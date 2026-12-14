package report

import (
	_ "embed"
	"fmt"
	"html/template"
	"os"
	"path/filepath"
	"time"

	"litebenchy/internal/results"
)

//go:embed quick.html
var quickTmplText string

// QuickEntry is one measured phase in the one-click run.
type QuickEntry struct {
	Cell          string
	ReportPath    string
	ReportLink    string
	Elapsed       time.Duration
	Gate          bool
	Rate          float64
	AchievedRPS   float64
	Pass          bool
	RunnerLimited bool
	BreakVUs      int
	BreakRate     float64
	AutoStop      string
	Err           error
}

type quickView struct {
	GeneratedAt  string
	Score        results.Score
	Entries      []QuickEntry
	TotalElapsed time.Duration
	LowerBound   bool
}

// WriteQuick renders the one-document Litebenchy score summary. Individual
// phase reports are linked from it.
func WriteQuick(outDir string, total time.Duration, entries []QuickEntry, score results.Score) (string, error) {
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return "", err
	}
	for i := range entries {
		if entries[i].ReportPath != "" {
			entries[i].ReportLink = filepath.Base(entries[i].ReportPath)
		}
	}
	t, err := template.New("quick").Funcs(template.FuncMap{
		"f0":  func(v float64) string { return fmt.Sprintf("%.0f", v) },
		"f1":  func(v float64) string { return fmt.Sprintf("%.1f", v) },
		"f2":  func(v float64) string { return fmt.Sprintf("%.2f", v) },
		"pct": func(v float64) string { return fmt.Sprintf("%.0f%%", v*100) },
		"dur": formatDuration,
	}).Parse(quickTmplText)
	if err != nil {
		return "", err
	}

	name := fmt.Sprintf("litebenchy-quick-%s.html", time.Now().Format("20060102-150405"))
	path := filepath.Join(outDir, name)
	f, err := os.Create(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	vm := quickView{
		GeneratedAt:  time.Now().Format("2006-01-02 15:04:05"),
		Score:        score,
		Entries:      entries,
		TotalElapsed: total,
		LowerBound:   score.HeavyStopped != "" && score.HeavyStopped != "break",
	}
	if err := t.Execute(f, vm); err != nil {
		return "", err
	}
	return path, nil
}
