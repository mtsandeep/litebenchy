package tui

import (
	"strings"
	"testing"

	"litebenchy/internal/config"
	"litebenchy/internal/exec"
	"litebenchy/internal/litebin"
	"litebenchy/internal/results"
	"litebenchy/internal/suite"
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
			want: "What are we testing?",
		},
		{
			name: "url",
			setup: func(m *Model) {
				m.path = "url"
				m.screen = scrURL
				m.setupScreen()
			},
			want: "Target an existing URL",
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
			want: "Existing LiteBin projects",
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
	if deployments != 35 || runs != 35 {
		t.Fatalf("separate custom counts = %d deployments / %d runs", deployments, runs)
	}
	m.customCombine = true
	deployments, runs = m.customCounts()
	if deployments != 20 || runs != 35 {
		t.Fatalf("combined custom counts = %d deployments / %d runs", deployments, runs)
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

func TestCombinedSuiteSelection(t *testing.T) {
	m := baseModel()
	m.path = "litebin"
	m.screen = scrSuite
	m.setupScreen()
	m.cursor = 4

	next, _ := m.choose()
	got := next.(Model)
	if len(got.cells) != 20 {
		t.Fatalf("combined cells = %d, want 20 deployments", len(got.cells))
	}
	runs := 0
	for _, c := range got.cells {
		runs += c.Runs()
	}
	if runs != 35 {
		t.Fatalf("combined runs = %d, want 35", runs)
	}
	if got.suiteLabel != "All stacks × all DBs (combined)" {
		t.Fatalf("suite label = %q", got.suiteLabel)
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

func TestRunningStageLine(t *testing.T) {
	m := baseModel()
	m.path = "litebin"
	m.screen = scrRunning
	m.plan = exec.Plan{Mode: exec.ModeSuite, Cells: suite.TableB(), Profile: suite.Profiles()[1]}
	m.current = exec.Event{Index: 2, Total: len(suite.TableB()), Cell: "go:mysql:read", Stage: "warm"}

	out := m.View()
	for _, want := range []string{"✓ cleanup", "✓ deploy", "✓ health", "◉ warm", "○ run"} {
		if !strings.Contains(out, want) {
			t.Fatalf("running screen missing %q:\n%s", want, out)
		}
	}
	for _, unwanted := range []string{"CELL PIPELINE", "○ report", "○ delete", "○ done"} {
		if strings.Contains(out, unwanted) {
			t.Fatalf("running screen should not show %q:\n%s", unwanted, out)
		}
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
