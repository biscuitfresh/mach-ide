package editorview_test

import (
	"testing"

	"mach.dev/engine/editorview"
)

func TestM12VimModalStateMachine(t *testing.T) {
	st := editorview.DefaultVimState(true)
	if st.Mode != editorview.VimNormal {
		t.Fatalf("expected initial VimNormal, got %s", st.Mode)
	}

	// Motions & visual selection
	act := editorview.HandleVimKey(st, "main.go", "w", false)
	if !act.Consumed || act.CommandID != "editor.moveCursor" || act.Params["direction"] != "wordRight" {
		t.Fatalf("expected w -> wordRight, got %+v", act)
	}

	// Visual mode extends selection on `j`
	act = editorview.HandleVimKey(act.State, "main.go", "v", false)
	if act.State.Mode != editorview.VimVisual {
		t.Fatalf("expected VimVisual, got %+v", act.State)
	}
	act = editorview.HandleVimKey(act.State, "main.go", "j", false)
	if act.CommandID != "editor.moveCursor" || act.Params["extend"] != true {
		t.Fatalf("expected visual j to extend selection, got %+v", act)
	}

	// Escape -> Normal, dd -> editor.deleteLine
	act = editorview.HandleVimKey(act.State, "main.go", "Escape", false)
	if act.State.Mode != editorview.VimNormal {
		t.Fatalf("expected Escape -> VimNormal")
	}
	act = editorview.HandleVimKey(act.State, "main.go", "d", false)
	if act.State.Pending != "d" || act.CommandID != "" {
		t.Fatalf("expected pending d, got %+v", act)
	}
	act = editorview.HandleVimKey(act.State, "main.go", "d", false)
	if act.CommandID != "editor.deleteLine" {
		t.Fatalf("expected dd -> editor.deleteLine, got %+v", act)
	}

	// Insert mode lets normal characters pass through until Escape
	act = editorview.HandleVimKey(act.State, "main.go", "i", false)
	if act.State.Mode != editorview.VimInsert {
		t.Fatalf("expected VimInsert")
	}
	pass := editorview.HandleVimKey(act.State, "main.go", "a", false)
	if pass.Consumed {
		t.Fatalf("expected insert-mode typing to pass through unconsumed")
	}
	act = editorview.HandleVimKey(act.State, "main.go", "Escape", false)

	// Command mode `:w<Enter>` -> doc.save
	act = editorview.HandleVimKey(act.State, "main.go", ":", false)
	act = editorview.HandleVimKey(act.State, "main.go", "w", false)
	act = editorview.HandleVimKey(act.State, "main.go", "Enter", false)
	if act.CommandID != "doc.save" || act.State.Mode != editorview.VimNormal {
		t.Fatalf("expected :w -> doc.save, got %+v", act)
	}
}
