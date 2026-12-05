package vcs

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"mach.dev/engine/text"
)

// MergeChoice selects how one conflict region in a 3-way merge is resolved.
type MergeChoice string

const (
	MergeChoiceOurs            MergeChoice = "ours"
	MergeChoiceTheirs          MergeChoice = "theirs"
	MergeChoiceBothOursFirst   MergeChoice = "both_ours_first"
	MergeChoiceBothTheirsFirst MergeChoice = "both_theirs_first"
	MergeChoiceBase            MergeChoice = "base"
	MergeChoiceCustom          MergeChoice = "custom"
)

// MergeResolution specifies the user or agent decision for one conflict region.
type MergeResolution struct {
	Choice     MergeChoice `json:"choice"`
	CustomText string      `json:"customText,omitempty"`
}

// ConflictSegment is either unchanged clean text or a 3-way MergeRegion conflict.
type ConflictSegment struct {
	IsConflict    bool         `json:"isConflict"`
	ConflictIndex int          `json:"conflictIndex,omitempty"`
	Text          string       `json:"text,omitempty"`
	Region        *MergeRegion `json:"region,omitempty"`
}

// MergeDocument represents a file parsed into clean segments and 3-way conflict regions.
type MergeDocument struct {
	Path          string            `json:"path"`
	HasConflicts  bool              `json:"hasConflicts"`
	ConflictCount int               `json:"conflictCount"`
	Regions       []MergeRegion     `json:"regions"`
	Segments      []ConflictSegment `json:"segments,omitempty"`
	OursLabel     string            `json:"oursLabel,omitempty"`
	TheirsLabel   string            `json:"theirsLabel,omitempty"`
}

// ResolvedMerge is the result of applying resolutions to a MergeDocument.
type ResolvedMerge struct {
	Path            string `json:"path"`
	MergedText      string `json:"mergedText"`
	ResolvedCount   int    `json:"resolvedCount"`
	UnresolvedCount int    `json:"unresolvedCount"`
	AllResolved     bool   `json:"allResolved"`
}

// ParseConflictMarkers parses Git conflict markers (both 2-way and diff3 3-way
// `<<<<<<<` / `|||||||` / `=======` / `>>>>>>>`) into structured MergeRegions.
func ParseConflictMarkers(path, content string) MergeDocument {
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	doc := MergeDocument{
		Path:    path,
		Regions: []MergeRegion{},
	}

	var cleanBuf []string
	flushClean := func() {
		if len(cleanBuf) == 0 {
			return
		}
		doc.Segments = append(doc.Segments, ConflictSegment{
			IsConflict: false,
			Text:       strings.Join(cleanBuf, "\n"),
		})
		cleanBuf = nil
	}

	i := 0
	for i < len(lines) {
		ln := lines[i]
		if !strings.HasPrefix(ln, "<<<<<<<") {
			cleanBuf = append(cleanBuf, ln)
			i++
			continue
		}

		startLine := i
		oursLabel := strings.TrimSpace(strings.TrimPrefix(ln, "<<<<<<<"))
		i++

		var oursLines, baseLines, theirsLines []string
		state := "ours"
		closed := false
		theirsLabel := ""

		for i < len(lines) {
			cur := lines[i]
			if strings.HasPrefix(cur, "|||||||") && state == "ours" {
				state = "base"
				i++
				continue
			}
			if strings.HasPrefix(cur, "=======") && (state == "ours" || state == "base") {
				state = "theirs"
				i++
				continue
			}
			if strings.HasPrefix(cur, ">>>>>>>") && state == "theirs" {
				theirsLabel = strings.TrimSpace(strings.TrimPrefix(cur, ">>>>>>>"))
				closed = true
				i++
				break
			}
			switch state {
			case "ours":
				oursLines = append(oursLines, cur)
			case "base":
				baseLines = append(baseLines, cur)
			case "theirs":
				theirsLines = append(theirsLines, cur)
			}
			i++
		}

		if !closed {
			// Unterminated marker: treat remaining lines literally to avoid data loss.
			cleanBuf = append(cleanBuf, lines[startLine:i]...)
			continue
		}

		flushClean()
		if doc.OursLabel == "" {
			doc.OursLabel = oursLabel
		}
		if doc.TheirsLabel == "" {
			doc.TheirsLabel = theirsLabel
		}
		region := MergeRegion{
			BaseRange: [2]text.LineCol{
				{Line: startLine, Col: 0},
				{Line: i - 1, Col: len(lines[i-1])},
			},
			OursText:   strings.Join(oursLines, "\n"),
			BaseText:   strings.Join(baseLines, "\n"),
			TheirsText: strings.Join(theirsLines, "\n"),
			Resolved:   false,
		}
		idx := len(doc.Regions)
		doc.Regions = append(doc.Regions, region)
		rCopy := region
		doc.Segments = append(doc.Segments, ConflictSegment{
			IsConflict:    true,
			ConflictIndex: idx,
			Region:        &rCopy,
		})
	}
	flushClean()

	doc.ConflictCount = len(doc.Regions)
	doc.HasConflicts = doc.ConflictCount > 0
	return doc
}

// ResolveConflict applies per-region choices to a MergeDocument, preserving
// any unresolved conflict markers verbatim so partial progress is never lost.
func ResolveConflict(doc MergeDocument, resolutions map[int]MergeResolution) (ResolvedMerge, error) {
	var parts []string
	resolvedCount := 0
	unresolvedCount := 0

	for _, seg := range doc.Segments {
		if !seg.IsConflict {
			parts = append(parts, seg.Text)
			continue
		}
		reg := seg.Region
		res, ok := resolutions[seg.ConflictIndex]
		if !ok || res.Choice == "" {
			unresolvedCount++
			parts = append(parts, formatConflictBlock(*reg, doc.OursLabel, doc.TheirsLabel))
			continue
		}

		switch res.Choice {
		case MergeChoiceOurs:
			if reg.OursText != "" {
				parts = append(parts, reg.OursText)
			}
		case MergeChoiceTheirs:
			if reg.TheirsText != "" {
				parts = append(parts, reg.TheirsText)
			}
		case MergeChoiceBase:
			if reg.BaseText != "" {
				parts = append(parts, reg.BaseText)
			}
		case MergeChoiceBothOursFirst:
			if reg.OursText != "" {
				parts = append(parts, reg.OursText)
			}
			if reg.TheirsText != "" {
				parts = append(parts, reg.TheirsText)
			}
		case MergeChoiceBothTheirsFirst:
			if reg.TheirsText != "" {
				parts = append(parts, reg.TheirsText)
			}
			if reg.OursText != "" {
				parts = append(parts, reg.OursText)
			}
		case MergeChoiceCustom:
			parts = append(parts, res.CustomText)
		default:
			return ResolvedMerge{}, fmt.Errorf("vcs: unsupported merge choice %q for conflict %d", res.Choice, seg.ConflictIndex)
		}
		resolvedCount++
	}

	return ResolvedMerge{
		Path:            doc.Path,
		MergedText:      strings.Join(parts, "\n"),
		ResolvedCount:   resolvedCount,
		UnresolvedCount: unresolvedCount,
		AllResolved:     unresolvedCount == 0,
	}, nil
}

func formatConflictBlock(reg MergeRegion, oursLabel, theirsLabel string) string {
	if oursLabel == "" {
		oursLabel = "HEAD"
	}
	if theirsLabel == "" {
		theirsLabel = "THEIRS"
	}
	var lines []string
	lines = append(lines, "<<<<<<< "+oursLabel)
	if reg.OursText != "" {
		lines = append(lines, reg.OursText)
	}
	if reg.BaseText != "" {
		lines = append(lines, "||||||| BASE")
		lines = append(lines, reg.BaseText)
	}
	lines = append(lines, "=======")
	if reg.TheirsText != "" {
		lines = append(lines, reg.TheirsText)
	}
	lines = append(lines, ">>>>>>> "+theirsLabel)
	return strings.Join(lines, "\n")
}

// InspectConflicts scans conflicted files reported by Git and parses their
// 3-way conflict regions (enriching empty base text from Git stage :1: when available).
func InspectConflicts(ctx context.Context, rootDir string) ([]MergeDocument, error) {
	st := Status(ctx, rootDir)
	if !st.IsRepo {
		return []MergeDocument{}, nil
	}
	docs := make([]MergeDocument, 0, st.Conflicts)
	for _, f := range st.Files {
		if f.Status != StatusConflict {
			continue
		}
		abs := filepath.Join(rootDir, filepath.FromSlash(f.Path))
		raw, err := os.ReadFile(abs)
		if err != nil {
			continue
		}
		md := ParseConflictMarkers(f.Path, string(raw))
		// If standard 2-way conflict markers lack ||||||| base, populate base from Git index stage 1.
		if md.HasConflicts && len(md.Regions) == 1 && md.Regions[0].BaseText == "" {
			if baseOut, _, bErr := runGit(ctx, rootDir, nil, "show", ":1:"+f.Path); bErr == nil {
				md.Regions[0].BaseText = strings.TrimRight(baseOut, "\n")
				for i := range md.Segments {
					if md.Segments[i].IsConflict && md.Segments[i].Region != nil {
						md.Segments[i].Region.BaseText = md.Regions[0].BaseText
					}
				}
			}
		}
		docs = append(docs, md)
	}
	return docs, nil
}
