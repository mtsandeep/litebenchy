package report

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"html/template"
	"os"
	"path/filepath"
	"strings"
	"time"

	"litebenchy/internal/results"
)

//go:embed report.html
var tmplText string

type repSummary struct {
	Rep       int
	AtSLA     float64
	Break     int
	BreakRate float64
	Dips      []int
	BestVUs   int
	BestLoad  string
	BestRPS   float64
	BestP95   float64
	OverSLA   bool
	Best      bool
}

type viewModel struct {
	Rep         results.Report
	AtSLA       float64
	Break       int
	BreakRate   float64
	Dips        []int
	MaxRPS      float64
	BestRep     int
	BestRepRPS  float64
	BestVUs     int
	OverSLA     bool
	LowestVU    int
	LowestLoad  string
	ObservedVUs int
	ObservedRPS float64
	ObservedP95 float64
	Reps        []repSummary
	JSON        template.JS
	RealThink   float64
	EstUsers    int
	EstLatency  float64
	EstVus      int
}

// formatDuration renders a wall-clock duration compactly (1h02m, 4m05s, 42s).
func formatDuration(d time.Duration) string {
	if d <= 0 {
		return "—"
	}
	d = d.Round(time.Second)
	h := d / time.Hour
	d -= h * time.Hour
	m := d / time.Minute
	s := (d - m*time.Minute) / time.Second
	switch {
	case h > 0:
		return fmt.Sprintf("%dh%02dm", h, m)
	case m > 0:
		return fmt.Sprintf("%dm%02ds", m, s)
	default:
		return fmt.Sprintf("%ds", s)
	}
}

func secsDuration(v float64) string {
	return formatDuration(time.Duration(v * float64(time.Second)))
}

// Write renders the result to a self-contained HTML file and returns its path.
func Write(outDir string, rep results.Report) (string, error) {
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return "", err
	}
	t, err := template.New("report").Funcs(template.FuncMap{
		"f2":   func(v float64) string { return fmt.Sprintf("%.2f", v) },
		"f1":   func(v float64) string { return fmt.Sprintf("%.1f", v) },
		"pct":  func(v float64) string { return fmt.Sprintf("%.0f%%", v*100) },
		"secs": secsDuration,
	}).Parse(tmplText)
	if err != nil {
		return "", err
	}

	at, br := rep.Summary()
	passed := rep.PassedSLA()
	var maxRPS float64
	bestRep, bestRepRPS := 0, -1.0
	summaries := make([]repSummary, 0, len(rep.Runs))
	breakRate := 0.0
	lowestRate := 0.0
	for _, run := range rep.Runs {
		for _, s := range run.Samples {
			if s.RPS > maxRPS {
				maxRPS = s.RPS
			}
			if s.Rate > 0 && (lowestRate == 0 || s.Rate < lowestRate) {
				lowestRate = s.Rate
			}
		}
		if run.BreakRate > 0 && (breakRate == 0 || run.BreakRate < breakRate) {
			breakRate = run.BreakRate
		}
		runPassed := run.PassedSLA(rep.SLAms)
		if runPassed && run.AtSLARPS > bestRepRPS {
			bestRepRPS, bestRep = run.AtSLARPS, run.Rep
		}
		var bv int
		var brps, bp95 float64
		if runPassed {
			bv, brps, bp95, _ = results.BestStep(run.Samples, rep.SLAms)
		} else {
			// Keep the peak step visible when the rep never met the SLA.
			bv, brps, bp95, _ = results.BestObserved(run.Samples)
		}
		bestLoad := fmt.Sprintf("%d VUs", bv)
		if bv == 0 {
			for _, s := range run.Samples {
				if s.RPS == brps && s.Rate > 0 {
					bestLoad = s.LoadLabel()
					break
				}
			}
		}
		summaries = append(summaries, repSummary{
			Rep: run.Rep, AtSLA: run.AtSLARPS, Break: run.BreakVUs, BreakRate: run.BreakRate, Dips: run.Dips,
			BestVUs: bv, BestLoad: bestLoad, BestRPS: brps, BestP95: bp95, OverSLA: !runPassed,
		})
	}
	for i := range summaries {
		summaries[i].Best = summaries[i].Rep == bestRep
	}
	bestVUs := 0
	for _, s := range summaries {
		if s.Rep == bestRep {
			bestVUs = s.BestVUs
			break
		}
	}
	if bestRepRPS < 0 {
		bestRepRPS = 0
	}
	obsVUs, obsRPS, obsP95 := rep.Peak()
	estUsers, estLat, estVus := rep.EstimateUsers(rep.RealThinkSec)
	jb, _ := json.Marshal(rep)

	name := fmt.Sprintf("litebenchy-%s-%s.html", sanitize(rep.Cell), rep.GeneratedAt.Format("20060102-150405"))
	path := filepath.Join(outDir, name)
	f, err := os.Create(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	vm := viewModel{
		Rep: rep, AtSLA: at, Break: br, BreakRate: breakRate, Dips: rep.DipVUs(), MaxRPS: maxRPS,
		BestRep: bestRep, BestRepRPS: bestRepRPS, BestVUs: bestVUs, Reps: summaries,
		OverSLA: !passed, LowestVU: rep.LowestVU(), LowestLoad: lowestLoad(rep, lowestRate),
		ObservedVUs: obsVUs, ObservedRPS: obsRPS, ObservedP95: obsP95,
		JSON:      template.JS(jb),
		RealThink: rep.RealThinkSec, EstUsers: estUsers, EstLatency: estLat, EstVus: estVus,
	}
	if err := t.Execute(f, vm); err != nil {
		return "", err
	}
	return path, nil
}

func sanitize(s string) string {
	if s == "" {
		return "target"
	}
	return strings.NewReplacer(":", "-", "/", "-", " ", "-", "\\", "-").Replace(s)
}

// lowestLoad labels the smallest tested control setting for the report.
func lowestLoad(rep results.Report, lowestRate float64) string {
	if rep.Auto != nil && rep.Auto.Unit == "rps" && lowestRate > 0 {
		return fmt.Sprintf("%.0f rps", lowestRate)
	}
	if v := rep.LowestVU(); v > 0 {
		return fmt.Sprintf("%d VUs", v)
	}
	return "—"
}
