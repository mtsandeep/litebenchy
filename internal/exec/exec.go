package exec

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"net/http"
	"net/url"
	"strings"
	"time"

	"litebenchy/internal/config"
	"litebenchy/internal/litebin"
	"litebenchy/internal/report"
	"litebenchy/internal/results"
	"litebenchy/internal/runner"
	"litebenchy/internal/suite"
)

// Mode selects the executor path.
type Mode string

const (
	ModeURL   Mode = "url"
	ModeSuite Mode = "suite"
	ModeQuick Mode = "quick"
)

// Target is one URL-mode target.
type Target struct {
	URL           string
	Label         string
	Method        string
	Body          string
	Headers       []string
	Cookies       []string
	Basic         string
	PreAuthURL    string
	PreAuthMethod string
	PreAuthBody   string
	Hosts         []string
}

// Plan is a complete run plan.
type Plan struct {
	Mode     Mode
	Targets  []Target
	Cells    []suite.Cell
	Profile  suite.Profile
	Server   string
	Token    string
	Meta     litebin.Meta
	Quick    *Quick
	OutDir   string
	K6Path   string
	Insecure bool
	Cleanup  bool
}

// Event is emitted as a plan progresses.
type Event struct {
	Index      int
	Total      int
	Cell       string
	Stage      string // cleanup, deploy, health, warm, run, report, delete, skip, error
	Message    string
	Rep        int
	Sample     *results.Sample
	ReportPath string
	Err        error
}

// Result is one completed cell.
type Result struct {
	Cell          string
	ReportPath    string
	Report        results.Report
	Elapsed       time.Duration
	Aborted       bool
	Gate          bool
	Rate          float64
	AchievedRPS   float64
	Pass          bool
	RunnerLimited bool
	Score         *results.Score
	Err           error
}

// Default gates step 10 rps at a time and stop at 50 rps: above that a local
// machine is often the bottleneck, not the server. An uncapped run keeps
// ramping each gate until the server (or k6) breaks.
const (
	quickLocalGateMaxRPS  = 50
	quickLocalGateStepRPS = 10
	quickLocalGateBudget  = 180

	// Uncapped phase budgets (seconds). The heavy and gate ramps are bounded
	// by a confirmed break; these are safety stops, not capacity limits.
	quickUncappedHeavyBudget = 1800
	quickUncappedGateBudget  = 420
)

// Quick is the one-click Litebenchy profile.
type Quick struct {
	Mix         results.Mix
	ThinkSec    float64
	SLAms       int
	Auto        results.AutoInfo
	Duration    string
	SampleLimit int

	// Uncapped ramps every phase with an arrival-rate sweep instead of the
	// bounded local gate ladder, so the server, not the local machine, sets the
	// capacity.
	Uncapped  bool
	RateStart int
	RateStep  int
	RateMax   int
}

// DefaultQuick returns the reference mix and auto sweep used by "Run litebenchy".
func DefaultQuick() Quick {
	return Quick{
		Mix:         results.Mix{Light: 0.70, DBRead: 0.10, DBWrite: 0.10, Heavy: 0.10},
		ThinkSec:    5,
		SLAms:       1000,
		Auto:        results.AutoInfo{Start: 1, Step: 25, Max: 2000, Confirm: 1, BudgetSec: 1800},
		Duration:    "10s",
		SampleLimit: 32,
		RateStart:   10,
		RateStep:    50,
		RateMax:     5000,
	}
}

func cfgFor(plan Plan, label, targetURL, method, body string, t Target) config.Config {
	return config.Config{
		TargetURL:     targetURL,
		Cell:          label,
		SLAms:         plan.Profile.SLAms,
		Think:         plan.Profile.Think,
		RealThink:     plan.Profile.RealThink,
		SampleLimit:   plan.Profile.SampleLimit,
		VUs:           plan.Profile.VUs,
		Duration:      plan.Profile.Duration,
		Reps:          plan.Profile.Reps,
		PreVUs:        50,
		MaxVUs:        300,
		OutDir:        plan.OutDir,
		K6Path:        plan.K6Path,
		Insecure:      plan.Insecure,
		Method:        method,
		Body:          body,
		Headers:       t.Headers,
		Cookies:       t.Cookies,
		Basic:         t.Basic,
		PreAuthURL:    t.PreAuthURL,
		PreAuthMethod: t.PreAuthMethod,
		PreAuthBody:   t.PreAuthBody,
		Hosts:         t.Hosts,
	}
}

func cellPhases(c suite.Cell) []suite.Phase {
	if len(c.Phases) > 0 {
		return c.Phases
	}
	return []suite.Phase{{Mode: c.Mode, Path: c.Path, Method: c.Method}}
}

func phaseLabel(c suite.Cell, p suite.Phase) string {
	if len(c.Phases) > 0 && p.Mode != "" {
		return c.Label + ":" + p.Mode
	}
	return c.Label
}

// Run executes a plan sequentially. Cell failures are returned as results; only
// setup errors (client/meta) stop the whole plan.
func Run(ctx context.Context, plan Plan, onEvent func(Event)) ([]Result, error) {
	emit := func(e Event) {
		if onEvent != nil {
			onEvent(e)
		}
	}

	if plan.Mode == ModeURL {
		out := make([]Result, 0, len(plan.Targets))
		for i, t := range plan.Targets {
			if ctx.Err() != nil {
				out = append(out, abortedTargets(plan.Targets, i)...)
				return out, ctx.Err()
			}
			label := targetLabel(t)
			method := strings.ToUpper(strings.TrimSpace(t.Method))
			if method == "" {
				method = http.MethodGet
			}
			emit(Event{Index: i + 1, Total: len(plan.Targets), Cell: label, Stage: "run", Message: "starting"})
			start := time.Now()
			info := fetchRuntimeInfo(ctx, originOf(t.URL), plan.Insecure)
			cfg := cfgFor(plan, label, t.URL, method, t.Body, t)
			rep, err := runner.RunWithProgress(ctx, cfg, func(ev runner.Event) {
				emit(Event{Index: i + 1, Total: len(plan.Targets), Cell: label, Stage: "run", Rep: ev.Rep, Sample: ev.Sample})
			})
			rep.Runtime = info
			res := Result{Cell: label, Report: rep, Err: err}
			if err == nil {
				path, werr := report.Write(plan.OutDir, rep)
				res.ReportPath, res.Err = path, werr
			}
			res.Elapsed = time.Since(start)
			if err != nil && ctx.Err() != nil {
				res.Aborted = true
			}
			emit(Event{Index: i + 1, Total: len(plan.Targets), Cell: label, Stage: stageForResult(res), ReportPath: res.ReportPath, Err: res.Err})
			out = append(out, res)
			if ctx.Err() != nil {
				out = append(out, abortedTargets(plan.Targets, i+1)...)
				return out, ctx.Err()
			}
		}
		return out, nil
	}

	if plan.Mode == ModeQuick {
		return runQuick(ctx, plan, emit)
	}

	client, err := litebin.New(plan.Server, plan.Token, plan.Insecure)
	if err != nil {
		return nil, err
	}
	meta := plan.Meta
	if meta.Domain == "" {
		meta, err = client.Meta(ctx)
		if err != nil {
			return nil, err
		}
	}

	out := make([]Result, 0, len(plan.Cells))
	for i, cell := range plan.Cells {
		if ctx.Err() != nil {
			out = append(out, abortedSuite(plan.Cells, i, 0, true)...)
			return out, ctx.Err()
		}
		label := cell.Label
		projectID := cell.ProjectID()
		emit(Event{Index: i + 1, Total: len(plan.Cells), Cell: label, Stage: "pre-cleanup", Message: "removing stale project"})
		_ = client.DeleteProject(ctx, projectID)

		emit(Event{Index: i + 1, Total: len(plan.Cells), Cell: label, Stage: "deploy", Message: "deploying " + cell.Image})
		var deploy litebin.DeployResult
		var deployErr error
		if compose := suite.Compose(cell); compose != "" {
			deploy, deployErr = client.DeployCompose(ctx, projectID, compose)
		} else {
			deploy, deployErr = client.DeployImage(ctx, projectID, cell.Image, 8080)
		}
		if deployErr != nil {
			emit(Event{Index: i + 1, Total: len(plan.Cells), Cell: label, Stage: "error", Err: deployErr})
			cleanup(client, projectID)
			if ctx.Err() != nil {
				out = append(out, abortedSuite(plan.Cells, i, 0, true)...)
				return out, ctx.Err()
			}
			out = append(out, Result{Cell: label, Err: deployErr})
			continue
		}

		emit(Event{Index: i + 1, Total: len(plan.Cells), Cell: label, Stage: "health", Message: "waiting for running + /health"})
		p, waitErr := client.WaitRunning(ctx, projectID, 4*time.Minute)
		if waitErr != nil {
			emit(Event{Index: i + 1, Total: len(plan.Cells), Cell: label, Stage: "error", Err: waitErr})
			cleanup(client, projectID)
			if ctx.Err() != nil {
				out = append(out, abortedSuite(plan.Cells, i, 0, true)...)
				return out, ctx.Err()
			}
			out = append(out, Result{Cell: label, Err: waitErr})
			continue
		}
		base := client.URL(meta, p)
		if deploy.URL != nil && strings.TrimSpace(*deploy.URL) != "" {
			base = strings.TrimRight(strings.TrimSpace(*deploy.URL), "/")
		}
		if err := waitHealthy(ctx, base, cell, plan.Insecure); err != nil {
			emit(Event{Index: i + 1, Total: len(plan.Cells), Cell: label, Stage: "error", Err: err})
			cleanup(client, projectID)
			if ctx.Err() != nil {
				out = append(out, abortedSuite(plan.Cells, i, 0, true)...)
				return out, ctx.Err()
			}
			out = append(out, Result{Cell: label, Err: err})
			continue
		}
		cellInfo := fetchRuntimeInfo(ctx, base, plan.Insecure)

		for j, phase := range cellPhases(cell) {
			plabel := phaseLabel(cell, phase)
			warmMsg, runMsg := "warming the test path", "starting measured run"
			if len(cell.Phases) > 0 {
				warmMsg = "warming the " + phase.Mode + " path"
				runMsg = "starting " + phase.Mode + " run"
			}
			emit(Event{Index: i + 1, Total: len(plan.Cells), Cell: plabel, Stage: "warm", Message: warmMsg})
			phaseStart := time.Now()
			warmup(ctx, base, suite.Cell{Mode: phase.Mode, Path: phase.Path, Method: phase.Method}, plan.Insecure)

			targetURL := joinURL(base, phase.Path)
			emit(Event{Index: i + 1, Total: len(plan.Cells), Cell: plabel, Stage: "run", Message: runMsg})
			cfg := cfgFor(plan, plabel, targetURL, phase.Method, "", Target{})
			rep, runErr := runner.RunWithProgress(ctx, cfg, func(ev runner.Event) {
				emit(Event{Index: i + 1, Total: len(plan.Cells), Cell: plabel, Stage: "run", Rep: ev.Rep, Sample: ev.Sample})
			})
			rep.Runtime = cellInfo
			res := Result{Cell: plabel, Report: rep, Err: runErr}
			if runErr == nil {
				path, werr := report.Write(plan.OutDir, rep)
				res.ReportPath, res.Err = path, werr
			}
			res.Elapsed = time.Since(phaseStart)
			if runErr != nil && ctx.Err() != nil {
				res.Aborted = true
			}
			emit(Event{Index: i + 1, Total: len(plan.Cells), Cell: plabel, Stage: stageForResult(res), ReportPath: res.ReportPath, Err: res.Err})
			out = append(out, res)

			if ctx.Err() != nil {
				emit(Event{Index: i + 1, Total: len(plan.Cells), Cell: label, Stage: "delete", Message: "removing project + volumes"})
				cleanup(client, projectID)
				out = append(out, abortedSuite(plan.Cells, i, j, false)...)
				return out, ctx.Err()
			}
		}

		emit(Event{Index: i + 1, Total: len(plan.Cells), Cell: label, Stage: "delete", Message: "removing project + volumes"})
		cleanup(client, projectID)
	}
	return out, nil
}

func targetLabel(t Target) string {
	if label := strings.TrimSpace(t.Label); label != "" {
		return label
	}
	return "target"
}

// abortedTargets fills in the URL targets that never ran after a cancellation.
func abortedTargets(targets []Target, from int) []Result {
	out := make([]Result, 0, len(targets)-from)
	for _, t := range targets[from:] {
		out = append(out, Result{Cell: targetLabel(t), Aborted: true, Err: context.Canceled})
	}
	return out
}

// abortedSuite fills in the suite phases that never ran after a cancellation.
// fromPhase is included when includePhase is true, otherwise it is skipped.
func abortedSuite(cells []suite.Cell, fromCell, fromPhase int, includePhase bool) []Result {
	var out []Result
	for ci := fromCell; ci < len(cells); ci++ {
		phases := cellPhases(cells[ci])
		start := 0
		if ci == fromCell {
			start = fromPhase
			if !includePhase {
				start = fromPhase + 1
			}
		}
		for pi := start; pi < len(phases); pi++ {
			out = append(out, Result{Cell: phaseLabel(cells[ci], phases[pi]), Aborted: true, Err: context.Canceled})
		}
	}
	return out
}

func stageForResult(r Result) string {
	if r.Err != nil {
		return "error"
	}
	return "done"
}

func cleanup(client *litebin.Client, projectID string) {
	cctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	_ = client.DeleteProject(cctx, projectID)
}

func joinURL(base, path string) string {
	return strings.TrimRight(base, "/") + path
}

func originOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return raw
	}
	return u.Scheme + "://" + u.Host
}

// fetchRuntimeInfo reads the fixture's self-reported config. Targets without
// /info (any normal app) are ignored.
func fetchRuntimeInfo(ctx context.Context, base string, insecure bool) *results.RuntimeInfo {
	c := httpClient(insecure)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, joinURL(base, "/info"), nil)
	if err != nil {
		return nil
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	var info results.RuntimeInfo
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		return nil
	}
	return &info
}

func httpClient(insecure bool) *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	if insecure {
		tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} // #nosec G402 - explicit opt-in
	}
	return &http.Client{Timeout: 15 * time.Second, Transport: tr}
}

func waitHealthy(ctx context.Context, base string, cell suite.Cell, insecure bool) error {
	c := httpClient(insecure)
	health := joinURL(base, "/health")
	deadline := time.Now().Add(2 * time.Minute)
	var last error
	for time.Now().Before(deadline) {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, health, nil)
		resp, err := c.Do(req)
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				if cell.DB != "none" {
					probe := joinURL(base, "/db?id=1")
					preq, _ := http.NewRequestWithContext(ctx, http.MethodGet, probe, nil)
					r, perr := c.Do(preq)
					if perr == nil {
						r.Body.Close()
						if r.StatusCode >= 200 && r.StatusCode < 300 {
							return nil
						}
					}
				} else {
					return nil
				}
			}
			last = fmt.Errorf("health returned HTTP %d", resp.StatusCode)
		} else {
			last = err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
	if last == nil {
		last = fmt.Errorf("health check timed out")
	}
	return fmt.Errorf("target not healthy: %w", last)
}

func warmup(ctx context.Context, base string, cell suite.Cell, insecure bool) {
	c := httpClient(insecure)
	n := 8
	if cell.Mode == "write" {
		n = 5
	}
	for i := 0; i < n; i++ {
		path := strings.ReplaceAll(cell.Path, "{id}", fmt.Sprintf("%d", 1+rand.Intn(10000)))
		req, _ := http.NewRequestWithContext(ctx, cell.Method, joinURL(base, path), nil)
		resp, err := c.Do(req)
		if err == nil {
			resp.Body.Close()
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(40 * time.Millisecond):
		}
	}
}

// runQuick deploys Go + SQLite once, measures heavy capacity with an auto-VU
// sweep (or an arrival-rate ramp when uncapped), then checks the light/DB
// gates: a 10→50 rps step locally, or a ramp to the break when uncapped.
func runQuick(ctx context.Context, plan Plan, emit func(Event)) ([]Result, error) {
	q := plan.Quick
	if q == nil {
		def := DefaultQuick()
		q = &def
	}
	client, err := litebin.New(plan.Server, plan.Token, plan.Insecure)
	if err != nil {
		return nil, err
	}
	meta := plan.Meta
	if meta.Domain == "" {
		meta, err = client.Meta(ctx)
		if err != nil {
			return nil, err
		}
	}

	cell := suite.QuickCell()
	projectID := cell.ProjectID()
	emit(Event{Index: 1, Total: 4, Cell: cell.Label, Stage: "pre-cleanup", Message: "removing stale project"})
	_ = client.DeleteProject(ctx, projectID)
	emit(Event{Index: 1, Total: 4, Cell: cell.Label, Stage: "deploy", Message: "deploying " + cell.Image})
	deploy, deployErr := client.DeployCompose(ctx, projectID, suite.Compose(cell))
	if deployErr != nil {
		emit(Event{Index: 1, Total: 4, Cell: cell.Label, Stage: "error", Err: deployErr})
		cleanup(client, projectID)
		return []Result{{Cell: cell.Label, Err: deployErr}}, nil
	}
	emit(Event{Index: 1, Total: 4, Cell: cell.Label, Stage: "health", Message: "waiting for running + /health"})
	p, waitErr := client.WaitRunning(ctx, projectID, 4*time.Minute)
	if waitErr != nil {
		emit(Event{Index: 1, Total: 4, Cell: cell.Label, Stage: "error", Err: waitErr})
		cleanup(client, projectID)
		return []Result{{Cell: cell.Label, Err: waitErr}}, nil
	}
	base := client.URL(meta, p)
	if deploy.URL != nil && strings.TrimSpace(*deploy.URL) != "" {
		base = strings.TrimRight(strings.TrimSpace(*deploy.URL), "/")
	}
	if err := waitHealthy(ctx, base, cell, plan.Insecure); err != nil {
		emit(Event{Index: 1, Total: 4, Cell: cell.Label, Stage: "error", Err: err})
		cleanup(client, projectID)
		return []Result{{Cell: cell.Label, Err: err}}, nil
	}
	info := fetchRuntimeInfo(ctx, base, plan.Insecure)
	out := make([]Result, 0, 4)

	// Heavy anchors the score: VU auto locally, rate auto when uncapped.
	emit(Event{Index: 1, Total: 4, Cell: "quick:heavy", Stage: "warm", Message: "warming the heavy path"})
	warmup(ctx, base, suite.Cell{Mode: "heavy", Path: "/heavy", Method: "GET"}, plan.Insecure)
	heavyCfg := quickCfg(plan, "quick:heavy", joinURL(base, "/heavy"), "GET")
	heavyMsg := "auto VUs until p95 > SLA"
	if q.Uncapped {
		heavyCfg.AutoRPS = true
		heavyCfg.AutoBudgetSec = quickUncappedHeavyBudget
		heavyMsg = fmt.Sprintf("ramp %d rps ×2 until p95 > SLA", q.RateStart)
	} else {
		heavyCfg.AutoVUs = true
		heavyCfg.VUStart = q.Auto.Start
		heavyCfg.VUStep = q.Auto.Step
		heavyCfg.VUMax = q.Auto.Max
		heavyCfg.VUConfirm = q.Auto.Confirm
		heavyCfg.AutoBudgetSec = q.Auto.BudgetSec
	}
	emit(Event{Index: 1, Total: 4, Cell: "quick:heavy", Stage: "run", Message: heavyMsg})
	heavyStart := time.Now()
	heavyRep, runErr := runner.RunWithProgress(ctx, heavyCfg, func(ev runner.Event) {
		emit(Event{Index: 1, Total: 4, Cell: "quick:heavy", Stage: "run", Rep: ev.Rep, Sample: ev.Sample})
	})
	heavyRep.Runtime = info
	heavyRes := Result{Cell: "quick:heavy", Report: heavyRep, Err: runErr, Elapsed: time.Since(heavyStart)}
	if runErr != nil {
		heavyRes.Aborted = ctx.Err() != nil
		emit(Event{Index: 1, Total: 4, Cell: "quick:heavy", Stage: "error", Err: runErr})
		cleanup(client, projectID)
		return []Result{heavyRes}, runErr
	}

	h := heavyCapacity(heavyRep)
	heavyVUs := 0
	if heavyRep.Auto != nil {
		heavyVUs = heavyRep.Auto.LastPassVUs
	}
	totalRate := 0.0
	if q.Mix.Heavy > 0 {
		totalRate = h / q.Mix.Heavy
	}
	gates := make([]results.Gate, 0, 3)
	qualified := h > 0 && totalRate > 0
	runnerLimited := heavyRep.Auto != nil && heavyRep.Auto.RunnerLimited
	gatesCapped := false

	if totalRate > 0 {
		lightTarget := math.Round(totalRate * q.Mix.Light)
		dbReadTarget := math.Round(totalRate * q.Mix.DBRead)
		dbWriteTarget := math.Round(totalRate * q.Mix.DBWrite)

		// Let the server drain after the heavy sweep before the gate checks. A
		// saturated heavy step can leave a multi-second backlog; 5 s was not
		// enough on a 2 vCPU box.
		time.Sleep(15 * time.Second)
		lightRes, lightGate := runQuickGate(ctx, plan, base, 2, "light", "/hello", "GET", lightTarget, info, emit)
		out = append(out, lightRes)
		gates = append(gates, lightGate)
		qualified = qualified && lightGate.Pass && lightRes.Err == nil
		runnerLimited = runnerLimited || lightGate.RunnerLimited

		time.Sleep(2 * time.Second)
		readRes, readGate := runQuickGate(ctx, plan, base, 3, "db-read", "/db?id={id}", "GET", dbReadTarget, info, emit)
		out = append(out, readRes)
		gates = append(gates, readGate)
		qualified = qualified && readGate.Pass && readRes.Err == nil
		runnerLimited = runnerLimited || readGate.RunnerLimited

		time.Sleep(2 * time.Second)
		writeRes, writeGate := runQuickGate(ctx, plan, base, 4, "db-write", "/write", "POST", dbWriteTarget, info, emit)
		out = append(out, writeRes)
		gates = append(gates, writeGate)
		qualified = qualified && writeGate.Pass && writeRes.Err == nil
		runnerLimited = runnerLimited || writeGate.RunnerLimited

		if !q.Uncapped {
			gatesCapped = lightGate.Capped || readGate.Capped || writeGate.Capped
		}
	} else {
		gates = append(gates,
			results.Gate{Name: "light"},
			results.Gate{Name: "db-read"},
			results.Gate{Name: "db-write"},
		)
	}

	heavyStopped := ""
	if heavyRep.Auto != nil {
		heavyStopped = heavyRep.Auto.StoppedReason
	}
	score := results.Score{
		Value:         quickScore(h, q.ThinkSec, q.Mix.Heavy),
		HeavyRPS:      round2(h),
		HeavyVUs:      heavyVUs,
		HeavyStopped:  heavyStopped,
		ThinkSec:      q.ThinkSec,
		Mix:           q.Mix,
		Gates:         gates,
		Qualified:     qualified,
		GatesCapped:   gatesCapped,
		Uncapped:      q.Uncapped,
		RunnerLimited: runnerLimited,
	}
	heavyRep.Score = &score
	heavyRes.Score = &score
	heavyRes.Report = heavyRep
	if path, werr := report.Write(plan.OutDir, heavyRep); werr == nil {
		heavyRes.ReportPath = path
	} else {
		heavyRes.Err = werr
	}
	out = append([]Result{heavyRes}, out...)

	emit(Event{Index: 1, Total: 4, Cell: cell.Label, Stage: "delete", Message: "removing project + volumes"})
	cleanup(client, projectID)
	return out, nil
}

func quickCfg(plan Plan, label, targetURL, method string) config.Config {
	q := plan.Quick
	if q == nil {
		def := DefaultQuick()
		q = &def
	}
	return config.Config{
		TargetURL:   targetURL,
		Cell:        label,
		SLAms:       q.SLAms,
		Think:       0.2,
		RealThink:   q.ThinkSec,
		SampleLimit: q.SampleLimit,
		VUs:         []int{q.Auto.Start},
		Duration:    q.Duration,
		Reps:        1,
		PreVUs:      100,
		MaxVUs:      1000,
		VUConfirm:   q.Auto.Confirm,
		RateStart:   q.RateStart,
		RateStep:    q.RateStep,
		RateMax:     q.RateMax,
		OutDir:      plan.OutDir,
		K6Path:      plan.K6Path,
		Insecure:    plan.Insecure,
		Method:      method,
	}
}

// heavyCapacity is the heavy phase's passing capacity: the last confirmed
// arrival rate for an uncapped ramp, or the at-SLA throughput of the VU sweep.
func heavyCapacity(rep results.Report) float64 {
	if rep.Auto != nil && rep.Auto.LastPassRate > 0 {
		return rep.Auto.LastPassRate
	}
	h, _ := rep.Summary()
	return h
}

// gateRamp describes one gate's arrival-rate sweep.
type gateRamp struct {
	start     float64
	max       float64
	step      float64
	linear    bool
	display   float64 // rate shown in the phase table
	budgetSec int
}

// runQuickGate measures one standard-load gate. The default run steps 10, 20,
// 30… up to 50 req/s; an uncapped run ramps until the server breaks and
// reports the capacity against the mix-implied target.
func runQuickGate(ctx context.Context, plan Plan, base string, index int, name, path, method string, target float64, info *results.RuntimeInfo, emit func(Event)) (Result, results.Gate) {
	label := "quick:" + name
	if target < 1 {
		return Result{Cell: label, Gate: true, Rate: target, Err: fmt.Errorf("mix target below 1 req/s; gate not measurable")},
			results.Gate{Name: name, TargetRPS: round2(target)}
	}

	uncapped := planQuickUncapped(plan)
	goal := math.Min(target, quickLocalGateMaxRPS)
	spec := gateRamp{
		start:     quickLocalGateStepRPS,
		max:       quickLocalGateMaxRPS,
		step:      quickLocalGateStepRPS,
		linear:    true,
		display:   goal,
		budgetSec: quickLocalGateBudget,
	}
	if uncapped {
		maxRate := float64(5000)
		step := 50.0
		if plan.Quick != nil {
			if plan.Quick.RateMax > 0 {
				maxRate = float64(plan.Quick.RateMax)
			}
			if plan.Quick.RateStep > 0 {
				step = float64(plan.Quick.RateStep)
			}
		}
		spec = gateRamp{
			start:     quickLocalGateStepRPS,
			max:       maxRate,
			step:      step,
			display:   target,
			budgetSec: quickUncappedGateBudget,
		}
		goal = target
	}
	if target < spec.start {
		spec.start = math.Max(1, math.Floor(target))
	}
	if spec.max < spec.start {
		spec.max = spec.start
	}

	res := runQuickRamp(ctx, plan, base, label, path, method, spec, info, index, emit)
	g := results.Gate{Name: name, TargetRPS: round2(target), Capped: target > spec.max}
	if res.Report.Auto != nil {
		g.RunnerLimited = res.Report.Auto.RunnerLimited
	}
	if s, ok := bestRateSample(res.Report); ok {
		g.RPS = round2(s.Rate)
		g.AchievedRPS = s.RPS
		g.P95Ms = s.P95Ms
		g.FailPct = s.FailPct
		g.Dropped = s.Dropped
	}
	g.Pass = g.RPS > 0 && g.RPS >= goal
	// A runner limit above the gate's goal does not invalidate a pass.
	if g.Pass {
		g.RunnerLimited = false
	}
	res.Pass = g.Pass
	res.RunnerLimited = g.RunnerLimited
	return res, g
}

func planQuickUncapped(plan Plan) bool {
	return plan.Quick != nil && plan.Quick.Uncapped
}

// runQuickRamp runs a bounded arrival-rate sweep and returns the last passing
// step. A linear sweep adds spec.step each time; a doubling sweep refines a
// failure with min(spec.step, 10% of the last pass).
func runQuickRamp(ctx context.Context, plan Plan, base, label, path, method string, spec gateRamp, info *results.RuntimeInfo, index int, emit func(Event)) Result {
	cfg := quickCfg(plan, label, joinURL(base, path), method)
	cfg.AutoRPS = true
	cfg.RateLinear = spec.linear
	cfg.RateStart = int(math.Max(1, math.Floor(spec.start)))
	cfg.RateMax = int(math.Ceil(spec.max))
	cfg.RateStep = int(math.Round(spec.step))
	cfg.AutoBudgetSec = spec.budgetSec
	warmup(ctx, base, suite.Cell{Mode: label, Path: path, Method: method}, plan.Insecure)
	msg := fmt.Sprintf("ramp %.0f req/s ×2 until break", spec.start)
	if spec.linear {
		msg = fmt.Sprintf("ramp %.0f→%.0f req/s (+%.0f)", spec.start, spec.max, spec.step)
	}
	emit(Event{Index: index, Total: 4, Cell: label, Stage: "run", Message: msg})
	start := time.Now()
	rep, err := runner.RunWithProgress(ctx, cfg, func(ev runner.Event) {
		emit(Event{Index: index, Total: 4, Cell: label, Stage: "run", Rep: ev.Rep, Sample: ev.Sample})
	})
	rep.Runtime = info
	res := Result{
		Cell: label, Report: rep, Err: err, Gate: true, Rate: spec.display,
		Elapsed: time.Since(start),
	}
	if s, ok := bestRateSample(rep); ok {
		res.Pass, res.AchievedRPS = s.Pass, s.Rate
	}
	if rep.Auto != nil {
		res.RunnerLimited = rep.Auto.RunnerLimited
	}
	if err == nil {
		if p, werr := report.Write(plan.OutDir, rep); werr == nil {
			res.ReportPath = p
		} else {
			res.Err = werr
		}
	}
	emit(Event{Index: index, Total: 4, Cell: label, Stage: stageForResult(res), ReportPath: res.ReportPath, Err: res.Err})
	return res
}

// bestRateSample returns the highest-rate passing sample, or the highest-rate
// sample when none passed, for display and gate metrics.
func bestRateSample(rep results.Report) (results.Sample, bool) {
	var best, highest results.Sample
	foundPass, foundAny := false, false
	for _, run := range rep.Runs {
		for _, s := range run.Samples {
			if s.Rate <= 0 {
				continue
			}
			if !foundAny || s.Rate > highest.Rate {
				highest, foundAny = s, true
			}
			if s.Pass && (!foundPass || s.Rate > best.Rate) {
				best, foundPass = s, true
			}
		}
	}
	if foundPass {
		return best, true
	}
	return highest, foundAny
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

// quickScore turns heavy RPS into estimated concurrent standard users.
func quickScore(heavyRPS, thinkSec, heavyShare float64) int {
	if heavyRPS <= 0 || thinkSec <= 0 || heavyShare <= 0 {
		return 0
	}
	users := heavyRPS * thinkSec / heavyShare
	return int(math.Round(users/10) * 10)
}
