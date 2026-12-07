package exec

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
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
	Cell       string
	ReportPath string
	Report     results.Report
	Elapsed    time.Duration
	Aborted    bool
	Err        error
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
