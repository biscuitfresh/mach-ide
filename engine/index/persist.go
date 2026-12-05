package index

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"sort"

	"mach.dev/engine/doc"
)

const (
	indexMagic   = "MACHIDX1"
	indexVersion = uint32(1)
)

var (
	ErrCorruptIndex = errors.New("index: corrupt or incompatible persistent index file")
)

var symbolKindTable = []SymbolKind{
	SymbolFunc,
	SymbolMethod,
	SymbolStruct,
	SymbolInterface,
	SymbolClass,
	SymbolWidget,
	SymbolTest,
	SymbolFile,
	SymbolService,
	SymbolMessage,
	SymbolTable,
}

var languageTable = []doc.LanguageID{
	doc.LangPlain,
	doc.LangGo,
	doc.LangDart,
	doc.LangYAML,
	doc.LangTOML,
	doc.LangJSON,
	doc.LangProtobuf,
	doc.LangSQL,
	doc.LangMarkdown,
}

func encodeSymbolKind(k SymbolKind) byte {
	for i, v := range symbolKindTable {
		if v == k {
			return byte(i)
		}
	}
	return byte(len(symbolKindTable))
}

func decodeSymbolKind(b byte) SymbolKind {
	if int(b) < len(symbolKindTable) {
		return symbolKindTable[b]
	}
	return SymbolFile
}

func encodeLanguage(l doc.LanguageID) byte {
	for i, v := range languageTable {
		if v == l {
			return byte(i)
		}
	}
	return 0
}

func decodeLanguage(b byte) doc.LanguageID {
	if int(b) < len(languageTable) {
		return languageTable[b]
	}
	return doc.LangPlain
}

// SaveFile atomically writes the StubIndex (file fingerprints, deduplicated stubs,
// and delta-encoded trigram posting lists) with a CRC32 integrity checksum.
func (idx *StubIndex) SaveFile(path string) error {
	clean := filepath.Clean(path)
	if err := os.MkdirAll(filepath.Dir(clean), 0o700); err != nil {
		return err
	}

	idx.mu.RLock()
	payload := idx.encodePayloadLocked()
	savedGen := idx.gen
	idx.mu.RUnlock()

	checksum := crc32.ChecksumIEEE(payload)
	var header [16]byte
	copy(header[0:8], indexMagic)
	binary.LittleEndian.PutUint32(header[8:12], indexVersion)
	binary.LittleEndian.PutUint32(header[12:16], checksum)

	tmp, err := os.CreateTemp(filepath.Dir(clean), ".mach-idx-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	bw := bufio.NewWriterSize(tmp, 256*1024)
	if _, err := bw.Write(header[:]); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := bw.Write(payload); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := bw.Flush(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, clean); err != nil {
		return err
	}
	cleanup = false
	idx.mu.Lock()
	idx.savedGen = savedGen
	idx.persisted = true
	idx.mu.Unlock()
	return nil
}

// LoadFile reads, CRC32-verifies, and loads a persisted StubIndex into memory.
func (idx *StubIndex) LoadFile(path string) error {
	raw, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return err
	}
	if len(raw) < 16 {
		return ErrCorruptIndex
	}
	if string(raw[0:8]) != indexMagic {
		return ErrCorruptIndex
	}
	if binary.LittleEndian.Uint32(raw[8:12]) != indexVersion {
		return ErrCorruptIndex
	}
	wantCRC := binary.LittleEndian.Uint32(raw[12:16])
	payload := raw[16:]
	if crc32.ChecksumIEEE(payload) != wantCRC {
		return ErrCorruptIndex
	}

	files, stubs, trigrams, err := decodePayload(payload)
	if err != nil {
		return err
	}

	idx.mu.Lock()
	idx.files = files
	idx.stubs = stubs
	idx.trigrams = trigrams
	idx.gen++
	idx.savedGen = idx.gen
	idx.persisted = true
	idx.mu.Unlock()
	return nil
}

func (idx *StubIndex) encodePayloadLocked() []byte {
	var buf bytes.Buffer
	buf.Grow(len(idx.files)*64 + len(idx.stubs)*32 + len(idx.trigrams)*16)

	var scratch [binary.MaxVarintLen64]byte
	writeUV := func(v uint64) {
		n := binary.PutUvarint(scratch[:], v)
		buf.Write(scratch[:n])
	}
	writeStr := func(s string) {
		writeUV(uint64(len(s)))
		buf.WriteString(s)
	}

	// 1. Files
	writeUV(uint64(len(idx.files)))
	for _, f := range idx.files {
		writeStr(f.Path)
		var meta [17]byte
		binary.LittleEndian.PutUint64(meta[0:8], uint64(f.ModTimeUnixNano))
		binary.LittleEndian.PutUint64(meta[8:16], uint64(f.SizeBytes))
		meta[16] = encodeLanguage(f.Language)
		buf.Write(meta[:])
	}

	// 2. Stubs
	writeUV(uint64(len(idx.stubs)))
	for i := range idx.stubs {
		it := &idx.stubs[i]
		writeStr(it.stub.Name)
		buf.WriteByte(encodeSymbolKind(it.stub.Kind))
		buf.WriteByte(encodeLanguage(it.stub.Language))
		writeUV(uint64(it.fileID))
		writeUV(uint64(it.stub.Line))
	}

	// 3. Trigram inverted index (sorted keys, delta-encoded posting lists)
	keys := make([]uint32, 0, len(idx.trigrams))
	for k := range idx.trigrams {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })

	writeUV(uint64(len(keys)))
	var triBuf [4]byte
	for _, k := range keys {
		postings := idx.trigrams[k]
		binary.LittleEndian.PutUint32(triBuf[:], k)
		buf.Write(triBuf[:])
		writeUV(uint64(len(postings)))
		var prev uint32
		for j, fid := range postings {
			delta := fid
			if j > 0 {
				delta = fid - prev
			}
			writeUV(uint64(delta))
			prev = fid
		}
	}
	return buf.Bytes()
}

func decodePayload(payload []byte) ([]fileRecord, []indexedStub, map[uint32][]uint32, error) {
	r := bytes.NewReader(payload)
	readUV := func() (uint64, error) {
		return binary.ReadUvarint(r)
	}
	readStr := func() (string, error) {
		n, err := readUV()
		if err != nil || n > (16<<20) {
			return "", ErrCorruptIndex
		}
		if n == 0 {
			return "", nil
		}
		b := make([]byte, n)
		if _, err := io.ReadFull(r, b); err != nil {
			return "", ErrCorruptIndex
		}
		return string(b), nil
	}

	// 1. Files
	numFiles, err := readUV()
	if err != nil || numFiles > 2_000_000 {
		return nil, nil, nil, ErrCorruptIndex
	}
	files := make([]fileRecord, numFiles)
	var meta [17]byte
	for i := uint64(0); i < numFiles; i++ {
		p, err := readStr()
		if err != nil {
			return nil, nil, nil, err
		}
		if _, err := io.ReadFull(r, meta[:]); err != nil {
			return nil, nil, nil, ErrCorruptIndex
		}
		files[i] = fileRecord{
			Path:            p,
			ModTimeUnixNano: int64(binary.LittleEndian.Uint64(meta[0:8])),
			SizeBytes:       int64(binary.LittleEndian.Uint64(meta[8:16])),
			Language:        decodeLanguage(meta[16]),
		}
	}

	// 2. Stubs
	numStubs, err := readUV()
	if err != nil || numStubs > 10_000_000 {
		return nil, nil, nil, ErrCorruptIndex
	}
	stubs := make([]indexedStub, numStubs)
	var kindLang [2]byte
	for i := uint64(0); i < numStubs; i++ {
		name, err := readStr()
		if err != nil {
			return nil, nil, nil, err
		}
		if _, err := io.ReadFull(r, kindLang[:]); err != nil {
			return nil, nil, nil, ErrCorruptIndex
		}
		fid, err := readUV()
		if err != nil || fid >= numFiles {
			return nil, nil, nil, ErrCorruptIndex
		}
		line, err := readUV()
		if err != nil {
			return nil, nil, nil, ErrCorruptIndex
		}
		stubs[i] = makeIndexedStub(SymbolStub{
			Name:     name,
			Kind:     decodeSymbolKind(kindLang[0]),
			Language: decodeLanguage(kindLang[1]),
			Path:     files[fid].Path,
			Line:     int(line),
		}, uint32(fid))
	}

	// 3. Trigrams
	numTris, err := readUV()
	if err != nil || numTris > 5_000_000 {
		return nil, nil, nil, ErrCorruptIndex
	}
	trigrams := make(map[uint32][]uint32, numTris)
	var triBuf [4]byte
	for i := uint64(0); i < numTris; i++ {
		if _, err := io.ReadFull(r, triBuf[:]); err != nil {
			return nil, nil, nil, ErrCorruptIndex
		}
		key := binary.LittleEndian.Uint32(triBuf[:])
		cnt, err := readUV()
		if err != nil || cnt > numFiles {
			return nil, nil, nil, ErrCorruptIndex
		}
		postings := make([]uint32, cnt)
		var prev uint32
		for j := uint64(0); j < cnt; j++ {
			delta, err := readUV()
			if err != nil {
				return nil, nil, nil, ErrCorruptIndex
			}
			cur := uint32(delta)
			if j > 0 {
				cur = prev + uint32(delta)
			}
			if uint64(cur) >= numFiles {
				return nil, nil, nil, ErrCorruptIndex
			}
			postings[j] = cur
			prev = cur
		}
		trigrams[key] = postings
	}

	return files, stubs, trigrams, nil
}
