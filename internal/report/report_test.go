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

func TestWriteCombinedMarksDips(t *testing.T) {
	dir := t.TempDir()
	rep := results.Report{
		Cell: "node:postgres:read", SLAms: 1000, Reps: 1,
		Runs: []results.Run{{
			Rep: 1, AtSLARPS: 200, BreakVUs: 200, Dips: []int{100},
			Samples: []results.Sample{
				{VUs: 100, RPS: 150, P95Ms: 1100},
				{VUs: 150, RPS: 200, P95Ms: 500},
				{VUs: 200, RPS: 250, P95Ms: 1200},
			},
		}},
	}
	path, err := WriteCombined(dir, []CombinedEntry{
		{Cell: rep.Cell, ReportPath: filepath.Join(dir, "read.html"), Report: rep},
	})
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	out := string(b)
	for _, want := range []string{"200 VUs", "*", "transient dip at 100 VUs; a higher step passed", "transient dip at a lower VU step"} {
		if !strings.Contains(out, want) {
			t.Fatalf("combined report missing dip marker %q", want)
		}
	}
}

func TestWriteOverSLAShowsPeak(t *testing.T) {
	rep := results.Report{
		GeneratedAt: time.Now(),
		Cell:        "node:postgres:read",
		SLAms:       1000,
		Reps:        1,
		VUs:         []int{100, 200},
		Runs: []results.Run{{
			Rep: 1, AtSLARPS: 0, BreakVUs: 100,
			Samples: []results.Sample{
				{VUs: 100, RPS: 122.7, P95Ms: 1160.7},
				{VUs: 200, RPS: 267.62, P95Ms: 1200.4},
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
	for _, want := range []string{"no step met the SLA", "267.62", "1200.4", "none <small>over SLA</small>", "no rep met the SLA"} {
		if !strings.Contains(out, want) {
			t.Fatalf("over-SLA report missing %q", want)
		}
	}
	if strings.Contains(out, "0.00 rps") || strings.Contains(out, "no step held") {
		t.Fatalf("over-SLA report should not show an at-SLA zero:\n%s", out)
	}
}

func TestWriteCombinedOverSLA(t *testing.T) {
	dir := t.TempDir()
	pass := results.Report{
		Cell: "pass", SLAms: 1000, Reps: 1,
		Runs: []results.Run{{Rep: 1, AtSLARPS: 100, Samples: []results.Sample{{VUs: 10, RPS: 100, P95Ms: 200}}}},
	}
	over := results.Report{
		Cell: "over", SLAms: 1000, Reps: 1,
		Runs: []results.Run{{Rep: 1, AtSLARPS: 0, BreakVUs: 100, Samples: []results.Sample{
			{VUs: 100, RPS: 122.7, P95Ms: 1160.7},
			{VUs: 200, RPS: 267.62, P95Ms: 1200.4},
		}}},
	}
	path, err := WriteCombined(dir, []CombinedEntry{
		{Cell: "over", ReportPath: filepath.Join(dir, "over.html"), Report: over},
		{Cell: "pass", ReportPath: filepath.Join(dir, "pass.html"), Report: pass},
	})
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	out := string(b)
	for _, want := range []string{"no step met SLA", "none · 100 VUs already over SLA", "267.62", "1200.4", "over.html"} {
		if !strings.Contains(out, want) {
			t.Fatalf("combined report missing %q", want)
		}
	}
	if strings.Index(out, ">pass<") > strings.Index(out, ">over<") {
		t.Fatal("passing cells should rank before over-SLA cells")
	}
	if strings.Contains(out, ">0.00<") {
		t.Fatal("combined report should not show a zero at-SLA for over-SLA cells")
	}
}
