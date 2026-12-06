package index

import (
	"bytes"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"

	"mach.dev/engine/doc"
	"mach.dev/engine/protocol"
	"mach.dev/engine/vfs"
)

// SymbolExtractor extracts top-level declarations for a source file.
// Higher layers (e.g. L5 session) may supply richer extractors, or pass nil
// to use Mach's fast built-in single-pass scanner.
type SymbolExtractor func(path string, lang doc.LanguageID, data []byte) []SymbolStub

// IndexStats summarizes an incremental or cold workspace indexing pass.
type IndexStats struct {
	TotalFiles     int `json:"totalFiles"`
	ReindexedFiles int `json:"reindexedFiles"`
	ReusedFiles    int `json:"reusedFiles"`
	TotalSymbols   int `json:"totalSymbols"`
	TrigramKeys    int `json:"trigramKeys"`
}

// GrepMatch represents one exact line/column text hit from trigram-accelerated grep.
type GrepMatch struct {
	Path     string `json:"path"`
	Line     int    `json:"line"` // 1-based line
	Col      int    `json:"col"`  // 1-based byte column
	LineText string `json:"lineText"`
}

// IndexWorkspace walks rootDir (respecting .gitignore via fsys.WalkFiles),
// reuses cached file stubs/trigrams whose (ModTime, Size) are unchanged, and
// indexes changed/new files in parallel across all CPU cores.
func (idx *StubIndex) IndexWorkspace(fsys vfs.FS, rootDir string, extractor SymbolExtractor) (IndexStats, error) {
	return idx.IndexWorkspaceCancelable(fsys, rootDir, extractor, nil)
}

// IndexWorkspaceCancelable indexes rootDir while cooperatively checking tok.
// If cancelled mid-run, workers exit promptly and the previous committed index
// remains intact.
func (idx *StubIndex) IndexWorkspaceCancelable(fsys vfs.FS, rootDir string, extractor SymbolExtractor, tok *protocol.CancelToken) (IndexStats, error) {
	if tok.IsCancelled() {
		return IndexStats{}, nil
	}
	files, err := fsys.WalkFiles(rootDir, 50000)
	if err != nil {
		return IndexStats{}, err
	}
	if tok.IsCancelled() {
		return IndexStats{}, nil
	}
	if extractor == nil {
		extractor = ScanDefaultSymbols
	}

	// Cheap pass first: only file fingerprints, so an unchanged workspace
	// never pays for rebuilding per-file stub/trigram tables.
	idx.mu.RLock()
	prevGen := idx.gen
	prevFiles := idx.files
	prevFileByPath := make(map[string]uint32, len(prevFiles))
	for i, f := range prevFiles {
		prevFileByPath[f.Path] = uint32(i)
	}
	idx.mu.RUnlock()

	type fileResult struct {
		rec    fileRecord
		stubs  []SymbolStub
		tris   []uint32
		reused bool
		oldID  uint32
	}

	results := make([]fileResult, len(files))
	var toIndex []int
	sameLayout := len(files) == len(prevFiles)

	for i, p := range files {
		if tok.IsCancelled() {
			return IndexStats{}, nil
		}
		lang := doc.DetectLanguage(p)
		var modNano, sizeBytes int64
		if info, statErr := fsys.Stat(p); statErr == nil {
			modNano = info.ModTime().UnixNano()
			sizeBytes = info.Size()
		}
		rec := fileRecord{
			Path:            p,
			ModTimeUnixNano: modNano,
			SizeBytes:       sizeBytes,
			Language:        lang,
		}
		if oldID, ok := prevFileByPath[p]; ok {
			oldRec := prevFiles[oldID]
			if oldRec.ModTimeUnixNano == modNano && oldRec.SizeBytes == sizeBytes && modNano != 0 {
				results[i] = fileResult{rec: rec, reused: true, oldID: oldID}
				if int(oldID) != i {
					sameLayout = false
				}
				continue
			}
		}
		sameLayout = false
		results[i].rec = rec
		toIndex = append(toIndex, i)
	}

	// Nothing changed (same files, same order, same fingerprints): the
	// committed index is already exactly what a rebuild would produce.
	if sameLayout {
		idx.mu.RLock()
		if idx.gen == prevGen {
			stats := IndexStats{
				TotalFiles:   len(idx.files),
				ReusedFiles:  len(idx.files),
				TotalSymbols: len(idx.stubs),
				TrigramKeys:  len(idx.trigrams),
			}
			idx.mu.RUnlock()
			return stats, nil
		}
		idx.mu.RUnlock()
	}

	// Something changed: gather the previous per-file stubs and trigrams for reuse.
	idx.mu.RLock()
	prevStubsByFile := make([][]SymbolStub, len(idx.files))
	for i := range idx.stubs {
		it := &idx.stubs[i]
		if int(it.fileID) < len(prevStubsByFile) {
			prevStubsByFile[it.fileID] = append(prevStubsByFile[it.fileID], it.stub)
		}
	}
	prevTrisByFile := make([][]uint32, len(idx.files))
	for tri, postings := range idx.trigrams {
		for _, fid := range postings {
			if int(fid) < len(prevTrisByFile) {
				prevTrisByFile[fid] = append(prevTrisByFile[fid], tri)
			}
		}
	}
	idx.mu.RUnlock()
	for i := range results {
		if results[i].reused {
			old := results[i].oldID
			if int(old) < len(prevStubsByFile) {
				results[i].stubs = prevStubsByFile[old]
				results[i].tris = prevTrisByFile[old]
			}
		}
	}

	if len(toIndex) > 0 {
		workers := runtime.GOMAXPROCS(0)
		if workers < 1 {
			workers = 1
		}
		if workers > len(toIndex) {
			workers = len(toIndex)
		}
		jobs := make(chan int, len(toIndex))
		for _, fi := range toIndex {
			jobs <- fi
		}
		close(jobs)

		var wg sync.WaitGroup
		wg.Add(workers)
		for w := 0; w < workers; w++ {
			go func() {
				defer wg.Done()
				for fi := range jobs {
					if tok.IsCancelled() {
						return
					}
					rec := results[fi].rec
					fileStub := SymbolStub{
						Name:     filepath.Base(rec.Path),
						Kind:     SymbolFile,
						Language: rec.Language,
						Path:     rec.Path,
						Line:     1,
					}
					data, readErr := fsys.ReadFile(rec.Path, 2<<20)
					if readErr != nil || isLikelyBinary(data) {
						results[fi].stubs = []SymbolStub{fileStub}
						continue
					}
					extracted := extractor(rec.Path, rec.Language, data)
					stubs := make([]SymbolStub, 0, 1+len(extracted))
					stubs = append(stubs, fileStub)
					stubs = append(stubs, extracted...)
					results[fi].stubs = stubs
					results[fi].tris = ExtractTrigrams(data)
				}
			}()
		}
		wg.Wait()
	}
	if tok.IsCancelled() {
		return IndexStats{}, nil
	}

	nextFiles := make([]fileRecord, len(results))
	totalStubs := 0
	reusedCount := 0
	for i := range results {
		nextFiles[i] = results[i].rec
		totalStubs += len(results[i].stubs)
		if results[i].reused {
			reusedCount++
		}
	}

	nextStubs := make([]indexedStub, 0, totalStubs)
	nextTris := make(map[uint32][]uint32, 4096)
	for i := range results {
		fid := uint32(i)
		for _, st := range results[i].stubs {
			nextStubs = append(nextStubs, makeIndexedStub(st, fid))
		}
		for _, tri := range results[i].tris {
			nextTris[tri] = append(nextTris[tri], fid)
		}
	}

	idx.mu.Lock()
	idx.files = nextFiles
	idx.stubs = nextStubs
	idx.trigrams = nextTris
	idx.gen++
	idx.mu.Unlock()

	return IndexStats{
		TotalFiles:     len(nextFiles),
		ReindexedFiles: len(toIndex),
		ReusedFiles:    reusedCount,
		TotalSymbols:   len(nextStubs),
		TrigramKeys:    len(nextTris),
	}, nil
}

// Grep uses the trigram inverted index to prune candidate files in microseconds,
// then scans only matching files for exact line/column hits.
func (idx *StubIndex) Grep(fsys vfs.FS, query string, caseSensitive bool, limit int) ([]GrepMatch, error) {
	if query == "" {
		return nil, nil
	}
	if limit <= 0 {
		limit = 100
	}

	candidatePaths := idx.candidateFilesForQuery(query)
	if len(candidatePaths) == 0 {
		return nil, nil
	}

	needle := []byte(query)
	needleLower := bytes.ToLower(needle)
	var matches []GrepMatch

	for _, p := range candidatePaths {
		data, err := fsys.ReadFile(p, 8<<20)
		if err != nil || isLikelyBinary(data) {
			continue
		}
		lineNum := 1
		pos := 0
		for pos <= len(data) {
			nl := bytes.IndexByte(data[pos:], '\n')
			var lineBytes []byte
			if nl < 0 {
				lineBytes = data[pos:]
			} else {
				lineBytes = data[pos : pos+nl]
			}
			lineBytes = bytes.TrimSuffix(lineBytes, []byte{'\r'})

			col := -1
			if caseSensitive {
				col = bytes.Index(lineBytes, needle)
			} else {
				col = bytes.Index(bytes.ToLower(lineBytes), needleLower)
			}
			if col >= 0 {
				matches = append(matches, GrepMatch{
					Path:     p,
					Line:     lineNum,
					Col:      col + 1,
					LineText: string(lineBytes),
				})
				if len(matches) >= limit {
					return matches, nil
				}
			}
			if nl < 0 {
				break
			}
			pos += nl + 1
			lineNum++
		}
	}
	return matches, nil
}

func (idx *StubIndex) candidateFilesForQuery(query string) []string {
	idx.mu.RLock()
	defer idx.mu.RUnlock()

	if len(idx.files) == 0 {
		return nil
	}
	qTris := ExtractTrigrams([]byte(query))
	if len(qTris) == 0 {
		// Short query (< 3 bytes): fall back to scanning all indexed files.
		paths := make([]string, len(idx.files))
		for i, f := range idx.files {
			paths[i] = f.Path
		}
		return paths
	}

	lists := make([][]uint32, 0, len(qTris))
	for _, tri := range qTris {
		p := idx.trigrams[tri]
		if len(p) == 0 {
			return nil
		}
		lists = append(lists, p)
	}
	sort.Slice(lists, func(i, j int) bool { return len(lists[i]) < len(lists[j]) })

	cur := lists[0]
	for i := 1; i < len(lists) && len(cur) > 0; i++ {
		cur = intersectSorted(cur, lists[i])
	}

	out := make([]string, 0, len(cur))
	for _, fid := range cur {
		if int(fid) < len(idx.files) {
			out = append(out, idx.files[fid].Path)
		}
	}
	return out
}

func intersectSorted(a, b []uint32) []uint32 {
	out := make([]uint32, 0, min(len(a), len(b)))
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		if a[i] == b[j] {
			out = append(out, a[i])
			i++
			j++
		} else if a[i] < b[j] {
			i++
		} else {
			j++
		}
	}
	return out
}

func lowerByte(b byte) byte {
	if b >= 'A' && b <= 'Z' {
		return b + ('a' - 'A')
	}
	return b
}

// ExtractTrigrams returns the sorted, deduplicated set of lowercase 3-byte
// trigrams present in data.
func ExtractTrigrams(data []byte) []uint32 {
	if len(data) < 3 {
		return nil
	}
	seen := make(map[uint32]struct{}, min(len(data), 1024))
	b0 := lowerByte(data[0])
	b1 := lowerByte(data[1])
	for i := 2; i < len(data); i++ {
		b2 := lowerByte(data[i])
		tri := uint32(b0)<<16 | uint32(b1)<<8 | uint32(b2)
		seen[tri] = struct{}{}
		b0, b1 = b1, b2
	}
	out := make([]uint32, 0, len(seen))
	for tri := range seen {
		out = append(out, tri)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func isLikelyBinary(data []byte) bool {
	sample := data
	if len(sample) > 8192 {
		sample = sample[:8192]
	}
	return bytes.IndexByte(sample, 0) >= 0
}

// ScanDefaultSymbols is a zero-regex, high-throughput (>2M LOC/s) symbol stub
// extractor for Go, Dart/Flutter, Protobuf, and SQL files.
func ScanDefaultSymbols(path string, lang doc.LanguageID, data []byte) []SymbolStub {
	switch lang {
	case doc.LangGo:
		return scanGoStubs(path, data)
	case doc.LangDart:
		return scanDartStubs(path, data)
	case doc.LangJava:
		return scanJavaStubs(path, data)
	case doc.LangProtobuf:
		return scanProtoStubs(path, data)
	case doc.LangSQL:
		return scanSQLStubs(path, data)
	default:
		return nil
	}
}

func scanGoStubs(path string, data []byte) []SymbolStub {
	var out []SymbolStub
	lineNum := 1
	for pos := 0; pos < len(data); {
		nl := bytes.IndexByte(data[pos:], '\n')
		var line []byte
		if nl < 0 {
			line = data[pos:]
		} else {
			line = data[pos : pos+nl]
		}
		trimmed := bytes.TrimSpace(line)
		switch {
		case bytes.HasPrefix(trimmed, []byte("func ")):
			rest := bytes.TrimSpace(trimmed[5:])
			kind := SymbolFunc
			if len(rest) > 0 && rest[0] == '(' {
				if closeIdx := bytes.IndexByte(rest, ')'); closeIdx > 0 {
					rest = bytes.TrimSpace(rest[closeIdx+1:])
					kind = SymbolMethod
				}
			}
			if name := leadingIdent(rest); name != "" {
				if kind == SymbolFunc && (strings.HasPrefix(name, "Test") || strings.HasPrefix(name, "Benchmark")) {
					kind = SymbolTest
				}
				out = append(out, SymbolStub{Name: name, Kind: kind, Language: doc.LangGo, Path: path, Line: lineNum})
			}
		case bytes.HasPrefix(trimmed, []byte("type ")):
			rest := bytes.TrimSpace(trimmed[5:])
			if name := leadingIdent(rest); name != "" {
				kind := SymbolStruct
				if bytes.Contains(rest, []byte("interface")) {
					kind = SymbolInterface
				}
				out = append(out, SymbolStub{Name: name, Kind: kind, Language: doc.LangGo, Path: path, Line: lineNum})
			}
		}
		if nl < 0 {
			break
		}
		pos += nl + 1
		lineNum++
	}
	return out
}

func scanDartStubs(path string, data []byte) []SymbolStub {
	var out []SymbolStub
	lineNum := 1
	for pos := 0; pos < len(data); {
		nl := bytes.IndexByte(data[pos:], '\n')
		var line []byte
		if nl < 0 {
			line = data[pos:]
		} else {
			line = data[pos : pos+nl]
		}
		trimmed := bytes.TrimSpace(line)
		switch {
		case bytes.Contains(trimmed, []byte("class ")):
			if idx := bytes.Index(trimmed, []byte("class ")); idx >= 0 && (idx == 0 || trimmed[idx-1] == ' ') {
				rest := bytes.TrimSpace(trimmed[idx+6:])
				if name := leadingIdent(rest); name != "" {
					kind := SymbolClass
					if bytes.Contains(rest, []byte("Widget")) {
						kind = SymbolWidget
					}
					out = append(out, SymbolStub{Name: name, Kind: kind, Language: doc.LangDart, Path: path, Line: lineNum})
				}
			}
		case bytes.HasPrefix(trimmed, []byte("void main(")) || bytes.HasPrefix(trimmed, []byte("Future<void> main(")):
			out = append(out, SymbolStub{Name: "main", Kind: SymbolFunc, Language: doc.LangDart, Path: path, Line: lineNum})
		case bytes.HasPrefix(trimmed, []byte("testWidgets(")) || bytes.HasPrefix(trimmed, []byte("test(")):
			if q := extractFirstQuoted(trimmed); q != "" {
				out = append(out, SymbolStub{Name: q, Kind: SymbolTest, Language: doc.LangDart, Path: path, Line: lineNum})
			}
		}
		if nl < 0 {
			break
		}
		pos += nl + 1
		lineNum++
	}
	return out
}

func scanJavaStubs(path string, data []byte) []SymbolStub {
	var out []SymbolStub
	lineNum := 1
	pendingTest := false
	for pos := 0; pos < len(data); {
		nl := bytes.IndexByte(data[pos:], '\n')
		var line []byte
		if nl < 0 {
			line = data[pos:]
		} else {
			line = data[pos : pos+nl]
		}
		trimmed := bytes.TrimSpace(line)
		switch {
		case len(trimmed) == 0 || bytes.HasPrefix(trimmed, []byte("//")) || bytes.HasPrefix(trimmed, []byte("*")):
			// Ignore blank lines and comments.
		case bytes.HasPrefix(trimmed, []byte("@Test")) ||
			bytes.HasPrefix(trimmed, []byte("@ParameterizedTest")) ||
			bytes.HasPrefix(trimmed, []byte("@RepeatedTest")):
			pendingTest = true
		default:
			if kw, kind := matchJavaTypeDecl(trimmed); kw != nil {
				if idx := bytes.Index(trimmed, kw); idx >= 0 {
					if name := leadingIdent(bytes.TrimSpace(trimmed[idx+len(kw):])); name != "" {
						out = append(out, SymbolStub{Name: name, Kind: kind, Language: doc.LangJava, Path: path, Line: lineNum})
					}
				}
				pendingTest = false
			} else if name := extractJavaMethodName(trimmed); name != "" {
				kind := SymbolMethod
				if pendingTest {
					kind = SymbolTest
				} else if name == "main" && bytes.Contains(trimmed, []byte("static")) && bytes.Contains(trimmed, []byte("void")) {
					kind = SymbolFunc
				}
				out = append(out, SymbolStub{Name: name, Kind: kind, Language: doc.LangJava, Path: path, Line: lineNum})
				pendingTest = false
			} else if !bytes.HasPrefix(trimmed, []byte("@")) {
				pendingTest = false
			}
		}
		if nl < 0 {
			break
		}
		pos += nl + 1
		lineNum++
	}
	return out
}

func matchJavaTypeDecl(trimmed []byte) ([]byte, SymbolKind) {
	candidates := []struct {
		kw   []byte
		kind SymbolKind
	}{
		{[]byte("@interface "), SymbolInterface},
		{[]byte("interface "), SymbolInterface},
		{[]byte("class "), SymbolClass},
		{[]byte("record "), SymbolClass},
		{[]byte("enum "), SymbolClass},
	}
	for _, c := range candidates {
		idx := bytes.Index(trimmed, c.kw)
		if idx >= 0 && (idx == 0 || trimmed[idx-1] == ' ') {
			return c.kw, c.kind
		}
	}
	return nil, ""
}

func extractJavaMethodName(trimmed []byte) string {
	paren := bytes.IndexByte(trimmed, '(')
	if paren <= 0 {
		return ""
	}
	before := bytes.TrimSpace(trimmed[:paren])
	if bytes.Contains(before, []byte("=")) || bytes.Contains(before, []byte("new ")) || bytes.Contains(before, []byte("return ")) {
		return ""
	}
	fields := bytes.Fields(before)
	if len(fields) < 2 {
		return ""
	}
	last := fields[len(fields)-1]
	name := leadingIdent(last)
	if name == "" || len(name) != len(last) {
		return ""
	}
	switch name {
	case "if", "for", "while", "switch", "catch", "synchronized", "return", "throw", "new":
		return ""
	}
	if bytes.HasSuffix(trimmed, []byte(";")) && !bytes.Contains(trimmed, []byte("abstract")) && !bytes.Contains(trimmed, []byte("native")) {
		return ""
	}
	return name
}

func scanProtoStubs(path string, data []byte) []SymbolStub {
	var out []SymbolStub
	lineNum := 1
	for pos := 0; pos < len(data); {
		nl := bytes.IndexByte(data[pos:], '\n')
		var line []byte
		if nl < 0 {
			line = data[pos:]
		} else {
			line = data[pos : pos+nl]
		}
		trimmed := bytes.TrimSpace(line)
		switch {
		case bytes.HasPrefix(trimmed, []byte("service ")):
			if name := leadingIdent(bytes.TrimSpace(trimmed[8:])); name != "" {
				out = append(out, SymbolStub{Name: name, Kind: SymbolService, Language: doc.LangProtobuf, Path: path, Line: lineNum})
			}
		case bytes.HasPrefix(trimmed, []byte("message ")):
			if name := leadingIdent(bytes.TrimSpace(trimmed[8:])); name != "" {
				out = append(out, SymbolStub{Name: name, Kind: SymbolMessage, Language: doc.LangProtobuf, Path: path, Line: lineNum})
			}
		case bytes.HasPrefix(trimmed, []byte("rpc ")):
			if name := leadingIdent(bytes.TrimSpace(trimmed[4:])); name != "" {
				out = append(out, SymbolStub{Name: name, Kind: SymbolMethod, Language: doc.LangProtobuf, Path: path, Line: lineNum})
			}
		}
		if nl < 0 {
			break
		}
		pos += nl + 1
		lineNum++
	}
	return out
}

func scanSQLStubs(path string, data []byte) []SymbolStub {
	var out []SymbolStub
	lineNum := 1
	for pos := 0; pos < len(data); {
		nl := bytes.IndexByte(data[pos:], '\n')
		var line []byte
		if nl < 0 {
			line = data[pos:]
		} else {
			line = data[pos : pos+nl]
		}
		upper := bytes.ToUpper(bytes.TrimSpace(line))
		if bytes.HasPrefix(upper, []byte("CREATE TABLE ")) {
			rest := bytes.TrimSpace(bytes.TrimSpace(line)[13:])
			if bytes.HasPrefix(bytes.ToUpper(rest), []byte("IF NOT EXISTS ")) {
				rest = bytes.TrimSpace(rest[14:])
			}
			if name := leadingIdent(rest); name != "" {
				out = append(out, SymbolStub{Name: name, Kind: SymbolTable, Language: doc.LangSQL, Path: path, Line: lineNum})
			}
		}
		if nl < 0 {
			break
		}
		pos += nl + 1
		lineNum++
	}
	return out
}

func leadingIdent(b []byte) string {
	end := 0
	for end < len(b) {
		c := b[end]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_' || (end > 0 && c >= '0' && c <= '9') {
			end++
		} else {
			break
		}
	}
	return string(b[:end])
}

func extractFirstQuoted(b []byte) string {
	for _, q := range []byte{'\'', '"'} {
		s := bytes.IndexByte(b, q)
		if s < 0 {
			continue
		}
		e := bytes.IndexByte(b[s+1:], q)
		if e > 0 {
			return string(b[s+1 : s+1+e])
		}
	}
	return ""
}
