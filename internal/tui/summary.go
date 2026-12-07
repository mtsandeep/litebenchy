package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"litebenchy/internal/results"
	"litebenchy/internal/runner"
)

var bestStyle = lipgloss.NewStyle().Bold(true).Foreground(copper)

func renderSummary(rep results.Report) string {
	at, br := rep.Summary()
	var maxRPS float64
	bestRep := 0
	bestRepRPS := -1.0
	for _, run := range rep.Runs {
		for _, s := range run.Samples {
			if s.RPS > maxRPS {
				maxRPS = s.RPS
			}
		}
		if run.AtSLARPS > bestRepRPS {
			bestRepRPS, bestRep = run.AtSLARPS, run.Rep
		}
	}
	var b strings.Builder
	b.WriteString(fmt.Sprintf("  cell      %s\n", rep.Cell))
	b.WriteString(fmt.Sprintf("  at-SLA    %.2f rps   (p95 <= %d ms, median of %d reps)\n", at, rep.SLAms, len(rep.Runs)))
	b.WriteString(fmt.Sprintf("  break     %s\n", breakLabel(br)))
	b.WriteString(fmt.Sprintf("  max RPS   %.2f\n\n", maxRPS))
	b.WriteString("    rep  at-SLA   break     best VUs  best RPS  p95@best\n")
	b.WriteString("  ─────────────────────────────────────────────────────────\n")
	for _, run := range rep.Runs {
		bv, brps, bp95, _ := results.BestStep(run.Samples, rep.SLAms)
		if run.Rep == bestRep {
			row := fmt.Sprintf("★ %-4d %-8.2f %-9s %-9d %-9.2f %.1f", run.Rep, run.AtSLARPS, breakLabel(run.BreakVUs), bv, brps, bp95)
			b.WriteString(bestStyle.Render(row) + "\n")
		} else {
			b.WriteString(fmt.Sprintf("  %-4d %-8.2f %-9s %-9d %-9.2f %.1f\n",
				run.Rep, run.AtSLARPS, breakLabel(run.BreakVUs), bv, brps, bp95))
		}
	}
	if bestRep > 0 {
		b.WriteString(fmt.Sprintf("\n  ★ best rep: #%d — %.2f rps at SLA (p95 <= %d ms)\n", bestRep, bestRepRPS, rep.SLAms))
	}
	return b.String()
}

func breakLabel(v int) string {
	if v == 0 {
		return "clean"
	}
	return fmt.Sprintf("%d VUs", v)
}

func liveBest(samples []runner.Event, slaMs int) string {
	var best float64
	var bestVUs int
	for _, ev := range samples {
		if ev.Sample != nil && ev.Sample.P95Ms <= float64(slaMs) && ev.Sample.FailPct < 5 && ev.Sample.RPS > best {
			best, bestVUs = ev.Sample.RPS, ev.Sample.VUs
		}
	}
	if best == 0 {
		return "best so far: —"
	}
	return fmt.Sprintf("best so far: %.2f rps @ %d VUs (p95 <= %d ms)", best, bestVUs, slaMs)
}

func renderSamples(samples []sampleRow, slaMs, limit int) string {
	var b strings.Builder
	b.WriteString("  rep  VUs    RPS     med     p95     p99     fail\n")
	b.WriteString("  ─────────────────────────────────────────────────\n")
	if len(samples) == 0 {
		b.WriteString("  (waiting for the first step to finish…)\n")
		return b.String()
	}
	start := 0
	if len(samples) > limit {
		start = len(samples) - limit
	}
	lastCell := ""
	for _, row := range samples[start:] {
		ev := row.Event
		s := ev.Sample
		if s == nil {
			continue
		}
		if lastCell != "" && row.Cell != lastCell {
			b.WriteString("\n")
		}
		lastCell = row.Cell
		b.WriteString(fmt.Sprintf("  %-4d %-6d %-7.2f %-7.1f %-7.1f %-7.1f %.2f%%\n",
			ev.Rep, s.VUs, s.RPS, s.MedMs, s.P95Ms, s.P99Ms, s.FailPct))
	}
	return b.String()
}
