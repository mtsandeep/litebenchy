package tui

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"litebenchy/internal/config"
	"litebenchy/internal/exec"
	"litebenchy/internal/litebin"
	"litebenchy/internal/results"
	"litebenchy/internal/runner"
	"litebenchy/internal/suite"
	targetsstore "litebenchy/internal/targets"
)

var resultsSample = results.Sample{VUs: 50, RPS: 842.4, P95Ms: 240, MedMs: 48, FailPct: 0.1}

func sampleReport() results.Report {
	return results.Report{
		Cell: "go:mysql:read", SLAms: 1000, Reps: 1,
		Runs: []results.Run{{Rep: 1, AtSLARPS: 842.4, Samples: []results.Sample{resultsSample}}},
	}
}

func baseModel() Model {
	m := New(config.Default())
	m.width, m.height = 110, 44
	return m
}

func TestWizardScreensRender(t *testing.T) {
	admin := litebin.Whoami{Kind: "token", Scope: ptrString("admin")}
	profile := suite.Profiles()[1]
	targets := []exec.Target{
		{URL: "https://one.example.com/hello", Label: "one", Method: "GET"},
		{URL: "https://two.example.com/db?id=1", Label: "two", Method: "GET"},
	}

	tests := []struct {
		name  string
		setup func(*Model)
		want  string
	}{
		{
			name: "welcome",
			setup: func(m *Model) {
				m.screen = scrWelcome
				m.setupScreen()
			},
			want: "What do you want to benchmark?",
		},
		{
			name: "url",
			setup: func(m *Model) {
				m.path = "url"
				m.screen = scrURL
				m.setupScreen()
			},
			want: "Benchmark a URL",
		},
		{
			name: "saved targets",
			setup: func(m *Model) {
				m.path = "url"
				m.savedTargets = []targetsstore.Saved{{Name: "prod", Target: targetsstore.Target{URL: "https://api.example.com", Method: "POST"}}}
				m.screen = scrSavedTargets
				m.setupScreen()
			},
			want: "URL targets",
		},
		{
			name: "save target",
			setup: func(m *Model) {
				m.path = "url"
				m.targets = []exec.Target{{URL: "https://api.example.com", Label: "prod"}}
				m.screen = scrSaveTarget
				m.setupScreen()
			},
			want: "Save target",
		},
		{
			name: "queue",
			setup: func(m *Model) {
				m.path = "url"
				m.targets = targets
				m.screen = scrQueue
				m.setupScreen()
			},
			want: "Continue with 2 target(s)",
		},
		{
			name: "url advanced",
			setup: func(m *Model) {
				m.path = "url"
				m.urlAdvanced = true
				m.screen = scrURL
				m.setupScreen()
			},
			want: "HTTP METHOD",
		},
		{
			name: "connect",
			setup: func(m *Model) {
				m.path = "litebin"
				m.screen = scrConnect
				m.setupScreen()
			},
			want: "Connect to LiteBin",
		},
		{
			name: "connect mode",
			setup: func(m *Model) {
				m.path = "litebin"
				m.server = "https://bench.example.com"
				m.screen = scrConnectMode
				m.setupScreen()
			},
			want: "Pair this machine",
		},
		{
			name: "token",
			setup: func(m *Model) {
				m.path = "litebin"
				m.server = "https://bench.example.com"
				m.screen = scrToken
				m.setupScreen()
			},
			want: "Paste an admin token",
		},
		{
			name: "fresh",
			setup: func(m *Model) {
				m.path = "fresh"
				m.screen = scrFresh
				m.setupScreen()
			},
			want: "bash -s master --auto-domain --create-admin",
		},
		{
			name: "pairing",
			setup: func(m *Model) {
				m.path = "fresh"
				m.screen = scrPairing
				m.pairing = true
				m.pairingServer = "https://bench.example.com"
				m.pairingStart = litebin.PairingStart{UserCode: "L8B-ABC123", VerificationURL: "/connect"}
				m.pairingStatus = "waiting for approval"
			},
			want: "https://bench.example.com/connect?code=L8B-ABC123",
		},
		{
			name: "what",
			setup: func(m *Model) {
				m.path = "litebin"
				m.who = admin
				m.screen = scrWhat
				m.setupScreen()
			},
			want: "Benchmark existing projects",
		},
		{
			name: "remember",
			setup: func(m *Model) {
				m.path = "litebin"
				m.server = "https://bench.example.com"
				m.who = admin
				m.screen = scrRemember
				m.setupScreen()
			},
			want: "Save this token?",
		},
		{
			name: "projects",
			setup: func(m *Model) {
				m.path = "project"
				m.meta = litebin.Meta{Domain: "192-0-2-10.sslip.io"}
				m.projects = []litebin.Project{{ID: "bench-go", Status: "running"}}
				m.selected = map[string]bool{"bench-go": true}
				m.screen = scrProjects
				m.setupScreen()
			},
			want: "bench-go",
		},
		{
			name: "project path",
			setup: func(m *Model) {
				m.path = "project"
				m.screen = scrProjectPath
				m.setupScreen()
			},
			want: "Test path",
		},
		{
			name: "suite",
			setup: func(m *Model) {
				m.path = "litebin"
				m.screen = scrSuite
				m.setupScreen()
			},
			want: "Which suite?",
		},
		{
			name: "db layout",
			setup: func(m *Model) {
				m.path = "litebin"
				m.suiteScope = "tableB"
				m.suiteLabel = "Table B"
				m.screen = scrDBLayout
				m.setupScreen()
			},
			want: "Read/write layout",
		},
		{
			name: "custom suite",
			setup: func(m *Model) {
				m.path = "litebin"
				m.screen = scrCustomSuite
				m.initCustomSuite()
				m.setupScreen()
			},
			want: "SUMMARY",
		},
		{
			name: "profile",
			setup: func(m *Model) {
				m.path = "litebin"
				m.screen = scrProfile
				m.setupScreen()
			},
			want: "Load profile",
		},
		{
			name: "custom profile",
			setup: func(m *Model) {
				m.path = "litebin"
				m.profile = profile
				m.screen = scrCustomProfile
				m.setupScreen()
			},
			want: "Custom profile",
		},
		{
			name: "review",
			setup: func(m *Model) {
				m.path = "url"
				m.who = admin
				m.screen = scrReview
				m.plan = exec.Plan{Mode: exec.ModeURL, Targets: targets, Profile: profile, OutDir: "results"}
			},
			want: "2 targets",
		},
		{
			name: "running",
			setup: func(m *Model) {
				m.path = "url"
				m.screen = scrRunning
				m.plan = exec.Plan{Mode: exec.ModeURL, Targets: targets, Profile: profile}
				m.current = exec.Event{Index: 1, Total: 2, Cell: "one", Stage: "run", Sample: &resultsSample}
			},
			want: "cell 1 / 2",
		},
		{
			name: "results",
			setup: func(m *Model) {
				m.screen = scrResults
				m.results = []exec.Result{{Cell: "go:mysql:read", Report: sampleReport(), ReportPath: "results/go.html"}}
			},
			want: "results/go.html",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := baseModel()
			tc.setup(&m)
			got := m.View()
			if strings.TrimSpace(got) == "" {
				t.Fatal("screen rendered empty")
			}
			if !strings.Contains(got, tc.want) {
				t.Fatalf("screen missing %q:\n%s", tc.want, got)
			}
		})
	}
}

func TestCustomSuiteBuildAndCounts(t *testing.T) {
	m := baseModel()
	m.path = "litebin"
	m.initCustomSuite()

	deployments, runs := m.customCounts()
	if deployments != 20 || runs != 35 {
		t.Fatalf("combined-by-default custom counts = %d deployments / %d runs", deployments, runs)
	}
	m.customCombine = false
	deployments, runs = m.customCounts()
	if deployments != 35 || runs != 35 {
		t.Fatalf("separate custom counts = %d deployments / %d runs", deployments, runs)
	}

	m.customStacks = map[string]bool{"go": true}
	m.customDBs = map[string]bool{"sqlite": true}
	m.customModes = map[string]bool{"read": true, "write": true}
	m.customHello = false
	m.customCombine = false
	m.screen = scrCustomSuite

	next, _ := m.buildCustomSuite()
	got := next.(Model)
	if len(got.cells) != 2 {
		t.Fatalf("separate custom cells = %d, want 2", len(got.cells))
	}

	m.customCombine = true
	next, _ = m.buildCustomSuite()
	got = next.(Model)
	if len(got.cells) != 1 || len(got.cells[0].Phases) != 2 {
		t.Fatalf("combined custom cells = %+v", got.cells)
	}
	if got.cells[0].ProjectID() != "bench-go-sqlite" {
		t.Fatalf("combined custom project = %q", got.cells[0].ProjectID())
	}
}

func TestTableCDefaultsToHeavyProfile(t *testing.T) {
	m := baseModel()
	m.path = "litebin"
	m.suiteLabel = "Table C"
	m.profile = suite.Profile{}
	m.screen = scrProfile
	m.setupScreen()
	if m.cursor >= len(m.choices) {
		t.Fatalf("cursor %d out of range", m.cursor)
	}
	if got := m.choices[m.cursor].Title; got != "Heavy" {
		t.Fatalf("Table C default profile = %q, want Heavy", got)
	}
}

func TestRunModeAndQuickPlan(t *testing.T) {
	m := baseModel()
	m.path = "litebin"
	m.screen = scrRunMode
	m.setupScreen()
	out := m.View()
	for _, want := range []string{"Run litebenchy", "Run litebenchy (uncapped)", "Advanced"} {
		if !strings.Contains(out, want) {
			t.Fatalf("run-mode screen missing %q:\n%s", want, out)
		}
	}

	m.buildQuickPlan(false)
	if m.plan.Mode != exec.ModeQuick {
		t.Fatalf("quick plan mode = %q", m.plan.Mode)
	}
	if m.plan.Quick == nil {
		t.Fatal("quick plan has no config")
	}
	if m.plan.Quick.Mix.Heavy != 0.10 || m.plan.Quick.ThinkSec != 5 {
		t.Fatalf("quick plan = %+v", m.plan.Quick)
	}
	if m.plan.Quick.Uncapped {
		t.Fatal("local quick plan should not be uncapped")
	}
	m.screen = scrReview
	if out := m.View(); !strings.Contains(out, "10 → 50") {
		t.Fatalf("local quick review missing gate ramp:\n%s", out)
	}

	m.buildQuickPlan(true)
	if !m.plan.Quick.Uncapped {
		t.Fatal("uncapped quick plan was not marked uncapped")
	}
	m.screen = scrReview
	if out := m.View(); !strings.Contains(out, "ramp") {
		t.Fatalf("uncapped quick review missing ramp plan:\n%s", out)
	}
}

func TestCustomHeavyOption(t *testing.T) {
	m := baseModel()
	m.path = "litebin"
	m.initCustomSuite()

	if m.customHeavy {
		t.Fatal("heavy should be opt-in in the custom matrix")
	}
	m.customHeavy = true
	deployments, runs := m.customCounts()
	if deployments != 25 || runs != 40 {
		t.Fatalf("heavy custom counts = %d deployments / %d runs, want 25/40", deployments, runs)
	}

	m.customStacks = map[string]bool{"go": true}
	m.customDBs = map[string]bool{}
	m.customModes = map[string]bool{}
	m.customHello = false
	m.customHeavy = true
	m.customCombine = false
	m.screen = scrCustomSuite

	next, _ := m.buildCustomSuite()
	got := next.(Model)
	if len(got.cells) != 1 || got.cells[0].Label != "go:heavy" {
		t.Fatalf("heavy-only custom cells = %+v", got.cells)
	}
}

func TestSaveTargetAuthToggle(t *testing.T) {
	m := baseModel()
	m.path = "url"
	m.targets = []exec.Target{{URL: "https://api.example.com", Label: "prod"}}
	m.screen = scrSaveTarget
	m.setupScreen()
	m.focus = 1
	m.applyFocus()

	out := m.View()
	if !strings.Contains(out, "[ ] no") {
		t.Fatalf("auth toggle should start unchecked:\n%s", out)
	}

	next, _ := m.Update(tea.KeyMsg{Type: tea.KeySpace})
	got := next.(Model)
	if !got.saveIncludeAuth {
		t.Fatal("space should toggle auth values on")
	}
	out = got.View()
	if !strings.Contains(out, "[x] yes") {
		t.Fatalf("auth toggle should be checked:\n%s", out)
	}
}

func TestSavedTargetLoadsAdvanced(t *testing.T) {
	m := baseModel()
	m.path = "url"
	m.savedTargets = []targetsstore.Saved{{
		Name: "prod-api",
		Target: targetsstore.Target{
			URL: "https://api.example.com/items", Label: "prod", Method: "POST", Body: `{"x":1}`,
			Headers: []string{"Authorization: Bearer t"}, PreAuthMethod: "POST",
		},
	}}
	m.screen = scrSavedTargets
	m.setupScreen()
	m.cursor = 1

	next, _ := m.choose()
	got := next.(Model)
	if got.urlDraft != "https://api.example.com/items" || got.labelDraft != "prod" {
		t.Fatalf("loaded drafts = %q / %q", got.urlDraft, got.labelDraft)
	}
	if !got.urlAdvanced || got.urlAdv.Method != "POST" || got.urlAdv.PreAuthMethod != "POST" {
		t.Fatalf("advanced = %v %+v", got.urlAdvanced, got.urlAdv)
	}
	if got.urlAdv.Headers != "Authorization: Bearer t" {
		t.Fatalf("headers = %q", got.urlAdv.Headers)
	}
}

func TestSuiteLayoutSelection(t *testing.T) {
	m := baseModel()
	m.path = "litebin"
	m.screen = scrSuite
	m.setupScreen()
	m.cursor = 1 // Table B

	next, _ := m.choose()
	layout := next.(Model)
	if layout.screen != scrDBLayout || layout.suiteScope != "tableB" {
		t.Fatalf("layout screen = %v scope=%q", layout.screen, layout.suiteScope)
	}

	if !strings.Contains(layout.choices[0].Title, "Combined") {
		t.Fatalf("top layout choice = %q, want combined first", layout.choices[0].Title)
	}

	layout.cursor = 0 // combined (default)
	next, _ = layout.choose()
	combined := next.(Model)
	if len(combined.cells) != 3 {
		t.Fatalf("combined cells = %d, want 3 deployments", len(combined.cells))
	}
	runs := 0
	for _, c := range combined.cells {
		runs += c.Runs()
	}
	if runs != 6 {
		t.Fatalf("combined runs = %d, want 6", runs)
	}
	if combined.suiteLabel != "Table B (combined)" {
		t.Fatalf("combined label = %q", combined.suiteLabel)
	}

	layout.cursor = 1 // separate
	next, _ = layout.choose()
	separate := next.(Model)
	if len(separate.cells) != 6 || separate.suiteLabel != "Table B" {
		t.Fatalf("separate cells=%d label=%q", len(separate.cells), separate.suiteLabel)
	}
}

func TestReviewShowsCombinedCounts(t *testing.T) {
	m := baseModel()
	m.path = "litebin"
	m.server = "https://bench.example.com"
	m.suiteLabel = "All stacks × all DBs (combined)"
	m.who = litebin.Whoami{Kind: "token", Scope: ptrString("admin")}
	m.plan = exec.Plan{
		Mode: exec.ModeSuite, Cells: suite.CombinedAllStacksAllDBs(),
		Profile: suite.Profiles()[1], OutDir: "results", Cleanup: true,
	}
	m.screen = scrReview

	out := m.View()
	for _, want := range []string{"20 deployments", "35 runs", "long run"} {
		if !strings.Contains(out, want) {
			t.Fatalf("combined review missing %q:\n%s", want, out)
		}
	}
}

func TestReviewSummarizesLongSuite(t *testing.T) {
	m := baseModel()
	m.path = "litebin"
	m.server = "https://bench.example.com"
	m.suiteLabel = "All stacks × all DBs"
	m.who = litebin.Whoami{Kind: "token", Scope: ptrString("admin")}
	m.plan = exec.Plan{
		Mode: exec.ModeSuite, Cells: suite.AllStacksAllDBs(),
		Profile: suite.Profiles()[1], OutDir: "results", Cleanup: true,
	}
	m.screen = scrReview
	got := m.View()
	for _, want := range []string{"35 cells", "long run", "delete project + volumes"} {
		if !strings.Contains(got, want) {
			t.Fatalf("review missing %q:\n%s", want, got)
		}
	}
}

func TestURLSubmitDerivesLabel(t *testing.T) {
	m := baseModel()
	m.path = "url"
	m.screen = scrURL
	m.setupScreen()
	m.inputs[0].SetValue("https://app.example.com/hello")
	m.inputs[1].SetValue("")

	next, _ := m.submitForm()
	got := next.(Model)
	if len(got.targets) != 1 {
		t.Fatalf("targets = %d", len(got.targets))
	}
	if got.targets[0].Label != "app.example.com" {
		t.Fatalf("derived label = %q", got.targets[0].Label)
	}
	if got.targets[0].Method != "GET" {
		t.Fatalf("default method = %q", got.targets[0].Method)
	}
	if got.screen != scrQueue {
		t.Fatalf("screen = %v, want queue", got.screen)
	}

	m = baseModel()
	m.path = "url"
	m.screen = scrURL
	m.setupScreen()
	m.inputs[0].SetValue("app.example.com/hello")
	m.inputs[1].SetValue("api smoke")
	next, _ = m.submitForm()
	got = next.(Model)
	if got.targets[0].Label != "api smoke" {
		t.Fatalf("explicit label = %q", got.targets[0].Label)
	}
}

func TestAdvancedRequestIncludesMethodAndBody(t *testing.T) {
	m := baseModel()
	m.path = "url"
	m.screen = scrURL
	m.urlAdvanced = true
	m.urlAdv = advDraft{Method: "POST", Body: `{"name":"x"}`, PreAuthMethod: "GET"}
	m.setupScreen()

	out := m.View()
	for _, want := range []string{"HTTP METHOD", "REQUEST BODY", "HEADERS", "HOST OVERRIDES"} {
		if !strings.Contains(out, want) {
			t.Fatalf("advanced request missing %q:\n%s", want, out)
		}
	}

	m.inputs[0].SetValue("https://app.example.com/items")
	m.inputs[1].SetValue("items")
	m.inputs[3].SetValue("post")
	m.inputs[4].SetValue(`{"name":"x"}`)
	m.inputs[5].SetValue("Authorization: Bearer t")
	m.inputs[11].SetValue("app.local=127.0.0.1")
	next, _ := m.submitForm()
	got := next.(Model)
	target := got.targets[0]
	if target.Method != "POST" || target.Body != `{"name":"x"}` {
		t.Fatalf("advanced target = %+v", target)
	}
	if len(target.Headers) != 1 || len(target.Hosts) != 1 {
		t.Fatalf("advanced lists = headers %v hosts %v", target.Headers, target.Hosts)
	}
}

func TestRenderSamplesPreservesRepAndSeparatesCells(t *testing.T) {
	rows := []sampleRow{
		{Cell: "a", Event: runner.Event{Rep: 1, Sample: &results.Sample{VUs: 10, RPS: 11, MedMs: 1, P95Ms: 2, P99Ms: 3}}},
		{Cell: "a", Event: runner.Event{Rep: 2, Sample: &results.Sample{VUs: 20, RPS: 12, MedMs: 1, P95Ms: 2, P99Ms: 3}}},
		{Cell: "b", Event: runner.Event{Rep: 1, Sample: &results.Sample{VUs: 10, RPS: 21, MedMs: 1, P95Ms: 2, P99Ms: 3}}},
	}

	out := renderSamples(rows, 1000, 8)
	for _, want := range []string{"  1   ", "  2   ", "11.00", "12.00", "21.00"} {
		if !strings.Contains(out, want) {
			t.Fatalf("samples missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "  0   ") {
		t.Fatalf("rep 0 should not appear:\n%s", out)
	}
	if !strings.Contains(out, "\n\n") {
		t.Fatalf("new cell group should be separated by a blank line:\n%s", out)
	}
}

func TestRunningStageLine(t *testing.T) {
	m := baseModel()
	m.path = "litebin"
	m.screen = scrRunning
	m.plan = exec.Plan{Mode: exec.ModeSuite, Cells: suite.TableB(), Profile: suite.Profiles()[1]}
	m.current = exec.Event{Index: 2, Total: len(suite.TableB()), Cell: "go:mysql:read", Stage: "warm"}

	out := m.View()
	for _, want := range []string{"✓ pre-cleanup", "✓ deploy", "✓ health", "◉ warm", "○ run", "○ delete"} {
		if !strings.Contains(out, want) {
			t.Fatalf("running screen missing %q:\n%s", want, out)
		}
	}
	for _, unwanted := range []string{"CELL PIPELINE", "○ report", "○ done"} {
		if strings.Contains(out, unwanted) {
			t.Fatalf("running screen should not show %q:\n%s", unwanted, out)
		}
	}
}

func TestResultsMarksTransientDip(t *testing.T) {
	rep := sampleReport()
	rep.Runs[0].BreakVUs = 0
	rep.Runs[0].Dips = []int{25}
	rep.Runs[0].AtSLARPS = 74.13

	m := baseModel()
	m.screen = scrResults
	m.results = []exec.Result{{Cell: "go:postgres:write", Report: rep, ReportPath: "results/dip.html"}}
	m.resultCursor = 0

	out := m.View()
	for _, want := range []string{"clean*", "transient dip at 25 VUs", "higher VU step passed"} {
		if !strings.Contains(out, want) {
			t.Fatalf("dip marker missing %q:\n%s", want, out)
		}
	}
}

func TestResultsCombinedReport(t *testing.T) {
	m := baseModel()
	m.screen = scrResults
	m.results = []exec.Result{
		{Cell: "one", Report: sampleReport(), ReportPath: "results/one.html"},
		{Cell: "two", Report: sampleReport(), ReportPath: "results/two.html"},
	}
	m.combinedPath = "results/litebenchy-summary.html"

	out := m.View()
	for _, want := range []string{"COMBINED REPORT", "litebenchy-summary.html", "c opens the comparison page"} {
		if !strings.Contains(out, want) {
			t.Fatalf("combined result page missing %q:\n%s", want, out)
		}
	}
}

func TestResultsShowsCancelled(t *testing.T) {
	m := baseModel()
	m.screen = scrResults
	m.runErr = context.Canceled
	m.totalElapsed = 90 * time.Second
	m.results = []exec.Result{
		{Cell: "one", Report: sampleReport(), ReportPath: "results/one.html", Elapsed: 30 * time.Second},
		{Cell: "two", Aborted: true, Err: context.Canceled},
	}
	m.resultCursor = 1

	out := m.View()
	for _, want := range []string{"run cancelled", "cancelled — did not run", "cancelled before it ran"} {
		if !strings.Contains(out, want) {
			t.Fatalf("cancelled results missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "✕ context canceled") {
		t.Fatalf("cancelled run should not show a raw context error:\n%s", out)
	}
}

func TestStageLineLifecycle(t *testing.T) {
	out := stageLine("run")
	for _, want := range []string{"✓ pre-cleanup", "✓ deploy", "✓ health", "✓ warm", "◉ run", "○ delete"} {
		if !strings.Contains(out, want) {
			t.Fatalf("stage line missing %q:\n%s", want, out)
		}
	}

	out = stageLine("delete")
	for _, want := range []string{"✓ pre-cleanup", "✓ run", "◉ delete"} {
		if !strings.Contains(out, want) {
			t.Fatalf("delete stage line missing %q:\n%s", want, out)
		}
	}
}

func TestRunningShowsElapsed(t *testing.T) {
	m := baseModel()
	m.path = "url"
	m.screen = scrRunning
	m.plan = exec.Plan{
		Mode: exec.ModeURL, Targets: []exec.Target{{URL: "https://one.example.com", Label: "one"}},
		Profile: suite.Profiles()[1],
	}
	m.startTime = time.Now().Add(-95 * time.Second)
	m.now = time.Now()
	m.current = exec.Event{Index: 1, Total: 1, Cell: "one", Stage: "run"}

	out := m.View()
	if !strings.Contains(out, "1m35s elapsed") {
		t.Fatalf("running screen missing elapsed:\n%s", out)
	}
}

func TestResultsShowsElapsed(t *testing.T) {
	m := baseModel()
	m.screen = scrResults
	m.totalElapsed = 2*time.Minute + 5*time.Second
	m.results = []exec.Result{{
		Cell: "one", Report: sampleReport(), ReportPath: "results/one.html", Elapsed: 42 * time.Second,
	}}

	out := m.View()
	for _, want := range []string{"TOTAL ELAPSED", "2m05s", "ELAPSED", "42s"} {
		if !strings.Contains(out, want) {
			t.Fatalf("results screen missing elapsed %q:\n%s", want, out)
		}
	}
}

func TestResultsOverSLAShowsPeak(t *testing.T) {
	over := results.Report{
		Cell: "node:postgres:read", SLAms: 1000, Reps: 1,
		Runs: []results.Run{{Rep: 1, AtSLARPS: 0, BreakVUs: 100, Samples: []results.Sample{
			{VUs: 100, RPS: 122.7, P95Ms: 1160.7},
			{VUs: 200, RPS: 267.62, P95Ms: 1200.4},
		}}},
	}
	m := baseModel()
	m.screen = scrResults
	m.results = []exec.Result{{Cell: "node:postgres:read", Report: over, ReportPath: "results/over.html"}}

	out := m.View()
	for _, want := range []string{"none", "no step met the SLA", "peak 267.62 rps @ 200 VUs", "p95 1200.4 ms"} {
		if !strings.Contains(out, want) {
			t.Fatalf("over-SLA results missing %q:\n%s", want, out)
		}
	}
}

func TestRenderSummaryOverSLA(t *testing.T) {
	rep := results.Report{
		Cell: "node:postgres:read", SLAms: 1000, Reps: 1,
		VUs: []int{100, 200},
		Runs: []results.Run{{Rep: 1, AtSLARPS: 0, BreakVUs: 100, Samples: []results.Sample{
			{VUs: 100, RPS: 122.7, P95Ms: 1160.7},
			{VUs: 200, RPS: 267.62, P95Ms: 1200.4},
		}}},
	}
	out := renderSummary(rep)
	for _, want := range []string{"no step met", "267.62 rps @ 200 VUs", "over SLA", "lowest step 100 VUs"} {
		if !strings.Contains(out, want) {
			t.Fatalf("over-SLA summary missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "0.00 rps") {
		t.Fatalf("over-SLA summary should not show 0.00 rps:\n%s", out)
	}
}

func TestRunDoneWritesCombinedReport(t *testing.T) {
	m := baseModel()
	m.cfg.OutDir = t.TempDir()
	m.screen = scrRunning

	next, _ := m.Update(runDoneMsg{results: []exec.Result{
		{Cell: "one", Report: sampleReport(), ReportPath: "results/one.html"},
		{Cell: "two", Report: sampleReport(), ReportPath: "results/two.html"},
	}})
	got := next.(Model)
	if got.combinedPath == "" {
		t.Fatal("combined report path was not set")
	}
	if _, err := os.Stat(got.combinedPath); err != nil {
		t.Fatalf("combined report missing: %v", err)
	}
}

func TestResultsSelectedReport(t *testing.T) {
	m := baseModel()
	m.screen = scrResults
	m.results = []exec.Result{
		{Cell: "one", Report: sampleReport(), ReportPath: "results/litebenchy-one.html"},
		{Cell: "two", Report: sampleReport(), ReportPath: "results/litebenchy-two.html"},
	}
	m.resultCursor = 1

	out := m.View()
	if !strings.Contains(out, "results/litebenchy-two.html") {
		t.Fatalf("selected report path missing:\n%s", out)
	}
	if !strings.Contains(out, "Enter or o opens") {
		t.Fatalf("open hint missing:\n%s", out)
	}
	if strings.Contains(out, "results/litebenchy-one.html") {
		t.Fatalf("unselected full path should not be shown:\n%s", out)
	}
}

func TestConnectModeShowsSavedToken(t *testing.T) {
	m := baseModel()
	m.path = "litebin"
	m.server = "https://bench.example.com"
	m.hasSaved = true
	m.savedScope = "admin"
	m.screen = scrConnectMode
	m.setupScreen()

	out := m.View()
	for _, want := range []string{"Use saved token", "Forget saved token", "scope admin"} {
		if !strings.Contains(out, want) {
			t.Fatalf("saved-token connect mode missing %q:\n%s", want, out)
		}
	}
}

func TestValidatedTokenOffersSave(t *testing.T) {
	m := baseModel()
	m.path = "litebin"
	m.screen = scrToken
	m.maybeSaveToken = true

	next, _ := m.Update(validatedMsg{
		meta: litebin.Meta{Domain: "bench.example.com"},
		who:  litebin.Whoami{Kind: "token", Scope: ptrString("admin")},
	})
	got := next.(Model)
	if got.screen != scrRemember {
		t.Fatalf("screen = %v, want remember", got.screen)
	}
}

func TestFieldHintFollowsFocus(t *testing.T) {
	m := baseModel()
	m.path = "url"
	m.screen = scrURL
	m.urlAdvanced = true
	m.setupScreen()

	m.focus = 3 // HTTP method
	m.applyFocus()
	out := m.View()
	if !strings.Contains(out, "GET, POST") {
		t.Fatalf("method hint missing:\n%s", out)
	}

	m.focus = 5 // Headers
	m.applyFocus()
	out = m.View()
	if !strings.Contains(out, "Name: value") {
		t.Fatalf("header hint missing:\n%s", out)
	}
	if strings.Contains(out, "GET, POST, PUT") {
		t.Fatalf("method hint should not show when headers are focused:\n%s", out)
	}
}

func TestAdvancedToggleExpandsForm(t *testing.T) {
	m := baseModel()
	m.path = "url"
	m.screen = scrURL
	m.setupScreen()
	if len(m.inputs) != 3 {
		t.Fatalf("collapsed inputs = %d", len(m.inputs))
	}
	next, _ := m.toggleURLAdvanced()
	got := next.(Model)
	if !got.urlAdvanced || len(got.inputs) != 12 {
		t.Fatalf("expanded: advanced=%v inputs=%d", got.urlAdvanced, len(got.inputs))
	}
	if got.focus != urlToggleIndex {
		t.Fatalf("focus = %d, want toggle", got.focus)
	}
}

func ptrString(s string) *string { return &s }
