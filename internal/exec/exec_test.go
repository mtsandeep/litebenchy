package exec

import (
	"context"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"litebenchy/internal/litebin"
	"litebenchy/internal/results"
	"litebenchy/internal/suite"
)

func TestRunCancelledMarksRemainingAborted(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	urlPlan := Plan{Mode: ModeURL, Targets: []Target{
		{URL: "https://one.example.com", Label: "one"},
		{URL: "https://two.example.com", Label: "two"},
	}}
	got, err := Run(ctx, urlPlan, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if len(got) != 2 || !got[0].Aborted || !got[1].Aborted {
		t.Fatalf("url results = %+v", got)
	}
	if got[0].ReportPath != "" || got[0].Report.Cell != "" {
		t.Fatalf("aborted target should have no report: %+v", got[0])
	}

	cells := []suite.Cell{suite.CombinedTableB()[0], suite.CombinedTableB()[1]}
	suitePlan := Plan{
		Mode:   ModeSuite,
		Server: "https://bench.example.com",
		Token:  "token",
		Meta:   litebin.Meta{Domain: "bench.example.com"},
		Cells:  cells,
	}
	got, err = Run(ctx, suitePlan, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	want := []string{"go:sqlite:read", "go:sqlite:write", "go:mysql:read", "go:mysql:write"}
	if len(got) != len(want) {
		t.Fatalf("suite results = %+v", got)
	}
	for i, w := range want {
		if got[i].Cell != w || !got[i].Aborted {
			t.Fatalf("result %d = %+v, want %s aborted", i, got[i], w)
		}
	}
}

func TestAbortedSuiteFromPhase(t *testing.T) {
	cells := []suite.Cell{suite.CombinedTableB()[0], suite.CombinedTableB()[1]}
	got := abortedSuite(cells, 0, 0, false)
	want := []string{"go:sqlite:write", "go:mysql:read", "go:mysql:write"}
	if len(got) != len(want) {
		t.Fatalf("aborted = %+v", got)
	}
	for i, w := range want {
		if got[i].Cell != w || !got[i].Aborted {
			t.Fatalf("aborted %d = %+v, want %s", i, got[i], w)
		}
	}
}

func TestFetchRuntimeInfo(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/info" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"runtime":"python 3.12","cpu":4,"workers":4,` +
			`"concurrency":"uvicorn 4 workers","pool_per_worker":5,"pool_total":20,` +
			`"database":"postgres 17","max_connections":151,` +
			`"cpu_limit":"unlimited","memory_limit":"unlimited"}`))
	}))
	defer srv.Close()

	info := fetchRuntimeInfo(context.Background(), srv.URL, false)
	if info == nil {
		t.Fatal("info was nil")
	}
	if info.CPU != 4 || info.PoolTotal != 20 || info.Database != "postgres 17" {
		t.Fatalf("info = %+v", info)
	}
	if got := info.Summary(); !strings.Contains(got, "4 cores") || !strings.Contains(got, "pool 20") {
		t.Fatalf("summary = %q", got)
	}

	// A target without /info is ignored.
	plain := httptest.NewServer(http.NotFoundHandler())
	defer plain.Close()
	if info := fetchRuntimeInfo(context.Background(), plain.URL, false); info != nil {
		t.Fatalf("expected nil info, got %+v", info)
	}
}

func TestLocalGateRamp(t *testing.T) {
	if quickLocalGateStepRPS != 10 || quickLocalGateMaxRPS != 50 {
		t.Fatalf("local gate ramp = %d→%d, want 10→50", quickLocalGateStepRPS, quickLocalGateMaxRPS)
	}
	// The local goal is the mix-implied rate up to the 50 rps ceiling.
	cases := []struct{ target, want float64 }{
		{5, 5},
		{28, 28},
		{1400, 50},
	}
	for _, c := range cases {
		if got := math.Min(c.target, quickLocalGateMaxRPS); got != c.want {
			t.Fatalf("goal(%v) = %v, want %v", c.target, got, c.want)
		}
	}
}

func TestHeavyCapacity(t *testing.T) {
	rate := results.Report{Auto: &results.AutoInfo{Unit: "rps", LastPassRate: 640}}
	if got := heavyCapacity(rate); got != 640 {
		t.Fatalf("rate capacity = %v, want 640", got)
	}
	vus := results.Report{Runs: []results.Run{{
		AtSLARPS: 87.5,
		Samples:  []results.Sample{{VUs: 4, RPS: 87.5, P95Ms: 100}},
	}}}
	if got := heavyCapacity(vus); got != 87.5 {
		t.Fatalf("VU capacity = %v, want 87.5", got)
	}
}

func TestQuickScore(t *testing.T) {
	if got := quickScore(48, 5, 0.10); got != 2400 {
		t.Fatalf("quickScore(48,5,0.1) = %d, want 2400", got)
	}
	if got := quickScore(0, 5, 0.10); got != 0 {
		t.Fatalf("quickScore(0) = %d, want 0", got)
	}
	q := DefaultQuick()
	sum := q.Mix.Light + q.Mix.DBRead + q.Mix.DBWrite + q.Mix.Heavy
	if math.Abs(sum-1) > 1e-9 {
		t.Fatalf("default mix sums to %v, want 1", sum)
	}
	if q.Auto.Start != 1 || q.Auto.Step != 25 || q.Auto.Confirm != 1 || q.Auto.BudgetSec != 1800 || q.Auto.Max != 2000 {
		t.Fatalf("default auto = %+v", q.Auto)
	}
	if q.RateStart != 10 || q.RateStep != 50 || q.RateMax != 5000 || q.Uncapped {
		t.Fatalf("default rate ramp = start %d step %d max %d uncapped %v", q.RateStart, q.RateStep, q.RateMax, q.Uncapped)
	}
}

func TestCellPhases(t *testing.T) {
	single := suite.TableB()[0]
	phases := cellPhases(single)
	if len(phases) != 1 {
		t.Fatalf("single phases = %d", len(phases))
	}
	if got := phaseLabel(single, phases[0]); got != "go:sqlite:read" {
		t.Fatalf("single label = %q", got)
	}

	combined := suite.CombinedAllStacksAllDBs()[1]
	phases = cellPhases(combined)
	if len(phases) != 2 {
		t.Fatalf("combined phases = %d", len(phases))
	}
	if got := phaseLabel(combined, phases[0]); got != "go:sqlite:read" {
		t.Fatalf("combined read label = %q", got)
	}
	if got := phaseLabel(combined, phases[1]); got != "go:sqlite:write" {
		t.Fatalf("combined write label = %q", got)
	}
}
