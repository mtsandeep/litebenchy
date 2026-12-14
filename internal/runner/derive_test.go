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

func rateSample(rate, rps, p95, fail float64, dropped int) results.Sample {
	return results.Sample{Rate: rate, RPS: rps, P95Ms: p95, FailPct: fail, Dropped: dropped}
}

func TestRateResolution(t *testing.T) {
	cases := []struct {
		lo      float64
		maxStep int
		want    float64
	}{
		{5, 50, 1},
		{10, 50, 1},
		{80, 50, 8},
		{400, 50, 40},
		{1000, 50, 50},
		{20, 50, 2},
	}
	for _, c := range cases {
		if got := rateResolution(c.lo, c.maxStep); got != c.want {
			t.Fatalf("rateResolution(%v, %d) = %v, want %v", c.lo, c.maxStep, got, c.want)
		}
	}
}

func TestMaxVUsForRate(t *testing.T) {
	cases := []struct {
		rate float64
		sla  int
		want int
	}{
		{10, 1000, 100},
		{1000, 1000, 1200},
		{5000, 1000, 4000},
		{0, 1000, 100},
	}
	for _, c := range cases {
		if got := maxVUsForRate(c.rate, c.sla); got != c.want {
			t.Fatalf("maxVUsForRate(%v, %d) = %d, want %d", c.rate, c.sla, got, c.want)
		}
	}
}

func TestRunnerLimited(t *testing.T) {
	// Server inside SLA but k6 dropped scheduled iterations: generator limit.
	if !runnerLimited(rateSample(100, 98, 200, 0, 12), 1000) {
		t.Fatal("dropped rate step should be runner-limited")
	}
	// Throughput far below schedule without drops: also a generator limit.
	if !runnerLimited(rateSample(100, 40, 200, 0, 0), 1000) {
		t.Fatal("underscheduled rate step should be runner-limited")
	}
	// Slow server: this is a real break, not a generator limit.
	if runnerLimited(rateSample(100, 40, 1500, 0, 12), 1000) {
		t.Fatal("over-SLA step must not be runner-limited")
	}
	// Schedule met (allowing for setup/teardown overhead).
	if runnerLimited(rateSample(100, 92, 200, 0, 0), 1000) {
		t.Fatal("on-schedule step must not be runner-limited")
	}
}

func TestDeriveRate(t *testing.T) {
	at, br, dips := deriveRate([]results.Sample{
		rateSample(10, 10, 200, 0, 0),
		rateSample(20, 20, 300, 0, 0),
		rateSample(40, 39, 1200, 0, 0),
	}, 1000)
	if at != 20 {
		t.Fatalf("at-SLA = %v, want 20", at)
	}
	if br != 40 {
		t.Fatalf("break = %v, want 40", br)
	}
	if len(dips) != 0 {
		t.Fatalf("dips = %v, want none", dips)
	}

	// A transient dip at 20 is ignored when 40 passes; break is clean.
	at, br, dips = deriveRate([]results.Sample{
		rateSample(10, 10, 200, 0, 0),
		rateSample(20, 20, 1300, 0, 0),
		rateSample(40, 40, 250, 0, 0),
	}, 1000)
	if br != 0 || at != 40 {
		t.Fatalf("dip run at=%v break=%v", at, br)
	}
	if !reflect.DeepEqual(dips, []float64{20}) {
		t.Fatalf("dips = %v, want [20]", dips)
	}

	// An underscheduled step is neither a pass nor a server break.
	at, br, dips = deriveRate([]results.Sample{
		rateSample(10, 10, 200, 0, 0),
		rateSample(20, 20, 250, 0, 0),
		rateSample(40, 8, 300, 0, 30),
	}, 1000)
	if br != 0 || at != 20 || len(dips) != 0 {
		t.Fatalf("runner-limited run at=%v break=%v dips=%v", at, br, dips)
	}
}
