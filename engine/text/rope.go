// Package text provides Mach's L0 immutable chunked Rope, UTF-8/UTF-16/LineCol
// coordinate conversions, and edit-rebasing Anchors (IntelliJ RangeMarkers).
//
// Layer: L0 (zero workspace dependencies, CGO_ENABLED=0).
package text

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

const chunkTargetBytes = 4096

var (
	ErrInvalidUTF8  = errors.New("text: invalid UTF-8 input")
	ErrOutOfBounds  = errors.New("text: byte offset out of bounds")
	ErrUnaligned    = errors.New("text: byte offset splits a UTF-8 rune")
	ErrInvalidRange = errors.New("text: start offset exceeds end offset")
	ErrInvalidLine  = errors.New("text: line or column out of bounds")
)

// LineCol is a zero-based (Line, ColBytes) coordinate inside a Rope.
type LineCol struct {
	Line int `json:"line"`
	Col  int `json:"col"`
}

// Bias controls how an Anchor moves when text is inserted at its exact offset.
type Bias uint8

const (
	BiasLeft Bias = iota
	BiasRight
)

// Anchor tracks a logical byte position across concurrent buffer edits.
type Anchor struct {
	Offset int  `json:"offset"`
	Bias   Bias `json:"bias"`
}

// Rebase returns the updated Anchor after replacing [editStart, editStart+deletedBytes)
// with insertedBytes bytes.
func (a Anchor) Rebase(editStart, deletedBytes, insertedBytes int) Anchor {
	editEnd := editStart + deletedBytes
	switch {
	case a.Offset < editStart:
		return a
	case a.Offset == editStart:
		if deletedBytes == 0 && a.Bias == BiasLeft {
			return a
		}
		if deletedBytes == 0 && a.Bias == BiasRight {
			return Anchor{Offset: editStart + insertedBytes, Bias: a.Bias}
		}
		if a.Bias == BiasLeft {
			return Anchor{Offset: editStart, Bias: a.Bias}
		}
		return Anchor{Offset: editStart + insertedBytes, Bias: a.Bias}
	case a.Offset < editEnd:
		if a.Bias == BiasLeft {
			return Anchor{Offset: editStart, Bias: a.Bias}
		}
		return Anchor{Offset: editStart + insertedBytes, Bias: a.Bias}
	default:
		return Anchor{Offset: a.Offset - deletedBytes + insertedBytes, Bias: a.Bias}
	}
}

type chunk struct {
	data      string
	newlines  int
	utf16Code int
}

func makeChunk(s string) chunk {
	nl := strings.Count(s, "\n")
	u16 := 0
	for _, r := range s {
		u16 += utf16.RuneLen(r)
	}
	return chunk{data: s, newlines: nl, utf16Code: u16}
}

// Rope is an immutable, copy-on-write chunked sequence of valid UTF-8 text
// with precomputed byte, newline, and UTF-16 code-unit summaries per chunk.
type Rope struct {
	chunks    []chunk
	byteLen   int
	newlines  int
	utf16Code int
}

// NewRope constructs an immutable Rope from UTF-8 text.
func NewRope(s string) (Rope, error) {
	if !utf8.ValidString(s) {
		return Rope{}, ErrInvalidUTF8
	}
	if len(s) == 0 {
		return Rope{}, nil
	}
	chunks := splitChunks(s)
	var totalBytes, totalNL, totalU16 int
	for _, c := range chunks {
		totalBytes += len(c.data)
		totalNL += c.newlines
		totalU16 += c.utf16Code
	}
	return Rope{
		chunks:    chunks,
		byteLen:   totalBytes,
		newlines:  totalNL,
		utf16Code: totalU16,
	}, nil
}

// MustRope constructs a Rope or returns an empty Rope if s is invalid UTF-8
// after replacing invalid sequences cleanly (non-panicking).
func MustRope(s string) Rope {
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "\uFFFD")
	}
	r, _ := NewRope(s)
	return r
}

func splitChunks(s string) []chunk {
	if len(s) == 0 {
		return nil
	}
	out := make([]chunk, 0, (len(s)/chunkTargetBytes)+1)
	for len(s) > 0 {
		cut := chunkTargetBytes
		if cut >= len(s) {
			out = append(out, makeChunk(s))
			break
		}
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		out = append(out, makeChunk(s[:cut]))
		s = s[cut:]
	}
	return out
}

// ByteLen returns the total byte length of the Rope.
func (r Rope) ByteLen() int { return r.byteLen }

// UTF16Len returns the total UTF-16 code-unit count (needed for LSP/Dart interop).
func (r Rope) UTF16Len() int { return r.utf16Code }

// LineCount returns the number of 0-indexed lines (always >= 1).
func (r Rope) LineCount() int { return r.newlines + 1 }

// String materializes the entire Rope as a Go string.
func (r Rope) String() string {
	if len(r.chunks) == 0 {
		return ""
	}
	if len(r.chunks) == 1 {
		return r.chunks[0].data
	}
	var b strings.Builder
	b.Grow(r.byteLen)
	for _, c := range r.chunks {
		b.WriteString(c.data)
	}
	return b.String()
}

func (r Rope) validateOffset(offset int) error {
	if offset < 0 || offset > r.byteLen {
		return fmt.Errorf("%w: %d (len %d)", ErrOutOfBounds, offset, r.byteLen)
	}
	if offset == 0 || offset == r.byteLen {
		return nil
	}
	pos := 0
	for _, c := range r.chunks {
		next := pos + len(c.data)
		if offset < next {
			if !utf8.RuneStart(c.data[offset-pos]) {
				return ErrUnaligned
			}
			return nil
		}
		if offset == next {
			return nil
		}
		pos = next
	}
	return nil
}

// Slice extracts the substring in [start, end) without materializing the full Rope.
func (r Rope) Slice(start, end int) (string, error) {
	if start > end {
		return "", ErrInvalidRange
	}
	if err := r.validateOffset(start); err != nil {
		return "", err
	}
	if err := r.validateOffset(end); err != nil {
		return "", err
	}
	if start == end {
		return "", nil
	}
	var b strings.Builder
	b.Grow(end - start)
	pos := 0
	for _, c := range r.chunks {
		cStart := pos
		cEnd := pos + len(c.data)
		pos = cEnd
		if cEnd <= start {
			continue
		}
		if cStart >= end {
			break
		}
		lo := 0
		if start > cStart {
			lo = start - cStart
		}
		hi := len(c.data)
		if end < cEnd {
			hi = end - cStart
		}
		b.WriteString(c.data[lo:hi])
	}
	return b.String(), nil
}

// Insert returns a new Rope with text inserted at offset, sharing unchanged chunks.
func (r Rope) Insert(offset int, text string) (Rope, error) {
	if !utf8.ValidString(text) {
		return Rope{}, ErrInvalidUTF8
	}
	if err := r.validateOffset(offset); err != nil {
		return Rope{}, err
	}
	if len(text) == 0 {
		return r, nil
	}
	if len(r.chunks) == 0 {
		return NewRope(text)
	}

	inserted := splitChunks(text)
	out := make([]chunk, 0, len(r.chunks)+len(inserted)+1)
	pos := 0
	placed := false
	for _, c := range r.chunks {
		next := pos + len(c.data)
		if !placed && offset >= pos && offset <= next {
			local := offset - pos
			if local > 0 {
				out = append(out, makeChunk(c.data[:local]))
			}
			out = append(out, inserted...)
			if local < len(c.data) {
				out = append(out, makeChunk(c.data[local:]))
			}
			placed = true
		} else {
			out = append(out, c)
		}
		pos = next
	}
	return rebuildSummary(out), nil
}

// Delete returns a new Rope with bytes [start, end) removed, sharing unchanged chunks.
func (r Rope) Delete(start, end int) (Rope, error) {
	if start > end {
		return Rope{}, ErrInvalidRange
	}
	if err := r.validateOffset(start); err != nil {
		return Rope{}, err
	}
	if err := r.validateOffset(end); err != nil {
		return Rope{}, err
	}
	if start == end {
		return r, nil
	}

	out := make([]chunk, 0, len(r.chunks))
	pos := 0
	for _, c := range r.chunks {
		cStart := pos
		cEnd := pos + len(c.data)
		pos = cEnd
		if cEnd <= start || cStart >= end {
			out = append(out, c)
			continue
		}
		if start > cStart {
			out = append(out, makeChunk(c.data[:start-cStart]))
		}
		if end < cEnd {
			out = append(out, makeChunk(c.data[end-cStart:]))
		}
	}
	return rebuildSummary(out), nil
}

func rebuildSummary(chunks []chunk) Rope {
	// Compact tiny adjacent chunks to prevent fragmentation across many edits.
	compacted := make([]chunk, 0, len(chunks))
	for _, c := range chunks {
		if len(c.data) == 0 {
			continue
		}
		if len(compacted) > 0 && len(compacted[len(compacted)-1].data)+len(c.data) <= chunkTargetBytes {
			prev := compacted[len(compacted)-1]
			compacted[len(compacted)-1] = chunk{
				data:      prev.data + c.data,
				newlines:  prev.newlines + c.newlines,
				utf16Code: prev.utf16Code + c.utf16Code,
			}
			continue
		}
		compacted = append(compacted, c)
	}
	var totalBytes, totalNL, totalU16 int
	for _, c := range compacted {
		totalBytes += len(c.data)
		totalNL += c.newlines
		totalU16 += c.utf16Code
	}
	return Rope{
		chunks:    compacted,
		byteLen:   totalBytes,
		newlines:  totalNL,
		utf16Code: totalU16,
	}
}

// ByteToLineCol converts a byte offset into a 0-based (Line, Col) position.
func (r Rope) ByteToLineCol(offset int) (LineCol, error) {
	if err := r.validateOffset(offset); err != nil {
		return LineCol{}, err
	}
	line := 0
	lastLineStart := 0
	pos := 0
	for _, c := range r.chunks {
		next := pos + len(c.data)
		if next <= offset {
			line += c.newlines
			if idx := strings.LastIndexByte(c.data, '\n'); idx >= 0 {
				lastLineStart = pos + idx + 1
			}
			pos = next
			continue
		}
		prefix := c.data[:offset-pos]
		line += strings.Count(prefix, "\n")
		if idx := strings.LastIndexByte(prefix, '\n'); idx >= 0 {
			lastLineStart = pos + idx + 1
		}
		break
	}
	return LineCol{Line: line, Col: offset - lastLineStart}, nil
}

// LineColToByte converts a 0-based (Line, Col) into a byte offset.
func (r Rope) LineColToByte(lc LineCol) (int, error) {
	if lc.Line < 0 || lc.Col < 0 || lc.Line >= r.LineCount() {
		return 0, ErrInvalidLine
	}
	lineStart, lineEnd, err := r.lineByteBounds(lc.Line)
	if err != nil {
		return 0, err
	}
	offset := lineStart + lc.Col
	if offset > lineEnd {
		return 0, ErrInvalidLine
	}
	if err := r.validateOffset(offset); err != nil {
		return 0, err
	}
	return offset, nil
}

// LineText returns the contents of 0-based line without its trailing '\n' or '\r\n'.
func (r Rope) LineText(line int) (string, error) {
	start, end, err := r.lineByteBounds(line)
	if err != nil {
		return "", err
	}
	s, err := r.Slice(start, end)
	if err != nil {
		return "", err
	}
	return strings.TrimSuffix(s, "\r"), nil
}

func (r Rope) lineByteBounds(targetLine int) (int, int, error) {
	if targetLine < 0 || targetLine >= r.LineCount() {
		return 0, 0, ErrInvalidLine
	}
	if r.byteLen == 0 {
		return 0, 0, nil
	}
	curLine := 0
	pos := 0
	lineStart := 0
	foundStart := targetLine == 0

	for _, c := range r.chunks {
		if !foundStart && curLine+c.newlines < targetLine {
			curLine += c.newlines
			pos += len(c.data)
			continue
		}
		for i := 0; i < len(c.data); i++ {
			if c.data[i] == '\n' {
				if foundStart {
					return lineStart, pos + i, nil
				}
				curLine++
				if curLine == targetLine {
					lineStart = pos + i + 1
					foundStart = true
				}
			}
		}
		pos += len(c.data)
	}
	if foundStart {
		return lineStart, r.byteLen, nil
	}
	return 0, 0, ErrInvalidLine
}
