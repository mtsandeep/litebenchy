package report

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"litebenchy/internal/results"
)

func TestWriteCombined(t *testing.T) {
	dir := t.TempDir()
	repA := results.Report{
		Cell: "a", SLAms: 1000, Reps: 1,
		Runs: []results.Run{{Rep: 1, AtSLARPS: 100, BreakVUs: 0, Samples: []results.Sample{{VUs: 10, RPS: 100, P95Ms: 100}}}},
	}
	repB := results.Report{
		Cell: "b", SLAms: 1000, Reps: 1,
		Runs: []results.Run{{Rep: 1, AtSLARPS: 50, BreakVUs: 25, Samples: []results.Sample{{VUs: 10, RPS: 50, P95Ms: 200}}}},
	}
	path, err := WriteCombined(dir, []CombinedEntry{
		{Cell: "b", ReportPath: filepath.Join(dir, "b.html"), Report: repB},
		{Cell: "fail", Err: errors.New("deploy failed")},
		{Cell: "a", ReportPath: filepath.Join(dir, "a.html"), Report: repA},
	})
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	out := string(b)
	for _, want := range []string{"Benchmark summary", ">a<", ">b<", "deploy failed", "a.html", "b.html", "class=\"best\""} {
		if !strings.Contains(out, want) {
			t.Fatalf("combined report missing %q", want)
		}
	}
	if strings.Index(out, ">a<") > strings.Index(out, ">b<") {
		t.Fatal("successful rows should be sorted by at-SLA")
	}
}

func TestWriteIncludesTransientDip(t *testing.T) {
	rep := results.Report{
		GeneratedAt: time.Now(),
		Cell:        "go:postgres:write",
		SLAms:       1000,
		Reps:        1,
		Runs: []results.Run{{
			Rep: 1, AtSLARPS: 74.13, BreakVUs: 0, Dips: []int{25},
			Samples: []results.Sample{
				{VUs: 10, Reqs: 60, RPS: 17.91, P95Ms: 258},
				{VUs: 25, Reqs: 150, RPS: 36.78, P95Ms: 1104.9},
				{VUs: 50, Reqs: 250, RPS: 74.13, P95Ms: 272.5},
			},
		}},
	}
	path, err := Write(t.TempDir(), rep)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	out := string(b)
	for _, want := range []string{"Transient dip:", "25 VUs breached", "dip at 25 VUs ignored", "* transient dip"} {
		if !strings.Contains(out, want) {
			t.Fatalf("report missing %q", want)
		}
	}
}
