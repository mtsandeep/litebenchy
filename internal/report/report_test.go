package report

import (
	"context"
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
	path, err := WriteCombined(dir, 3*time.Minute+20*time.Second, []CombinedEntry{
		{Cell: "b", ReportPath: filepath.Join(dir, "b.html"), Report: repB, Elapsed: 65 * time.Second},
		{Cell: "fail", Err: errors.New("deploy failed")},
		{Cell: "a", ReportPath: filepath.Join(dir, "a.html"), Report: repA, Elapsed: 30 * time.Second},
	})
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	out := string(b)
	for _, want := range []string{"Benchmark summary", ">a<", ">b<", "deploy failed", "a.html", "b.html", "class=\"best\"", "total 3m20s", "1m05s", "30s"} {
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

func TestWriteIncludesScore(t *testing.T) {
	rep := results.Report{
		GeneratedAt: time.Now(),
		Cell:        "quick:heavy",
		SLAms:       1000,
		Reps:        1,
		Runs: []results.Run{{
			Rep: 1, AtSLARPS: 48, BreakVUs: 35,
			Samples: []results.Sample{
				{VUs: 10, RPS: 9, P95Ms: 100},
				{VUs: 35, RPS: 48, P95Ms: 200},
				{VUs: 60, RPS: 70, P95Ms: 1800},
			},
		}},
		Score: &results.Score{
			Value: 2400, HeavyRPS: 48, HeavyVUs: 35, ThinkSec: 5,
			Mix: results.Mix{Light: 0.70, DBRead: 0.10, DBWrite: 0.10, Heavy: 0.10},
			Gates: []results.Gate{
				{Name: "light", RPS: 336, AchievedRPS: 331, P95Ms: 45, Pass: true},
				{Name: "db-read", RPS: 48, AchievedRPS: 47, P95Ms: 80, Pass: true},
				{Name: "db-write", RPS: 48, AchievedRPS: 46, P95Ms: 120, Pass: true},
			},
			Qualified: true,
		},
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
	for _, want := range []string{"Litebenchy score: 2400", "qualified", "light", "db-read", "db-write", "PASS", "336.0 rps"} {
		if !strings.Contains(out, want) {
			t.Fatalf("report missing %q", want)
		}
	}
}

func TestWriteQuick(t *testing.T) {
	score := results.Score{
		Value: 2400, HeavyRPS: 48, HeavyVUs: 35, ThinkSec: 5,
		Mix: results.Mix{Light: 0.70, DBRead: 0.10, DBWrite: 0.10, Heavy: 0.10},
		Gates: []results.Gate{
			{Name: "light", RPS: 336, AchievedRPS: 331, P95Ms: 45, Pass: true},
			{Name: "db-read", RPS: 48, AchievedRPS: 47, P95Ms: 80, Pass: true},
		},
		Qualified: true,
	}
	entries := []QuickEntry{
		{Cell: "quick:heavy", ReportPath: "heavy.html", BreakVUs: 35, AchievedRPS: 48},
		{Cell: "quick:light", ReportPath: "light.html", Gate: true, Rate: 336, AchievedRPS: 331, Pass: true},
	}
	path, err := WriteQuick(t.TempDir(), 3*time.Minute, entries, score)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	out := string(b)
	for _, want := range []string{"Litebenchy score: 2400", "qualified", "quick:heavy", "quick:light", "heavy.html", "light.html", "PASS", "336.0"} {
		if !strings.Contains(out, want) {
			t.Fatalf("quick report missing %q", want)
		}
	}
}

func TestWriteQuickUncapped(t *testing.T) {
	score := results.Score{
		Value: 64000, HeavyRPS: 1280, ThinkSec: 5, Uncapped: true,
		HeavyStopped: "runner", RunnerLimited: true,
		Mix: results.Mix{Light: 0.70, DBRead: 0.10, DBWrite: 0.10, Heavy: 0.10},
		Gates: []results.Gate{
			{Name: "light", RPS: 8960, TargetRPS: 8960, AchievedRPS: 8960, P95Ms: 40, Pass: true},
			{Name: "db-read", RPS: 640, TargetRPS: 1280, AchievedRPS: 640, P95Ms: 400, RunnerLimited: true},
		},
		Qualified: false,
	}
	entries := []QuickEntry{
		{Cell: "quick:heavy", ReportPath: "heavy.html", AchievedRPS: 1280, BreakRate: 2560, AutoStop: "break"},
		{Cell: "quick:db-read", ReportPath: "db-read.html", Gate: true, Rate: 1280, AchievedRPS: 640, RunnerLimited: true},
	}
	path, err := WriteQuick(t.TempDir(), 12*time.Minute, entries, score)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	out := string(b)
	for _, want := range []string{"uncapped", "runner-limited", "lower bound", "LIMIT", "break 2560 rps", "1280.0"} {
		if !strings.Contains(out, want) {
			t.Fatalf("uncapped quick report missing %q", want)
		}
	}
}

func TestWriteRateRampReport(t *testing.T) {
	rep := results.Report{
		GeneratedAt: time.Now(),
		Cell:        "quick:heavy",
		SLAms:       1000,
		Reps:        1,
		Mode:        "auto-rate",
		Duration:    "10s",
		Auto: &results.AutoInfo{
			Unit: "rps", Start: 10, Step: 50, Max: 5000, Confirm: 1, BudgetSec: 600,
			LastPassRate: 1280, StoppedReason: "break",
		},
		Runs: []results.Run{{
			Rep: 1, AtSLARPS: 1280, BreakRate: 2560,
			Samples: []results.Sample{
				{Rate: 10, Reqs: 100, RPS: 10, P95Ms: 100, Pass: true},
				{Rate: 1280, Reqs: 12800, RPS: 1279, P95Ms: 200, Pass: true},
				{Rate: 2560, Reqs: 24000, RPS: 2400, P95Ms: 1400},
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
	for _, want := range []string{"auto-rate", "10 rps ×2", "step ≤ 50", "1280 rps", "2560.0 rps", "--auto-rate"} {
		if !strings.Contains(out, want) {
			t.Fatalf("rate report missing %q", want)
		}
	}
}

func TestWriteLinearRateReport(t *testing.T) {
	rep := results.Report{
		GeneratedAt: time.Now(),
		Cell:        "quick:light",
		SLAms:       1000,
		Reps:        1,
		Mode:        "auto-rate",
		Duration:    "10s",
		Auto: &results.AutoInfo{
			Unit: "rps", Linear: true, Start: 10, Step: 10, Max: 50, Confirm: 1,
			BudgetSec: 180, LastPassRate: 50, StoppedReason: "max",
		},
		Runs: []results.Run{{
			Rep: 1, AtSLARPS: 50,
			Samples: []results.Sample{
				{Rate: 10, Reqs: 100, RPS: 10, P95Ms: 40, Pass: true},
				{Rate: 20, Reqs: 200, RPS: 20, P95Ms: 45, Pass: true},
				{Rate: 30, Reqs: 300, RPS: 30, P95Ms: 50, Pass: true},
				{Rate: 40, Reqs: 400, RPS: 40, P95Ms: 55, Pass: true},
				{Rate: 50, Reqs: 500, RPS: 50, P95Ms: 60, Pass: true},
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
	for _, want := range []string{"10→50 rps (+10)", "step 10", "--rate-linear"} {
		if !strings.Contains(out, want) {
			t.Fatalf("linear rate report missing %q", want)
		}
	}
}

func TestWriteSnapshotHidesCharts(t *testing.T) {
	rep := results.Report{
		GeneratedAt: time.Now(),
		Cell:        "quick:light",
		SLAms:       1000,
		Mode:        "snapshot",
		Rate:        336,
		Reps:        1,
		Runs: []results.Run{{
			Rep: 1, AtSLARPS: 331,
			Samples: []results.Sample{{Rate: 336, RPS: 331, P95Ms: 45, Pass: true}},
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
	if strings.Contains(out, "Requests / sec vs VUs") {
		t.Fatal("snapshot report should not render VU charts")
	}
	if !strings.Contains(out, "snapshot") || !strings.Contains(out, "336.0 rps") {
		t.Fatal("snapshot report should show its mode and rate")
	}
}

func TestWriteCombinedAborted(t *testing.T) {
	dir := t.TempDir()
	done := results.Report{
		Cell: "done", SLAms: 1000, Reps: 1,
		Runs: []results.Run{{Rep: 1, AtSLARPS: 100, Samples: []results.Sample{{VUs: 10, RPS: 100, P95Ms: 200}}}},
	}
	path, err := WriteCombined(dir, 90*time.Second, []CombinedEntry{
		{Cell: "pending", Aborted: true, Err: context.Canceled},
		{Cell: "done", ReportPath: filepath.Join(dir, "done.html"), Report: done, Elapsed: 30 * time.Second},
	})
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	out := string(b)
	for _, want := range []string{"1 cancelled", "cancelled — did not run", ">pending<", "done.html"} {
		if !strings.Contains(out, want) {
			t.Fatalf("combined report missing %q", want)
		}
	}
	if strings.Index(out, ">done<") > strings.Index(out, ">pending<") {
		t.Fatal("cancelled rows should sort after finished rows")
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
	path, err := WriteCombined(dir, 0, []CombinedEntry{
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

func TestWriteRuntimeInfo(t *testing.T) {
	rep := results.Report{
		GeneratedAt: time.Now(),
		Cell:        "go:postgres:read",
		SLAms:       1000,
		Reps:        1,
		VUs:         []int{100},
		Runtime: &results.RuntimeInfo{
			Runtime: "go go1.26.2", CPU: 4, Workers: 4, Concurrency: "GOMAXPROCS 4",
			PoolPerWorker: 20, PoolTotal: 20, Database: "postgres 17.2",
			MaxConnections: 151, CPULimit: "unlimited", MemoryLimit: "unlimited",
		},
		Runs: []results.Run{{Rep: 1, AtSLARPS: 100, Samples: []results.Sample{{VUs: 100, RPS: 100, P95Ms: 200}}}},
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
	for _, want := range []string{"Runtime", "go go1.26.2", "4 cores", "GOMAXPROCS 4", "pool 20", "postgres 17.2"} {
		if !strings.Contains(out, want) {
			t.Fatalf("runtime report missing %q", want)
		}
	}
}

func TestWriteOverSLAShowsPeak(t *testing.T) {
	rep := results.Report{
		GeneratedAt: time.Now(),
		Cell:        "node:postgres:read",
		SLAms:       1000,
		Reps:        1,
		ElapsedSec:  125,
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
	for _, want := range []string{"no step met the SLA", "267.62", "1200.4", "none <small>over SLA</small>", "no rep met the SLA", "2m05s"} {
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
	path, err := WriteCombined(dir, 0, []CombinedEntry{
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
