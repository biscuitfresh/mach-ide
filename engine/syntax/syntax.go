// Package syntax provides Mach's L2 arena-indexed Concrete Syntax Tree (CST)
// representation (`uint32` NodeIDs, zero heap pointer graphs to eliminate Go GC
// scan pressure), lexical highlighting tokens, and syntactic selection expansion.
//
// Layer: L2 (depends only on L0-L1).
package syntax

import (
	"strings"
	"unicode"

	"mach.dev/engine/doc"
)

// NodeID indexes into Tree.Nodes; 0 denotes no node.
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

// Node is a value-type CST node stored inside a flat contiguous slice arena.
type Node struct {
	Kind        string
	StartByte   uint32
	EndByte     uint32
	Parent      NodeID
	FirstChild  NodeID
	NextSibling NodeID
}

// Tree is a GC-friendly flat CST arena (to be populated by pure-Go gotreesitter in M2).
type Tree struct {
	Language doc.LanguageID
	Nodes    []Node
}

// TokenSpan marks a half-open byte range [StartCol, EndCol) within a single line.
type TokenSpan struct {
	StartCol int       `json:"startCol"`
	EndCol   int       `json:"endCol"`
	Kind     TokenKind `json:"kind"`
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

// TokenizeLine performs fast zero-CGo lexical classification on a single line
// for Go and Dart buffers (M0 baseline prior to full gotreesitter query highlights in M2).
func TokenizeLine(lang doc.LanguageID, line string) []TokenSpan {
	if len(line) == 0 {
		return nil
	}
	trimmed := strings.TrimSpace(line)
	if strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "#") {
		return []TokenSpan{{StartCol: 0, EndCol: len(line), Kind: TokenComment}}
	}

	kwTable := goKeywords
	if lang == doc.LangDart {
		kwTable = dartKeywords
	} else if lang != doc.LangGo {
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
