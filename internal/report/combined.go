package report

import (
	_ "embed"
	"fmt"
	"html/template"
	"os"
	"path/filepath"
	"sort"
	"time"

	"litebenchy/internal/results"
)

//go:embed combined.html
var combinedTmplText string

// CombinedEntry is one finished cell or URL target for the summary page.
type CombinedEntry struct {
	Cell       string
	ReportPath string
	Report     results.Report
	Elapsed    time.Duration
	Aborted    bool
	Err        error
}

type combinedRow struct {
	Cell         string
	AtSLA        float64
	BestRep      int
	BestRepAtSLA float64
	Break        int
	BestVUs      int
	BestRPS      float64
	BestP95      float64
	LowestVU     int
	OverSLA      bool
	Dips         []int
	Elapsed      time.Duration
	Aborted      bool
	ReportLink   string
	Err          string
	Best         bool
}

type combinedView struct {
	GeneratedAt  string
	Rows         []combinedRow
	Count        int
	Failed       int
	Cancelled    int
	HasDips      bool
	TotalElapsed time.Duration
}

// rowRank orders rows: finished cells first, then failures, then cancelled.
func rowRank(r combinedRow) int {
	switch {
	case r.Aborted:
		return 2
	case r.Err != "":
		return 1
	default:
		return 0
	}
}

// WriteCombined renders one comparison page for all reports in a plan. It
// sorts successful rows by at-SLA RPS and leaves failed rows at the bottom.
func WriteCombined(outDir string, total time.Duration, entries []CombinedEntry) (string, error) {
	if len(entries) == 0 {
		return "", fmt.Errorf("no reports to combine")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return "", err
	}

	rows := make([]combinedRow, 0, len(entries))
	for _, e := range entries {
		row := combinedRow{Cell: e.Cell, Elapsed: e.Elapsed, Aborted: e.Aborted}
		if row.Aborted {
			rows = append(rows, row)
			continue
		}
		if e.Err != nil {
			row.Err = e.Err.Error()
			rows = append(rows, row)
			continue
		}
		at, br := e.Report.Summary()
		row.AtSLA, row.Break = at, br
		row.LowestVU = e.Report.LowestVU()
		row.Dips = e.Report.DipVUs()
		if e.ReportPath != "" {
			row.ReportLink = filepath.Base(e.ReportPath)
		}

		if !e.Report.PassedSLA() {
			// No step met the SLA: show the peak step and its latency so the
			// row still reports what the run achieved.
			row.OverSLA = true
			row.BestVUs, row.BestRPS, row.BestP95 = e.Report.Peak()
			bestRep, bestRPS := 0, -1.0
			for _, run := range e.Report.Runs {
				_, rps, _, _ := results.BestObserved(run.Samples)
				if rps > bestRPS {
					bestRPS, bestRep = rps, run.Rep
				}
			}
			row.BestRep, row.BestRepAtSLA = bestRep, bestRPS
			rows = append(rows, row)
			continue
		}

		bestRep, bestAt := 0, -1.0
		var bestSamples []results.Sample
		for _, run := range e.Report.Runs {
			if run.AtSLARPS > bestAt {
				bestAt, bestRep, bestSamples = run.AtSLARPS, run.Rep, run.Samples
			}
		}
		row.BestRep, row.BestRepAtSLA = bestRep, bestAt
		row.BestVUs, row.BestRPS, row.BestP95, _ = results.BestStep(bestSamples, e.Report.SLAms)
		rows = append(rows, row)
	}

	sort.SliceStable(rows, func(i, j int) bool {
		ri, rj := rowRank(rows[i]), rowRank(rows[j])
		if ri != rj {
			return ri < rj
		}
		if ri != 0 {
			return false
		}
		// Cells that met the SLA rank first; over-SLA cells follow by peak.
		if rows[i].OverSLA != rows[j].OverSLA {
			return !rows[i].OverSLA
		}
		if rows[i].OverSLA {
			return rows[i].BestRPS > rows[j].BestRPS
		}
		return rows[i].AtSLA > rows[j].AtSLA
	})
	if len(rows) > 0 && rowRank(rows[0]) == 0 && !rows[0].OverSLA {
		rows[0].Best = true
	}

	failed, cancelled := 0, 0
	hasDips := false
	for _, row := range rows {
		if row.Err != "" {
			failed++
		}
		if row.Aborted {
			cancelled++
		}
		if len(row.Dips) > 0 {
			hasDips = true
		}
	}

	t, err := template.New("combined").Funcs(template.FuncMap{
		"f1":  func(v float64) string { return fmt.Sprintf("%.1f", v) },
		"f2":  func(v float64) string { return fmt.Sprintf("%.2f", v) },
		"add": func(a, b int) int { return a + b },
		"dur": formatDuration,
	}).Parse(combinedTmplText)
	if err != nil {
		return "", err
	}

	name := fmt.Sprintf("litebenchy-summary-%s.html", time.Now().Format("20060102-150405"))
	path := filepath.Join(outDir, name)
	f, err := os.Create(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if err := t.Execute(f, combinedView{
		GeneratedAt:  time.Now().Format("2006-01-02 15:04:05"),
		Rows:         rows,
		Count:        len(rows),
		Failed:       failed,
		Cancelled:    cancelled,
		HasDips:      hasDips,
		TotalElapsed: total,
	}); err != nil {
		return "", err
	}
	return path, nil
}
