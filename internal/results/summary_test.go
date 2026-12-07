package results

import "testing"

func TestReportDipVUs(t *testing.T) {
	r := Report{Runs: []Run{
		{Dips: []int{25}},
		{Dips: []int{25, 50}},
		{},
	}}
	got := r.DipVUs()
	want := []int{25, 50}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("dips = %v, want %v", got, want)
	}
}

func TestSummaryUsesUpperMedianBreak(t *testing.T) {
	r := Report{Runs: []Run{
		{AtSLARPS: 10, BreakVUs: 0},
		{AtSLARPS: 20, BreakVUs: 0},
		{AtSLARPS: 30, BreakVUs: 25},
	}}
	at, br := r.Summary()
	if at != 20 || br != 0 {
		t.Fatalf("summary at=%.2f break=%d, want 20/clean", at, br)
	}

	r.Runs = []Run{
		{AtSLARPS: 10, BreakVUs: 0},
		{AtSLARPS: 20, BreakVUs: 100},
		{AtSLARPS: 30, BreakVUs: 100},
	}
	at, br = r.Summary()
	if at != 20 || br != 100 {
		t.Fatalf("summary at=%.2f break=%d, want 20/100", at, br)
	}
}

func TestBestObservedAndPassedSLA(t *testing.T) {
	samples := []Sample{
		{VUs: 100, RPS: 122.7, P95Ms: 1160.7},
		{VUs: 150, RPS: 186.75, P95Ms: 1149.6},
		{VUs: 200, RPS: 267.62, P95Ms: 1200.4},
	}
	vus, rps, p95, _ := BestObserved(samples)
	if vus != 200 || rps != 267.62 || p95 != 1200.4 {
		t.Fatalf("best observed = %d/%v/%v", vus, rps, p95)
	}
	r := Report{SLAms: 1000, Runs: []Run{{Rep: 1, Samples: samples}}}
	if r.PassedSLA() {
		t.Fatal("report should not have a passing step")
	}
	if got := r.LowestVU(); got != 100 {
		t.Fatalf("lowest VU = %d, want 100", got)
	}
	rv, rrps, rp95 := r.Peak()
	if rv != 200 || rrps != 267.62 || rp95 != 1200.4 {
		t.Fatalf("peak = %d/%v/%v", rv, rrps, rp95)
	}

	// A higher step recovering means the report did pass once.
	r.Runs[0].Samples = append(r.Runs[0].Samples, Sample{VUs: 50, RPS: 100, P95Ms: 200})
	if !r.PassedSLA() {
		t.Fatal("report with a passing step should report PassedSLA")
	}
}
