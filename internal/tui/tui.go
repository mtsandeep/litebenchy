package tui

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"litebenchy/internal/config"
	"litebenchy/internal/report"
	"litebenchy/internal/results"
	"litebenchy/internal/runner"
)

type state int

const (
	stForm state = iota
	stRunning
	stDone
	stError
)

type runDoneMsg struct {
	path   string
	report results.Report
	err    error
}

type progressMsg struct{ ev runner.Event }

type tickMsg time.Time

func tickCmd() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func readNext(ch chan tea.Msg) tea.Cmd {
	return func() tea.Msg {
		msg, ok := <-ch
		if !ok {
			return nil
		}
		return msg
	}
}

type Model struct {
	cfg    config.Config
	inputs []textinput.Model
	focus  int
	state  state
	spin   spinner.Model
	path   string
	err    error

	events     chan tea.Msg
	samples    []runner.Event
	current    runner.Event
	stepIndex  int
	totalSteps int
	startTime  time.Time
	now        time.Time
	rep        results.Report
}

func New(cfg config.Config) Model {
	url := textinput.New()
	url.Placeholder = "https://go-mysql.example.com/ping"
	url.CharLimit = 300
	url.Width = 64

	cell := textinput.New()
	cell.Placeholder = "go:mysql"
	cell.CharLimit = 64
	cell.Width = 40

	sla := textinput.New()
	sla.SetValue(strconv.Itoa(cfg.SLAms))
	sla.CharLimit = 6
	sla.Width = 10

	think := textinput.New()
	think.SetValue(strconv.FormatFloat(cfg.Think, 'g', -1, 64))
	think.CharLimit = 8
	think.Width = 10

	vus := textinput.New()
	vus.SetValue(joinInts(cfg.VUs))
	vus.CharLimit = 64
	vus.Width = 40

	sampleLimit := textinput.New()
	sampleLimit.SetValue(strconv.Itoa(cfg.SampleLimit))
	sampleLimit.CharLimit = 10
	sampleLimit.Width = 12

	sp := spinner.New()
	sp.Spinner = spinner.Dot

	inputs := []textinput.Model{url, cell, sla, think, vus, sampleLimit}
	inputs[0].Focus()

	return Model{cfg: cfg, inputs: inputs, focus: 0, spin: sp, now: time.Now()}
}

func (m Model) Init() tea.Cmd { return textinput.Blink }

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			return m, tea.Quit
		}
		switch m.state {
		case stForm:
			switch msg.String() {
			case "tab", "down", "enter":
				if msg.String() == "enter" && m.focus == len(m.inputs)-1 {
					return m.start()
				}
				m.focus = (m.focus + 1) % len(m.inputs)
				m.applyFocus()
				return m, nil
			case "shift+tab", "up":
				m.focus = (m.focus - 1 + len(m.inputs)) % len(m.inputs)
				m.applyFocus()
				return m, nil
			}
			var cmd tea.Cmd
			m.inputs[m.focus], cmd = m.inputs[m.focus].Update(msg)
			return m, cmd
		case stDone, stError:
			if msg.String() == "enter" || msg.String() == "q" || msg.String() == "esc" {
				return m, tea.Quit
			}
			return m, nil
		}
		return m, nil

	case progressMsg:
		if msg.ev.Phase == "start" {
			m.current = msg.ev
		} else {
			m.samples = append(m.samples, msg.ev)
			m.stepIndex++
			m.current = msg.ev
		}
		return m, readNext(m.events)

	case tickMsg:
		if m.state == stRunning {
			m.now = time.Time(msg)
			return m, tickCmd()
		}
		return m, nil

	case spinner.TickMsg:
		if m.state == stRunning {
			var cmd tea.Cmd
			m.spin, cmd = m.spin.Update(msg)
			return m, cmd
		}
		return m, nil

	case runDoneMsg:
		m.rep = msg.report
		if msg.err != nil {
			m.err = msg.err
			m.state = stError
			return m, nil
		}
		m.path = msg.path
		m.state = stDone
		return m, nil
	}
	return m, nil
}

func (m Model) View() string {
	switch m.state {
	case stRunning:
		return m.viewRunning()
	case stDone:
		return m.viewDone()
	case stError:
		return m.viewError()
	}

	labels := []string{"Target URL", "Run label", "SLA p95 (ms)", "Think (s)", "VU steps", "Sample cap (KB)"}
	var b strings.Builder
	b.WriteString("\n  litebenchy — one cell, through the proxy\n\n")
	for i, in := range m.inputs {
		marker := "  "
		if i == m.focus {
			marker = "▸ "
		}
		b.WriteString(fmt.Sprintf("  %s%-16s %s\n", marker, labels[i], in.View()))
	}
	b.WriteString("\n  tab/↓ next · shift+tab/↑ prev · enter run · ctrl+c quit\n")
	return b.String()
}

func (m Model) viewRunning() string {
	elapsed := m.now.Sub(m.startTime).Round(time.Second)

	var b strings.Builder
	b.WriteString("\n  ")
	b.WriteString(m.spin.View())
	b.WriteString(" litebenchy — ")
	b.WriteString(m.cfg.Cell)
	b.WriteString("\n\n")

	cur := ""
	if m.current.VUs > 0 {
		phase := "running"
		if m.current.Phase == "start" {
			phase = "running"
		}
		cur = fmt.Sprintf("%s %d VUs · rep %d/%d", phase, m.current.VUs, m.current.Rep, m.current.Reps)
	}
	b.WriteString(fmt.Sprintf("  %-34s steps %d/%d · elapsed %s\n\n", cur, m.stepIndex, m.totalSteps, elapsed))
	b.WriteString(renderSamples(m.samples, m.cfg.SLAms, 14))
	b.WriteString("\n  ")
	b.WriteString(liveBest(m.samples, m.cfg.SLAms))
	b.WriteString("\n  ctrl+c to abort\n")
	return b.String()
}

func (m Model) viewDone() string {
	var b strings.Builder
	b.WriteString("\n  ✅ done\n\n")
	b.WriteString(renderSummary(m.rep))
	if m.path != "" {
		b.WriteString("\n  report: " + m.path + "\n")
	}
	b.WriteString(fmt.Sprintf("\n  real-world: single-endpoint ceiling at %gs think time, not a user count.\n", m.rep.ThinkSec))
	if estUsers, estLat, estVus := m.rep.EstimateUsers(m.rep.RealThinkSec); estUsers > 0 {
		b.WriteString(fmt.Sprintf("  ≈ %d concurrent users at %gs think (service ~%.0fms), vs %d VUs tested.\n", estUsers, m.rep.RealThinkSec, estLat, estVus))
		b.WriteString("  users ≈ RPS × (real think + latency); only if real traffic hits the same endpoint/latency.\n")
	}
	b.WriteString("\n  Enter/q to quit\n")
	return b.String()
}

func (m Model) viewError() string {
	var b strings.Builder
	b.WriteString("\n  ❌ failed: " + m.err.Error() + "\n\n")
	if len(m.rep.Runs) > 0 {
		b.WriteString(renderSummary(m.rep))
		b.WriteString("\n")
	}
	b.WriteString("  Enter/q to quit\n")
	return b.String()
}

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

var bestStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#e0602f"))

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

func renderSamples(samples []runner.Event, slaMs, limit int) string {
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
	for _, ev := range samples[start:] {
		s := ev.Sample
		if s == nil {
			continue
		}
		b.WriteString(fmt.Sprintf("  %-4d %-6d %-7.2f %-7.1f %-7.1f %-7.1f %.2f%%\n",
			ev.Rep, s.VUs, s.RPS, s.MedMs, s.P95Ms, s.P99Ms, s.FailPct))
	}
	return b.String()
}

func (m Model) start() (tea.Model, tea.Cmd) {
	cfg := m.cfg
	cfg.TargetURL = strings.TrimSpace(m.inputs[0].Value())
	cfg.Cell = strings.TrimSpace(m.inputs[1].Value())
	if cfg.TargetURL == "" {
		m.err = fmt.Errorf("target URL is required")
		m.state = stError
		return m, nil
	}
	if cfg.Cell == "" {
		cfg.Cell = "target"
	}
	if v, err := strconv.Atoi(strings.TrimSpace(m.inputs[2].Value())); err == nil && v > 0 {
		cfg.SLAms = v
	}
	if th, err := strconv.ParseFloat(strings.TrimSpace(m.inputs[3].Value()), 64); err == nil && th >= 0 {
		cfg.Think = th
	}
	if vus, err := parseVUs(m.inputs[4].Value()); err == nil && len(vus) > 0 {
		cfg.VUs = vus
	}
	if lim, err := strconv.Atoi(strings.TrimSpace(m.inputs[5].Value())); err == nil && lim >= 0 {
		cfg.SampleLimit = lim
	}
	m.cfg = cfg
	m.state = stRunning
	m.startTime = time.Now()
	m.now = time.Now()
	m.totalSteps = len(cfg.VUs) * cfg.Reps
	m.events = make(chan tea.Msg, 64)

	go func(ch chan tea.Msg) {
		defer close(ch)
		rep, err := runner.RunWithProgress(context.Background(), cfg, func(ev runner.Event) {
			ch <- progressMsg{ev: ev}
		})
		if err != nil {
			ch <- runDoneMsg{report: rep, err: err}
			return
		}
		path, err := report.Write(cfg.OutDir, rep)
		ch <- runDoneMsg{path: path, report: rep, err: err}
	}(m.events)

	return m, tea.Batch(m.spin.Tick, tickCmd(), readNext(m.events))
}

func (m *Model) applyFocus() {
	for i := range m.inputs {
		if i == m.focus {
			m.inputs[i].Focus()
		} else {
			m.inputs[i].Blur()
		}
	}
}

func parseVUs(s string) ([]int, error) {
	parts := strings.Split(s, ",")
	out := make([]int, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		v, err := strconv.Atoi(p)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

func joinInts(xs []int) string {
	parts := make([]string, len(xs))
	for i, x := range xs {
		parts[i] = strconv.Itoa(x)
	}
	return strings.Join(parts, ",")
}
