// Package text provides Mach's L0 immutable height-balanced B-tree Rope,
// UTF-8/UTF-16/LineCol O(log N) coordinate conversions, and edit-rebasing
// Anchors (IntelliJ RangeMarkers).
//
// Layer: L0 (zero workspace dependencies, CGO_ENABLED=0).
package text

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"unicode/utf16"
	"unicode/utf8"
)

const (
	leafMinBytes = 2040
	leafMaxBytes = 4096
	chunkSplitAt = 4000
	minChildren  = 4
	maxChildren  = 8
)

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

// Summary caches aggregate metrics at each B-tree node for O(log N) indexing.
type Summary struct {
	Bytes int
	Lines int
	UTF16 int
}

func (s Summary) add(other Summary) Summary {
	return Summary{
		Bytes: s.Bytes + other.Bytes,
		Lines: s.Lines + other.Lines,
		UTF16: s.UTF16 + other.UTF16,
	}
}

type ropeNode struct {
	height   uint8
	sum      Summary
	text     string
	children []*ropeNode
}

// Rope is an immutable, height-balanced B-tree sequence of valid UTF-8 text.
type Rope struct {
	root *ropeNode
}

// summarizeValidLeaf computes Summary while validating UTF-8 with an SWAR ASCII fast path.
func summarizeValidLeaf(s string) (Summary, error) {
	if isASCIIString(s) {
		return Summary{
			Bytes: len(s),
			Lines: strings.Count(s, "\n"),
			UTF16: len(s),
		}, nil
	}
	if !utf8.ValidString(s) {
		return Summary{}, ErrInvalidUTF8
	}
	nl := strings.Count(s, "\n")
	u16 := 0
	for _, r := range s {
		u16 += utf16.RuneLen(r)
	}
	return Summary{Bytes: len(s), Lines: nl, UTF16: u16}, nil
}

// summarizeTrustedLeaf computes Summary for already-validated UTF-8 text.
func summarizeTrustedLeaf(s string) Summary {
	if isASCIIString(s) {
		return Summary{
			Bytes: len(s),
			Lines: strings.Count(s, "\n"),
			UTF16: len(s),
		}
	}
	nl := strings.Count(s, "\n")
	u16 := 0
	for _, r := range s {
		u16 += utf16.RuneLen(r)
	}
	return Summary{Bytes: len(s), Lines: nl, UTF16: u16}
}

func isASCIIString(s string) bool {
	i := 0
	n := len(s)
	for ; i+8 <= n; i += 8 {
		var word uint64
		// Load 8 bytes without unsafe using bit shifts / slice indexing.
		word = uint64(s[i]) |
			uint64(s[i+1])<<8 |
			uint64(s[i+2])<<16 |
			uint64(s[i+3])<<24 |
			uint64(s[i+4])<<32 |
			uint64(s[i+5])<<40 |
			uint64(s[i+6])<<48 |
			uint64(s[i+7])<<56
		if word&0x8080808080808080 != 0 {
			return false
		}
	}
	for ; i < n; i++ {
		if s[i]&0x80 != 0 {
			return false
		}
	}
	return true
}

func makeTrustedLeafNode(s string) *ropeNode {
	return &ropeNode{
		height: 0,
		sum:    summarizeTrustedLeaf(s),
		text:   s,
	}
}

func makeInternalNode(children []*ropeNode) *ropeNode {
	var total Summary
	for _, c := range children {
		total = total.add(c.sum)
	}
	return &ropeNode{
		height:   children[0].height + 1,
		sum:      total,
		children: children,
	}
}

// NewRope constructs an immutable balanced B-tree Rope from UTF-8 text.
func NewRope(s string) (Rope, error) {
	if len(s) == 0 {
		return Rope{}, nil
	}
	leaves, err := buildValidatedLeaves(s)
	if err != nil {
		return Rope{}, err
	}
	return buildTreeFromLeaves(leaves), nil
}

// NewRopeFromBytes constructs an immutable balanced B-tree Rope from raw UTF-8 bytes
// without mutating or aliasing the caller's slice.
func NewRopeFromBytes(b []byte) (Rope, error) {
	if len(b) == 0 {
		return Rope{}, nil
	}
	if len(b) < (1 << 20) {
		return NewRope(string(b))
	}
	workers := runtime.GOMAXPROCS(0)
	if workers < 1 {
		workers = 1
	}
	if workers == 1 {
		return NewRope(string(b))
	}
	if workers > 32 {
		workers = 32
	}
	if len(b)/workers < leafMinBytes {
		workers = max(1, len(b)/leafMinBytes)
	}

	bounds := make([]int, workers+1)
	bounds[0] = 0
	bounds[workers] = len(b)
	for w := 1; w < workers; w++ {
		cut := (w * len(b)) / workers
		aligned, ok := alignRuneBoundaryBackBytes(b, bounds[w-1], cut)
		if !ok {
			return Rope{}, ErrInvalidUTF8
		}
		bounds[w] = aligned
	}

	results := make([][]*ropeNode, workers)
	errs := make([]error, workers)
	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func(idx int) {
			defer wg.Done()
			chunkStr := string(b[bounds[idx]:bounds[idx+1]])
			results[idx], errs[idx] = buildRangeLeaves(chunkStr, 0, len(chunkStr), true)
		}(w)
	}
	wg.Wait()

	totalLeaves := 0
	for w := 0; w < workers; w++ {
		if errs[w] != nil {
			return Rope{}, errs[w]
		}
		totalLeaves += len(results[w])
	}
	all := make([]*ropeNode, 0, totalLeaves)
	for w := 0; w < workers; w++ {
		all = append(all, results[w]...)
	}
	return buildTreeFromLeaves(all), nil
}

func alignRuneBoundaryBackBytes(b []byte, minPos, pos int) (int, bool) {
	for steps := 0; steps < utf8.UTFMax && pos > minPos; steps++ {
		if utf8.RuneStart(b[pos]) {
			return pos, true
		}
		pos--
	}
	if pos > minPos && utf8.RuneStart(b[pos]) {
		return pos, true
	}
	return 0, false
}

// MustRope constructs a Rope, replacing any invalid UTF-8 sequences cleanly.
func MustRope(s string) Rope {
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "\uFFFD")
	}
	r, _ := NewRope(s)
	return r
}

func buildValidatedLeaves(s string) ([]*ropeNode, error) {
	if len(s) <= leafMaxBytes {
		sum, err := summarizeValidLeaf(s)
		if err != nil {
			return nil, err
		}
		return []*ropeNode{{height: 0, sum: sum, text: s}}, nil
	}

	workers := runtime.GOMAXPROCS(0)
	if workers < 1 {
		workers = 1
	}
	if len(s) < (1<<20) || workers == 1 {
		return buildRangeLeaves(s, 0, len(s), true)
	}
	if workers > 32 {
		workers = 32
	}
	if len(s)/workers < leafMinBytes {
		workers = max(1, len(s)/leafMinBytes)
	}

	bounds := make([]int, workers+1)
	bounds[0] = 0
	bounds[workers] = len(s)
	for w := 1; w < workers; w++ {
		cut := (w * len(s)) / workers
		aligned, ok := alignRuneBoundaryBack(s, bounds[w-1], cut)
		if !ok {
			return nil, ErrInvalidUTF8
		}
		bounds[w] = aligned
	}

	results := make([][]*ropeNode, workers)
	errs := make([]error, workers)
	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func(idx int) {
			defer wg.Done()
			results[idx], errs[idx] = buildRangeLeaves(s, bounds[idx], bounds[idx+1], true)
		}(w)
	}
	wg.Wait()

	totalLeaves := 0
	for w := 0; w < workers; w++ {
		if errs[w] != nil {
			return nil, errs[w]
		}
		totalLeaves += len(results[w])
	}
	all := make([]*ropeNode, 0, totalLeaves)
	for w := 0; w < workers; w++ {
		all = append(all, results[w]...)
	}
	return all, nil
}

func alignRuneBoundaryBack(s string, minPos, pos int) (int, bool) {
	for steps := 0; steps < utf8.UTFMax && pos > minPos; steps++ {
		if utf8.RuneStart(s[pos]) {
			return pos, true
		}
		pos--
	}
	if pos > minPos && utf8.RuneStart(s[pos]) {
		return pos, true
	}
	return 0, false
}

func buildRangeLeaves(s string, start, end int, validate bool) ([]*ropeNode, error) {
	length := end - start
	if length <= 0 {
		return nil, nil
	}
	if length <= leafMaxBytes {
		sub := s[start:end]
		var sum Summary
		var err error
		if validate {
			sum, err = summarizeValidLeaf(sub)
			if err != nil {
				return nil, err
			}
		} else {
			sum = summarizeTrustedLeaf(sub)
		}
		return []*ropeNode{{height: 0, sum: sum, text: sub}}, nil
	}

	k := (length + chunkSplitAt - 1) / chunkSplitAt
	backing := make([]ropeNode, k)
	leaves := make([]*ropeNode, k)
	cur := start
	for j := 0; j < k; j++ {
		next := end
		if j < k-1 {
			target := start + ((j + 1) * length) / k
			aligned, ok := alignRuneBoundaryBack(s, cur, target)
			if !ok {
				return nil, ErrInvalidUTF8
			}
			next = aligned
		}
		sub := s[cur:next]
		var sum Summary
		var err error
		if validate {
			sum, err = summarizeValidLeaf(sub)
			if err != nil {
				return nil, err
			}
		} else {
			sum = summarizeTrustedLeaf(sub)
		}
		backing[j] = ropeNode{height: 0, sum: sum, text: sub}
		leaves[j] = &backing[j]
		cur = next
	}
	return leaves, nil
}

func partitionTrustedStringToLeaves(s string) []*ropeNode {
	if len(s) == 0 {
		return nil
	}
	leaves, _ := buildRangeLeaves(s, 0, len(s), false)
	return leaves
}

func buildTreeFromLeaves(leaves []*ropeNode) Rope {
	if len(leaves) == 0 {
		return Rope{}
	}
	level := leaves
	for len(level) > 1 {
		if len(level) <= maxChildren {
			return Rope{root: makeInternalNode(level)}
		}
		groups := (len(level) + maxChildren - 1) / maxChildren
		nextLevel := make([]*ropeNode, 0, groups)
		base := len(level) / groups
		rem := len(level) % groups
		idx := 0
		for g := 0; g < groups; g++ {
			size := base
			if g < rem {
				size++
			}
			children := make([]*ropeNode, size)
			copy(children, level[idx:idx+size])
			nextLevel = append(nextLevel, makeInternalNode(children))
			idx += size
		}
		level = nextLevel
	}
	return Rope{root: level[0]}
}

// SameAs reports whether r and o are the same immutable Rope value (shared
// root). It is an O(1) identity check: true guarantees equal content, false
// does not imply different content.
func (r Rope) SameAs(o Rope) bool {
	return r.root == o.root
}

// ByteLen returns the total byte length of the Rope.
func (r Rope) ByteLen() int {
	if r.root == nil {
		return 0
	}
	return r.root.sum.Bytes
}

// UTF16Len returns the total UTF-16 code-unit count (needed for LSP/Dart interop).
func (r Rope) UTF16Len() int {
	if r.root == nil {
		return 0
	}
	return r.root.sum.UTF16
}

// LineCount returns the number of 0-indexed lines (always >= 1).
func (r Rope) LineCount() int {
	if r.root == nil {
		return 1
	}
	return r.root.sum.Lines + 1
}

// String materializes the entire Rope as a Go string.
func (r Rope) String() string {
	if r.root == nil {
		return ""
	}
	if r.root.height == 0 {
		return r.root.text
	}
	var b strings.Builder
	b.Grow(r.root.sum.Bytes)
	writeNodeText(&b, r.root)
	return b.String()
}

func writeNodeText(b *strings.Builder, n *ropeNode) {
	if n.height == 0 {
		b.WriteString(n.text)
		return
	}
	for _, c := range n.children {
		writeNodeText(b, c)
	}
}

// AppendBytes appends the full UTF-8 contents of the Rope onto dst, growing dst
// at most once. Callers that reuse a scratch slice avoid per-edit heap allocations.
func (r Rope) AppendBytes(dst []byte) []byte {
	if r.root == nil || r.root.sum.Bytes == 0 {
		return dst
	}
	need := len(dst) + r.root.sum.Bytes
	if cap(dst) < need {
		grown := make([]byte, len(dst), need)
		copy(grown, dst)
		dst = grown
	}
	return appendNodeBytes(dst, r.root)
}

func appendNodeBytes(dst []byte, n *ropeNode) []byte {
	if n.height == 0 {
		return append(dst, n.text...)
	}
	for _, c := range n.children {
		dst = appendNodeBytes(dst, c)
	}
	return dst
}

func (r Rope) validateOffset(offset int) error {
	if offset < 0 || offset > r.ByteLen() {
		return fmt.Errorf("%w: %d (len %d)", ErrOutOfBounds, offset, r.ByteLen())
	}
	if offset == 0 || offset == r.ByteLen() {
		return nil
	}
	n := r.root
	pos := 0
	for n.height > 0 {
		for _, c := range n.children {
			next := pos + c.sum.Bytes
			if offset < next {
				n = c
				break
			}
			if offset == next {
				return nil
			}
			pos = next
		}
	}
	if !utf8.RuneStart(n.text[offset-pos]) {
		return ErrUnaligned
	}
	return nil
}

// Slice extracts the substring in [start, end) in O(log N + (end-start)) without materializing the full Rope.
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
	sliceNode(&b, r.root, 0, start, end)
	return b.String(), nil
}

func sliceNode(b *strings.Builder, n *ropeNode, baseOffset, start, end int) {
	nodeEnd := baseOffset + n.sum.Bytes
	if nodeEnd <= start || baseOffset >= end {
		return
	}
	if baseOffset >= start && nodeEnd <= end {
		writeNodeText(b, n)
		return
	}
	if n.height == 0 {
		lo := max(0, start-baseOffset)
		hi := min(len(n.text), end-baseOffset)
		b.WriteString(n.text[lo:hi])
		return
	}
	pos := baseOffset
	for _, c := range n.children {
		cEnd := pos + c.sum.Bytes
		if cEnd > start && pos < end {
			sliceNode(b, c, pos, start, end)
		}
		pos = cEnd
		if pos >= end {
			break
		}
	}
}

// Split partitions the Rope at byte offset into two independent, height-balanced Ropes.
func (r Rope) Split(offset int) (Rope, Rope, error) {
	if err := r.validateOffset(offset); err != nil {
		return Rope{}, Rope{}, err
	}
	if offset == 0 {
		return Rope{}, r, nil
	}
	if offset == r.ByteLen() {
		return r, Rope{}, nil
	}
	left, right := splitNode(r.root, offset)
	return left, right, nil
}

func splitNode(n *ropeNode, offset int) (Rope, Rope) {
	if n.height == 0 {
		if offset == 0 {
			return Rope{}, Rope{root: n}
		}
		if offset == len(n.text) {
			return Rope{root: n}, Rope{}
		}
		return Rope{root: makeTrustedLeafNode(n.text[:offset])},
			Rope{root: makeTrustedLeafNode(n.text[offset:])}
	}

	pos := 0
	for idx, c := range n.children {
		next := pos + c.sum.Bytes
		if offset == next {
			return childrenToRope(n.children[:idx+1]), childrenToRope(n.children[idx+1:])
		}
		if offset < next {
			subLeft, subRight := splitNode(c, offset-pos)
			leftPrefix := childrenToRope(n.children[:idx])
			rightSuffix := childrenToRope(n.children[idx+1:])
			return Concat(leftPrefix, subLeft), Concat(subRight, rightSuffix)
		}
		pos = next
	}
	return Rope{root: n}, Rope{}
}

func childrenToRope(children []*ropeNode) Rope {
	switch len(children) {
	case 0:
		return Rope{}
	case 1:
		return Rope{root: children[0]}
	default:
		cp := make([]*ropeNode, len(children))
		copy(cp, children)
		return Rope{root: makeInternalNode(cp)}
	}
}

// Concat joins left and right in O(log N) while preserving all B-tree height and size invariants.
func Concat(left, right Rope) Rope {
	if left.root == nil {
		return right
	}
	if right.root == nil {
		return left
	}
	if left.root.height == 0 && right.root.height == 0 {
		return buildTreeFromLeaves(partitionTrustedStringToLeaves(left.root.text + right.root.text))
	}
	if left.root.height == 0 && left.root.sum.Bytes < leafMinBytes {
		return prependUndersizedLeaf(left.root.text, right)
	}
	if right.root.height == 0 && right.root.sum.Bytes < leafMinBytes {
		return appendUndersizedLeaf(left, right.root.text)
	}
	if left.root.height == right.root.height {
		return mergeEqualHeightRoots(left.root, right.root)
	}
	if left.root.height > right.root.height {
		newRoot, extra := insertRightAtHeight(left.root, right.root)
		if extra != nil {
			newRoot = makeInternalNode([]*ropeNode{newRoot, extra})
		}
		return Rope{root: newRoot}
	}
	newRoot, extra := insertLeftAtHeight(left.root, right.root)
	if extra != nil {
		newRoot = makeInternalNode([]*ropeNode{extra, newRoot})
	}
	return Rope{root: newRoot}
}

func prependUndersizedLeaf(prefix string, right Rope) Rope {
	newRoot, extra := replaceLeftmostLeaf(right.root, prefix)
	if extra != nil {
		newRoot = makeInternalNode([]*ropeNode{newRoot, extra})
	}
	return Rope{root: newRoot}
}

func replaceLeftmostLeaf(n *ropeNode, prefix string) (*ropeNode, *ropeNode) {
	if n.height == 1 {
		mergedLeaves := partitionTrustedStringToLeaves(prefix + n.children[0].text)
		children := make([]*ropeNode, 0, len(n.children)-1+len(mergedLeaves))
		children = append(children, mergedLeaves...)
		children = append(children, n.children[1:]...)
		return splitIfOverfull(children)
	}
	c0, extra := replaceLeftmostLeaf(n.children[0], prefix)
	children := make([]*ropeNode, 0, len(n.children)+1)
	children = append(children, c0)
	if extra != nil {
		children = append(children, extra)
	}
	children = append(children, n.children[1:]...)
	return splitIfOverfull(children)
}

func appendUndersizedLeaf(left Rope, suffix string) Rope {
	newRoot, extra := replaceRightmostLeaf(left.root, suffix)
	if extra != nil {
		newRoot = makeInternalNode([]*ropeNode{newRoot, extra})
	}
	return Rope{root: newRoot}
}

func replaceRightmostLeaf(n *ropeNode, suffix string) (*ropeNode, *ropeNode) {
	lastIdx := len(n.children) - 1
	if n.height == 1 {
		mergedLeaves := partitionTrustedStringToLeaves(n.children[lastIdx].text + suffix)
		children := make([]*ropeNode, 0, lastIdx+len(mergedLeaves))
		children = append(children, n.children[:lastIdx]...)
		children = append(children, mergedLeaves...)
		return splitIfOverfull(children)
	}
	cLast, extra := replaceRightmostLeaf(n.children[lastIdx], suffix)
	children := make([]*ropeNode, 0, len(n.children)+1)
	children = append(children, n.children[:lastIdx]...)
	children = append(children, cLast)
	if extra != nil {
		children = append(children, extra)
	}
	return splitIfOverfull(children)
}

func mergeEqualHeightRoots(l, r *ropeNode) Rope {
	children := make([]*ropeNode, 0, len(l.children)+len(r.children))
	children = append(children, l.children...)
	children = append(children, r.children...)
	n1, n2 := splitIfOverfull(children)
	if n2 != nil {
		return Rope{root: makeInternalNode([]*ropeNode{n1, n2})}
	}
	return Rope{root: n1}
}

func insertRightAtHeight(node *ropeNode, addRoot *ropeNode) (*ropeNode, *ropeNode) {
	if node.height == addRoot.height+1 {
		children := make([]*ropeNode, len(node.children)+1)
		copy(children, node.children)
		children[len(node.children)] = addRoot
		return splitIfOverfull(children)
	}
	lastIdx := len(node.children) - 1
	if node.height == addRoot.height+1 || (addRoot.height > 0 && node.height == addRoot.height+1) {
		// unreachable: handled above
	}
	if addRoot.height > 0 && node.children[lastIdx].height == addRoot.height {
		target := node.children[lastIdx]
		merged := make([]*ropeNode, 0, len(target.children)+len(addRoot.children))
		merged = append(merged, target.children...)
		merged = append(merged, addRoot.children...)
		m1, m2 := splitIfOverfull(merged)
		children := make([]*ropeNode, 0, len(node.children)+1)
		children = append(children, node.children[:lastIdx]...)
		children = append(children, m1)
		if m2 != nil {
			children = append(children, m2)
		}
		return splitIfOverfull(children)
	}
	cLast, extra := insertRightAtHeight(node.children[lastIdx], addRoot)
	children := make([]*ropeNode, 0, len(node.children)+1)
	children = append(children, node.children[:lastIdx]...)
	children = append(children, cLast)
	if extra != nil {
		children = append(children, extra)
	}
	return splitIfOverfull(children)
}

func insertLeftAtHeight(addRoot *ropeNode, node *ropeNode) (*ropeNode, *ropeNode) {
	if node.height == addRoot.height+1 {
		children := make([]*ropeNode, len(node.children)+1)
		children[0] = addRoot
		copy(children[1:], node.children)
		return splitIfOverfull(children)
	}
	if addRoot.height > 0 && node.children[0].height == addRoot.height {
		target := node.children[0]
		merged := make([]*ropeNode, 0, len(addRoot.children)+len(target.children))
		merged = append(merged, addRoot.children...)
		merged = append(merged, target.children...)
		m1, m2 := splitIfOverfull(merged)
		children := make([]*ropeNode, 0, len(node.children)+1)
		children = append(children, m1)
		if m2 != nil {
			children = append(children, m2)
		}
		children = append(children, node.children[1:]...)
		return splitIfOverfull(children)
	}
	c0, extra := insertLeftAtHeight(addRoot, node.children[0])
	children := make([]*ropeNode, 0, len(node.children)+1)
	if extra != nil {
		// extra sits to the left of c0 when descending the left spine
		children = append(children, extra, c0)
	} else {
		children = append(children, c0)
	}
	children = append(children, node.children[1:]...)
	return splitIfOverfull(children)
}

func splitIfOverfull(children []*ropeNode) (*ropeNode, *ropeNode) {
	if len(children) <= maxChildren {
		return makeInternalNode(children), nil
	}
	mid := len(children) / 2
	left := make([]*ropeNode, mid)
	copy(left, children[:mid])
	right := make([]*ropeNode, len(children)-mid)
	copy(right, children[mid:])
	return makeInternalNode(left), makeInternalNode(right)
}

// Insert returns a new Rope with text inserted at offset, sharing unchanged subtrees.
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
	if r.root == nil {
		return NewRope(text)
	}
	if r.root.height == 0 && r.root.sum.Bytes+len(text) <= leafMaxBytes {
		combined := r.root.text[:offset] + text + r.root.text[offset:]
		return Rope{root: makeTrustedLeafNode(combined)}, nil
	}
	left, right, err := r.Split(offset)
	if err != nil {
		return Rope{}, err
	}
	mid, err := NewRope(text)
	if err != nil {
		return Rope{}, err
	}
	return Concat(Concat(left, mid), right), nil
}

// Delete returns a new Rope with bytes [start, end) removed, sharing unchanged subtrees.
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
	if r.root.height == 0 {
		remaining := r.root.text[:start] + r.root.text[end:]
		if len(remaining) == 0 {
			return Rope{}, nil
		}
		return Rope{root: makeTrustedLeafNode(remaining)}, nil
	}
	left, midAndRight, err := r.Split(start)
	if err != nil {
		return Rope{}, err
	}
	_, right, err := midAndRight.Split(end - start)
	if err != nil {
		return Rope{}, err
	}
	return Concat(left, right), nil
}

// ByteToLineCol converts a byte offset into a 0-based (Line, Col) position in O(log N).
func (r Rope) ByteToLineCol(offset int) (LineCol, error) {
	if err := r.validateOffset(offset); err != nil {
		return LineCol{}, err
	}
	if r.root == nil {
		return LineCol{Line: 0, Col: 0}, nil
	}
	n := r.root
	pos := 0
	lines := 0
	for n.height > 0 {
		for _, c := range n.children {
			next := pos + c.sum.Bytes
			if offset <= next {
				n = c
				break
			}
			lines += c.sum.Lines
			pos = next
		}
	}
	// The line usually starts in this leaf. Finding the last newline here
	// avoids looking up both line boundaries from the root for every offset.
	prefix := n.text[:offset-pos]
	if local := strings.Count(prefix, "\n"); local > 0 {
		start := strings.LastIndexByte(prefix, '\n') + 1
		return LineCol{Line: lines + local, Col: len(prefix) - start}, nil
	}
	// A long line can span arbitrarily many leaves. Use subtree counts to
	// locate its start without walking backward through all of them.
	return LineCol{Line: lines, Col: offset - r.lineStart(lines)}, nil
}

// LineColToByte converts a 0-based (Line, Col) into a byte offset in O(log N).
func (r Rope) LineColToByte(lc LineCol) (int, error) {
	if lc.Line < 0 || lc.Col < 0 || lc.Line >= r.LineCount() {
		return 0, ErrInvalidLine
	}
	// Viewport boundaries only need the line start, always a rune boundary.
	if lc.Col == 0 {
		return r.lineStart(lc.Line), nil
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

func (r Rope) lineStart(line int) int {
	if line == 0 {
		return 0
	}
	return r.nthNewlineOffset(line-1) + 1
}

func (r Rope) lineByteBounds(targetLine int) (int, int, error) {
	if targetLine < 0 || targetLine >= r.LineCount() {
		return 0, 0, ErrInvalidLine
	}
	if r.root == nil {
		return 0, 0, nil
	}
	lineEnd := r.root.sum.Bytes
	if targetLine < r.root.sum.Lines {
		lineEnd = r.nthNewlineOffset(targetLine)
	}
	return r.lineStart(targetLine), lineEnd, nil
}

// nthNewlineOffset finds the byte offset of the k-th (0-indexed) '\n' in O(log N).
func (r Rope) nthNewlineOffset(k int) int {
	n := r.root
	seenNL := 0
	pos := 0
	for n.height > 0 {
		for _, c := range n.children {
			if seenNL+c.sum.Lines > k {
				n = c
				break
			}
			seenNL += c.sum.Lines
			pos += c.sum.Bytes
		}
	}
	rem := k - seenNL
	// Count newlines in bulk to narrow the search on dense leaves. For
	// just a few remaining newlines, direct IndexByte calls are cheaper.
	cur := 0
	end := len(n.text)
	for rem >= 8 && end-cur > 64 {
		mid := cur + (end-cur)/2
		count := strings.Count(n.text[cur:mid], "\n")
		if rem < count {
			end = mid
		} else {
			cur = mid
			rem -= count
		}
	}
	for {
		idx := strings.IndexByte(n.text[cur:end], '\n')
		if idx < 0 {
			return pos + len(n.text)
		}
		if rem == 0 {
			return pos + cur + idx
		}
		rem--
		cur += idx + 1
	}
}

// ByteToUTF16 converts a rune-aligned UTF-8 byte offset to a UTF-16 code-unit offset in O(log N).
func (r Rope) ByteToUTF16(offset int) (int, error) {
	if err := r.validateOffset(offset); err != nil {
		return 0, err
	}
	if offset == 0 || r.root == nil {
		return 0, nil
	}
	if offset == r.root.sum.Bytes {
		return r.root.sum.UTF16, nil
	}
	n := r.root
	pos := 0
	u16 := 0
	for n.height > 0 {
		for _, c := range n.children {
			next := pos + c.sum.Bytes
			if offset < next {
				n = c
				break
			}
			u16 += c.sum.UTF16
			pos = next
			if offset == next {
				return u16, nil
			}
		}
	}
	local := offset - pos
	if n.sum.UTF16 == n.sum.Bytes {
		return u16 + local, nil
	}
	for _, rn := range n.text[:local] {
		u16 += utf16.RuneLen(rn)
	}
	return u16, nil
}

// UTF16ToByte converts a UTF-16 code-unit offset to a UTF-8 byte offset in O(log N).
func (r Rope) UTF16ToByte(u16Offset int) (int, error) {
	if u16Offset < 0 || u16Offset > r.UTF16Len() {
		return 0, fmt.Errorf("%w: utf16 %d (len %d)", ErrOutOfBounds, u16Offset, r.UTF16Len())
	}
	if u16Offset == 0 || r.root == nil {
		return 0, nil
	}
	if u16Offset == r.root.sum.UTF16 {
		return r.root.sum.Bytes, nil
	}
	n := r.root
	u16Pos := 0
	bytePos := 0
	for n.height > 0 {
		for _, c := range n.children {
			nextU16 := u16Pos + c.sum.UTF16
			if u16Offset < nextU16 {
				n = c
				break
			}
			u16Pos = nextU16
			bytePos += c.sum.Bytes
			if u16Offset == nextU16 {
				return bytePos, nil
			}
		}
	}
	target := u16Offset - u16Pos
	if n.sum.UTF16 == n.sum.Bytes {
		return bytePos + target, nil
	}
	cur := 0
	for idx, rn := range n.text {
		if cur == target {
			return bytePos + idx, nil
		}
		step := utf16.RuneLen(rn)
		if cur+step > target {
			return 0, ErrUnaligned
		}
		cur += step
	}
	if cur == target {
		return bytePos + len(n.text), nil
	}
	return 0, ErrOutOfBounds
}

// CheckInvariants verifies all B-tree structural, leaf-size, UTF-8, and Summary invariants.
func (r Rope) CheckInvariants() error {
	if r.root == nil {
		return nil
	}
	return checkNodeInvariants(r.root, true, r.root.height > 0)
}

func checkNodeInvariants(n *ropeNode, isRoot, multiLeafTree bool) error {
	if n.height == 0 {
		if len(n.children) != 0 {
			return errors.New("rope invariant: leaf node has children")
		}
		if len(n.text) == 0 || len(n.text) > leafMaxBytes {
			return fmt.Errorf("rope invariant: leaf size %d out of range", len(n.text))
		}
		if multiLeafTree && len(n.text) < leafMinBytes {
			return fmt.Errorf("rope invariant: non-single leaf size %d < leafMinBytes %d", len(n.text), leafMinBytes)
		}
		expected, err := summarizeValidLeaf(n.text)
		if err != nil {
			return fmt.Errorf("rope invariant: invalid leaf UTF-8: %w", err)
		}
		if n.sum != expected {
			return fmt.Errorf("rope invariant: leaf summary %+v != expected %+v", n.sum, expected)
		}
		return nil
	}

	minCh := minChildren
	if isRoot {
		minCh = 2
	}
	if len(n.children) < minCh || len(n.children) > maxChildren {
		return fmt.Errorf("rope invariant: internal node (root=%v) child count %d not in [%d,%d]",
			isRoot, len(n.children), minCh, maxChildren)
	}
	var sum Summary
	for i, c := range n.children {
		if c == nil {
			return fmt.Errorf("rope invariant: nil child at %d", i)
		}
		if c.height != n.height-1 {
			return fmt.Errorf("rope invariant: child %d height %d != parent %d - 1", i, c.height, n.height)
		}
		if err := checkNodeInvariants(c, false, multiLeafTree); err != nil {
			return err
		}
		sum = sum.add(c.sum)
	}
	if n.sum != sum {
		return fmt.Errorf("rope invariant: internal summary %+v != child sum %+v", n.sum, sum)
	}
	return nil
}
