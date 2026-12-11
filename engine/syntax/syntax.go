// Package syntax provides Mach's L2 arena-indexed Concrete Syntax Tree (CST)
// representation (`uint32` NodeIDs, zero heap pointer graphs inside `[]Node` so
// Go's GC marks the arena `noscan`), pure-Go `gotreesitter` incremental parsing,
// CST-driven syntax highlighting, and IntelliJ-style syntactic `Extend Selection`.
//
// Layer: L2 (depends only on L0-L1).
package syntax

import (
	"sort"
	"strings"
	"sync"
	"unicode"

	"mach.dev/engine/doc"
)

// NodeID indexes into Tree.Nodes; 0 denotes no node (sentinel).
type NodeID uint32

// TokenKind classifies spans for theme-token syntax highlighting.
type TokenKind string

const (
	TokenPlain    TokenKind = "plain"
	TokenKeyword  TokenKind = "keyword"
	TokenType     TokenKind = "type"
	TokenFunction TokenKind = "function"
	TokenString   TokenKind = "string"
	TokenComment  TokenKind = "comment"
	TokenNumber   TokenKind = "number"
)

// Node is a pointer-free value-type CST node stored inside a flat contiguous slice arena.
// Keeping zero pointers inside Node ensures Go's GC treats []Node as noscan.
type Node struct {
	KindID      uint16
	Named       bool
	HasError    bool
	StartByte   uint32
	EndByte     uint32
	Parent      NodeID
	FirstChild  NodeID
	NextSibling NodeID
}

// Tree is a GC-friendly flat CST arena populated by pure-Go gotreesitter.
// Nodes[0] is the empty sentinel; Nodes[1] is the root node when len(Nodes) > 1.
type Tree struct {
	Language  doc.LanguageID
	KindNames []string
	Nodes     []Node

	// Lazily built (or precomputed during flattenTree), read-only acceleration
	// tables for HighlightLine. A Tree is immutable once published, so they are
	// safe for concurrent readers.
	tablesReady bool
	hlOnce      sync.Once
	kinds       []kindInfo          // indexed by Node.KindID
	bigKids     map[NodeID][]NodeID // parent -> children, only for wide parents
}

// kindInfo is the per-grammar-kind part of token classification, computed once
// per grammar (or per manually-built Tree) instead of running strings.Contains
// per leaf per line.
type kindInfo struct {
	atomic    TokenKind // valid when isAtomic: the whole subtree is one token
	isAtomic  bool
	leaf      TokenKind // class of a named leaf of this kind (when !identLike)
	identLike bool      // identifier kinds whose class depends on the parent
}

// wideParentChildren is the child count above which a parent gets a child
// index so HighlightLine can binary-search to the first overlapping child
// instead of scanning siblings linearly.
const wideParentChildren = 64

func buildKindInfos(kindNames []string) []kindInfo {
	out := make([]kindInfo, len(kindNames))
	for i, name := range kindNames {
		var ki kindInfo
		ki.atomic, ki.isAtomic = classifyAtomicNode(name)
		ki.leaf, ki.identLike = classifyNamedKind(name)
		out[i] = ki
	}
	return out
}

func (t *Tree) ensureHighlightTables() {
	if t.tablesReady {
		return
	}
	t.hlOnce.Do(func() {
		t.kinds = buildKindInfos(t.KindNames)
		counts := make([]uint32, len(t.Nodes))
		for id := NodeID(1); int(id) < len(t.Nodes); id++ {
			if p := t.Nodes[id].Parent; p != 0 && int(p) < len(counts) {
				counts[p]++
			}
		}
		for p := NodeID(1); int(p) < len(counts); p++ {
			c := int(counts[p])
			if c <= wideParentChildren {
				continue
			}
			if t.bigKids == nil {
				t.bigKids = make(map[NodeID][]NodeID)
			}
			kids := make([]NodeID, 0, c)
			for ch := t.Nodes[p].FirstChild; ch != 0; ch = t.Nodes[ch].NextSibling {
				kids = append(kids, ch)
			}
			t.bigKids[p] = kids
		}
	})
}

// Root returns the root NodeID (1), or 0 if the tree is empty.
func (t *Tree) Root() NodeID {
	if t == nil || len(t.Nodes) <= 1 {
		return 0
	}
	return 1
}

// NodeCount returns the number of real CST nodes in the arena (excluding sentinel 0).
func (t *Tree) NodeCount() int {
	if t == nil || len(t.Nodes) <= 1 {
		return 0
	}
	return len(t.Nodes) - 1
}

// KindOf returns the grammar node type name for id, or "" if invalid.
func (t *Tree) KindOf(id NodeID) string {
	if t == nil || id == 0 || int(id) >= len(t.Nodes) {
		return ""
	}
	kid := int(t.Nodes[id].KindID)
	if kid < 0 || kid >= len(t.KindNames) {
		return ""
	}
	return t.KindNames[kid]
}

// ExpandSelection implements IntelliJ-style syntactic Extend Selection (Ctrl+W):
// given a byte selection [startByte, endByte], it returns the next strictly
// enclosing CST node span, preferring named syntactic constructs.
func (t *Tree) ExpandSelection(startByte, endByte uint32) (uint32, uint32, string, bool) {
	root := t.Root()
	if root == 0 {
		return startByte, endByte, "", false
	}
	if startByte > endByte {
		startByte, endByte = endByte, startByte
	}
	rootNode := t.Nodes[root]
	if endByte > rootNode.EndByte {
		endByte = rootNode.EndByte
	}
	if startByte > endByte {
		startByte = endByte
	}

	cur := t.deepestCoveringNode(root, startByte, endByte)
	if cur == 0 {
		return startByte, endByte, "", false
	}

	// If caret is zero-width, select the innermost non-empty node first.
	if startByte == endByte {
		for cur != 0 {
			n := t.Nodes[cur]
			if n.EndByte > n.StartByte {
				return n.StartByte, n.EndByte, t.KindOf(cur), true
			}
			cur = n.Parent
		}
		return startByte, endByte, "", false
	}

	// Otherwise climb until finding a strictly larger enclosing span.
	for cur != 0 {
		n := t.Nodes[cur]
		if n.StartByte < startByte || n.EndByte > endByte {
			// If an anonymous parent has the exact same span as its named parent, prefer the named one.
			for !t.Nodes[cur].Named && t.Nodes[cur].Parent != 0 {
				p := t.Nodes[t.Nodes[cur].Parent]
				if p.StartByte == n.StartByte && p.EndByte == n.EndByte {
					cur = t.Nodes[cur].Parent
					continue
				}
				break
			}
			chosen := t.Nodes[cur]
			return chosen.StartByte, chosen.EndByte, t.KindOf(cur), true
		}
		cur = n.Parent
	}
	return startByte, endByte, "", false
}

func (t *Tree) deepestCoveringNode(id NodeID, startByte, endByte uint32) NodeID {
	cur := id
	for {
		var bestChild NodeID
		for ch := t.Nodes[cur].FirstChild; ch != 0; ch = t.Nodes[ch].NextSibling {
			cn := t.Nodes[ch]
			if startByte == endByte {
				if cn.StartByte <= startByte && startByte < cn.EndByte {
					bestChild = ch
					break
				}
				// Caret immediately after an identifier/leaf token still belongs to it if nothing follows.
				if cn.StartByte < startByte && startByte == cn.EndByte && bestChild == 0 {
					bestChild = ch
				}
			} else if cn.StartByte <= startByte && endByte <= cn.EndByte {
				bestChild = ch
				break
			}
		}
		if bestChild == 0 {
			return cur
		}
		cur = bestChild
	}
}

// TokenSpan marks a half-open byte range [StartCol, EndCol) within a single line.
type TokenSpan struct {
	StartCol int       `json:"startCol"`
	EndCol   int       `json:"endCol"`
	Kind     TokenKind `json:"kind"`
}

// HighlightLine extracts CST-driven TokenSpans for the line occupying
// [lineStartByte, lineEndByte) in the document. Subtrees outside the line are
// pruned in O(log N + visibleNodes).
func (t *Tree) HighlightLine(lineStartByte, lineEndByte uint32, lineText string) []TokenSpan {
	if len(lineText) == 0 {
		return nil
	}
	root := t.Root()
	if root == 0 {
		return TokenizeLine(doc.LangPlain, lineText)
	}
	if lineEndByte <= lineStartByte {
		return nil
	}

	t.ensureHighlightTables()
	var raw []TokenSpan
	t.collectLineSpans(root, lineStartByte, lineEndByte, lineText, &raw)
	if len(raw) == 0 {
		return []TokenSpan{{StartCol: 0, EndCol: len(lineText), Kind: TokenPlain}}
	}
	return normalizeLineSpans(raw, len(lineText))
}

func (t *Tree) collectLineSpans(id NodeID, lineStart, lineEnd uint32, lineText string, out *[]TokenSpan) {
	n := t.Nodes[id]
	if n.EndByte <= lineStart || n.StartByte >= lineEnd {
		return
	}

	var ki kindInfo
	if int(n.KindID) < len(t.kinds) {
		ki = t.kinds[n.KindID]
	}
	if atomicKind, ok := ki.atomic, ki.isAtomic; ok {
		s := int(max(n.StartByte, lineStart) - lineStart)
		e := int(min(n.EndByte, lineEnd) - lineStart)
		if e > len(lineText) {
			e = len(lineText)
		}
		if s < e {
			*out = append(*out, TokenSpan{StartCol: s, EndCol: e, Kind: atomicKind})
		}
		return
	}

	if n.FirstChild == 0 {
		s := int(max(n.StartByte, lineStart) - lineStart)
		e := int(min(n.EndByte, lineEnd) - lineStart)
		if e > len(lineText) {
			e = len(lineText)
		}
		if s < e {
			tokKind := t.classifyLeafNode(id, ki, lineText[s:e])
			*out = append(*out, TokenSpan{StartCol: s, EndCol: e, Kind: tokKind})
		}
		return
	}

	if kids, wide := t.bigKids[id]; wide {
		// Siblings are ordered and non-overlapping, so EndByte is
		// non-decreasing: jump straight to the first child ending after the line starts.
		i := sort.Search(len(kids), func(i int) bool { return t.Nodes[kids[i]].EndByte > lineStart })
		for ; i < len(kids); i++ {
			if t.Nodes[kids[i]].StartByte >= lineEnd {
				break
			}
			t.collectLineSpans(kids[i], lineStart, lineEnd, lineText, out)
		}
		return
	}
	for ch := n.FirstChild; ch != 0; ch = t.Nodes[ch].NextSibling {
		cn := t.Nodes[ch]
		if cn.EndByte <= lineStart {
			continue
		}
		if cn.StartByte >= lineEnd {
			break
		}
		t.collectLineSpans(ch, lineStart, lineEnd, lineText, out)
	}
}

func classifyAtomicNode(kind string) (TokenKind, bool) {
	switch {
	case strings.Contains(kind, "comment"):
		return TokenComment, true
	case kind == "interpreted_string_literal" ||
		kind == "raw_string_literal" ||
		kind == "rune_literal" ||
		kind == "string_literal" ||
		kind == "string" ||
		kind == "double_quote_scalar" ||
		kind == "single_quote_scalar" ||
		kind == "block_scalar" ||
		kind == "code_fence_content":
		return TokenString, true
	case kind == "int_literal" ||
		kind == "float_literal" ||
		kind == "imaginary_literal" ||
		kind == "decimal_integer_literal" ||
		kind == "decimal_floating_point_literal" ||
		kind == "hex_integer_literal" ||
		kind == "integer" ||
		kind == "float" ||
		kind == "number":
		return TokenNumber, true
	default:
		return TokenPlain, false
	}
}

// classifyNamedKind is the kind-name-only part of leaf classification for named
// nodes. identLike reports kinds whose final class also depends on the parent.
func classifyNamedKind(kindName string) (kind TokenKind, identLike bool) {
	switch {
	case strings.Contains(kindName, "type") ||
		kindName == "class_name" ||
		kindName == "atx_heading" ||
		kindName == "heading_content":
		return TokenType, false
	case strings.Contains(kindName, "string") || kindName == "string_content" || kindName == "character_literal":
		return TokenString, false
	case strings.Contains(kindName, "number") || strings.Contains(kindName, "int") || strings.Contains(kindName, "float"):
		return TokenNumber, false
	case strings.Contains(kindName, "keyword") ||
		kindName == "true" || kindName == "false" || kindName == "nil" || kindName == "null" ||
		kindName == "null_literal" || kindName == "this" || kindName == "super" ||
		kindName == "boolean_scalar" || kindName == "null_scalar" ||
		kindName == "key" || kindName == "bare_key":
		return TokenKeyword, false
	case kindName == "identifier" || kindName == "field_identifier" || kindName == "property_name":
		return TokenPlain, true
	}
	return TokenPlain, false
}

func (t *Tree) classifyLeafNode(id NodeID, ki kindInfo, text string) TokenKind {
	n := t.Nodes[id]
	if !n.Named {
		if isWordToken(text) {
			return TokenKeyword
		}
		return TokenPlain
	}
	if !ki.identLike {
		return ki.leaf
	}
	parentKind := t.KindOf(n.Parent)
	switch {
	case parentKind == "function_declaration" ||
		parentKind == "method_declaration" ||
		parentKind == "constructor_declaration" ||
		parentKind == "method_invocation" ||
		parentKind == "function_signature" ||
		parentKind == "call_expression" ||
		parentKind == "selector_expression" ||
		parentKind == "rpc":
		if parentKind == "selector_expression" {
			// Only color the method/field name if this is the rightmost child in a call.
			grandKind := t.KindOf(t.Nodes[n.Parent].Parent)
			if grandKind == "call_expression" && n.NextSibling == 0 {
				return TokenFunction
			}
			return TokenPlain
		}
		if parentKind == "method_invocation" {
			// In Java `obj.foo(arg)`, the method name identifier immediately precedes `argument_list`.
			if t.KindOf(n.NextSibling) == "argument_list" {
				return TokenFunction
			}
			return TokenPlain
		}
		return TokenFunction
	case parentKind == "class_definition" ||
		parentKind == "class_declaration" ||
		parentKind == "interface_declaration" ||
		parentKind == "enum_declaration" ||
		parentKind == "record_declaration" ||
		parentKind == "annotation_type_declaration" ||
		parentKind == "marker_annotation" ||
		parentKind == "annotation" ||
		parentKind == "type_spec" ||
		parentKind == "message_name" ||
		parentKind == "service_name" ||
		parentKind == "enum_name":
		return TokenType
	}
	return TokenPlain
}

func isWordToken(s string) bool {
	if len(s) == 0 {
		return false
	}
	hasAlpha := false
	for _, r := range s {
		if unicode.IsLetter(r) {
			hasAlpha = true
		} else if r != '_' && !unicode.IsDigit(r) && r != '@' && r != '-' {
			return false
		}
	}
	return hasAlpha
}

func normalizeLineSpans(raw []TokenSpan, lineLen int) []TokenSpan {
	out := make([]TokenSpan, 0, len(raw))
	cursor := 0
	for _, sp := range raw {
		s := sp.StartCol
		e := sp.EndCol
		if s < cursor {
			s = cursor
		}
		if e <= s {
			continue
		}
		if s > cursor {
			out = append(out, TokenSpan{StartCol: cursor, EndCol: s, Kind: TokenPlain})
		}
		if len(out) > 0 && out[len(out)-1].Kind == sp.Kind && out[len(out)-1].EndCol == s {
			out[len(out)-1].EndCol = e
		} else {
			out = append(out, TokenSpan{StartCol: s, EndCol: e, Kind: sp.Kind})
		}
		cursor = e
	}
	if cursor < lineLen {
		out = append(out, TokenSpan{StartCol: cursor, EndCol: lineLen, Kind: TokenPlain})
	}
	return out
}

var goKeywords = map[string]bool{
	"package": true, "import": true, "func": true, "type": true, "struct": true,
	"interface": true, "return": true, "if": true, "else": true, "for": true,
	"range": true, "switch": true, "case": true, "default": true, "go": true,
	"defer": true, "select": true, "chan": true, "map": true, "var": true, "const": true,
}

var dartKeywords = map[string]bool{
	"import": true, "part": true, "class": true, "extends": true, "implements": true,
	"with": true, "mixin": true, "enum": true, "sealed": true, "final": true,
	"const": true, "var": true, "void": true, "async": true, "await": true,
	"return": true, "if": true, "else": true, "for": true, "switch": true,
	"case": true, "required": true, "override": true, "late": true, "super": true,
}

var javaKeywords = map[string]bool{
	"package": true, "import": true, "public": true, "private": true, "protected": true,
	"class": true, "interface": true, "enum": true, "record": true, "extends": true,
	"implements": true, "permits": true, "sealed": true, "static": true, "final": true,
	"abstract": true, "synchronized": true, "volatile": true, "transient": true,
	"native": true, "void": true, "boolean": true, "byte": true, "short": true,
	"int": true, "long": true, "float": true, "double": true, "char": true, "var": true,
	"return": true, "if": true, "else": true, "for": true, "while": true, "do": true,
	"switch": true, "case": true, "default": true, "break": true, "continue": true,
	"try": true, "catch": true, "finally": true, "throw": true, "throws": true,
	"new": true, "this": true, "super": true, "instanceof": true, "true": true,
	"false": true, "null": true,
}

// TokenizeLine performs fast zero-CGo lexical classification on a single line
// as a fallback when no CST is available (e.g., plaintext or huge log buffers).
func TokenizeLine(lang doc.LanguageID, line string) []TokenSpan {
	if len(line) == 0 {
		return nil
	}
	if lang == doc.LangMarkdown {
		return TokenizeMarkdownLine(line)
	}
	trimmed := strings.TrimSpace(line)
	if strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "#") {
		return []TokenSpan{{StartCol: 0, EndCol: len(line), Kind: TokenComment}}
	}

	kwTable := goKeywords
	switch lang {
	case doc.LangGo:
		kwTable = goKeywords
	case doc.LangDart:
		kwTable = dartKeywords
	case doc.LangJava:
		kwTable = javaKeywords
	default:
		return []TokenSpan{{StartCol: 0, EndCol: len(line), Kind: TokenPlain}}
	}

	var spans []TokenSpan
	i := 0
	for i < len(line) {
		if idx := strings.Index(line[i:], "//"); idx == 0 {
			spans = append(spans, TokenSpan{StartCol: i, EndCol: len(line), Kind: TokenComment})
			break
		}
		ch := line[i]
		if ch == '"' || ch == '\'' || ch == '`' {
			quote := ch
			end := i + 1
			for end < len(line) {
				if line[end] == '\\' && quote != '`' && end+1 < len(line) {
					end += 2
					continue
				}
				if line[end] == quote {
					end++
					break
				}
				end++
			}
			spans = append(spans, TokenSpan{StartCol: i, EndCol: end, Kind: TokenString})
			i = end
			continue
		}
		if isIdentStart(ch) {
			end := i + 1
			for end < len(line) && isIdentPart(line[end]) {
				end++
			}
			word := line[i:end]
			kind := TokenPlain
			switch {
			case kwTable[word]:
				kind = TokenKeyword
			case end < len(line) && line[end] == '(':
				kind = TokenFunction
			case unicode.IsUpper(rune(word[0])):
				kind = TokenType
			}
			spans = append(spans, TokenSpan{StartCol: i, EndCol: end, Kind: kind})
			i = end
			continue
		}
		if ch >= '0' && ch <= '9' {
			end := i + 1
			for end < len(line) && ((line[end] >= '0' && line[end] <= '9') || line[end] == '.') {
				end++
			}
			spans = append(spans, TokenSpan{StartCol: i, EndCol: end, Kind: TokenNumber})
			i = end
			continue
		}
		end := i + 1
		for end < len(line) && !isIdentStart(line[end]) && line[end] != '"' && line[end] != '\'' && line[end] != '`' && !(line[end] >= '0' && line[end] <= '9') {
			if end+1 <= len(line) && strings.HasPrefix(line[end:], "//") {
				break
			}
			end++
		}
		spans = append(spans, TokenSpan{StartCol: i, EndCol: end, Kind: TokenPlain})
		i = end
	}
	return spans
}

func isIdentStart(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '_' || b == '@'
}

func isIdentPart(b byte) bool {
	return isIdentStart(b) || (b >= '0' && b <= '9')
}

// TokenizeMarkdownLine highlights ATX headings, fenced code delimiters,
// blockquotes, table pipes/dividers, list bullets, bold spans, inline code,
// and Markdown links so documentation buffers scan cleanly like IntelliJ.
func TokenizeMarkdownLine(line string) []TokenSpan {
	if len(line) == 0 {
		return nil
	}
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return []TokenSpan{{StartCol: 0, EndCol: len(line), Kind: TokenPlain}}
	}
	// ATX headings: `# Heading` .. `###### Heading`
	if strings.HasPrefix(trimmed, "#") {
		hashes := 0
		for hashes < len(trimmed) && hashes < 6 && trimmed[hashes] == '#' {
			hashes++
		}
		if hashes > 0 && (hashes == len(trimmed) || trimmed[hashes] == ' ' || trimmed[hashes] == '\t') {
			return []TokenSpan{{StartCol: 0, EndCol: len(line), Kind: TokenType}}
		}
	}
	// Code fence delimiters (``` or ~~~) and horizontal rules (---, ***, ___)
	if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
		return []TokenSpan{{StartCol: 0, EndCol: len(line), Kind: TokenComment}}
	}
	if isMarkdownRuleOrTableSep(trimmed) {
		return []TokenSpan{{StartCol: 0, EndCol: len(line), Kind: TokenKeyword}}
	}

	var raw []TokenSpan
	i := 0
	for i < len(line) && (line[i] == ' ' || line[i] == '\t') {
		i++
	}
	// Blockquote prefix `> `
	if i < len(line) && line[i] == '>' {
		raw = append(raw, TokenSpan{StartCol: i, EndCol: i + 1, Kind: TokenKeyword})
		i++
	} else if i+1 < len(line) && (line[i] == '-' || line[i] == '*' || line[i] == '+') && line[i+1] == ' ' {
		// Unordered list bullet
		raw = append(raw, TokenSpan{StartCol: i, EndCol: i + 1, Kind: TokenKeyword})
		i++
	} else {
		// Ordered list marker `1. `
		numEnd := i
		for numEnd < len(line) && line[numEnd] >= '0' && line[numEnd] <= '9' {
			numEnd++
		}
		if numEnd > i && numEnd+1 < len(line) && line[numEnd] == '.' && line[numEnd+1] == ' ' {
			raw = append(raw, TokenSpan{StartCol: i, EndCol: numEnd + 1, Kind: TokenNumber})
			i = numEnd + 1
		}
	}

	for i < len(line) {
		ch := line[i]
		// Table pipe delimiter `|`
		if ch == '|' {
			raw = append(raw, TokenSpan{StartCol: i, EndCol: i + 1, Kind: TokenKeyword})
			i++
			continue
		}
		// Inline code `` `...` ``
		if ch == '`' {
			end := strings.IndexByte(line[i+1:], '`')
			if end >= 0 {
				raw = append(raw, TokenSpan{StartCol: i, EndCol: i + 1 + end + 1, Kind: TokenString})
				i = i + 1 + end + 1
				continue
			}
		}
		// Bold `**...**`
		if ch == '*' && i+1 < len(line) && line[i+1] == '*' {
			end := strings.Index(line[i+2:], "**")
			if end > 0 {
				raw = append(raw, TokenSpan{StartCol: i, EndCol: i + 2 + end + 2, Kind: TokenKeyword})
				i = i + 2 + end + 2
				continue
			}
		}
		// Markdown link `[label](url)`
		if ch == '[' {
			closeBracket := strings.IndexByte(line[i+1:], ']')
			if closeBracket > 0 {
				afterBracket := i + 1 + closeBracket + 1
				if afterBracket < len(line) && line[afterBracket] == '(' {
					closeParen := strings.IndexByte(line[afterBracket+1:], ')')
					if closeParen >= 0 {
						raw = append(raw, TokenSpan{StartCol: i, EndCol: afterBracket, Kind: TokenFunction})
						raw = append(raw, TokenSpan{StartCol: afterBracket, EndCol: afterBracket + 1 + closeParen + 1, Kind: TokenComment})
						i = afterBracket + 1 + closeParen + 1
						continue
					}
				}
			}
		}
		i++
	}
	if len(raw) == 0 {
		return []TokenSpan{{StartCol: 0, EndCol: len(line), Kind: TokenPlain}}
	}
	return normalizeLineSpans(raw, len(line))
}

func isMarkdownRuleOrTableSep(trimmed string) bool {
	if len(trimmed) < 3 {
		return false
	}
	hasDash := false
	for i := 0; i < len(trimmed); i++ {
		c := trimmed[i]
		switch c {
		case '-', '=', ':':
			hasDash = true
		case '|', ' ', '\t':
		default:
			return false
		}
	}
	return hasDash
}
