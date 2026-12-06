package syntax

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"mach.dev/engine/doc"
)

// The reference implementation below is the pre-optimization HighlightLine
// path (per-leaf strings.Contains classification and a linear sibling scan).
// The optimized path must produce byte-for-byte identical spans.

func (t *Tree) refHighlightLine(lineStartByte, lineEndByte uint32, lineText string) []TokenSpan {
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
	var raw []TokenSpan
	t.refCollect(root, lineStartByte, lineEndByte, lineText, &raw)
	if len(raw) == 0 {
		return []TokenSpan{{StartCol: 0, EndCol: len(lineText), Kind: TokenPlain}}
	}
	return normalizeLineSpans(raw, len(lineText))
}

func (t *Tree) refCollect(id NodeID, lineStart, lineEnd uint32, lineText string, out *[]TokenSpan) {
	n := t.Nodes[id]
	if n.EndByte <= lineStart || n.StartByte >= lineEnd {
		return
	}
	kindName := t.KindOf(id)
	if atomicKind, ok := classifyAtomicNode(kindName); ok {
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
			*out = append(*out, TokenSpan{StartCol: s, EndCol: e, Kind: t.refClassify(id, kindName, lineText[s:e])})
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
		t.refCollect(ch, lineStart, lineEnd, lineText, out)
	}
}

func (t *Tree) refClassify(id NodeID, kindName, text string) TokenKind {
	n := t.Nodes[id]
	if !n.Named {
		if isWordToken(text) {
			return TokenKeyword
		}
		return TokenPlain
	}
	switch {
	case strings.Contains(kindName, "type") ||
		kindName == "class_name" ||
		kindName == "atx_heading" ||
		kindName == "heading_content":
		return TokenType
	case strings.Contains(kindName, "string") || kindName == "string_content" || kindName == "character_literal":
		return TokenString
	case strings.Contains(kindName, "number") || strings.Contains(kindName, "int") || strings.Contains(kindName, "float"):
		return TokenNumber
	case strings.Contains(kindName, "keyword") ||
		kindName == "true" || kindName == "false" || kindName == "nil" || kindName == "null" ||
		kindName == "null_literal" || kindName == "this" || kindName == "super" ||
		kindName == "boolean_scalar" || kindName == "null_scalar" ||
		kindName == "key" || kindName == "bare_key":
		return TokenKeyword
	case kindName == "identifier" || kindName == "field_identifier" || kindName == "property_name":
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
				grandKind := t.KindOf(t.Nodes[n.Parent].Parent)
				if grandKind == "call_expression" && n.NextSibling == 0 {
					return TokenFunction
				}
				return TokenPlain
			}
			if parentKind == "method_invocation" {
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
	}
	return TokenPlain
}

func assertSameHighlighting(t *testing.T, lang doc.LanguageID, src string) (wide bool) {
	t.Helper()
	tree, err := Parse(lang, []byte(src))
	if err != nil {
		t.Fatalf("Parse(%s): %v", lang, err)
	}
	offset := 0
	for i, line := range strings.Split(src, "\n") {
		start, end := uint32(offset), uint32(offset+len(line))
		got := tree.HighlightLine(start, end, line)
		want := tree.refHighlightLine(start, end, line)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s line %d %q:\n got  %+v\n want %+v", lang, i, line, got, want)
		}
		offset += len(line) + 1
	}
	return len(tree.bigKids) > 0
}

func TestHighlightLineMatchesReferenceImplementation(t *testing.T) {
	var goSrc strings.Builder
	goSrc.WriteString("package bench\n\nimport \"fmt\"\n\n// Doc comment.\ntype T struct{ A int }\n\n")
	for i := 0; i < 300; i++ {
		fmt.Fprintf(&goSrc, "// worker %d\nfunc worker_%d(v int, s string) (int, error) {\n\tx := fmt.Sprintf(\"%%d\", v+%d) // trailing\n\tif v > 0x1F && true { return len(x) + 3.5e2, nil }\n\treturn 0, nil\n}\n\n", i, i, i)
	}
	goSrc.WriteString("func (t *T) M() { t.A = fmt.Println(\"x\"); _ = t.A }\n")

	samples := map[doc.LanguageID]string{
		doc.LangGo:       goSrc.String(),
		doc.LangDart:     "import 'package:flutter/material.dart';\n\nclass MachCanvas extends StatelessWidget {\n  @override\n  Widget build(BuildContext context) {\n    return Text('hi $name', style: TextStyle(fontSize: 12.5)); // c\n  }\n}\n",
		doc.LangJava:     "package com.example;\n\npublic class Greeter {\n  @Override\n  public String toString() {\n    return \"hi\" + '!' + 42;\n  }\n}\n",
		doc.LangYAML:     "name: mach_desktop\nenvironment:\n  sdk: ^3.12.2\n  flag: true\n  none: null\n  list:\n    - a\n    - \"b\"\n",
		doc.LangJSON:     "{\"engine\": \"mach\", \"version\": 2, \"ready\": true, \"x\": null, \"arr\": [1, 2.5, \"s\"]}\n",
		doc.LangProtobuf: "syntax = \"proto3\";\npackage mach;\nmessage Ping { string id = 1; }\nservice S { rpc Do(Ping) returns (Ping); }\nenum E { A = 0; }\n",
		doc.LangSQL:      "SELECT id, name FROM symbols WHERE kind = 'widget' AND n > 3 LIMIT 20;\n",
		doc.LangMarkdown: "# Mach IDE\n\nText `code`\n\n- Go engine\n- Flutter shell\n\n```go\nx := 1\n```\n",
		doc.LangTOML:     "[[budget]]\nid = \"P6\"\nmax_p95_ms = 2.0\nok = true\n",
	}
	sawWide := false
	for lang, src := range samples {
		if assertSameHighlighting(t, lang, src) {
			sawWide = true
		}
	}
	if !sawWide {
		t.Fatal("expected at least one sample to exercise the wide-parent binary search path")
	}
}
