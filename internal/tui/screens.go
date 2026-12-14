package tui

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"litebenchy/internal/creds"
	"litebenchy/internal/exec"
	"litebenchy/internal/results"
)

const liveSampleLimit = 9

func (m Model) viewScreen(width int) string {
	switch m.screen {
	case scrWelcome:
		return m.viewWelcome(width)
	case scrURL:
		return m.viewURL(width)
	case scrSavedTargets:
		return m.viewSavedTargets(width)
	case scrSaveTarget:
		return m.viewSaveTarget(width)
	case scrQueue:
		return m.viewQueue(width)
	case scrConnect:
		return m.viewConnect(width)
	case scrConnectMode:
		return m.viewConnectMode(width)
	case scrToken:
		return m.viewToken(width)
	case scrFresh:
		return m.viewFresh(width)
	case scrPairing:
		return m.viewPairing(width)
	case scrWhat:
		return m.viewWhat(width)
	case scrRunMode:
		return m.viewRunMode(width)
	case scrRemember:
		return m.viewRemember(width)
	case scrProjects:
		return m.viewProjects(width)
	case scrProjectPath:
		return m.viewProjectPath(width)
	case scrSuite:
		return m.viewSuite(width)
	case scrDBLayout:
		return m.viewDBLayout(width)
	case scrCustomSuite:
		return m.viewCustomSuite(width)
	case scrProfile:
		return m.viewProfile(width)
	case scrCustomProfile:
		return m.viewCustomProfile(width)
	case scrReview:
		return m.viewReview(width)
	case scrRunning:
		return m.viewRunning(width)
	case scrResults:
		return m.viewResults(width)
	}
	return ""
}

func (m Model) viewWelcome(width int) string {
	body := renderChoices(m.choices, m.cursor, width)
	return renderCard("What do you want to benchmark?",
		"Pick where the target lives. Nothing is deployed until you confirm the plan.",
		body, width)
}

func (m Model) viewSavedTargets(width int) string {
	body := renderChoices(m.choices, m.cursor, width)
	if m.note != "" {
		body += "\n\n" + goodStyle.Render("✓ "+m.note)
	}
	if m.err != "" {
		body += "\n\n" + badStyle.Render("✕ "+m.err)
	}
	return renderCard("URL targets",
		"Pick a saved target or start a new one.",
		body, width)
}

func (m Model) viewSaveTarget(width int) string {
	body := m.formBody(width)
	body += "\n\n" + dimStyle.Render("Auth values include headers, cookies, basic auth, and the pre-auth body.") + "\n" +
		dimStyle.Render("Stored under your user config directory with user-only permissions.")
	return renderCard("Save target",
		"Reuse this URL and its advanced settings next time.",
		body, width)
}

func (m Model) viewURL(width int) string {
	body := m.formBody(width)
	body += "\n\n" + dimStyle.Render("A GET is sent by default. Select Advanced request options for method, body, and auth.") + "\n" +
		dimStyle.Render("No app yet? Use LiteBin to deploy the benchmark fixtures, or run one fixture with Docker.")
	return renderCard("Benchmark a URL",
		"Measure a deployed app through its real proxy, TLS, and CDN.",
		body, width)
}

func (m Model) viewQueue(width int) string {
	body := renderTargets(m.targets, width)
	if len(m.targets) > 0 {
		body += "\n\n"
	}
	body += renderChoices(m.choices, m.cursor, width)
	if m.note != "" {
		body += "\n\n" + goodStyle.Render("✓ "+m.note)
	}
	if m.err != "" {
		body += "\n\n" + badStyle.Render("✕ "+m.err)
	}
	return renderCard("Run queue",
		"Targets run one after another. Press d to remove the last one.",
		body, width)
}

func (m Model) viewConnect(width int) string {
	body := m.formBody(width)
	if m.busy {
		body += "\n\n" + accentStyle.Render(m.spin.View()+" validating server…")
	}
	return renderCard("Connect to LiteBin",
		"Enter the server URL, then choose pairing or a token on the next step.",
		body, width)
}

func (m Model) viewConnectMode(width int) string {
	body := labelStyle.Render("SERVER") + "  " + wordmarkStyle.Render(fit(m.server, width-12)) + "\n\n" +
		renderChoices(m.choices, m.cursor, width)
	if m.busy {
		body += "\n\n" + accentStyle.Render(m.spin.View()+" validating saved token…")
	} else if m.err != "" {
		body += "\n\n" + badStyle.Render("✕ "+m.err)
	}
	return renderCard("How do you want to connect?",
		"Reuse a saved token, pair this machine, or paste a token.",
		body, width)
}

func (m Model) viewRemember(width int) string {
	var b strings.Builder
	b.WriteString(labelStyle.Render("SERVER") + "  " + wordmarkStyle.Render(fit(m.server, width-12)) + "\n")
	b.WriteString(labelStyle.Render("SCOPE") + "  " + wordmarkStyle.Render(m.who.ScopeValue()) + "\n\n")
	b.WriteString(renderChoices(m.choices, m.cursor, width))
	if path, err := creds.Path(); err == nil {
		b.WriteString("\n\n" + dimStyle.Render("Stored at "+path))
	}
	if m.err != "" {
		b.WriteString("\n\n" + badStyle.Render("✕ "+m.err))
	}
	return renderCard("Save this token?",
		"Saving avoids the browser approval next time; Esc skips it.",
		b.String(), width)
}

func (m Model) viewToken(width int) string {
	body := labelStyle.Render("SERVER") + "  " + wordmarkStyle.Render(fit(m.server, width-12)) + "\n\n" +
		m.formBody(width) + "\n\n" +
		dimStyle.Render("Create tokens in the dashboard under Settings > Access Tokens.")
	return renderCard("Paste an admin token",
		"The suite needs admin scope to delete projects and volumes.",
		body, width)
}

func (m Model) viewPairing(width int) string {
	if m.busy {
		return renderCard("Approve this machine",
			"Token received. Validating server and scope…",
			accentStyle.Render(m.spin.View()+" validating…"), width)
	}

	var b strings.Builder
	b.WriteString(labelStyle.Render("SERVER") + "\n")
	b.WriteString(wordmarkStyle.Render(fit(m.pairingServer, width-8)) + "\n\n")
	if m.pairingStart.UserCode == "" {
		if m.pairing {
			b.WriteString(accentStyle.Render(m.spin.View() + " " + m.pairingStatus))
		} else {
			b.WriteString(dimStyle.Render("pairing did not start"))
		}
	} else {
		url := m.pairingStart.ApprovalURL(m.pairingServer)
		b.WriteString(labelStyle.Render("CODE") + "  " + accentStyle.Bold(true).Render(m.pairingStart.UserCode) + "\n\n")
		b.WriteString(labelStyle.Render("OPEN") + "\n")
		b.WriteString(accentStyle.Bold(true).Render(url) + "\n\n")
		b.WriteString(dimStyle.Render("Press enter to open the page again.") + "\n\n")
		if m.pairing {
			b.WriteString(accentStyle.Render(m.spin.View() + " " + m.pairingStatus))
		}
	}
	b.WriteString("\n\n" + mutedStyle.Render("Sign in, choose the admin scope, and approve this client. The token arrives automatically."))
	if m.err != "" {
		b.WriteString("\n\n" + badStyle.Render("✕ "+m.err) + "\n" + dimStyle.Render("Esc to go back and try again."))
	}
	return renderCard("Approve this machine",
		"Open the link in your browser; this screen polls until you approve.",
		b.String(), width)
}

func (m Model) viewFresh(width int) string {
	cmd := `curl -fsSL https://l8b.in | sudo bash -s master --auto-domain --create-admin`
	body := "1. SSH into the VPS.\n" +
		"2. Run the non-interactive master install:\n\n" +
		codeBlock(cmd, width-8) + "\n\n" +
		"3. Save the generated admin password the installer prints once.\n" +
		"4. Paste the server URL below and press enter.\n" +
		"5. Choose Pair this machine, then approve with admin scope in the browser.\n\n" +
		dimStyle.Render("Real domain? Use --domain your.domain instead of --auto-domain.") + "\n" +
		dimStyle.Render("If --create-admin was skipped (no terminal), open the printed setup link first to create the admin, then pair here.") +
		"\n\n" + m.formBody(width)
	if m.busy {
		body += "\n\n" + accentStyle.Render(m.spin.View()+" working…")
	}
	return renderCard("New VPS fast lane",
		"Install LiteBin and benchmark.",
		body, width)
}

func (m Model) viewWhat(width int) string {
	body := renderChoices(m.choices, m.cursor, width)
	if m.who.Scope != nil {
		kind := "good"
		if !m.who.HasAdmin() {
			kind = "warn"
		}
		body += "\n\n" + badge(kind, "token scope "+m.who.ScopeValue()) +
			"  " + dimStyle.Render("the suite needs admin to delete projects and volumes; existing projects do not")
	}
	if m.err != "" {
		body += "\n\n" + badStyle.Render("✕ "+m.err)
	}
	return renderCard("What do you want to run on LiteBin?",
		"Run the fixture suite, or benchmark projects already on the server.",
		body, width)
}

func (m Model) viewRunMode(width int) string {
	body := renderChoices(m.choices, m.cursor, width)
	if m.who.Scope != nil {
		kind := "good"
		if !m.who.HasAdmin() {
			kind = "warn"
		}
		body += "\n\n" + badge(kind, "token scope "+m.who.ScopeValue()) +
			"  " + dimStyle.Render("the quick run needs admin to deploy and delete the fixture")
	}
	if m.err != "" {
		body += "\n\n" + badStyle.Render("✕ "+m.err)
	}
	return renderCard("Benchmark mode",
		"A quick score from here, or a full test from a server near the target.",
		body, width)
}

func (m Model) viewProjects(width int) string {
	var body strings.Builder
	if m.busy && len(m.projects) == 0 {
		body.WriteString(accentStyle.Render(m.spin.View() + " loading projects…"))
	} else {
		body.WriteString(renderChoices(m.choices, m.cursor, width))
		if n := m.selectedCount(); n > 0 {
			body.WriteString("\n\n" + badge("good", fmt.Sprintf("%d selected", n)))
		}
	}
	if m.err != "" {
		body.WriteString("\n\n" + badStyle.Render("✕ "+m.err))
	}
	return renderCard("Existing projects",
		"Space toggles a project; Enter continues to the test path and load profile.",
		body.String(), width)
}

func (m Model) viewProjectPath(width int) string {
	return renderCard("Test path",
		"Every selected project is probed at this path with this method.",
		m.formBody(width), width)
}

func (m Model) viewSuite(width int) string {
	return renderCard("Which suite?",
		"One cell at a time. Database cells get a fresh project and volume.",
		renderChoices(m.choices, m.cursor, width), width)
}

func (m Model) viewDBLayout(width int) string {
	body := labelStyle.Render("SUITE") + "  " + wordmarkStyle.Render(m.suiteLabel) + "\n\n" +
		renderChoices(m.choices, m.cursor, width)
	if m.err != "" {
		body += "\n\n" + badStyle.Render("✕ "+m.err)
	}
	return renderCard("Read/write layout",
		"Combined per database is the default. Pick separate cells only when you want each workload isolated.",
		body, width)
}

func (m Model) viewCustomSuite(width int) string {
	items := m.customItems()
	var b strings.Builder
	last := ""
	idx := 0
	for _, it := range items {
		if it.group != last {
			if last != "" {
				b.WriteString("\n")
			}
			b.WriteString(labelStyle.Render(it.group) + "\n")
			last = it.group
		}
		focused := idx == m.cursor
		b.WriteString(renderCheckRow(it.label, m.customSelected(it), focused, width))
		b.WriteString("\n")
		idx++
	}
	deployments, runs := m.customCounts()
	b.WriteString("\n" + labelStyle.Render("SUMMARY") + "  " +
		badge("info", fmt.Sprintf("%d deployments · %d runs", deployments, runs)))
	if m.err != "" {
		b.WriteString("\n\n" + badStyle.Render("✕ "+m.err))
	}
	return renderCard("Custom matrix",
		"Space toggles each row; a selects all; enter builds the plan.",
		b.String(), width)
}

func renderCheckRow(label string, on, focused bool, width int) string {
	inner := width - 6
	if inner < 10 {
		inner = 10
	}
	marker := "  "
	if focused {
		marker = "▸ "
	}
	box := "[ ]"
	if on {
		box = "[x]"
	}
	ls := wordmarkStyle
	if focused {
		ls = accentStyle.Bold(true)
		box = accentStyle.Bold(true).Render(box)
	} else {
		box = mutedStyle.Render(box)
	}
	return rowStyle.Width(inner).Render(marker + box + " " + ls.Render(label))
}

func (m Model) viewProfile(width int) string {
	return renderCard("Load profile",
		"Choose the VU sweep and duration used for every cell.",
		renderChoices(m.choices, m.cursor, width), width)
}

func (m Model) viewCustomProfile(width int) string {
	return renderCard("Custom profile",
		"These values apply to every cell in the plan.",
		m.formBody(width), width)
}

func (m Model) viewReview(width int) string {
	if m.plan.Mode == exec.ModeQuick {
		return m.viewQuickReview(width)
	}
	plan := m.plan
	left := strings.Builder{}
	left.WriteString(labelStyle.Render("TARGET") + "\n")
	if plan.Mode == exec.ModeURL && len(plan.Targets) > 0 {
		left.WriteString(wordmarkStyle.Render("URL") + "  " + fit(plan.Targets[0].URL, width-12) + "\n")
		left.WriteString(mutedStyle.Render(fit(plan.Targets[0].Label, width-12)) + "\n")
	} else if plan.Mode == exec.ModeURL {
		left.WriteString(dimStyle.Render("no targets queued") + "\n")
	} else {
		left.WriteString(wordmarkStyle.Render("LiteBin") + "  " + fit(m.server, width-12) + "\n")
		left.WriteString(mutedStyle.Render(m.suiteLabel) + "\n")
	}
	left.WriteString("\n" + labelStyle.Render("CELLS") + "\n")
	if plan.Mode == exec.ModeURL {
		left.WriteString(wordmarkStyle.Render(fmt.Sprintf("%d", len(plan.Targets))) + " targets · one at a time\n")
		for i, t := range plan.Targets {
			if i >= 4 {
				left.WriteString("  " + dimStyle.Render("…") + "\n")
				break
			}
			left.WriteString("  " + mutedStyle.Render(fmt.Sprintf("%02d", i+1)) + "  " +
				wordmarkStyle.Render(fit(t.Label, 18)) + "  " + dimStyle.Render(t.Method) + "\n")
		}
	} else {
		runs := 0
		for _, c := range plan.Cells {
			runs += c.Runs()
		}
		if runs != len(plan.Cells) {
			left.WriteString(wordmarkStyle.Render(fmt.Sprintf("%d", len(plan.Cells))) +
				fmt.Sprintf(" deployments · %d runs · one at a time\n", runs))
		} else {
			left.WriteString(wordmarkStyle.Render(fmt.Sprintf("%d", len(plan.Cells))) + " cells · one at a time\n")
		}
	}
	left.WriteString("\n" + labelStyle.Render("PROFILE") + "\n")
	left.WriteString(wordmarkStyle.Render(plan.Profile.Name) + "  " +
		mutedStyle.Render(fmt.Sprintf("%s · %s · %d rep(s)", ints(plan.Profile.VUs), plan.Profile.Duration, plan.Profile.Reps)) + "\n")

	right := strings.Builder{}
	right.WriteString(labelStyle.Render("CLEANUP") + "\n")
	if plan.Cleanup {
		right.WriteString(goodStyle.Render("delete project + volumes after each cell") + "\n")
	} else {
		right.WriteString(dimStyle.Render("no cleanup") + "\n")
	}
	right.WriteString("\n" + labelStyle.Render("TOKEN") + "\n")
	if m.who.Scope != nil {
		right.WriteString(badge("good", m.who.ScopeValue()) + "\n")
	} else {
		right.WriteString(dimStyle.Render("—") + "\n")
	}
	right.WriteString("\n" + labelStyle.Render("LOAD GENERATOR") + "\n")
	right.WriteString(wordmarkStyle.Render("this machine") + "\n")
	right.WriteString("\n" + labelStyle.Render("OUTPUT") + "\n")
	right.WriteString(mutedStyle.Render(plan.OutDir) + "\n")

	cols := joinColumns(left.String(), right.String(), 4)
	body := cols
	if plan.Mode == exec.ModeSuite {
		runs := 0
		for _, c := range plan.Cells {
			runs += c.Runs()
		}
		if runs > 20 {
			body += "\n\n" + badge("warn", "long run - one deployment at a time")
		}
	}
	if strings.Contains(m.meta.Domain, "sslip.io") {
		body += "\n" + badge("warn", "sslip tryout — TLS may fail; use a real domain for reliable HTTPS")
	}
	if m.err != "" {
		body += "\n\n" + badStyle.Render("✕ "+m.err)
	}
	return renderCard("Review plan",
		"Nothing has run yet. Enter to start; Esc to go back.",
		body, width)
}

func (m Model) viewQuickReview(width int) string {
	plan := m.plan
	q := plan.Quick
	left := strings.Builder{}
	left.WriteString(labelStyle.Render("TARGET") + "\n")
	left.WriteString(wordmarkStyle.Render("LiteBin") + "  " + fit(m.server, width-12) + "\n")
	left.WriteString("\n" + labelStyle.Render("PLAN") + "\n")
	if q != nil {
		first := q.Auto.Start
		if first < 1 {
			first = 1
		}
		mins := float64(q.Auto.BudgetSec) / 60
		if mins <= 0 {
			mins = 10
		}
		if q.Uncapped {
			left.WriteString(fmt.Sprintf("heavy · ramp %d, %d, %d… rps\n", q.RateStart, q.RateStart*2, q.RateStart*4))
			left.WriteString("light · DB read · DB write ramp until break\n")
			left.WriteString(fmt.Sprintf("break or %g min cap\n", mins))
		} else {
			left.WriteString(fmt.Sprintf("heavy · auto VUs %d, %d, %d…\n", first, first*2, first*4))
			left.WriteString("light · DB read · DB write ramp 10 → 50 rps\n")
			left.WriteString(fmt.Sprintf("break or %g min cap\n", mins))
		}
	}
	left.WriteString("\n" + labelStyle.Render("PROFILE") + "\n")
	left.WriteString(wordmarkStyle.Render("Auto") + "\n")
	if q != nil && q.Uncapped {
		left.WriteString(dimStyle.Render("marks runner-limited if k6 saturates first") + "\n")
	}

	right := strings.Builder{}
	right.WriteString(labelStyle.Render("CLEANUP") + "\n")
	if plan.Cleanup {
		right.WriteString(goodStyle.Render("delete project + volume after the run") + "\n")
	} else {
		right.WriteString(dimStyle.Render("no cleanup") + "\n")
	}
	right.WriteString("\n" + labelStyle.Render("TOKEN") + "\n")
	if m.who.Scope != nil {
		right.WriteString(badge("good", m.who.ScopeValue()) + "\n")
	} else {
		right.WriteString(dimStyle.Render("—") + "\n")
	}
	right.WriteString("\n" + labelStyle.Render("LOAD GENERATOR") + "\n")
	right.WriteString(wordmarkStyle.Render("this machine") + "\n")
	if q != nil && q.Uncapped {
		right.WriteString(dimStyle.Render("run it near the target for full capacity") + "\n")
	}
	right.WriteString("\n" + labelStyle.Render("OUTPUT") + "\n")
	right.WriteString(mutedStyle.Render(plan.OutDir) + "\n")

	body := joinColumns(left.String(), right.String(), 4)
	if strings.Contains(m.meta.Domain, "sslip.io") {
		body += "\n" + badge("warn", "sslip tryout — TLS may fail; use a real domain for reliable HTTPS")
	}
	if m.err != "" {
		body += "\n\n" + badStyle.Render("✕ "+m.err)
	}
	return renderCard("Review plan",
		"Nothing has run yet. Enter to start; Esc to go back.",
		body, width)
}

func (m Model) viewRunning(width int) string {
	total := m.totalCells()
	idx := m.current.Index
	if idx == 0 {
		idx = 1
	}
	cell := m.current.Cell
	if cell == "" {
		cell = "starting plan"
	}
	stage := m.current.Stage
	if stage == "" {
		stage = "starting"
	}

	body := fmt.Sprintf("%s%s  %s\n", accentStyle.Bold(true).Render(fmt.Sprintf("cell %d / %d", idx, total)),
		dimStyle.Render(elapsedLabel(m.startTime, m.now)), wordmarkStyle.Render(cell))
	body += dimStyle.Render(stageLine(stage)) + "\n"

	if m.current.Sample != nil {
		s := m.current.Sample
		body += fmt.Sprintf("\n\n%s  %s   %s  %s\n",
			labelStyle.Render("rps"), wordmarkStyle.Render(fmt.Sprintf("%.0f", s.RPS)),
			labelStyle.Render("p95"), wordmarkStyle.Render(fmt.Sprintf("%.1fms", s.P95Ms)))
		if s.Rate > 0 {
			body += fmt.Sprintf("%s  %s   %s  %s\n",
				labelStyle.Render("fail"), wordmarkStyle.Render(fmt.Sprintf("%.2f%%", s.FailPct)),
				labelStyle.Render("rate"), wordmarkStyle.Render(fmt.Sprintf("%.0f/s", s.Rate)))
		} else {
			body += fmt.Sprintf("%s  %s   %s  %s\n",
				labelStyle.Render("fail"), wordmarkStyle.Render(fmt.Sprintf("%.2f%%", s.FailPct)),
				labelStyle.Render("vus"), wordmarkStyle.Render(fmt.Sprintf("%d", s.VUs)))
		}
	}
	if m.current.Message != "" {
		body += "\n" + mutedStyle.Render(m.current.Message)
	}
	if m.err != "" {
		body += "\n\n" + badStyle.Render("✕ "+m.err)
	}
	body += "\n\n" + dimStyle.Render("recent steps") + "\n" + dimStyle.Render(strings.Repeat("─", min(width-8, 62))) + "\n"
	if len(m.samples) == 0 {
		body += dimStyle.Render("waiting for the first finished VU step…")
	} else {
		body += renderSamples(m.samples, m.plan.Profile.SLAms, liveSampleLimit)
	}
	body += "\n\n" + accentStyle.Render(m.spin.View()+" running")
	return renderCard("Plan running", "The controller deploys, warms, measures, reports, and cleans up.", body, width)
}

func (m Model) viewQuickResults(width int) string {
	var body strings.Builder
	if m.runErr != nil {
		if errors.Is(m.runErr, context.Canceled) {
			body.WriteString(warnStyle.Render("! run cancelled — showing partial results") + "\n\n")
		} else {
			body.WriteString(badStyle.Render("✕ "+m.runErr.Error()) + "\n\n")
		}
	}
	if m.totalElapsed > 0 {
		body.WriteString(labelStyle.Render("TOTAL ELAPSED") + "  " + wordmarkStyle.Render(formatElapsed(m.totalElapsed)) + "\n\n")
	}
	if sc := m.quickScore(); sc != nil {
		body.WriteString(quickScoreBlock(*sc) + "\n\n")
	} else {
		body.WriteString(dimStyle.Render("no score was produced") + "\n\n")
	}
	if m.combinedPath != "" {
		body.WriteString(labelStyle.Render("QUICK REPORT") + "\n")
		body.WriteString(wordmarkStyle.Render(wrapPath(m.combinedPath, max(20, width-10))) + "\n")
		body.WriteString(dimStyle.Render("Enter/o or c opens it.") + "\n")
	} else {
		body.WriteString(dimStyle.Render("no quick report") + "\n")
	}
	if m.err != "" {
		body.WriteString("\n" + badStyle.Render("✕ "+m.err))
	}
	body.WriteString("\n\n" + mutedStyle.Render("n starts a new plan; q quits."))
	return renderCard("Results", "One score, one report.", body.String(), width)
}

func (m Model) viewResults(width int) string {
	if m.plan.Mode == exec.ModeQuick {
		return m.viewQuickResults(width)
	}
	var body strings.Builder
	if m.runErr != nil {
		if errors.Is(m.runErr, context.Canceled) {
			body.WriteString(warnStyle.Render("! run cancelled — showing partial results") + "\n\n")
		} else {
			body.WriteString(badStyle.Render("✕ "+m.runErr.Error()) + "\n\n")
		}
	}
	if m.totalElapsed > 0 {
		body.WriteString(labelStyle.Render("TOTAL ELAPSED") + "  " + wordmarkStyle.Render(formatElapsed(m.totalElapsed)) + "\n\n")
	}
	if len(m.results) == 0 {
		body.WriteString(dimStyle.Render("no cells completed"))
		body.WriteString("\n\n" + mutedStyle.Render("n starts a new plan."))
		return renderCard("Results", "No reports were written.", body.String(), width)
	}

	cursor := m.resultCursor
	if cursor < 0 {
		cursor = 0
	}
	if cursor >= len(m.results) {
		cursor = len(m.results) - 1
	}

	body.WriteString(labelStyle.Render(fmt.Sprintf("  %-28s %-10s %-9s %-8s %s", "CELL", "AT-SLA", "BREAK", "ELAPSED", "REPORT")) + "\n")
	body.WriteString(dimStyle.Render(strings.Repeat("─", min(width-8, 82))) + "\n")
	hasDips := false
	for i, r := range m.results {
		marker := "  "
		cellStyle := wordmarkStyle
		if i == cursor {
			marker = "▸ "
			cellStyle = accentStyle.Bold(true)
		}
		if r.Aborted {
			body.WriteString(marker + cellStyle.Render(fmt.Sprintf("%-28s", fit(r.Cell, 28))) + " " +
				warnStyle.Render("cancelled — did not run") + "\n")
			continue
		}
		if r.Err != nil {
			body.WriteString(marker + cellStyle.Render(fmt.Sprintf("%-28s", fit(r.Cell, 28))) + " " +
				badStyle.Render("failed: "+fit(r.Err.Error(), 34)) + "\n")
			continue
		}
		if r.Gate {
			status := goodStyle.Render("PASS")
			if !r.Pass {
				status = badStyle.Render("FAIL")
			}
			body.WriteString(marker + cellStyle.Render(fmt.Sprintf("%-28s", fit(r.Cell, 28))) + " " +
				fmt.Sprintf("%-10s ", status) +
				fmt.Sprintf("%-9s ", fmt.Sprintf("%.0f/%.0f", r.Rate, r.AchievedRPS)) +
				fmt.Sprintf("%-8s ", formatElapsed(r.Elapsed)) + fit(filepath.Base(r.ReportPath), 32) + "\n")
			continue
		}
		at, br := r.Report.Summary()
		atText := fmt.Sprintf("%.2f", at)
		brText := breakLabel(br)
		overSLA := !r.Report.PassedSLA()
		if overSLA {
			atText = "—"
			brText = "none"
		}
		if len(r.Report.DipVUs()) > 0 {
			brText += "*"
			hasDips = true
		}
		brCol := fmt.Sprintf("%-9s", brText)
		if overSLA {
			brCol = warnStyle.Render(brCol)
		}
		body.WriteString(marker + cellStyle.Render(fmt.Sprintf("%-28s", fit(r.Cell, 28))) + " " +
			fmt.Sprintf("%-10s ", atText) + brCol + " " +
			fmt.Sprintf("%-8s ", formatElapsed(r.Elapsed)) +
			fit(filepath.Base(r.ReportPath), 32) + "\n")
	}
	if hasDips {
		body.WriteString("\n" + dimStyle.Render("* transient dip at a lower VU step; a higher step passed") + "\n")
	}
	overSLA := false
	for _, r := range m.results {
		if r.Err == nil && !r.Report.PassedSLA() {
			overSLA = true
			break
		}
	}
	if overSLA {
		body.WriteString("\n" + dimStyle.Render("— no step met the SLA; select the row for its peak observed step.") + "\n")
	}
	if m.combinedPath != "" {
		body.WriteString("\n" + labelStyle.Render("COMBINED REPORT") + "\n")
		body.WriteString(wordmarkStyle.Render(wrapPath(m.combinedPath, max(20, width-10))) + "\n")
		body.WriteString(dimStyle.Render("c opens the comparison page.") + "\n")
	}

	r := m.results[cursor]
	body.WriteString("\n" + labelStyle.Render("SELECTED REPORT") + "\n")
	if r.Aborted {
		body.WriteString(warnStyle.Render("✕ cancelled before it ran — no report was written"))
	} else if r.Err != nil {
		body.WriteString(badStyle.Render("✕ no report: " + r.Err.Error()))
	} else if r.ReportPath == "" {
		body.WriteString(dimStyle.Render("no report written"))
	} else {
		body.WriteString(wordmarkStyle.Render(wrapPath(r.ReportPath, max(20, width-10))) + "\n")
		body.WriteString(dimStyle.Render("Enter or o opens it in your default browser."))
		if r.Elapsed > 0 {
			body.WriteString("\n" + dimStyle.Render("elapsed "+formatElapsed(r.Elapsed)+" · warm-up + measured run"))
		}
		if !r.Report.PassedSLA() {
			vus, rps, p95 := r.Report.Peak()
			body.WriteString("\n\n" + warnStyle.Render(fmt.Sprintf("! no step met the %d ms SLA — peak %.2f rps @ %d VUs (p95 %.1f ms)", r.Report.SLAms, rps, vus, p95)) + "\n" +
				dimStyle.Render("Treat it as an upper bound, not usable capacity."))
		}
		if dips := r.Report.DipVUs(); len(dips) > 0 {
			body.WriteString("\n\n" + warnStyle.Render(fmt.Sprintf("! transient dip at %s VUs — a higher VU step passed, so it did not set the break point", ints(dips))) + "\n" +
				dimStyle.Render("Re-run the cell or inspect the report to confirm the dip was transient."))
		}
	}
	if m.err != "" {
		body.WriteString("\n\n" + badStyle.Render("✕ "+m.err))
	}
	body.WriteString("\n\n" + mutedStyle.Render("n starts a new plan; q quits."))
	return renderCard("Results", "Select a row and open its HTML report.", body.String(), width)
}

func (m Model) quickScore() *results.Score {
	for _, r := range m.results {
		if r.Score != nil {
			return r.Score
		}
	}
	return nil
}

func quickScoreBlock(s results.Score) string {
	mode := "local"
	if s.Uncapped {
		mode = "uncapped"
	}
	verdict := goodStyle.Render("qualified")
	switch {
	case s.RunnerLimited:
		verdict = warnStyle.Render("runner-limited")
	case !s.Qualified:
		verdict = warnStyle.Render("unqualified")
	}
	var b strings.Builder
	b.WriteString(labelStyle.Render("LITEBENCHY SCORE") + "  " +
		accentStyle.Bold(true).Render(fmt.Sprintf("%d", s.Value)) + "  " + verdict + "\n")
	b.WriteString(dimStyle.Render(fmt.Sprintf("%-9s %s", "mode", mode)) + "\n")
	b.WriteString(dimStyle.Render(fmt.Sprintf("%-9s %.1f rps", "heavy", s.HeavyRPS)) + "\n")
	for _, g := range s.Gates {
		v := goodStyle.Render("PASS")
		switch {
		case g.RunnerLimited:
			v = warnStyle.Render("LIMIT")
		case !g.Pass:
			v = badStyle.Render("FAIL")
		}
		b.WriteString(fmt.Sprintf("%-9s %5.0f rps  %s\n", g.Name, g.RPS, v))
	}
	switch {
	case s.RunnerLimited:
		b.WriteString(dimStyle.Render("the generator saturated first — capacity is a lower bound") + "\n")
	case s.HeavyStopped != "" && s.HeavyStopped != "break":
		b.WriteString(dimStyle.Render("no confirmed break — lower bound") + "\n")
	}
	return b.String()
}

func wrapPath(s string, width int) string {
	if width <= 0 {
		return s
	}
	r := []rune(s)
	var b strings.Builder
	for len(r) > width {
		cut := width
		for i := width; i > width/2; i-- {
			if r[i] == '/' || r[i] == '\\' {
				cut = i + 1
				break
			}
		}
		b.WriteString(string(r[:cut]))
		b.WriteString("\n")
		r = r[cut:]
	}
	b.WriteString(string(r))
	return b.String()
}

func (m Model) formBody(width int) string {
	var b strings.Builder
	for i, label := range m.inputLabels {
		focused := i == m.focus
		if m.screen == scrURL && i == urlToggleIndex {
			b.WriteString(renderToggleField(label, m.urlAdvanced, focused, width))
		} else if m.screen == scrSaveTarget && i == 1 {
			b.WriteString(renderToggleFieldText(label, m.saveIncludeAuth, focused, width, "yes", "no"))
		} else if m.screen == scrURL && m.urlAdvanced && i > urlToggleIndex {
			b.WriteString(renderCompactField(label, m.inputs[i].View(), focused, width))
		} else {
			b.WriteString(renderField(label, m.inputs[i].View(), focused, width))
		}
		if i < len(m.inputLabels)-1 {
			b.WriteString("\n")
		}
	}

	// Keep the focused field's help in one fixed place so the form does not
	// jump around as focus moves.
	hint := m.focusedHint()
	if hint == "" {
		hint = "Tab and shift+tab move between fields."
	}
	b.WriteString("\n\n" + labelStyle.Render("FIELD HELP") + "  " + mutedStyle.Render(hint))
	if m.err != "" {
		b.WriteString("\n\n" + badStyle.Render("✕ "+m.err))
	}
	return b.String()
}

func (m Model) focusedHint() string {
	if m.focus < 0 || m.focus >= len(m.inputLabels) {
		return ""
	}
	return fieldHint(m.inputLabels[m.focus])
}

func (m Model) totalCells() int {
	if m.plan.Mode == exec.ModeURL {
		if len(m.plan.Targets) == 0 {
			return 1
		}
		return len(m.plan.Targets)
	}
	if m.plan.Mode == exec.ModeQuick {
		return 4
	}
	if len(m.plan.Cells) == 0 {
		return 1
	}
	return len(m.plan.Cells)
}

// stageOrder is the per-cell lifecycle shown in the running view. Reporting is
// silent; delete is the final cleanup after the measurement.
var stageOrder = []string{"pre-cleanup", "deploy", "health", "warm", "run", "delete"}

func stageLine(stage string) string {
	var parts []string
	seen := false
	for _, s := range stageOrder {
		switch {
		case s == stage:
			parts = append(parts, accentStyle.Render("◉ "+s))
			seen = true
		case !seen:
			parts = append(parts, goodStyle.Render("✓ "+s))
		default:
			parts = append(parts, dimStyle.Render("○ "+s))
		}
	}
	return strings.Join(parts, "  ")
}

func renderTargets(targets []exec.Target, width int) string {
	var b strings.Builder
	for i, t := range targets {
		auth := targetAuthSummary(t)
		b.WriteString(fmt.Sprintf("%s  %s\n", accentStyle.Render(fmt.Sprintf("%02d", i+1)), wordmarkStyle.Render(t.Label)))
		b.WriteString("    " + mutedStyle.Render(t.Method+" "+fit(t.URL, width-10)) + "\n")
		if auth != "" {
			b.WriteString("    " + dimStyle.Render(auth) + "\n")
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

func targetAuthSummary(t exec.Target) string {
	var parts []string
	if len(t.Headers) > 0 {
		parts = append(parts, fmt.Sprintf("%d header(s)", len(t.Headers)))
	}
	if len(t.Cookies) > 0 {
		parts = append(parts, fmt.Sprintf("%d cookie(s)", len(t.Cookies)))
	}
	if t.Basic != "" {
		parts = append(parts, "basic auth")
	}
	if t.Body != "" {
		parts = append(parts, "body")
	}
	if t.PreAuthURL != "" {
		parts = append(parts, "pre-auth session")
	}
	if len(t.Hosts) > 0 {
		parts = append(parts, fmt.Sprintf("%d host override(s)", len(t.Hosts)))
	}
	return strings.Join(parts, " · ")
}

func (m Model) selectedCount() int {
	n := 0
	for _, p := range m.projects {
		if m.selected[p.ID] {
			n++
		}
	}
	return n
}

// fieldHint explains the format of the field that currently has focus.
func fieldHint(label string) string {
	l := strings.ToLower(label)
	switch {
	case strings.Contains(l, "target name"):
		return "A short name for this saved URL target."
	case strings.Contains(l, "include auth"):
		return "Checked saves headers, cookies, basic auth, and the pre-auth body; unchecked keeps them out of the file."
	case strings.Contains(l, "target url"):
		return "Full URL; https:// is added if the scheme is missing."
	case strings.Contains(l, "run label"):
		return "Optional. Blank defaults to the URL host."
	case strings.Contains(l, "advanced request options"):
		return "Space or Enter opens these fields."
	case strings.Contains(l, "http method"):
		return "GET, POST, PUT, PATCH, DELETE, HEAD, OPTIONS. Default GET."
	case strings.Contains(l, "request body"):
		return "Sent as-is. Non-empty bodies default Content-Type to application/json."
	case strings.Contains(l, "headers"):
		return "Name: value; separate multiple with ';'. $ENV expands at run time."
	case strings.Contains(l, "cookies"):
		return "name=value; separate multiple with ';'. $ENV expands at run time."
	case strings.Contains(l, "basic auth"):
		return "user:pass; encoded to a Basic Authorization header automatically."
	case strings.Contains(l, "pre-auth url"):
		return "Hit once before the run; its Set-Cookie is reused by every VU."
	case strings.Contains(l, "pre-auth method"):
		return "HTTP method for the pre-auth request. Default GET."
	case strings.Contains(l, "pre-auth body"):
		return "Optional body for the pre-auth request."
	case strings.Contains(l, "method"):
		return "HTTP method. GET is the default."
	case strings.Contains(l, "host overrides"):
		return "host=ip; separate multiple with ';'. For no-DNS or localhost targets."
	case strings.Contains(l, "admin token"):
		return "Needs admin scope for suite cleanup. Pairing is preferred if you do not have one."
	case strings.Contains(l, "server url"):
		return "Scheme optional; https is assumed. Example: https://bench.example.com."
	case strings.Contains(l, "path"):
		return "Path appended to each project URL. Default /."
	case strings.Contains(l, "sla"):
		return "Target p95 latency in milliseconds."
	case strings.Contains(l, "think"):
		return "Pause between requests, in seconds."
	case strings.Contains(l, "vu steps"):
		return "Comma-separated concurrency steps, e.g. 10,25,50,100."
	case strings.Contains(l, "duration"):
		return "Time to hold each VU step, e.g. 10s."
	case strings.Contains(l, "reps"):
		return "How many times to repeat the VU sweep."
	case strings.Contains(l, "sample cap"):
		return "Maximum response-body KB to embed per step; 0 keeps the full body."
	default:
		return ""
	}
}

func renderCompactField(label, value string, focused bool, width int) string {
	inner := width - 6
	if inner < 10 {
		inner = 10
	}
	marker := "  "
	if focused {
		marker = "▸ "
	}
	ls := labelStyle
	if focused {
		ls = accentStyle.Bold(true)
	}
	name := fmt.Sprintf("%-18s", fit(strings.ToUpper(label), 18))
	return rowStyle.Width(inner).Render(marker + ls.Render(name) + "  " + value)
}

func renderToggleField(label string, on, focused bool, width int) string {
	return renderToggleFieldText(label, on, focused, width, "on", "off")
}

func renderToggleFieldText(label string, on, focused bool, width int, onText, offText string) string {
	inner := width - 6
	if inner < 10 {
		inner = 10
	}
	marker := "  "
	if focused {
		marker = "▸ "
	}
	ls := labelStyle
	if focused {
		ls = accentStyle.Bold(true)
	}
	box := "[ ] " + offText
	if on {
		box = "[x] " + onText
	}
	if focused {
		box = accentStyle.Bold(true).Render(box)
	} else {
		box = mutedStyle.Render(box)
	}
	return ls.Render(strings.ToUpper(label)) + "\n" +
		rowStyle.Width(inner).Render(marker+box)
}

func codeBlock(s string, width int) string {
	if width < 20 {
		width = 20
	}
	return cardStyle.Width(width).Render(mutedStyle.Render(s))
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
