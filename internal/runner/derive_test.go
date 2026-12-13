package runner

import (
	"reflect"
	"strings"
	"testing"

	"litebenchy/internal/results"
)

func sample(vus int, p95, fail float64) results.Sample {
	return results.Sample{VUs: vus, RPS: float64(vus), P95Ms: p95, FailPct: fail}
}

func TestDeriveIgnoresTransientFailure(t *testing.T) {
	// 25 VUs is a noisy dip; 50 VUs recovers and is the highest tested step.
	at, br, dips := derive([]results.Sample{
		sample(10, 258, 0),
		sample(25, 1104.9, 0),
		sample(50, 272.5, 0),
	}, 1000)
	if br != 0 {
		t.Fatalf("break = %d, want clean", br)
	}
	if at != 50 {
		t.Fatalf("at-SLA = %.2f, want 50", at)
	}
	if !reflect.DeepEqual(dips, []int{25}) {
		t.Fatalf("dips = %v, want [25]", dips)
	}
}

func TestDeriveBreakAfterLastGood(t *testing.T) {
	at, br, dips := derive([]results.Sample{
		sample(10, 200, 0),
		sample(25, 1100, 0),
		sample(50, 300, 0),
		sample(100, 1200, 0),
	}, 1000)
	if br != 100 {
		t.Fatalf("break = %d, want 100", br)
	}
	if at != 50 {
		t.Fatalf("at-SLA = %.2f, want 50", at)
	}
	if !reflect.DeepEqual(dips, []int{25}) {
		t.Fatalf("dips = %v, want [25]", dips)
	}
}

func TestDeriveSustainedFailure(t *testing.T) {
	_, br, dips := derive([]results.Sample{
		sample(10, 200, 0),
		sample(25, 1100, 0),
		sample(50, 1200, 0),
	}, 1000)
	if br != 25 {
		t.Fatalf("break = %d, want 25", br)
	}
	if len(dips) != 0 {
		t.Fatalf("dips = %v, want none", dips)
	}

	_, br, dips = derive([]results.Sample{
		sample(10, 1200, 0),
		sample(25, 1300, 0),
	}, 1000)
	if br != 10 {
		t.Fatalf("all-bad break = %d, want 10", br)
	}
	if len(dips) != 0 {
		t.Fatalf("all-bad dips = %v, want none", dips)
	}
}

func TestSnapshotRateAndScript(t *testing.T) {
	if got := snapshotRate(1228.9899999999998); got != 1229 {
		t.Fatalf("snapshotRate(1228.9899) = %v, want 1229", got)
	}
	if got := snapshotRate(175.57); got != 176 {
		t.Fatalf("snapshotRate(175.57) = %v, want 176", got)
	}
	if got := snapshotRate(0); got != 0 {
		t.Fatalf("snapshotRate(0) = %v, want 0", got)
	}
	if !strings.Contains(benchScript, "Math.round(RATE)") {
		t.Fatal("benchScript must round the arrival rate for k6")
	}
}

func TestAutoResolution(t *testing.T) {
	cases := []struct{ lo, maxStep, want int }{
		{0, 25, 1},
		{8, 25, 1},
		{50, 25, 5},
		{200, 25, 20},
		{1000, 25, 25},
		{400, 10, 10},
	}
	for _, c := range cases {
		if got := autoResolution(c.lo, c.maxStep); got != c.want {
			t.Fatalf("autoResolution(%d, %d) = %d, want %d", c.lo, c.maxStep, got, c.want)
		}
	}
}

func TestDeriveConfirmPassAtSameVU(t *testing.T) {
	// 25 failed once, the confirmation at 25 passed, then 50 confirmed the break.
	at, br, dips := derive([]results.Sample{
		sample(10, 200, 0),
		sample(25, 1200, 0),
		sample(25, 300, 0),
		sample(50, 1300, 0),
	}, 1000)
	if at != 25 {
		t.Fatalf("at-SLA = %.2f, want 25", at)
	}
	if br != 50 {
		t.Fatalf("break = %d, want 50", br)
	}
	if len(dips) != 0 {
		t.Fatalf("dips = %v, want none", dips)
	}
}

func TestDeriveFailureRateAndClean(t *testing.T) {
	_, br, dips := derive([]results.Sample{
		sample(10, 200, 0),
		sample(25, 200, 6),
		sample(50, 200, 0),
	}, 1000)
	if br != 0 {
		t.Fatalf("transient fail-rate break = %d, want clean", br)
	}
	if !reflect.DeepEqual(dips, []int{25}) {
		t.Fatalf("dips = %v, want [25]", dips)
	}

	at, br, dips := derive([]results.Sample{
		sample(10, 200, 0),
		sample(25, 200, 0),
	}, 1000)
	if br != 0 || at != 25 || len(dips) != 0 {
		t.Fatalf("clean run at=%.2f break=%d dips=%v", at, br, dips)
	}
}
