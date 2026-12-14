package runner

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"litebenchy/internal/config"
	"litebenchy/internal/results"
)

// benchScript is the k6 workload. It hits one URL with a cache-buster and a
// fixed think time so runs stay comparable.
const benchScript = `import http from 'k6/http';
import encoding from 'k6/encoding';
import { check, sleep } from 'k6';

const HOSTS = JSON.parse(__ENV.HOSTS_JSON || '{}');

const RATE = Number(__ENV.RATE || 0);
const OPTS = {
  insecureSkipTLSVerify: __ENV.INSECURE === '1',
  hosts: HOSTS,
};
if (RATE > 0) {
  OPTS.scenarios = {
    snapshot: {
      executor: 'constant-arrival-rate',
      rate: Math.round(RATE),
      timeUnit: '1s',
      duration: __ENV.DUR || '10s',
      preAllocatedVUs: Number(__ENV.PRE_VUS || 50),
      maxVUs: Number(__ENV.MAX_VUS || 300),
    },
  };
} else {
  OPTS.vus = Number(__ENV.VUS || 5);
  OPTS.duration = __ENV.DUR || '10s';
}
export const options = OPTS;

const URL = __ENV.URL;
const METHOD = (__ENV.METHOD || 'GET').toUpperCase();
const BODY = __ENV.BODY || null;
const HEADERS = JSON.parse(__ENV.AUTH_HEADERS || '{}');
const STATIC_COOKIES = JSON.parse(__ENV.AUTH_COOKIES || '{}');
const PREAUTH_URL = __ENV.PREAUTH_URL || '';
const PREAUTH_METHOD = (__ENV.PREAUTH_METHOD || 'GET').toUpperCase();
const PREAUTH_BODY = __ENV.PREAUTH_BODY || '';

export function setup() {
  const cookies = Object.assign({}, STATIC_COOKIES);
  if (PREAUTH_URL) {
    const res = http.request(PREAUTH_METHOD, PREAUTH_URL, PREAUTH_BODY || null, {
      headers: HEADERS,
      redirects: 5,
      timeout: '20s',
    });
    for (const name in res.cookies) {
      const arr = res.cookies[name];
      if (arr && arr.length) cookies[name] = arr[arr.length - 1].value;
    }
  }
  return { cookies: cookies, headers: HEADERS };
}

let jarReady = false;

export default function (data) {
  if (!jarReady) {
    const jar = http.cookieJar();
    for (const name in data.cookies) jar.set(URL, name, data.cookies[name]);
    jarReady = true;
  }
  const base = URL.replace('{id}', String(1 + Math.floor(Math.random() * 10000)));
  const sep = base.includes('?') ? '&' : '?';
  const url = ` + "`" + `${base}${sep}_t=${Date.now()}_${__VU}_${__ITER}` + "`" + `;
  const res = http.request(METHOD, url, BODY, { headers: data.headers, timeout: '15s' });
  if (__VU === 1 && __ITER === 0 && res.status >= 200 && res.status < 400) {
    const full = res.body || '';
    const limit = Number(__ENV.SAMPLE_LIMIT || 16384);
    const capped = limit > 0 && full.length > limit ? full.slice(0, limit) : full;
    console.log('LBSAMPLE_STATUS ' + res.status);
    console.log('LBSAMPLE_CT ' + (res.headers['Content-Type'] || ''));
    console.log('LBSAMPLE_CLEN ' + (res.headers['Content-Length'] || ''));
    console.log('LBSAMPLE_TRUNC ' + (capped.length < full.length ? '1' : '0'));
    console.log('LBSAMPLE_B64 ' + encoding.b64encode(capped));
  }
  check(res, { 'status 2xx/3xx': (r) => r.status >= 200 && r.status < 400 });
  sleep(Number(__ENV.THINK || 0.2));
}
`

type metric struct {
	Count int     `json:"count"`
	Rate  float64 `json:"rate"`
	Value float64 `json:"value"`
	Med   float64 `json:"med"`
	P95   float64 `json:"p(95)"`
	P99   float64 `json:"p(99)"`
	Max   float64 `json:"max"`
}

type k6Summary struct {
	Metrics map[string]metric `json:"metrics"`
}

// Event is a progress update emitted during a sweep.
type Event struct {
	Phase   string // "start" or "done"
	Rep     int
	Reps    int
	VUs     int
	Rate    float64
	Attempt int
	Sample  *results.Sample
}

// Run executes the sweep without progress callbacks.
func Run(ctx context.Context, cfg config.Config) (results.Report, error) {
	return RunWithProgress(ctx, cfg, nil)
}

// runEnv carries the per-run k6 invocation details shared by every step.
type runEnv struct {
	k6Path    string
	dir       string
	script    string
	authEnv   []string
	hostsJSON string
	ins       string
}

// RunWithProgress executes cfg.Reps repetitions of the VU sweep, an auto-VU
// walk, or one arrival-rate snapshot, and calls onProgress before/after each
// step.
func RunWithProgress(ctx context.Context, cfg config.Config, onProgress func(Event)) (results.Report, error) {
	emit := func(e Event) {
		if onProgress != nil {
			onProgress(e)
		}
	}
	k6Path, err := resolveK6(cfg.K6Path)
	if err != nil {
		return results.Report{}, err
	}
	headers, cookies, err := buildAuth(cfg)
	if err != nil {
		return results.Report{}, err
	}
	hj, _ := json.Marshal(headers)
	cj, _ := json.Marshal(cookies)
	authEnv := []string{
		"AUTH_HEADERS=" + string(hj),
		"AUTH_COOKIES=" + string(cj),
		"PREAUTH_URL=" + cfg.PreAuthURL,
		"PREAUTH_METHOD=" + cfg.PreAuthMethod,
		"PREAUTH_BODY=" + cfg.PreAuthBody,
	}
	ins := "0"
	if cfg.Insecure {
		ins = "1"
	}
	hostMap := map[string]string{}
	for _, h := range cfg.Hosts {
		name, ip, ok := cut(h, "=")
		if !ok {
			return results.Report{}, fmt.Errorf("invalid --host %q (want 'host=ip')", h)
		}
		hostMap[strings.TrimSpace(name)] = strings.TrimSpace(ip)
	}
	hostsJSON, _ := json.Marshal(hostMap)
	dir, err := os.MkdirTemp("", "litebenchy-*")
	if err != nil {
		return results.Report{}, err
	}
	defer os.RemoveAll(dir)

	script := filepath.Join(dir, "bench.js")
	if err := os.WriteFile(script, []byte(benchScript), 0o644); err != nil {
		return results.Report{}, err
	}
	env := runEnv{
		k6Path: k6Path, dir: dir, script: script,
		authEnv: authEnv, hostsJSON: string(hostsJSON), ins: ins,
	}

	rep := results.Report{
		GeneratedAt:  time.Now(),
		Target:       cfg.TargetURL,
		Cell:         cfg.Cell,
		SLAms:        cfg.SLAms,
		ThinkSec:     cfg.Think,
		RealThinkSec: cfg.RealThink,
		SampleLimit:  cfg.SampleLimit,
		Method:       strings.ToUpper(cfg.Method),
		AuthMode:     authMode(cfg),
		HeaderNames:  sortedKeys(headers),
		CookieNames:  sortedKeys(cookies),
		PreAuthURL:   redactURL(cfg.PreAuthURL),
		Insecure:     cfg.Insecure,
		VUs:          cfg.VUs,
		Duration:     cfg.Duration,
		Reps:         cfg.Reps,
	}

	runStart := time.Now()
	switch {
	case cfg.AutoVUs:
		rep.Mode = "auto"
		rep.Reps = 1
		rep.Auto = &results.AutoInfo{
			Unit: "vus", Start: cfg.VUStart, Step: cfg.VUStep, Max: cfg.VUMax, Confirm: cfg.VUConfirm,
			BudgetSec: cfg.AutoBudgetSec,
		}
		if err := runAuto(ctx, env, cfg, &rep, emit); err != nil {
			return rep, err
		}
	case cfg.AutoRPS:
		rep.Mode = "auto-rate"
		rep.Reps = 1
		rep.VUs = nil
		rep.Auto = &results.AutoInfo{
			Unit: "rps", Linear: cfg.RateLinear, Start: cfg.RateStart, Step: cfg.RateStep, Max: cfg.RateMax,
			Confirm: cfg.VUConfirm, BudgetSec: cfg.AutoBudgetSec,
		}
		if err := runAutoRate(ctx, env, cfg, &rep, emit); err != nil {
			return rep, err
		}
	case cfg.Rate > 0:
		rep.Mode = "snapshot"
		rep.Rate = cfg.Rate
		rep.Reps = 1
		rep.VUs = nil
		run := results.Run{Cell: cfg.Cell, URL: cfg.TargetURL, Rep: 1, SLAms: cfg.SLAms}
		if err := runSnapshot(ctx, env, cfg, &run, emit); err != nil {
			return rep, err
		}
		run.AtSLARPS, run.BreakVUs, run.Dips = derive(run.Samples, cfg.SLAms)
		rep.Runs = append(rep.Runs, run)
	default:
		for r := 1; r <= cfg.Reps; r++ {
			run := results.Run{Cell: cfg.Cell, URL: cfg.TargetURL, Rep: r, SLAms: cfg.SLAms}
			for _, vus := range cfg.VUs {
				emit(Event{Phase: "start", Rep: r, Reps: cfg.Reps, VUs: vus})
				s, err := runStep(ctx, env, cfg, vus, 0, r, 1)
				if err != nil {
					return rep, err
				}
				run.Samples = append(run.Samples, s)
				emit(Event{Phase: "done", Rep: r, Reps: cfg.Reps, VUs: vus, Sample: &s})
			}
			run.AtSLARPS, run.BreakVUs, run.Dips = derive(run.Samples, cfg.SLAms)
			rep.Runs = append(rep.Runs, run)
		}
	}
	rep.ElapsedSec = round(time.Since(runStart).Seconds(), 1)
	return rep, nil
}

// runAuto doubles VU steps until the SLA breaks, then steps up from the last
// pass until the next step fails. The first failed step is kept in Samples;
// derive() ignores it when the confirmation passes at the same VU count.
func runAuto(ctx context.Context, env runEnv, cfg config.Config, rep *results.Report, emit func(Event)) error {
	auto := rep.Auto
	run := results.Run{Cell: cfg.Cell, URL: cfg.TargetURL, Rep: 1, SLAms: cfg.SLAms}
	start := auto.Start
	if start < 1 {
		start = 1
	}
	maxVUs := auto.Max
	if maxVUs < start {
		maxVUs = start
	}
	budget := time.Duration(auto.BudgetSec) * time.Second
	if budget <= 0 {
		budget = 10 * time.Minute
	}
	started := time.Now()
	budgetLeft := func() bool { return time.Since(started) < budget }

	// A short settle between k6 runs lets the server drain before the next
	// step, so a hot queue from the previous load does not skew the next read.
	const settle = 2 * time.Second
	firstRun := true
	settleBeforeRun := func() error {
		if firstRun {
			firstRun = false
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(settle):
			return nil
		}
	}

	// runAt runs one VU step and reruns a failure up to auto.Confirm times.
	runAt := func(vus int) (bool, error) {
		if err := settleBeforeRun(); err != nil {
			return false, err
		}
		emit(Event{Phase: "start", Rep: 1, Reps: 1, VUs: vus, Attempt: 1})
		s, err := runStep(ctx, env, cfg, vus, 0, 1, 1)
		if err != nil {
			return false, err
		}
		run.Samples = append(run.Samples, s)
		emit(Event{Phase: "done", Rep: 1, Reps: 1, VUs: vus, Attempt: 1, Sample: &s})
		if s.Pass {
			return true, nil
		}
		for a := 2; a <= auto.Confirm+1; a++ {
			if err := settleBeforeRun(); err != nil {
				return false, err
			}
			emit(Event{Phase: "start", Rep: 1, Reps: 1, VUs: vus, Attempt: a})
			c, err := runStep(ctx, env, cfg, vus, 0, 1, a)
			if err != nil {
				return false, err
			}
			run.Samples = append(run.Samples, c)
			emit(Event{Phase: "done", Rep: 1, Reps: 1, VUs: vus, Attempt: a, Sample: &c})
			if c.Pass {
				return true, nil
			}
		}
		return false, nil
	}

	lo, hi := 0, 0
	for vus := start; vus <= maxVUs; {
		if ctx.Err() != nil {
			auto.StoppedReason = "error"
			return ctx.Err()
		}
		if !budgetLeft() {
			auto.StoppedReason = "budget"
			break
		}
		pass, err := runAt(vus)
		if err != nil {
			auto.StoppedReason = "error"
			return err
		}
		if !pass {
			hi = vus
			break
		}
		lo = vus
		if vus >= maxVUs {
			break
		}
		next := vus * 2
		if next > maxVUs {
			next = maxVUs
		}
		if next <= vus {
			break
		}
		vus = next
	}

	// Step up from the last pass until the next step fails. This keeps the
	// refinement monotonic: passes, then one fail, instead of jumping around
	// above the break.
	if lo > 0 && hi > lo {
		for {
			if ctx.Err() != nil {
				auto.StoppedReason = "error"
				return ctx.Err()
			}
			if !budgetLeft() {
				auto.StoppedReason = "budget"
				break
			}
			step := autoResolution(lo, auto.Step)
			next := lo + step
			if next >= hi {
				break
			}
			pass, err := runAt(next)
			if err != nil {
				auto.StoppedReason = "error"
				return err
			}
			if !pass {
				hi = next
				break
			}
			lo = next
		}
	}

	if auto.StoppedReason == "" {
		if hi > 0 {
			auto.StoppedReason = "break"
		} else {
			auto.StoppedReason = "max"
		}
	}
	auto.LastPassVUs = lo
	run.AtSLARPS, run.BreakVUs, run.Dips = derive(run.Samples, cfg.SLAms)
	rep.Runs = append(rep.Runs, run)

	rep.VUs = nil
	seen := map[int]bool{}
	for _, s := range run.Samples {
		if s.VUs > 0 && !seen[s.VUs] {
			seen[s.VUs] = true
			rep.VUs = append(rep.VUs, s.VUs)
		}
	}
	return nil
}

// autoResolution is the refinement step: at most maxStep VUs, and at most 10%
// of the last passing VU count.
func autoResolution(lo, maxStep int) int {
	if lo < 1 {
		return 1
	}
	res := lo / 10
	if res < 1 {
		res = 1
	}
	if maxStep > 0 && res > maxStep {
		res = maxStep
	}
	return res
}

// rateResolution is the arrival-rate refinement step: at most maxStep req/s,
// and at most 10% of the last passing rate.
func rateResolution(lo float64, maxStep int) float64 {
	res := math.Floor(lo / 10)
	if res < 1 {
		res = 1
	}
	if maxStep > 0 && res > float64(maxStep) {
		res = float64(maxStep)
	}
	return res
}

// maxVUsForRate sizes the arrival-rate VU pool for the SLA: at the target rate
// every request may take up to the SLA, so the pool must hold rate×SLA. A
// little headroom absorbs jitter; the cap keeps a runaway ramp bounded.
func maxVUsForRate(rate float64, slaMs int) int {
	if rate <= 0 || slaMs <= 0 {
		return 100
	}
	need := int(math.Ceil(rate * float64(slaMs) / 1000 * 1.2))
	if need < 100 {
		need = 100
	}
	if need > 4000 {
		need = 4000
	}
	return need
}

// runnerLimited reports that k6 could not drive the requested rate while the
// server was still inside the SLA and failure limit. That is a limiter on the
// load-generating machine (CPU, VU pool, or network), not a server break.
func runnerLimited(s results.Sample, slaMs int) bool {
	return s.Underscheduled(slaMs)
}

// runAutoRate ramps arrival rate from auto.Start, doubling (or adding
// auto.Step when Linear) until the SLA breaks, then steps up from the last
// pass by min(auto.Step, 10% of the last pass) until the next step fails. A
// linear ramp is already bounded by its step, so it skips refinement. A step
// that cannot meet its own schedule while the server is still inside the SLA
// is treated as a generator limit: the ramp stops and the run is marked
// runner-limited.
func runAutoRate(ctx context.Context, env runEnv, cfg config.Config, rep *results.Report, emit func(Event)) error {
	auto := rep.Auto
	run := results.Run{Cell: cfg.Cell, URL: cfg.TargetURL, Rep: 1, SLAms: cfg.SLAms}
	start := float64(auto.Start)
	if start < 1 {
		start = 1
	}
	maxRate := float64(auto.Max)
	if maxRate < start {
		maxRate = start
	}
	budget := time.Duration(auto.BudgetSec) * time.Second
	if budget <= 0 {
		budget = 10 * time.Minute
	}
	started := time.Now()
	budgetLeft := func() bool { return time.Since(started) < budget }

	// A short settle between k6 runs lets the server drain, so a hot queue
	// from the previous step does not skew the next read.
	const settle = 2 * time.Second
	firstRun := true
	settleBeforeRun := func() error {
		if firstRun {
			firstRun = false
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(settle):
			return nil
		}
	}

	runAt := func(rate float64, attempt int) (results.Sample, bool, error) {
		if err := settleBeforeRun(); err != nil {
			return results.Sample{}, false, err
		}
		emit(Event{Phase: "start", Rep: 1, Reps: 1, Rate: rate, Attempt: attempt})
		stepCfg := cfg
		stepCfg.MaxVUs = maxVUsForRate(rate, cfg.SLAms)
		stepCfg.PreVUs = stepCfg.MaxVUs
		if stepCfg.PreVUs > 500 {
			stepCfg.PreVUs = 500
		}
		s, err := runStep(ctx, env, stepCfg, 0, rate, 1, attempt)
		if err != nil {
			return results.Sample{}, false, err
		}
		run.Samples = append(run.Samples, s)
		emit(Event{Phase: "done", Rep: 1, Reps: 1, Rate: rate, Attempt: attempt, Sample: &s})
		return s, s.Pass, nil
	}

	// passAt runs one rate step and reruns a failure up to auto.Confirm times.
	passAt := func(rate float64) (pass, limited bool, err error) {
		s, ok, err := runAt(rate, 1)
		if err != nil {
			return false, false, err
		}
		if ok {
			return true, false, nil
		}
		if runnerLimited(s, cfg.SLAms) {
			return false, true, nil
		}
		for a := 2; a <= auto.Confirm+1; a++ {
			c, ok, err := runAt(rate, a)
			if err != nil {
				return false, false, err
			}
			if ok {
				return true, false, nil
			}
			if runnerLimited(c, cfg.SLAms) {
				return false, true, nil
			}
		}
		return false, false, nil
	}

	lo, hi := 0.0, 0.0
	for rate := start; rate <= maxRate; {
		if ctx.Err() != nil {
			auto.StoppedReason = "error"
			return ctx.Err()
		}
		if !budgetLeft() {
			auto.StoppedReason = "budget"
			break
		}
		pass, limited, err := passAt(rate)
		if err != nil {
			auto.StoppedReason = "error"
			return err
		}
		if limited {
			auto.RunnerLimited = true
			auto.StoppedReason = "runner"
			break
		}
		if !pass {
			hi = rate
			break
		}
		lo = rate
		if rate >= maxRate {
			break
		}
		next := math.Min(rate*2, maxRate)
		if auto.Linear {
			step := float64(auto.Step)
			if step < 1 {
				step = 1
			}
			next = math.Min(rate+step, maxRate)
		}
		if next <= rate {
			break
		}
		rate = next
	}

	// Step up from the last pass until the next step fails, keeping the
	// refinement monotonic: passes, then one fail. A zero step or a linear
	// ramp disables refinement (a gate only needs pass/fail at a known target,
	// and a linear ramp is already resolved to its step size).
	if auto.StoppedReason == "" && lo > 0 && hi > lo && auto.Step > 0 && !auto.Linear {
		for {
			if ctx.Err() != nil {
				auto.StoppedReason = "error"
				return ctx.Err()
			}
			if !budgetLeft() {
				auto.StoppedReason = "budget"
				break
			}
			next := lo + rateResolution(lo, auto.Step)
			if next >= hi {
				break
			}
			pass, limited, err := passAt(next)
			if err != nil {
				auto.StoppedReason = "error"
				return err
			}
			if limited {
				auto.RunnerLimited = true
				auto.StoppedReason = "runner"
				break
			}
			if !pass {
				hi = next
				break
			}
			lo = next
		}
	}

	if auto.StoppedReason == "" {
		if hi > 0 {
			auto.StoppedReason = "break"
		} else {
			auto.StoppedReason = "max"
		}
	}
	auto.LastPassRate = lo
	run.AtSLARPS, run.BreakRate, run.DipRates = deriveRate(run.Samples, cfg.SLAms)
	rep.Runs = append(rep.Runs, run)
	rep.VUs = nil
	return nil
}

// runSnapshot runs one constant-arrival-rate snapshot.
func runSnapshot(ctx context.Context, env runEnv, cfg config.Config, run *results.Run, emit func(Event)) error {
	emit(Event{Phase: "start", Rep: 1, Reps: 1, Rate: cfg.Rate})
	s, err := runStep(ctx, env, cfg, 0, cfg.Rate, 1, 1)
	if err != nil {
		return err
	}
	run.Samples = append(run.Samples, s)
	emit(Event{Phase: "done", Rep: 1, Reps: 1, Rate: cfg.Rate, Sample: &s})
	return nil
}

// runStep invokes k6 once and parses its summary export.
func runStep(ctx context.Context, env runEnv, cfg config.Config, vus int, rate float64, rep, attempt int) (results.Sample, error) {
	// k6's constant-arrival-rate executor takes an integer rate.
	rate = snapshotRate(rate)
	tag := fmt.Sprintf("r%d-v%d", rep, vus)
	if rate > 0 {
		tag = fmt.Sprintf("r%d-rate%g", rep, rate)
	}
	if attempt > 1 {
		tag += fmt.Sprintf("-a%d", attempt)
	}
	sumFile := filepath.Join(env.dir, "s-"+tag+".json")
	think := cfg.Think
	if rate > 0 {
		think = 0
	}
	var out bytes.Buffer
	cmd := exec.CommandContext(ctx, env.k6Path, "run",
		"-e", "URL="+cfg.TargetURL,
		"-e", fmt.Sprintf("VUS=%d", vus),
		"-e", "DUR="+cfg.Duration,
		"-e", fmt.Sprintf("THINK=%v", think),
		"-e", fmt.Sprintf("RATE=%g", rate),
		"-e", fmt.Sprintf("PRE_VUS=%d", cfg.PreVUs),
		"-e", fmt.Sprintf("MAX_VUS=%d", cfg.MaxVUs),
		"-e", fmt.Sprintf("SAMPLE_LIMIT=%d", cfg.SampleLimit*1024),
		"-e", "INSECURE="+env.ins,
		"-e", "HOSTS_JSON="+env.hostsJSON,
		"-e", "METHOD="+strings.ToUpper(cfg.Method),
		"-e", "BODY="+cfg.Body,
		"--summary-trend-stats", "avg,min,med,max,p(90),p(95),p(99)",
		"--summary-export="+sumFile,
		env.script,
	)
	cmd.Env = append(os.Environ(), env.authEnv...)
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		return results.Sample{}, fmt.Errorf("k6 run (vus=%d rate=%g): %w\n%s", vus, rate, err, tail(out.String(), 1200))
	}
	b, err := os.ReadFile(sumFile)
	if err != nil {
		return results.Sample{}, fmt.Errorf("read summary (vus=%d rate=%g): %w", vus, rate, err)
	}
	var s k6Summary
	if err := json.Unmarshal(b, &s); err != nil {
		return results.Sample{}, fmt.Errorf("parse summary (vus=%d rate=%g): %w", vus, rate, err)
	}
	dur := s.Metrics["http_req_duration"]
	reqs := s.Metrics["http_reqs"]
	fail := s.Metrics["http_req_failed"]
	dropped := s.Metrics["dropped_iterations"]
	sample := results.Sample{
		VUs:     vus,
		Rate:    rate,
		Attempt: attempt,
		Reqs:    reqs.Count,
		RPS:     round(reqs.Rate, 2),
		MedMs:   round(dur.Med, 1),
		P95Ms:   round(dur.P95, 1),
		P99Ms:   round(dur.P99, 1),
		MaxMs:   round(dur.Max, 1),
		FailPct: round(fail.Value*100, 2),
		Dropped: dropped.Count,
	}
	sample.Pass = passes(sample, cfg.SLAms)
	sample.Resp = parseSampleLog(out.String())
	return sample, nil
}

func passes(s results.Sample, slaMs int) bool {
	return s.P95Ms <= float64(slaMs) && s.FailPct < 5 && s.Dropped == 0
}

// snapshotRate rounds an arrival rate to the integer k6 requires.
func snapshotRate(rate float64) float64 {
	if rate <= 0 {
		return 0
	}
	return math.Round(rate)
}

// resolveK6 returns the k6 executable to use. An explicit path wins; otherwise
// a k6 binary next to litebenchy (or in a sibling bin/ directory) is preferred
// over PATH, so a portable release works with no flags.
func resolveK6(configured string) (string, error) {
	configured = strings.TrimSpace(configured)
	if configured != "" && configured != "k6" && configured != "k6.exe" {
		if strings.ContainsAny(configured, `/\`) {
			if info, err := os.Stat(configured); err == nil && !info.IsDir() {
				return configured, nil
			}
			return "", fmt.Errorf("k6 not found at %q", configured)
		}
		if p, err := exec.LookPath(configured); err == nil {
			return p, nil
		}
		return "", fmt.Errorf("k6 %q is not on PATH", configured)
	}

	if exe, err := os.Executable(); err == nil {
		base := filepath.Dir(exe)
		for _, sub := range []string{"", "bin"} {
			for _, name := range []string{"k6", "k6.exe"} {
				candidate := filepath.Join(base, sub, name)
				if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
					return candidate, nil
				}
			}
		}
	}

	if p, err := exec.LookPath("k6"); err == nil {
		return p, nil
	}

	return "", errors.New("k6 is required but was not found. Download k6 from https://github.com/grafana/k6/releases, put k6 next to litebenchy (or in a bin/ folder beside it), or pass --k6 /path/to/k6")
}

// derive computes the max RPS whose p95 is within SLA (the usable capacity) and
// the break point. A lower VU step that transiently breaches SLA is ignored if
// a higher VU step recovers and stays within SLA; the break is the lowest
// failing step above the highest passing step. If the highest tested step
// passes, the run is clean (break 0).
func derive(samples []results.Sample, slaMs int) (atSLA float64, breakVUs int, dips []int) {
	highestGood, highestVU := 0, 0
	for _, s := range samples {
		if s.VUs > highestVU {
			highestVU = s.VUs
		}
		if s.P95Ms <= float64(slaMs) && s.FailPct < 5 {
			if s.RPS > atSLA {
				atSLA = s.RPS
			}
			if s.VUs > highestGood {
				highestGood = s.VUs
			}
		}
	}
	for _, s := range samples {
		bad := s.P95Ms > float64(slaMs) || s.FailPct >= 5
		if !bad {
			continue
		}
		if s.VUs < highestGood {
			dips = append(dips, s.VUs)
			continue
		}
		if s.VUs > highestGood && (breakVUs == 0 || s.VUs < breakVUs) {
			breakVUs = s.VUs
		}
	}
	sort.Ints(dips)
	return atSLA, breakVUs, dips
}

// deriveRate is the arrival-rate equivalent of derive: the highest passing
// achieved RPS and the lowest failing rate above it. A step the generator
// could not schedule is neither a pass nor a server break, so it is skipped.
func deriveRate(samples []results.Sample, slaMs int) (atSLA, breakRate float64, dips []float64) {
	highestGood := 0.0
	for _, s := range samples {
		if s.P95Ms <= float64(slaMs) && s.FailPct < 5 && s.Dropped == 0 {
			if s.RPS > atSLA {
				atSLA = s.RPS
			}
			if s.Rate > highestGood {
				highestGood = s.Rate
			}
		}
	}
	for _, s := range samples {
		if runnerLimited(s, slaMs) {
			continue
		}
		bad := s.P95Ms > float64(slaMs) || s.FailPct >= 5 || s.Dropped > 0
		if !bad {
			continue
		}
		if s.Rate < highestGood {
			dips = append(dips, s.Rate)
			continue
		}
		if s.Rate > highestGood && (breakRate == 0 || s.Rate < breakRate) {
			breakRate = s.Rate
		}
	}
	sort.Float64s(dips)
	return atSLA, breakRate, dips
}

func round(f float64, places int) float64 {
	p := math.Pow(10, float64(places))
	return math.Round(f*p) / p
}

var (
	reStatus = regexp.MustCompile(`LBSAMPLE_STATUS (\d+)`)
	reCT     = regexp.MustCompile(`LBSAMPLE_CT ([^"\r\n]*)`)
	reCLen   = regexp.MustCompile(`LBSAMPLE_CLEN ([^"\r\n]*)`)
	reTrunc  = regexp.MustCompile(`LBSAMPLE_TRUNC ([01])`)
	reB64    = regexp.MustCompile(`LBSAMPLE_B64 ([A-Za-z0-9+/=]+)`)
)

// parseSampleLog extracts the sample response the bench script logged on VU 1's
// first iteration of a step. Returns nil if none was captured.
func parseSampleLog(s string) *results.SampleResponse {
	sm := reStatus.FindStringSubmatch(s)
	bm := reB64.FindStringSubmatch(s)
	if len(sm) < 2 || len(bm) < 2 {
		return nil
	}
	status, _ := strconv.Atoi(sm[1])
	if status < 200 || status >= 400 {
		return nil
	}
	raw, err := base64.StdEncoding.DecodeString(bm[1])
	if err != nil {
		return nil
	}
	sr := &results.SampleResponse{Status: status, Body: string(raw), Bytes: int64(len(raw))}
	if m := reCT.FindStringSubmatch(s); len(m) > 1 {
		sr.ContentType = strings.TrimSpace(m[1])
	}
	if m := reTrunc.FindStringSubmatch(s); len(m) > 1 {
		sr.Truncated = m[1] == "1"
	}
	if m := reCLen.FindStringSubmatch(s); len(m) > 1 {
		if v, err := strconv.ParseInt(strings.TrimSpace(m[1]), 10, 64); err == nil && v > 0 {
			sr.Bytes = v
		}
	}
	return sr
}

func tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[len(s)-n:]
}

func buildAuth(cfg config.Config) (map[string]string, map[string]string, error) {
	headers := map[string]string{}
	for _, h := range cfg.Headers {
		name, value, ok := cut(h, ":")
		if !ok {
			return nil, nil, fmt.Errorf("invalid --header %q (want 'Name: value')", h)
		}
		headers[strings.TrimSpace(name)] = os.ExpandEnv(strings.TrimSpace(value))
	}
	if cfg.Basic != "" {
		headers["Authorization"] = "Basic " + base64.StdEncoding.EncodeToString([]byte(os.ExpandEnv(cfg.Basic)))
	}
	if cfg.Body != "" {
		hasCT := false
		for k := range headers {
			if strings.EqualFold(k, "Content-Type") {
				hasCT = true
			}
		}
		if !hasCT {
			headers["Content-Type"] = "application/json"
		}
	}
	cookies := map[string]string{}
	for _, c := range cfg.Cookies {
		name, value, ok := cut(c, "=")
		if !ok {
			return nil, nil, fmt.Errorf("invalid --cookie %q (want 'name=value')", c)
		}
		cookies[strings.TrimSpace(name)] = os.ExpandEnv(strings.TrimSpace(value))
	}
	return headers, cookies, nil
}

func cut(s, sep string) (string, string, bool) {
	i := strings.Index(s, sep)
	if i < 0 {
		return "", "", false
	}
	return s[:i], s[i+len(sep):], true
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func authMode(cfg config.Config) string {
	var parts []string
	if len(cfg.Headers) > 0 {
		parts = append(parts, "header")
	}
	if cfg.Basic != "" {
		parts = append(parts, "basic")
	}
	if len(cfg.Cookies) > 0 {
		parts = append(parts, "cookie")
	}
	if cfg.PreAuthURL != "" {
		parts = append(parts, "pre-auth")
	}
	if len(parts) == 0 {
		return "none"
	}
	return strings.Join(parts, "+")
}

func redactURL(u string) string {
	if u == "" {
		return ""
	}
	p, err := url.Parse(u)
	if err != nil {
		return "(invalid url)"
	}
	if p.RawQuery != "" {
		p.RawQuery = "redacted"
	}
	return p.String()
}
