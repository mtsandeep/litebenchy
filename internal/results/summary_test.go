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
