package polyglot

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"mach.dev/engine/doc"
	"mach.dev/engine/vfs"
)

// Graph holds all discovered cross-language Go <-> Dart edges in a workspace.
type Graph struct {
	Edges  []CrossLangEdge    `json:"edges"`
	ByKind map[BridgeKind]int `json:"byKind"`
}

var (
	protoServiceRe = regexp.MustCompile(`^\s*service\s+([A-Za-z_][A-Za-z0-9_]*)\s*\{`)
	protoRPCRe     = regexp.MustCompile(`^\s*rpc\s+([A-Za-z_][A-Za-z0-9_]*)\s*\(`)
	goExportRe     = regexp.MustCompile(`^\s*//export\s+([A-Za-z_][A-Za-z0-9_]*)`)
	goJSONRPCRegRe = regexp.MustCompile(`(?:ID:\s*"([a-zA-Z0-9_.-]+)"|Register\(\s*"([a-zA-Z0-9_.-]+)")`)
	goHTTPRouteRe  = regexp.MustCompile(`(?:HandleFunc|Handle|GET|POST|PUT|DELETE|PATCH)\s*\(\s*"(/[a-zA-Z0-9_./:{}-]+)"`)
	openAPIPathRe  = regexp.MustCompile(`^\s{2}["']?(/[a-zA-Z0-9_./:{}-]+)["']?\s*:\s*$`)
	dartJSONRPCRe  = regexp.MustCompile(`dispatchCommand\s*\(\s*['"]([a-zA-Z0-9_.-]+)['"]`)
	dartFFILookup  = regexp.MustCompile(`lookup(?:Function)?(?:<[^>]+>)?\s*\(\s*['"]([A-Za-z_][A-Za-z0-9_]*)['"]`)
	dartHTTPPathRe = regexp.MustCompile(`['"]((?:https?://[^'"]+)?(/[a-zA-Z0-9_./:{}-]+))['"]`)
	dartMethodCall = regexp.MustCompile(`\.([a-zA-Z_][A-Za-z0-9_]*)\s*\(`)
)

// BuildGraph scans workspace files (merged with unsaved buffer overlays) and
// constructs Go <-> Dart cross-language links for Protobuf/gRPC, JSON-RPC,
// OpenAPI/HTTP routes, and dart:ffi <-> Go //export symbols.
func BuildGraph(fsys vfs.FS, rootDir string, overlays map[string]string) (Graph, error) {
	files := collectPolyglotFiles(fsys, rootDir, overlays)

	// Collected endpoints keyed by contract identifier.
	protoRPCs := make(map[string]string) // methodName -> "Service.Method"
	goRPCs := make(map[string][]EndpointRef)
	goJSONRPC := make(map[string][]EndpointRef)
	goRoutes := make(map[string][]EndpointRef)
	goExports := make(map[string][]EndpointRef)
	openAPIRoutes := make(map[string]bool)

	dartCalls := make(map[string][]EndpointRef) // lower(methodName) -> call sites
	dartJSONRPC := make(map[string][]EndpointRef)
	dartRoutes := make(map[string][]EndpointRef)
	dartFFI := make(map[string][]EndpointRef)

	for _, p := range files {
		src, ok := readFileWithOverlay(fsys, overlays, p)
		if !ok {
			continue
		}
		ext := strings.ToLower(filepath.Ext(p))
		switch ext {
		case ".proto":
			scanProtoFile(src, protoRPCs)
		case ".yaml", ".yml":
			if strings.Contains(src, "openapi:") || strings.Contains(src, "paths:") {
				scanOpenAPIFile(src, openAPIRoutes)
			}
		case ".go":
			scanGoFile(p, src, goRPCs, goJSONRPC, goRoutes, goExports)
		case ".dart":
			scanDartFile(p, src, dartCalls, dartJSONRPC, dartRoutes, dartFFI)
		}
	}

	var edges []CrossLangEdge
	seen := make(map[string]bool)
	addEdge := func(e CrossLangEdge) {
		key := string(e.Kind) + "|" + e.Contract + "|" + e.GoSide.Path + "|" + e.DartSide.Path + "|" + e.GoSide.Symbol + "|" + e.DartSide.Symbol
		if seen[key] {
			return
		}
		seen[key] = true
		edges = append(edges, e)
	}

	// 1. Protobuf/gRPC edges: .proto rpc Method -> Go handler method <-> Dart client call (.lowerCamelMethod)
	for method, fullContract := range protoRPCs {
		goHandlers := goRPCs[method]
		dartSites := dartCalls[strings.ToLower(method)]
		for _, g := range goHandlers {
			for _, d := range dartSites {
				addEdge(CrossLangEdge{
					Kind:     BridgeProtobufRPC,
					Contract: fullContract,
					GoSide:   g,
					DartSide: d,
				})
			}
		}
	}

	// 2. JSON-RPC method edges (e.g. Mach's own Go CommandRegistry <-> Flutter dispatchCommand)
	for method, gList := range goJSONRPC {
		dList := dartJSONRPC[method]
		for _, g := range gList {
			for _, d := range dList {
				addEdge(CrossLangEdge{
					Kind:     BridgeJSONRPC,
					Contract: method,
					GoSide:   g,
					DartSide: d,
				})
			}
		}
	}

	// 3. OpenAPI / HTTP route edges
	for route, gList := range goRoutes {
		dList := dartRoutes[route]
		if len(dList) == 0 && !openAPIRoutes[route] {
			continue
		}
		for _, g := range gList {
			for _, d := range dList {
				addEdge(CrossLangEdge{
					Kind:     BridgeOpenAPI,
					Contract: route,
					GoSide:   g,
					DartSide: d,
				})
			}
		}
	}

	// 4. Dart FFI <-> Go //export C-shared symbols
	for sym, gList := range goExports {
		dList := dartFFI[sym]
		for _, g := range gList {
			for _, d := range dList {
				addEdge(CrossLangEdge{
					Kind:     BridgeDartGoFFI,
					Contract: sym,
					GoSide:   g,
					DartSide: d,
				})
			}
		}
	}

	sort.Slice(edges, func(i, j int) bool {
		if edges[i].Kind != edges[j].Kind {
			return edges[i].Kind < edges[j].Kind
		}
		if edges[i].Contract != edges[j].Contract {
			return edges[i].Contract < edges[j].Contract
		}
		return edges[i].GoSide.Path < edges[j].GoSide.Path
	})

	byKind := make(map[BridgeKind]int)
	for _, e := range edges {
		byKind[e.Kind]++
	}
	return Graph{Edges: edges, ByKind: byKind}, nil
}

// ResolveAt returns all CrossLangEdges matching either side at (docPath, 0-based line)
// or matching a symbol/contract substring on that line.
func (g Graph) ResolveAt(docPath string, line0 int, lineText string) []CrossLangEdge {
	clean := filepath.Clean(docPath)
	line1 := line0 + 1
	var matched []CrossLangEdge
	for _, e := range g.Edges {
		if filepath.Clean(e.DartSide.Path) == clean && e.DartSide.Line == line1 {
			matched = append(matched, e)
			continue
		}
		if filepath.Clean(e.GoSide.Path) == clean && e.GoSide.Line == line1 {
			matched = append(matched, e)
			continue
		}
	}
	if len(matched) > 0 || strings.TrimSpace(lineText) == "" {
		return matched
	}
	// Fallback: match contract/symbol referenced on the current line.
	lowerLine := strings.ToLower(lineText)
	for _, e := range g.Edges {
		if strings.Contains(lineText, e.Contract) ||
			strings.Contains(lowerLine, strings.ToLower(e.GoSide.Symbol)) ||
			strings.Contains(lowerLine, strings.ToLower(e.DartSide.Symbol)) {
			matched = append(matched, e)
		}
	}
	return matched
}

func scanProtoFile(src string, out map[string]string) {
	service := ""
	for _, ln := range strings.Split(src, "\n") {
		if m := protoServiceRe.FindStringSubmatch(ln); m != nil {
			service = m[1]
			continue
		}
		if m := protoRPCRe.FindStringSubmatch(ln); m != nil {
			rpcName := m[1]
			if service != "" {
				out[rpcName] = service + "." + rpcName
			} else {
				out[rpcName] = rpcName
			}
		}
	}
}

func scanOpenAPIFile(src string, out map[string]bool) {
	for _, ln := range strings.Split(src, "\n") {
		if m := openAPIPathRe.FindStringSubmatch(ln); m != nil {
			out[m[1]] = true
		}
	}
}

func scanGoFile(
	path, src string,
	goRPCs, goJSONRPC, goRoutes, goExports map[string][]EndpointRef,
) {
	lines := strings.Split(src, "\n")
	for i, ln := range lines {
		line1 := i + 1
		if m := goExportRe.FindStringSubmatch(ln); m != nil {
			sym := m[1]
			goExports[sym] = append(goExports[sym], EndpointRef{
				Language: doc.LangGo,
				Symbol:   sym,
				Path:     path,
				Line:     line1 + 1,
			})
		}
		if m := goJSONRPCRegRe.FindStringSubmatch(ln); m != nil {
			cmd := m[1]
			if cmd == "" {
				cmd = m[2]
			}
			if strings.Contains(cmd, ".") {
				goJSONRPC[cmd] = append(goJSONRPC[cmd], EndpointRef{
					Language: doc.LangGo,
					Symbol:   cmd,
					Path:     path,
					Line:     line1,
				})
			}
		}
		if m := goHTTPRouteRe.FindStringSubmatch(ln); m != nil {
			route := m[1]
			goRoutes[route] = append(goRoutes[route], EndpointRef{
				Language: doc.LangGo,
				Symbol:   route,
				Path:     path,
				Line:     line1,
			})
		}
	}

	// Parse Go AST for exported RPC handler methods (`func (s *Srv) Method(ctx ...)`).
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, src, parser.SkipObjectResolution)
	if err != nil && file == nil {
		return
	}
	for _, decl := range file.Decls {
		fd, ok := decl.(*ast.FuncDecl)
		if !ok || fd.Name == nil || fd.Recv == nil || len(fd.Name.Name) == 0 {
			continue
		}
		if !unicode.IsUpper(rune(fd.Name.Name[0])) {
			continue
		}
		line1 := fset.Position(fd.Name.Pos()).Line
		goRPCs[fd.Name.Name] = append(goRPCs[fd.Name.Name], EndpointRef{
			Language: doc.LangGo,
			Symbol:   fd.Name.Name,
			Path:     path,
			Line:     line1,
		})
	}
}

func scanDartFile(
	path, src string,
	dartCalls, dartJSONRPC, dartRoutes, dartFFI map[string][]EndpointRef,
) {
	for i, ln := range strings.Split(src, "\n") {
		line1 := i + 1
		if m := dartJSONRPCRe.FindStringSubmatch(ln); m != nil {
			cmd := m[1]
			dartJSONRPC[cmd] = append(dartJSONRPC[cmd], EndpointRef{
				Language: doc.LangDart,
				Symbol:   cmd,
				Path:     path,
				Line:     line1,
			})
		}
		if m := dartFFILookup.FindStringSubmatch(ln); m != nil {
			sym := m[1]
			dartFFI[sym] = append(dartFFI[sym], EndpointRef{
				Language: doc.LangDart,
				Symbol:   sym,
				Path:     path,
				Line:     line1,
			})
		}
		for _, m := range dartHTTPPathRe.FindAllStringSubmatch(ln, -1) {
			if len(m) >= 3 && strings.HasPrefix(m[2], "/api/") {
				route := m[2]
				dartRoutes[route] = append(dartRoutes[route], EndpointRef{
					Language: doc.LangDart,
					Symbol:   route,
					Path:     path,
					Line:     line1,
				})
			}
		}
		for _, m := range dartMethodCall.FindAllStringSubmatch(ln, -1) {
			if len(m) >= 2 {
				callName := m[1]
				dartCalls[strings.ToLower(callName)] = append(dartCalls[strings.ToLower(callName)], EndpointRef{
					Language: doc.LangDart,
					Symbol:   callName,
					Path:     path,
					Line:     line1,
				})
			}
		}
	}
}

func collectPolyglotFiles(fsys vfs.FS, rootDir string, overlays map[string]string) []string {
	seen := make(map[string]bool)
	var out []string
	add := func(p string) {
		clean := filepath.Clean(p)
		ext := strings.ToLower(filepath.Ext(clean))
		switch ext {
		case ".go", ".dart", ".proto", ".yaml", ".yml":
		default:
			return
		}
		if seen[clean] {
			return
		}
		seen[clean] = true
		out = append(out, clean)
	}
	for p := range overlays {
		add(p)
	}
	if fsys != nil && rootDir != "" {
		if files, err := fsys.WalkFiles(rootDir, 5000); err == nil {
			for _, f := range files {
				add(f)
			}
		}
	}
	sort.Strings(out)
	return out
}

func readFileWithOverlay(fsys vfs.FS, overlays map[string]string, path string) (string, bool) {
	clean := filepath.Clean(path)
	if txt, ok := overlays[clean]; ok {
		return txt, true
	}
	if fsys == nil {
		return "", false
	}
	b, err := fsys.ReadFile(clean, 2<<20)
	if err != nil {
		return "", false
	}
	return string(b), true
}
