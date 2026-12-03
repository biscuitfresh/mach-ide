package langflutter

import (
	"encoding/json"
	"errors"
	"math"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// DartFileCoverage stores per-line gutter coverage parsed from Flutter's `coverage/lcov.info`.
type DartFileCoverage struct {
	Path           string         `json:"path"`
	CoveredLines   []int          `json:"coveredLines"`
	UncoveredLines []int          `json:"uncoveredLines"`
	LineStatus     map[int]string `json:"lineStatus"` // 1-based line -> "covered" | "uncovered"
	LinesFound     int            `json:"linesFound"`
	LinesHit       int            `json:"linesHit"`
	CoveragePct    float64        `json:"coveragePct"`
}

// DartCoverageReport aggregates Flutter/Dart LCOV line coverage across files.
type DartCoverageReport struct {
	Kind        string             `json:"kind"` // "flutter"
	LinesFound  int                `json:"linesFound"`
	LinesHit    int                `json:"linesHit"`
	CoveragePct float64            `json:"coveragePct"`
	Files       []DartFileCoverage `json:"files"`
}

// ParseLCOV parses a Flutter `coverage/lcov.info` file into per-file line coverage.
func ParseLCOV(rootDir, raw string) DartCoverageReport {
	rep := DartCoverageReport{
		Kind:  "flutter",
		Files: []DartFileCoverage{},
	}

	var curPath string
	var curStatus map[int]string
	flush := func() {
		if curPath == "" || curStatus == nil {
			return
		}
		var cov, uncov []int
		for ln, st := range curStatus {
			if st == "covered" {
				cov = append(cov, ln)
			} else {
				uncov = append(uncov, ln)
			}
		}
		sort.Ints(cov)
		sort.Ints(uncov)
		if cov == nil {
			cov = []int{}
		}
		if uncov == nil {
			uncov = []int{}
		}
		found := len(cov) + len(uncov)
		hit := len(cov)
		pct := 0.0
		if found > 0 {
			pct = math.Round((float64(hit)*1000.0)/float64(found)) / 10.0
		}
		rep.LinesFound += found
		rep.LinesHit += hit
		rep.Files = append(rep.Files, DartFileCoverage{
			Path:           curPath,
			CoveredLines:   cov,
			UncoveredLines: uncov,
			LineStatus:     curStatus,
			LinesFound:     found,
			LinesHit:       hit,
			CoveragePct:    pct,
		})
		curPath = ""
		curStatus = nil
	}

	for _, ln := range strings.Split(raw, "\n") {
		ln = strings.TrimSpace(ln)
		switch {
		case strings.HasPrefix(ln, "SF:"):
			flush()
			p := strings.TrimSpace(strings.TrimPrefix(ln, "SF:"))
			if !filepath.IsAbs(p) && rootDir != "" {
				p = filepath.Join(rootDir, filepath.FromSlash(p))
			}
			curPath = filepath.Clean(p)
			curStatus = make(map[int]string)
		case strings.HasPrefix(ln, "DA:") && curStatus != nil:
			parts := strings.Split(strings.TrimPrefix(ln, "DA:"), ",")
			if len(parts) >= 2 {
				lineNum, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
				hits, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
				if err1 == nil && err2 == nil && lineNum > 0 {
					if hits > 0 {
						curStatus[lineNum] = "covered"
					} else if curStatus[lineNum] != "covered" {
						curStatus[lineNum] = "uncovered"
					}
				}
			}
		case ln == "end_of_record":
			flush()
		}
	}
	flush()

	if rep.LinesFound > 0 {
		rep.CoveragePct = math.Round((float64(rep.LinesHit)*1000.0)/float64(rep.LinesFound)) / 10.0
	}
	return rep
}

// FrameTiming summarizes one Flutter UI/Raster frame parsed from a Dart VM timeline.
type FrameTiming struct {
	FrameNumber int     `json:"frameNumber"`
	Name        string  `json:"name"`
	BuildMs     float64 `json:"buildMs"`
	RasterMs    float64 `json:"rasterMs"`
	TotalMs     float64 `json:"totalMs"`
	Jank        bool    `json:"jank"`
}

// TimelineReport summarizes frame timing distribution and jank counts.
type TimelineReport struct {
	Attached   bool          `json:"attached"`
	Source     string        `json:"source"`
	BudgetMs   float64       `json:"budgetMs"`
	FrameCount int           `json:"frameCount"`
	JankFrames int           `json:"jankFrames"`
	P50Ms      float64       `json:"p50Ms"`
	P95Ms      float64       `json:"p95Ms"`
	MaxMs      float64       `json:"maxMs"`
	Frames     []FrameTiming `json:"frames"`
}

type rawTraceEvent struct {
	Name string  `json:"name"`
	Cat  string  `json:"cat"`
	Ph   string  `json:"ph"`
	Ts   float64 `json:"ts"`  // microseconds
	Dur  float64 `json:"dur"` // microseconds
}

// ParseDartTimeline parses Chrome Trace / Dart VM Service `getVMTimeline` JSON
// (`{"traceEvents":[...]}` or a raw JSON array) into structured frame timings.
func ParseDartTimeline(rawJSON string, budgetMs float64) (TimelineReport, error) {
	if budgetMs <= 0 {
		budgetMs = 8.33 // 120 Hz default budget
	}
	trimmed := strings.TrimSpace(rawJSON)
	if trimmed == "" {
		return TimelineReport{}, errors.New("langflutter: empty timeline JSON")
	}

	var events []rawTraceEvent
	if strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal([]byte(trimmed), &events); err != nil {
			return TimelineReport{}, err
		}
	} else {
		var env struct {
			TraceEvents []rawTraceEvent `json:"traceEvents"`
		}
		if err := json.Unmarshal([]byte(trimmed), &env); err != nil {
			return TimelineReport{}, err
		}
		events = env.TraceEvents
	}

	var buildDurs, rasterDurs []float64
	var explicitFrames []FrameTiming
	for _, ev := range events {
		durMs := ev.Dur / 1000.0
		if durMs <= 0 {
			continue
		}
		lower := strings.ToLower(ev.Name)
		switch {
		case strings.Contains(lower, "frame") && !strings.Contains(lower, "raster") && !strings.Contains(lower, "build"):
			explicitFrames = append(explicitFrames, FrameTiming{
				FrameNumber: len(explicitFrames) + 1,
				Name:        ev.Name,
				BuildMs:     roundMs(durMs * 0.5),
				RasterMs:    roundMs(durMs * 0.5),
				TotalMs:     roundMs(durMs),
				Jank:        durMs > budgetMs,
			})
		case strings.Contains(lower, "build") || strings.Contains(lower, "layout") || strings.Contains(lower, "paint") || strings.Contains(lower, "vsync"):
			buildDurs = append(buildDurs, durMs)
		case strings.Contains(lower, "raster") || strings.Contains(lower, "gpudraw") || strings.Contains(lower, "scene"):
			rasterDurs = append(rasterDurs, durMs)
		}
	}

	frames := explicitFrames
	if len(frames) == 0 {
		n := max(len(buildDurs), len(rasterDurs))
		frames = make([]FrameTiming, 0, n)
		for i := 0; i < n; i++ {
			b := 0.0
			if i < len(buildDurs) {
				b = buildDurs[i]
			}
			r := 0.0
			if i < len(rasterDurs) {
				r = rasterDurs[i]
			}
			tot := b + r
			frames = append(frames, FrameTiming{
				FrameNumber: i + 1,
				Name:        "Frame",
				BuildMs:     roundMs(b),
				RasterMs:    roundMs(r),
				TotalMs:     roundMs(tot),
				Jank:        tot > budgetMs,
			})
		}
	}

	totals := make([]float64, 0, len(frames))
	jank := 0
	maxMs := 0.0
	for _, f := range frames {
		totals = append(totals, f.TotalMs)
		if f.Jank {
			jank++
		}
		if f.TotalMs > maxMs {
			maxMs = f.TotalMs
		}
	}
	sort.Float64s(totals)

	return TimelineReport{
		Attached:   false,
		Source:     "trace-json",
		BudgetMs:   roundMs(budgetMs),
		FrameCount: len(frames),
		JankFrames: jank,
		P50Ms:      percentileMs(totals, 0.50),
		P95Ms:      percentileMs(totals, 0.95),
		MaxMs:      roundMs(maxMs),
		Frames:     frames,
	}, nil
}

func roundMs(v float64) float64 {
	return math.Round(v*100.0) / 100.0
}

func percentileMs(sorted []float64, q float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	idx := int(math.Ceil(q*float64(len(sorted)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return roundMs(sorted[idx])
}
