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

export const options = {
  vus: Number(__ENV.VUS || 5),
  duration: __ENV.DUR || '10s',
  insecureSkipTLSVerify: __ENV.INSECURE === '1',
  hosts: HOSTS,
};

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
	Phase  string // "start" or "done"
	Rep    int
	Reps   int
	VUs    int
	Sample *results.Sample
}

// Run executes the sweep without progress callbacks.
func Run(ctx context.Context, cfg config.Config) (results.Report, error) {
	return RunWithProgress(ctx, cfg, nil)
}

// RunWithProgress executes cfg.Reps repetitions of the VU sweep and calls
// onProgress (if non-nil) before and after each step.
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
	for r := 1; r <= cfg.Reps; r++ {
		run := results.Run{Cell: cfg.Cell, URL: cfg.TargetURL, Rep: r, SLAms: cfg.SLAms}
		for _, vus := range cfg.VUs {
			emit(Event{Phase: "start", Rep: r, Reps: cfg.Reps, VUs: vus})
			sumFile := filepath.Join(dir, fmt.Sprintf("s-r%d-v%d.json", r, vus))
			var out bytes.Buffer
			cmd := exec.CommandContext(ctx, k6Path, "run",
				"-e", "URL="+cfg.TargetURL,
				"-e", fmt.Sprintf("VUS=%d", vus),
				"-e", "DUR="+cfg.Duration,
				"-e", fmt.Sprintf("THINK=%v", cfg.Think),
				"-e", fmt.Sprintf("SAMPLE_LIMIT=%d", cfg.SampleLimit*1024),
				"-e", "INSECURE="+ins,
				"-e", "HOSTS_JSON="+string(hostsJSON),
				"-e", "METHOD="+strings.ToUpper(cfg.Method),
				"-e", "BODY="+cfg.Body,
				"--summary-trend-stats", "avg,min,med,max,p(90),p(95),p(99)",
				"--summary-export="+sumFile,
				script,
			)
			cmd.Env = append(os.Environ(), authEnv...)
			cmd.Stdout = &out
			cmd.Stderr = &out
			if err := cmd.Run(); err != nil {
				return rep, fmt.Errorf("k6 run (%d VUs): %w\n%s", vus, err, tail(out.String(), 1200))
			}
			b, err := os.ReadFile(sumFile)
			if err != nil {
				return rep, fmt.Errorf("read summary (%d VUs): %w", vus, err)
			}
			var s k6Summary
			if err := json.Unmarshal(b, &s); err != nil {
				return rep, fmt.Errorf("parse summary (%d VUs): %w", vus, err)
			}
			dur := s.Metrics["http_req_duration"]
			reqs := s.Metrics["http_reqs"]
			fail := s.Metrics["http_req_failed"]
			sample := results.Sample{
				VUs:     vus,
				Reqs:    reqs.Count,
				RPS:     round(reqs.Rate, 2),
				MedMs:   round(dur.Med, 1),
				P95Ms:   round(dur.P95, 1),
				P99Ms:   round(dur.P99, 1),
				MaxMs:   round(dur.Max, 1),
				FailPct: round(fail.Value*100, 2),
			}
			sample.Resp = parseSampleLog(out.String())
			run.Samples = append(run.Samples, sample)
			emit(Event{Phase: "done", Rep: r, Reps: cfg.Reps, VUs: vus, Sample: &sample})
		}
		run.AtSLARPS, run.BreakVUs, run.Dips = derive(run.Samples, cfg.SLAms)
		rep.Runs = append(rep.Runs, run)
	}
	rep.ElapsedSec = round(time.Since(runStart).Seconds(), 1)
	return rep, nil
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
