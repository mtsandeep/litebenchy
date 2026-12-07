package exec

import (
	"context"
	"errors"
	"testing"

	"litebenchy/internal/litebin"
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
