package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"litebenchy/internal/results"
	"litebenchy/internal/runner"
)

var bestStyle = lipgloss.NewStyle().Bold(true).Foreground(copper)

func renderSummary(rep results.Report) string {
	at, br := rep.Summary()
	passed := rep.PassedSLA()
	var maxRPS float64
	bestRep := 0
	bestRepRPS := -1.0
	for _, run := range rep.Runs {
		for _, s := range run.Samples {
			if s.RPS > maxRPS {
				maxRPS = s.RPS
			}
		}
		if run.PassedSLA(rep.SLAms) && run.AtSLARPS > bestRepRPS {
			bestRepRPS, bestRep = run.AtSLARPS, run.Rep
		}
	}
	var b strings.Builder
	b.WriteString(fmt.Sprintf("  cell      %s\n", rep.Cell))
	if rep.ElapsedSec > 0 {
		b.WriteString(fmt.Sprintf("  run time  %s\n", formatElapsed(time.Duration(rep.ElapsedSec*float64(time.Second)))))
	}
	if passed {
		b.WriteString(fmt.Sprintf("  at-SLA    %.2f rps   (p95 <= %d ms, median of %d reps)\n", at, rep.SLAms, len(rep.Runs)))
		b.WriteString(fmt.Sprintf("  break     %s\n", breakLabel(br)))
	} else {
		vus, rps, p95 := rep.Peak()
		b.WriteString(fmt.Sprintf("  at-SLA    —          (no step met p95 <= %d ms)\n", rep.SLAms))
		b.WriteString(fmt.Sprintf("  peak      %.2f rps @ %d VUs (p95 %.1f ms, over SLA)\n", rps, vus, p95))
		b.WriteString(fmt.Sprintf("  break     none       (lowest step %d VUs was over SLA)\n", rep.LowestVU()))
	}
	b.WriteString(fmt.Sprintf("  max RPS   %.2f\n\n", maxRPS))
	b.WriteString("    rep  at-SLA   break     best VUs  best RPS  p95@best\n")
	b.WriteString("  ─────────────────────────────────────────────────────────\n")
	for _, run := range rep.Runs {
		runPassed := run.PassedSLA(rep.SLAms)
		var bv int
		var brps, bp95 float64
		atText := fmt.Sprintf("%-8.2f", run.AtSLARPS)
		brText := breakLabel(run.BreakVUs)
		if runPassed {
			bv, brps, bp95, _ = results.BestStep(run.Samples, rep.SLAms)
		} else {
			bv, brps, bp95, _ = results.BestObserved(run.Samples)
			atText = "—       "
			brText = "none"
		}
		if run.Rep == bestRep {
			row := fmt.Sprintf("★ %-4d %-8s %-9s %-9d %-9.2f %.1f", run.Rep, atText, brText, bv, brps, bp95)
			b.WriteString(bestStyle.Render(row) + "\n")
		} else {
			b.WriteString(fmt.Sprintf("  %-4d %-8s %-9s %-9d %-9.2f %.1f\n",
				run.Rep, atText, brText, bv, brps, bp95))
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

// formatElapsed renders a duration compactly for the results screen.
func formatElapsed(d time.Duration) string {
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

// elapsedLabel renders " · 4m05s elapsed" for the running screen, or "" when
// the clock has not started.
func elapsedLabel(start, now time.Time) string {
	if start.IsZero() || now.IsZero() || now.Before(start) {
		return ""
	}
	return " · " + formatElapsed(now.Sub(start)) + " elapsed"
}

func liveBest(samples []runner.Event, slaMs int) string {
	var best float64
	var bestVUs int
	var peak, peakP95 float64
	var peakVUs int
	for _, ev := range samples {
		if ev.Sample == nil {
			continue
		}
		s := ev.Sample
		if s.RPS > peak {
			peak, peakVUs, peakP95 = s.RPS, s.VUs, s.P95Ms
		}
		if s.P95Ms <= float64(slaMs) && s.FailPct < 5 && s.RPS > best {
			best, bestVUs = s.RPS, s.VUs
		}
	}
	if best == 0 {
		if peak == 0 {
			return "best so far: —"
		}
		return fmt.Sprintf("best so far: %.2f rps @ %d VUs (over SLA, p95 %.0f ms)", peak, peakVUs, peakP95)
	}
	return fmt.Sprintf("best so far: %.2f rps @ %d VUs (p95 <= %d ms)", best, bestVUs, slaMs)
}

func renderSamples(samples []sampleRow, slaMs, limit int) string {
	var b strings.Builder
	b.WriteString("  rep  VUs/rate RPS     med     p95     p99     fail\n")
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
		vusText := fmt.Sprintf("%d", s.VUs)
		if s.Rate > 0 {
			vusText = fmt.Sprintf("%.0f/s", s.Rate)
		}
		b.WriteString(fmt.Sprintf("  %-4d %-8s %-7.0f %-7.1f %-7.1f %-7.1f %.2f%%\n",
			ev.Rep, vusText, s.RPS, s.MedMs, s.P95Ms, s.P99Ms, s.FailPct))
	}
	return b.String()
}
