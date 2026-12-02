package refactor_test

import (
	"strings"
	"testing"

	"mach.dev/engine/doc"
	"mach.dev/engine/refactor"
	"mach.dev/engine/text"
)

func makeSnap(t *testing.T, path string, lang doc.LanguageID, src string) doc.BufferSnapshot {
	t.Helper()
	rp, err := text.NewRope(src)
	if err != nil {
		t.Fatalf("NewRope(%s): %v", path, err)
	}
	return doc.BufferSnapshot{
		ID:       doc.DocID(path),
		Path:     path,
		Language: lang,
		Revision: 1,
		Rope:     rp,
	}
}

func TestM7MultiFileGoRenameSkipsStringsAndComments(t *testing.T) {
	aSrc := "package demo\n\n// computeScore is documented here\nfunc computeScore(x int) int {\n\t_ = \"computeScore\"\n\treturn x * 2\n}\n"
	bSrc := "package demo\n\nfunc main() int {\n\treturn computeScore(21)\n}\n"

	snaps := map[string]doc.BufferSnapshot{
		"/ws/a.go": makeSnap(t, "/ws/a.go", doc.LangGo, aSrc),
		"/ws/b.go": makeSnap(t, "/ws/b.go", doc.LangGo, bSrc),
	}

	plan, err := refactor.PlanRename(snaps, "/ws/a.go", 3, 7, "calculateScore")
	if err != nil {
		t.Fatalf("PlanRename: %v", err)
	}
	if len(plan.Files) != 2 || len(plan.Transaction.Steps) != 2 {
		t.Fatalf("expected 2 files in single atomic transaction, got %+v", plan.Files)
	}
	afterA := plan.Transaction.Steps[0].After.Rope.String()
	afterB := plan.Transaction.Steps[1].After.Rope.String()
	if !strings.Contains(afterA, "func calculateScore(") || !strings.Contains(afterA, "\"computeScore\"") || !strings.Contains(afterA, "// computeScore") {
		t.Fatalf("expected AST rename to preserve comments & string literals in a.go:\n%s", afterA)
	}
	if !strings.Contains(afterB, "return calculateScore(21)") {
		t.Fatalf("expected cross-file call site renamed in b.go:\n%s", afterB)
	}
}

func TestM7ExtractFunctionFlutterWidgetWrapAndGoIntentions(t *testing.T) {
	// 1. Extract Go function
	goSrc := "package main\n\nfunc main() {\n\tx := 1 + 2\n\t_ = x\n}\n"
	goSnap := makeSnap(t, "/ws/main.go", doc.LangGo, goSrc)
	start := strings.Index(goSrc, "x := 1 + 2")
	end := start + len("x := 1 + 2")
	extPlan, err := refactor.PlanExtractFunction(goSnap, start, end, "initValue")
	if err != nil {
		t.Fatalf("PlanExtractFunction: %v", err)
	}
	gotGo := extPlan.Transaction.Steps[0].After.Rope.String()
	if !strings.Contains(gotGo, "initValue()") || !strings.Contains(gotGo, "func initValue() {") {
		t.Fatalf("unexpected ExtractFunction output:\n%s", gotGo)
	}

	// 2. Extract Flutter Widget & Wrap with Padding/Column/Builder
	dartSrc := "class Home extends StatelessWidget {\n  Widget build(BuildContext context) {\n    return Text('Mach');\n  }\n}\n"
	dartSnap := makeSnap(t, "/ws/home.dart", doc.LangDart, dartSrc)
	wStart := strings.Index(dartSrc, "Text('Mach')")
	wEnd := wStart + len("Text('Mach')")

	wPlan, err := refactor.PlanExtractFlutterWidget(dartSnap, wStart, wEnd, "MachTitle")
	if err != nil {
		t.Fatalf("PlanExtractFlutterWidget: %v", err)
	}
	gotDart := wPlan.Transaction.Steps[0].After.Rope.String()
	if !strings.Contains(gotDart, "return const MachTitle();") || !strings.Contains(gotDart, "class MachTitle extends StatelessWidget") {
		t.Fatalf("unexpected ExtractFlutterWidget output:\n%s", gotDart)
	}

	for _, wrapper := range []string{"Padding", "Column", "Builder"} {
		wrapPlan, err := refactor.PlanWrapFlutterWidget(dartSnap, wStart, wEnd, wrapper)
		if err != nil {
			t.Fatalf("PlanWrapFlutterWidget(%s): %v", wrapper, err)
		}
		if !strings.Contains(wrapPlan.Transaction.Steps[0].After.Rope.String(), wrapper+"(") {
			t.Fatalf("expected %s wrapper in output", wrapper)
		}
	}

	// 3. Go Implement Interface (skipping already-implemented method) + JSON struct tags
	ifaceSrc := "package store\n\ntype Store interface {\n\tGet(id string) ([]byte, error)\n\tClose() error\n}\n"
	structSrc := "package store\n\ntype UserRecord struct {\n\tUserID string\n\tFullName string\n}\n\nfunc (u *UserRecord) Close() error { return nil }\n"
	snaps := map[string]doc.BufferSnapshot{
		"/ws/iface.go":  makeSnap(t, "/ws/iface.go", doc.LangGo, ifaceSrc),
		"/ws/struct.go": makeSnap(t, "/ws/struct.go", doc.LangGo, structSrc),
	}

	implPlan, err := refactor.PlanGoImplementInterface(snaps, "/ws/struct.go", "UserRecord", "Store")
	if err != nil {
		t.Fatalf("PlanGoImplementInterface: %v", err)
	}
	gotImpl := implPlan.Transaction.Steps[0].After.Rope.String()
	if !strings.Contains(gotImpl, "func (u *UserRecord) Get(id string) ([]byte, error)") {
		t.Fatalf("expected Get stub generated:\n%s", gotImpl)
	}
	if strings.Count(gotImpl, "Close() error") != 1 {
		t.Fatalf("expected already-implemented Close() NOT duplicated:\n%s", gotImpl)
	}

	tagPlan, err := refactor.PlanGoAddJSONTags(snaps["/ws/struct.go"], 3)
	if err != nil {
		t.Fatalf("PlanGoAddJSONTags: %v", err)
	}
	gotTags := tagPlan.Transaction.Steps[0].After.Rope.String()
	if !strings.Contains(gotTags, "`json:\"user_id\"`") || !strings.Contains(gotTags, "`json:\"full_name\"`") {
		t.Fatalf("expected snake_case json tags:\n%s", gotTags)
	}

	// 4. Context Actions (Alt+Enter) discovery
	actions := refactor.DiscoverContextActions(snaps, snaps["/ws/struct.go"], 3, 2)
	if len(actions) < 2 {
		t.Fatalf("expected context actions on Go struct, got %+v", actions)
	}
}
