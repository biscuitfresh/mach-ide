package syntax

import (
	"errors"
	"fmt"
	"sync"

	"github.com/odvcencio/gotreesitter"
	"github.com/odvcencio/gotreesitter/grammars"

	"mach.dev/engine/doc"
)

var (
	ErrUnsupportedLanguage = errors.New("syntax: unsupported language")
	ErrTreeClosed          = errors.New("syntax: incremental tree is closed")
)

// EditInput describes a single byte+point buffer mutation for incremental re-parsing.
type EditInput struct {
	StartByte   uint32
	OldEndByte  uint32
	NewEndByte  uint32
	StartRow    uint32
	StartCol    uint32
	OldEndRow   uint32
	OldEndCol   uint32
	NewEndRow   uint32
	NewEndCol   uint32
}

type cachedGrammar struct {
	entry     *grammars.LangEntry
	lang      *gotreesitter.Language
	parsers   sync.Pool
	kindNames []string
	kindInfos []kindInfo
}

var (
	grammarMu    sync.RWMutex
	grammarCache = make(map[doc.LanguageID]*cachedGrammar)
)

var langToGrammarName = map[doc.LanguageID]string{
	doc.LangGo:       "go",
	doc.LangDart:     "dart",
	doc.LangJava:     "java",
	doc.LangYAML:     "yaml",
	doc.LangJSON:     "json",
	doc.LangProtobuf: "proto",
	doc.LangSQL:      "sql",
	doc.LangMarkdown: "markdown",
	doc.LangTOML:     "toml",
}

// SupportedLanguages returns the list of languages backed by pure-Go gotreesitter CSTs.
func SupportedLanguages() []doc.LanguageID {
	return []doc.LanguageID{
		doc.LangGo,
		doc.LangDart,
		doc.LangJava,
		doc.LangYAML,
		doc.LangJSON,
		doc.LangProtobuf,
		doc.LangSQL,
		doc.LangMarkdown,
		doc.LangTOML,
	}
}

func loadGrammar(lang doc.LanguageID) (*cachedGrammar, error) {
	grammarMu.RLock()
	cg, ok := grammarCache[lang]
	grammarMu.RUnlock()
	if ok {
		return cg, nil
	}

	gName, supported := langToGrammarName[lang]
	if !supported {
		return nil, fmt.Errorf("%w: %q", ErrUnsupportedLanguage, lang)
	}

	grammarMu.Lock()
	defer grammarMu.Unlock()
	if cg, ok := grammarCache[lang]; ok {
		return cg, nil
	}

	entry := grammars.DetectLanguageByName(gName)
	if entry == nil {
		return nil, fmt.Errorf("%w: grammar %q not found", ErrUnsupportedLanguage, gName)
	}
	gtsLang := entry.Language()
	if gtsLang == nil {
		return nil, fmt.Errorf("%w: grammar %q failed to initialize", ErrUnsupportedLanguage, gName)
	}

	baseKinds := make([]string, len(gtsLang.SymbolNames)+1)
	copy(baseKinds, gtsLang.SymbolNames)
	baseKinds[len(gtsLang.SymbolNames)] = "ERROR"

	cg = &cachedGrammar{
		entry:     entry,
		lang:      gtsLang,
		kindNames: baseKinds,
		kindInfos: buildKindInfos(baseKinds),
	}
	cg.parsers.New = func() any {
		return gotreesitter.NewParser(gtsLang)
	}
	grammarCache[lang] = cg
	return cg, nil
}

// Parse performs a pure-Go gotreesitter parse and flattens the result into
// Mach's pointer-free noscan Tree arena.
func Parse(lang doc.LanguageID, src []byte) (*Tree, error) {
	cg, err := loadGrammar(lang)
	if err != nil {
		return nil, err
	}
	p := cg.parsers.Get().(*gotreesitter.Parser)
	defer cg.parsers.Put(p)

	var raw *gotreesitter.Tree
	if cg.entry.TokenSourceFactory != nil {
		raw, err = p.ParseWithTokenSource(src, cg.entry.TokenSourceFactory(src, cg.lang))
	} else {
		raw, err = p.Parse(src)
	}
	if err != nil {
		return nil, err
	}
	defer raw.Release()

	return flattenTree(lang, cg, raw, 256), nil
}

// IncrementalTree maintains a gotreesitter parser + previous tree for O(edit)
// incremental re-parsing alongside Mach's immutable noscan Tree arena snapshot.
type IncrementalTree struct {
	mu      sync.Mutex
	lang    doc.LanguageID
	cg      *cachedGrammar
	parser  *gotreesitter.Parser
	rawTree *gotreesitter.Tree
	arena   *Tree
	srcBuf  []byte
	closed  bool
}

// NewIncremental parses initial src and prepares an incremental CST session.
func NewIncremental(lang doc.LanguageID, src []byte) (*IncrementalTree, error) {
	return NewIncrementalWith(lang, func(dst []byte) []byte {
		return append(dst, src...)
	})
}

// NewIncrementalWith fills an internal scratch buffer via appendSrc, parses it,
// and prepares an incremental CST session without forcing a Rope->string->[]byte copy.
func NewIncrementalWith(lang doc.LanguageID, appendSrc func([]byte) []byte) (*IncrementalTree, error) {
	cg, err := loadGrammar(lang)
	if err != nil {
		return nil, err
	}
	srcBuf := appendSrc(nil)
	p := gotreesitter.NewParser(cg.lang)
	var raw *gotreesitter.Tree
	if cg.entry.TokenSourceFactory != nil {
		raw, err = p.ParseWithTokenSource(srcBuf, cg.entry.TokenSourceFactory(srcBuf, cg.lang))
	} else {
		raw, err = p.Parse(srcBuf)
	}
	if err != nil {
		return nil, err
	}
	return &IncrementalTree{
		lang:    lang,
		cg:      cg,
		parser:  p,
		rawTree: raw,
		arena:   flattenTree(lang, cg, raw, 256),
		srcBuf:  srcBuf,
	}, nil
}

// Snapshot returns the latest immutable flat CST arena.
func (it *IncrementalTree) Snapshot() *Tree {
	if it == nil {
		return nil
	}
	it.mu.Lock()
	defer it.mu.Unlock()
	return it.arena
}

// ApplyEdit updates the syntax tree incrementally using gotreesitter.InputEdit
// and projects a fresh immutable noscan Tree arena.
func (it *IncrementalTree) ApplyEdit(newSrc []byte, edit EditInput) (*Tree, error) {
	return it.applyEditBytes(newSrc, edit)
}

// ApplyEditWith fills the IncrementalTree's reusable byte buffer via appendSrc
// and performs an incremental re-parse without per-edit full-file string/[]byte allocations.
func (it *IncrementalTree) ApplyEditWith(appendSrc func([]byte) []byte, edit EditInput) (*Tree, error) {
	it.mu.Lock()
	defer it.mu.Unlock()
	if it.closed || it.rawTree == nil {
		return nil, ErrTreeClosed
	}
	it.srcBuf = appendSrc(it.srcBuf[:0])
	return it.applyEditLocked(it.srcBuf, edit)
}

func (it *IncrementalTree) applyEditBytes(newSrc []byte, edit EditInput) (*Tree, error) {
	it.mu.Lock()
	defer it.mu.Unlock()
	if it.closed || it.rawTree == nil {
		return nil, ErrTreeClosed
	}
	return it.applyEditLocked(newSrc, edit)
}

func (it *IncrementalTree) applyEditLocked(newSrc []byte, edit EditInput) (*Tree, error) {
	it.rawTree.Edit(gotreesitter.InputEdit{
		StartByte:   edit.StartByte,
		OldEndByte:  edit.OldEndByte,
		NewEndByte:  edit.NewEndByte,
		StartPoint:  gotreesitter.Point{Row: edit.StartRow, Column: edit.StartCol},
		OldEndPoint: gotreesitter.Point{Row: edit.OldEndRow, Column: edit.OldEndCol},
		NewEndPoint: gotreesitter.Point{Row: edit.NewEndRow, Column: edit.NewEndCol},
	})

	var next *gotreesitter.Tree
	var err error
	if it.cg.entry.TokenSourceFactory != nil {
		next, err = it.parser.ParseIncrementalWithTokenSource(
			newSrc, it.rawTree, it.cg.entry.TokenSourceFactory(newSrc, it.cg.lang),
		)
	} else {
		next, err = it.parser.ParseIncremental(newSrc, it.rawTree)
	}
	if err != nil {
		return nil, err
	}

	old := it.rawTree
	it.rawTree = next
	old.Release()

	prevCap := 256
	if it.arena != nil && len(it.arena.Nodes) > prevCap {
		prevCap = len(it.arena.Nodes) + 16
	}
	it.arena = flattenTree(it.lang, it.cg, next, prevCap)
	return it.arena, nil
}

// Close releases underlying gotreesitter tree resources.
func (it *IncrementalTree) Close() {
	if it == nil {
		return
	}
	it.mu.Lock()
	defer it.mu.Unlock()
	if !it.closed && it.rawTree != nil {
		it.rawTree.Release()
		it.rawTree = nil
	}
	it.srcBuf = nil
	it.closed = true
}

func flattenTree(lang doc.LanguageID, cg *cachedGrammar, raw *gotreesitter.Tree, capHint int) *Tree {
	root := raw.RootNode()
	if root == nil {
		return &Tree{Language: lang}
	}

	gtsLang := cg.lang
	kindNames := cg.kindNames
	kindInfos := cg.kindInfos
	var extraKinds map[string]uint16
	copiedKinds := false

	resolveKind := func(gn *gotreesitter.Node) uint16 {
		name := gn.Type(gtsLang)
		sym := int(gn.Symbol())
		if sym >= 0 && sym < len(cg.kindNames) && cg.kindNames[sym] == name {
			return uint16(sym)
		}
		if name == "ERROR" {
			return uint16(len(cg.kindNames) - 1)
		}
		if extraKinds != nil {
			if id, ok := extraKinds[name]; ok {
				return id
			}
		} else {
			extraKinds = make(map[string]uint16, 4)
		}
		if !copiedKinds {
			kindNames = append([]string(nil), cg.kindNames...)
			kindInfos = append([]kindInfo(nil), cg.kindInfos...)
			copiedKinds = true
		}
		id := uint16(len(kindNames))
		kindNames = append(kindNames, name)
		var ki kindInfo
		ki.atomic, ki.isAtomic = classifyAtomicNode(name)
		ki.leaf, ki.identLike = classifyNamedKind(name)
		kindInfos = append(kindInfos, ki)
		extraKinds[name] = id
		return id
	}

	if capHint < 256 {
		capHint = 256
	}
	// Nodes[0] is sentinel so NodeID(0) denotes "no node".
	nodes := make([]Node, 1, capHint)
	var bigKids map[NodeID][]NodeID

	var visit func(gn *gotreesitter.Node, parent NodeID) NodeID
	visit = func(gn *gotreesitter.Node, parent NodeID) NodeID {
		id := NodeID(len(nodes))
		nodes = append(nodes, Node{
			KindID:    resolveKind(gn),
			Named:     gn.IsNamed(),
			HasError:  gn.HasError(),
			StartByte: gn.StartByte(),
			EndByte:   gn.EndByte(),
			Parent:    parent,
		})

		cc := gn.ChildCount()
		var kids []NodeID
		if cc > wideParentChildren {
			kids = make([]NodeID, 0, cc)
		}
		var prevChild NodeID
		for i := 0; i < cc; i++ {
			ch := gn.Child(i)
			if ch == nil {
				continue
			}
			cid := visit(ch, id)
			if kids != nil {
				kids = append(kids, cid)
			}
			if prevChild == 0 {
				nodes[id].FirstChild = cid
			} else {
				nodes[prevChild].NextSibling = cid
			}
			prevChild = cid
		}
		if len(kids) > wideParentChildren {
			if bigKids == nil {
				bigKids = make(map[NodeID][]NodeID, 4)
			}
			bigKids[id] = kids
		}
		return id
	}

	visit(root, 0)
	return &Tree{
		Language:    lang,
		KindNames:   kindNames,
		Nodes:       nodes,
		tablesReady: true,
		kinds:       kindInfos,
		bigKids:     bigKids,
	}
}
