package index_test

import (
	"testing"

	"mach.dev/engine/doc"
	"mach.dev/engine/index"
)

func TestStubIndexCamelHumpAndExactRanking(t *testing.T) {
	idx := index.NewStubIndex()
	idx.ReplaceAll([]index.SymbolStub{
		{Name: "CodeCanvasRenderBox", Kind: index.SymbolClass, Language: doc.LangDart, Path: "code_canvas.dart", Line: 12},
		{Name: "CommandRegistry", Kind: index.SymbolStruct, Language: doc.LangGo, Path: "registry.go", Line: 20},
		{Name: "CanClose", Kind: index.SymbolFunc, Language: doc.LangGo, Path: "window.go", Line: 5},
	})

	res := idx.Search("CCRB", 5)
	if len(res) == 0 || res[0].Name != "CodeCanvasRenderBox" {
		t.Fatalf("CamelHump search for CCRB = %+v, want CodeCanvasRenderBox first", res)
	}
	res2 := idx.Search("CommandRegistry", 5)
	if len(res2) == 0 || res2[0].Name != "CommandRegistry" {
		t.Fatalf("Exact search = %+v", res2)
	}
}
