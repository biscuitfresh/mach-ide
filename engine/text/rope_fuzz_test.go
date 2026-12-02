package text_test

import (
	"bytes"
	"math/rand/v2"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"mach.dev/engine/text"
)

func runeBoundaryOffsets(b []byte) []int {
	offs := make([]int, 0, len(b)+1)
	offs = append(offs, 0)
	for i := 0; i < len(b); {
		_, w := utf8.DecodeRune(b[i:])
		i += w
		offs = append(offs, i)
	}
	return offs
}

func TestRope100kRandomUTF8EditsAndAnchors(t *testing.T) {
	rng := rand.New(rand.NewPCG(20261202, 100000))
	snippets := []string{
		"func main() {\n",
		"\treturn nil\n}\n",
		"class MachCanvas extends LeafRenderObjectWidget {\n",
		"// 🚀 日本語テスト 🎯\n",
		"🧪",
		"\n",
		strings.Repeat("ab🚀日本語\n", 180), // crosses leaf split boundaries
		strings.Repeat("x", 900),
	}

	var model []byte
	r := text.Rope{}

	leftAnchor := text.Anchor{Offset: 0, Bias: text.BiasLeft}
	rightAnchor := text.Anchor{Offset: 0, Bias: text.BiasRight}

	const totalOps = 100_000
	for step := 0; step < totalOps; step++ {
		if r.ByteLen() != len(model) {
			t.Fatalf("step %d: ByteLen=%d, want %d", step, r.ByteLen(), len(model))
		}

		// Keep buffer bounded in [0, 24 KiB] so 100k ops exercise multi-leaf splits/merges quickly.
		op := rng.IntN(10)
		if len(model) > 20*1024 {
			op = 4 // force delete
		} else if len(model) < 2048 && op >= 4 && op <= 6 {
			op = 0 // grow across leaf threshold
		}

		switch {
		case op <= 3: // Insert
			offs := runeBoundaryOffsets(model)
			pos := offs[rng.IntN(len(offs))]
			ins := snippets[rng.IntN(len(snippets))]
			if len(model)+len(ins) > 24*1024 {
				ins = snippets[rng.IntN(6)]
			}

			var err error
			r, err = r.Insert(pos, ins)
			if err != nil {
				t.Fatalf("step %d: Insert(%d): %v", step, pos, err)
			}
			model = append(model[:pos], append([]byte(ins), model[pos:]...)...)
			leftAnchor = leftAnchor.Rebase(pos, 0, len(ins))
			rightAnchor = rightAnchor.Rebase(pos, 0, len(ins))

		case op <= 6 && len(model) > 0: // Delete
			offs := runeBoundaryOffsets(model)
			i1 := rng.IntN(len(offs))
			i2 := rng.IntN(len(offs))
			if i1 > i2 {
				i1, i2 = i2, i1
			}
			start, end := offs[i1], offs[i2]
			var err error
			r, err = r.Delete(start, end)
			if err != nil {
				t.Fatalf("step %d: Delete(%d, %d): %v", step, start, end, err)
			}
			model = append(model[:start], model[end:]...)
			leftAnchor = leftAnchor.Rebase(start, end-start, 0)
			rightAnchor = rightAnchor.Rebase(start, end-start, 0)

		default: // Query checks: Slice, LineCol, UTF16, LineText
			offs := runeBoundaryOffsets(model)
			i1 := rng.IntN(len(offs))
			i2 := rng.IntN(len(offs))
			if i1 > i2 {
				i1, i2 = i2, i1
			}
			start, end := offs[i1], offs[i2]
			gotSlice, err := r.Slice(start, end)
			if err != nil {
				t.Fatalf("step %d: Slice(%d, %d): %v", step, start, end, err)
			}
			if gotSlice != string(model[start:end]) {
				t.Fatalf("step %d: Slice mismatch", step)
			}

			pos := offs[rng.IntN(len(offs))]
			gotLC, err := r.ByteToLineCol(pos)
			if err != nil {
				t.Fatalf("step %d: ByteToLineCol(%d): %v", step, pos, err)
			}
			prefix := model[:pos]
			wantLine := bytes.Count(prefix, []byte{'\n'})
			lastNL := bytes.LastIndexByte(prefix, '\n')
			wantCol := pos
			if lastNL >= 0 {
				wantCol = pos - (lastNL + 1)
			}
			if gotLC.Line != wantLine || gotLC.Col != wantCol {
				t.Fatalf("step %d: ByteToLineCol(%d) = %+v, want {%d %d}", step, pos, gotLC, wantLine, wantCol)
			}
			backByte, err := r.LineColToByte(gotLC)
			if err != nil || backByte != pos {
				t.Fatalf("step %d: LineColToByte(%+v) = %d, err=%v (want %d)", step, gotLC, backByte, err, pos)
			}

			gotU16, err := r.ByteToUTF16(pos)
			if err != nil {
				t.Fatalf("step %d: ByteToUTF16(%d): %v", step, pos, err)
			}
			wantU16 := len(utf16.Encode([]rune(string(prefix))))
			if gotU16 != wantU16 {
				t.Fatalf("step %d: ByteToUTF16(%d) = %d, want %d", step, pos, gotU16, wantU16)
			}
			backFromU16, err := r.UTF16ToByte(gotU16)
			if err != nil || backFromU16 != pos {
				t.Fatalf("step %d: UTF16ToByte(%d) = %d, err=%v (want %d)", step, gotU16, backFromU16, err, pos)
			}

			if r.LineCount() > 0 {
				ln := rng.IntN(r.LineCount())
				gotLine, err := r.LineText(ln)
				if err != nil {
					t.Fatalf("step %d: LineText(%d): %v", step, ln, err)
				}
				lines := strings.Split(string(model), "\n")
				wantLineText := strings.TrimSuffix(lines[ln], "\r")
				if gotLine != wantLineText {
					t.Fatalf("step %d: LineText(%d) = %q, want %q", step, ln, gotLine, wantLineText)
				}
			}
		}

		// Anchors must always stay aligned on valid UTF-8 rune boundaries inside [0, ByteLen].
		if leftAnchor.Offset < 0 || leftAnchor.Offset > r.ByteLen() {
			t.Fatalf("step %d: leftAnchor out of bounds: %d", step, leftAnchor.Offset)
		}
		if rightAnchor.Offset < 0 || rightAnchor.Offset > r.ByteLen() {
			t.Fatalf("step %d: rightAnchor out of bounds: %d", step, rightAnchor.Offset)
		}
		if _, err := r.ByteToLineCol(leftAnchor.Offset); err != nil {
			t.Fatalf("step %d: leftAnchor unaligned %d: %v", step, leftAnchor.Offset, err)
		}
		if _, err := r.ByteToLineCol(rightAnchor.Offset); err != nil {
			t.Fatalf("step %d: rightAnchor unaligned %d: %v", step, rightAnchor.Offset, err)
		}

		if step%500 == 0 {
			if err := r.CheckInvariants(); err != nil {
				t.Fatalf("step %d: CheckInvariants failed: %v", step, err)
			}
			if r.String() != string(model) {
				t.Fatalf("step %d: String() diverged from model", step)
			}
		}
	}

	if err := r.CheckInvariants(); err != nil {
		t.Fatalf("final CheckInvariants failed: %v", err)
	}
	if r.String() != string(model) {
		t.Fatalf("final String() diverged from model")
	}
}

func FuzzRopeEdits(f *testing.F) {
	f.Add([]byte("package main\nfunc main() { println(\"🚀\") }\n"), uint16(12), "/* ok */", uint16(5), uint16(3))
	f.Add([]byte(strings.Repeat("line\n", 1200)), uint16(3000), strings.Repeat("Z", 5000), uint16(100), uint16(2500))
	f.Add([]byte{0xff, 0xfe, 0xfd}, uint16(0), "abc", uint16(0), uint16(1))

	f.Fuzz(func(t *testing.T, initial []byte, rawInsOff uint16, ins string, rawDelStart, rawDelLen uint16) {
		r, err := text.NewRopeFromBytes(initial)
		if err != nil {
			if utf8.Valid(initial) {
				t.Fatalf("NewRopeFromBytes rejected valid UTF-8: %v", err)
			}
			return
		}
		if !utf8.Valid(initial) {
			t.Fatalf("NewRopeFromBytes accepted invalid UTF-8")
		}
		if err := r.CheckInvariants(); err != nil {
			t.Fatalf("initial CheckInvariants: %v", err)
		}

		if r.ByteLen() > 0 {
			pos := int(rawInsOff) % (r.ByteLen() + 1)
			r2, err := r.Insert(pos, ins)
			if err == nil {
				if err := r2.CheckInvariants(); err != nil {
					t.Fatalf("after Insert CheckInvariants: %v", err)
				}
				left, right, err := r2.Split(pos)
				if err != nil {
					t.Fatalf("Split at valid offset %d failed: %v", pos, err)
				}
				if err := left.CheckInvariants(); err != nil {
					t.Fatalf("left CheckInvariants: %v", err)
				}
				if err := right.CheckInvariants(); err != nil {
					t.Fatalf("right CheckInvariants: %v", err)
				}
				rejoined := text.Concat(left, right)
				if err := rejoined.CheckInvariants(); err != nil {
					t.Fatalf("rejoined CheckInvariants: %v", err)
				}
				if rejoined.String() != r2.String() {
					t.Fatalf("Concat(Split(r2)) did not preserve exact bytes")
				}

				delStart := int(rawDelStart) % (rejoined.ByteLen() + 1)
				delEnd := min(rejoined.ByteLen(), delStart+int(rawDelLen))
				if r3, delErr := rejoined.Delete(delStart, delEnd); delErr == nil {
					if err := r3.CheckInvariants(); err != nil {
						t.Fatalf("after Delete CheckInvariants: %v", err)
					}
				}
			}
		}
	})
}

func TestOpen100MBLogWithinBudget(t *testing.T) {
	const targetBytes = 100 << 20 // 100 MiB
	line := []byte("2026-12-02T15:30:00Z INFO engine/session: dispatched command=editor.displaySnapshot duration_us=184\n")
	buf := bytes.Repeat(line, targetBytes/len(line)+1)[:targetBytes]

	start := time.Now()
	r, err := text.NewRopeFromBytes(buf)
	openElapsed := time.Since(start)
	if err != nil {
		t.Fatalf("NewRopeFromBytes(100 MiB): %v", err)
	}
	t.Logf("100 MiB NewRopeFromBytes elapsed: %v (lines=%d)", openElapsed, r.LineCount())

	if err := r.CheckInvariants(); err != nil {
		t.Fatalf("100 MiB CheckInvariants failed: %v", err)
	}

	midLine := r.LineCount() / 2
	lineStart := time.Now()
	gotLine, err := r.LineText(midLine)
	lineElapsed := time.Since(lineStart)
	if err != nil {
		t.Fatalf("LineText(%d): %v", midLine, err)
	}
	if len(gotLine) == 0 {
		t.Fatalf("expected non-empty midpoint line")
	}

	midOff, err := r.LineColToByte(text.LineCol{Line: midLine, Col: 0})
	if err != nil {
		t.Fatalf("LineColToByte(%d): %v", midLine, err)
	}
	insStart := time.Now()
	r2, err := r.Insert(midOff, "// marker\n")
	insElapsed := time.Since(insStart)
	if err != nil {
		t.Fatalf("midpoint Insert on 100 MiB Rope: %v", err)
	}
	if r2.LineCount() != r.LineCount()+1 {
		t.Fatalf("LineCount = %d, want %d", r2.LineCount(), r.LineCount()+1)
	}
	t.Logf("100 MiB midpoint LineText=%v, midpoint Insert=%v", lineElapsed, insElapsed)

	// Guard against dramatic slowdowns even under -race instrumentation.
	if openElapsed > 5*time.Second {
		t.Fatalf("NewRopeFromBytes(100 MiB) took too long: %v", openElapsed)
	}
}

func BenchmarkOpen100MB(b *testing.B) {
	const targetBytes = 100 << 20
	line := []byte("2026-12-02T15:30:00Z INFO engine/session: dispatched command=editor.displaySnapshot duration_us=184\n")
	buf := bytes.Repeat(line, targetBytes/len(line)+1)[:targetBytes]

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		r, err := text.NewRopeFromBytes(buf)
		if err != nil {
			b.Fatal(err)
		}
		if r.ByteLen() != targetBytes {
			b.Fatal("unexpected length")
		}
	}
}
