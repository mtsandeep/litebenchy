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
	ReportLink   string
	Err          string
	Best         bool
}

type combinedView struct {
	GeneratedAt string
	Rows        []combinedRow
	Count       int
	Failed      int
}

// WriteCombined renders one comparison page for all reports in a plan. It
// sorts successful rows by at-SLA RPS and leaves failed rows at the bottom.
func WriteCombined(outDir string, entries []CombinedEntry) (string, error) {
	if len(entries) == 0 {
		return "", fmt.Errorf("no reports to combine")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return "", err
	}

	rows := make([]combinedRow, 0, len(entries))
	for _, e := range entries {
		row := combinedRow{Cell: e.Cell}
		if e.Err != nil {
			row.Err = e.Err.Error()
			rows = append(rows, row)
			continue
		}
		at, br := e.Report.Summary()
		row.AtSLA, row.Break = at, br

		bestRep, bestAt := 0, -1.0
		var bestSamples []results.Sample
		for _, run := range e.Report.Runs {
			if run.AtSLARPS > bestAt {
				bestAt, bestRep, bestSamples = run.AtSLARPS, run.Rep, run.Samples
			}
		}
		row.BestRep, row.BestRepAtSLA = bestRep, bestAt
		row.BestVUs, row.BestRPS, row.BestP95, _ = results.BestStep(bestSamples, e.Report.SLAms)
		if e.ReportPath != "" {
			row.ReportLink = filepath.Base(e.ReportPath)
		}
		rows = append(rows, row)
	}

	sort.SliceStable(rows, func(i, j int) bool {
		fi, fj := rows[i].Err != "", rows[j].Err != ""
		if fi != fj {
			return !fi
		}
		if fi {
			return false
		}
		return rows[i].AtSLA > rows[j].AtSLA
	})
	if len(rows) > 0 && rows[0].Err == "" {
		rows[0].Best = true
	}

	failed := 0
	for _, row := range rows {
		if row.Err != "" {
			failed++
		}
	}

	t, err := template.New("combined").Funcs(template.FuncMap{
		"f1":  func(v float64) string { return fmt.Sprintf("%.1f", v) },
		"f2":  func(v float64) string { return fmt.Sprintf("%.2f", v) },
		"add": func(a, b int) int { return a + b },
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
		GeneratedAt: time.Now().Format("2006-01-02 15:04:05"),
		Rows:        rows,
		Count:       len(rows),
		Failed:      failed,
	}); err != nil {
		return "", err
	}
	return path, nil
}
