package tui

import (
	"strings"
	"testing"
	"time"

	"litebenchy/internal/results"
)

func TestRenderSummarySmoke(t *testing.T) {
	rep := results.Report{
		Cell: "go:mysql", SLAms: 1000, Reps: 2, GeneratedAt: time.Now(),
		Runs: []results.Run{
			{Rep: 1, AtSLARPS: 42.5, BreakVUs: 0, Samples: []results.Sample{
				{VUs: 10, RPS: 20, P95Ms: 200, FailPct: 0},
				{VUs: 50, RPS: 42.5, P95Ms: 400, FailPct: 0},
			}},
			{Rep: 2, AtSLARPS: 40.1, BreakVUs: 100, Samples: []results.Sample{
				{VUs: 10, RPS: 19, P95Ms: 210, FailPct: 0},
				{VUs: 100, RPS: 55, P95Ms: 2000, FailPct: 8},
			}},
		},
	}
	out := renderSummary(rep)
	t.Log("\n" + out)
	for _, want := range []string{"go:mysql", "41.30", "100 VUs", "42.50"} {
		if !strings.Contains(out, want) {
			t.Fatalf("summary missing %q:\n%s", want, out)
		}
	}
}
