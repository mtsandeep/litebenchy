package results

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Sample is one k6 step (a fixed VU count or an arrival-rate snapshot).
type Sample struct {
	VUs     int             `json:"vus,omitempty"`
	Rate    float64         `json:"rate,omitempty"`
	Attempt int             `json:"attempt,omitempty"`
	Reqs    int             `json:"reqs"`
	RPS     float64         `json:"rps"`
	MedMs   float64         `json:"med_ms"`
	P95Ms   float64         `json:"p95_ms"`
	P99Ms   float64         `json:"p99_ms"`
	MaxMs   float64         `json:"max_ms"`
	FailPct float64         `json:"fail_pct"`
	Dropped int             `json:"dropped,omitempty"`
	Pass    bool            `json:"pass,omitempty"`
	Resp    *SampleResponse `json:"resp,omitempty"`
}

// IsRate reports whether this step was driven by an arrival rate rather than a
// fixed VU count.
func (s Sample) IsRate() bool { return s.Rate > 0 && s.VUs == 0 }

// LoadLabel renders the step's control setting for tables and reports.
func (s Sample) LoadLabel() string {
	if s.IsRate() {
		return fmt.Sprintf("%.0f rps", s.Rate)
	}
	if s.VUs > 0 {
		return fmt.Sprintf("%d VUs", s.VUs)
	}
	return "—"
}

// Underscheduled reports whether an arrival-rate step missed its own schedule
// while the server stayed inside the SLA and failure limit. That points at the
// load generator, not the target.
func (s Sample) Underscheduled(slaMs int) bool {
	if s.Rate <= 0 {
		return false
	}
	if s.P95Ms > float64(slaMs) || s.FailPct >= 5 {
		return false
	}
	// Dropped iterations are the direct signal. The throughput check catches a
	// generator that stalled without recording drops, while leaving room for
	// setup/teardown overhead on short steps.
	return s.Dropped > 0 || s.RPS < 0.75*s.Rate
}

// Mix is the reference request mix used by the quick score.
type Mix struct {
	Light   float64 `json:"light"`
	DBRead  float64 `json:"db_read"`
	DBWrite float64 `json:"db_write"`
	Heavy   float64 `json:"heavy"`
}

// Gate is one standard-load check used to qualify the quick score. A local
// run steps arrival rate 10→50 req/s; an uncapped run ramps until the server
// breaks, so RPS is the highest passing rate found.
type Gate struct {
	Name          string  `json:"name"`
	RPS           float64 `json:"rps"`                  // highest passing rate found by the ramp
	TargetRPS     float64 `json:"target_rps,omitempty"` // mix-implied rate used as the pass goal
	Capped        bool    `json:"capped,omitempty"`
	AchievedRPS   float64 `json:"achieved_rps,omitempty"`
	P95Ms         float64 `json:"p95_ms"`
	FailPct       float64 `json:"fail_pct"`
	Dropped       int     `json:"dropped,omitempty"`
	Pass          bool    `json:"pass"`
	RunnerLimited bool    `json:"runner_limited,omitempty"`
}

// Score is the single Litebenchy number. Value is the estimated number of
// concurrent standard users at the SLA, derived from the measured heavy RPS.
type Score struct {
	Value         int     `json:"value"`
	HeavyRPS      float64 `json:"heavy_rps"`
	HeavyVUs      int     `json:"heavy_vus"`
	HeavyStopped  string  `json:"heavy_stopped,omitempty"` // break, budget, max, runner, error
	ThinkSec      float64 `json:"think_sec"`
	Mix           Mix     `json:"mix"`
	Gates         []Gate  `json:"gates"`
	Qualified     bool    `json:"qualified"`
	GatesCapped   bool    `json:"gates_capped,omitempty"`
	Uncapped      bool    `json:"uncapped,omitempty"`
	RunnerLimited bool    `json:"runner_limited,omitempty"`
}

// AutoInfo records how an auto sweep chose its steps. Unit is "vus" for a VU
// sweep or "rps" for an arrival-rate ramp; Start, Step, and Max use that unit.
// Linear ramps add Step each time instead of doubling.
type AutoInfo struct {
	Unit          string  `json:"unit,omitempty"`
	Linear        bool    `json:"linear,omitempty"`
	Start         int     `json:"start"`
	Step          int     `json:"step"`
	Max           int     `json:"max"`
	Confirm       int     `json:"confirm"`
	BudgetSec     int     `json:"budget_sec,omitempty"`
	LastPassVUs   int     `json:"last_pass_vus"`
	LastPassRate  float64 `json:"last_pass_rate,omitempty"`
	RunnerLimited bool    `json:"runner_limited,omitempty"`
	StoppedReason string  `json:"stopped_reason,omitempty"` // break, budget, max, runner, error
}

// SampleResponse is a captured successful response body (truncated) for a run.
type SampleResponse struct {
	Status      int    `json:"status"`
	ContentType string `json:"content_type"`
	Bytes       int64  `json:"bytes"`
	Truncated   bool   `json:"truncated"`
	Body        string `json:"-"`
}

// Run is one repetition of one cell (stack:db) against one URL.
type Run struct {
	Cell     string   `json:"cell"`
	URL      string   `json:"url"`
	Rep      int      `json:"rep"`
	SLAms    int      `json:"sla_ms"`
	Samples  []Sample `json:"samples"`
	AtSLARPS float64  `json:"at_sla_rps"`
	BreakVUs int      `json:"break_vus"`
	// Dips are lower VU steps that breached SLA/failure limits but were
	// followed by a higher passing step. They are ignored for the break point
	// but worth surfacing so the run can be rechecked.
	Dips []int `json:"dip_vus,omitempty"`
	// BreakRate and DipRates are the arrival-rate equivalents for an uncapped
	// rate ramp.
	BreakRate float64   `json:"break_rate,omitempty"`
	DipRates  []float64 `json:"dip_rates,omitempty"`
}

// Report is the top-level artifact written to JSON and rendered to HTML.
type Report struct {
	GeneratedAt  time.Time    `json:"generated_at"`
	Target       string       `json:"target"`
	Cell         string       `json:"cell"`
	K6Version    string       `json:"k6_version,omitempty"`
	SLAms        int          `json:"sla_ms"`
	ThinkSec     float64      `json:"think_sec"`
	RealThinkSec float64      `json:"real_think_sec"`
	SampleLimit  int          `json:"sample_limit"`
	Method       string       `json:"method,omitempty"`
	AuthMode     string       `json:"auth_mode,omitempty"`
	HeaderNames  []string     `json:"header_names,omitempty"`
	CookieNames  []string     `json:"cookie_names,omitempty"`
	PreAuthURL   string       `json:"pre_auth_url,omitempty"`
	Insecure     bool         `json:"insecure,omitempty"`
	VUs          []int        `json:"vus"`
	Duration     string       `json:"duration"`
	Reps         int          `json:"reps"`
	Mode         string       `json:"mode,omitempty"` // sweep, auto, snapshot
	Rate         float64      `json:"rate,omitempty"` // snapshot arrival rate (req/s)
	Auto         *AutoInfo    `json:"auto,omitempty"`
	Score        *Score       `json:"score,omitempty"`
	ElapsedSec   float64      `json:"elapsed_sec,omitempty"`
	Runtime      *RuntimeInfo `json:"runtime,omitempty"`
	Runs         []Run        `json:"runs"`
}

// RuntimeInfo is the self-reported fixture configuration from /info.
type RuntimeInfo struct {
	Runtime        string `json:"runtime"`
	CPU            int    `json:"cpu"`
	Workers        int    `json:"workers"`
	Concurrency    string `json:"concurrency"`
	PoolPerWorker  int    `json:"pool_per_worker"`
	PoolTotal      int    `json:"pool_total"`
	Database       string `json:"database"`
	MaxConnections int    `json:"max_connections"`
	CPULimit       string `json:"cpu_limit"`
	MemoryLimit    string `json:"memory_limit"`
}

// Summary renders the runtime line shown in the report header.
func (r *RuntimeInfo) Summary() string {
	if r == nil {
		return ""
	}
	parts := []string{r.Runtime}
	if r.CPU > 0 {
		parts = append(parts, fmt.Sprintf("%d cores", r.CPU))
	}
	if r.Concurrency != "" {
		parts = append(parts, r.Concurrency)
	}
	if r.PoolTotal > 0 {
		parts = append(parts, fmt.Sprintf("pool %d", r.PoolTotal))
	}
	if r.Database != "" && r.Database != "none" {
		parts = append(parts, r.Database)
	}
	if r.CPULimit != "" {
		parts = append(parts, "cpu "+r.CPULimit)
	}
	if r.MemoryLimit != "" {
		parts = append(parts, "mem "+r.MemoryLimit)
	}
	return strings.Join(parts, " · ")
}

// Summary aggregates the reps for the cell: median at-SLA RPS and the
// upper-median break point. The upper median keeps one noisy low rep from
// making a clean cell look broken.
func (r Report) Summary() (atSLA float64, breakVUs int) {
	if len(r.Runs) == 0 {
		return 0, 0
	}
	vals := make([]float64, 0, len(r.Runs))
	breaks := make([]int, 0, len(r.Runs))
	for _, run := range r.Runs {
		vals = append(vals, run.AtSLARPS)
		breaks = append(breaks, run.BreakVUs)
	}
	sort.Ints(breaks)
	return median(vals), breaks[len(breaks)/2]
}

// DipVUs returns the unique lower-VU dips seen across all reps.
func (r Report) DipVUs() []int {
	set := map[int]bool{}
	for _, run := range r.Runs {
		for _, vus := range run.Dips {
			set[vus] = true
		}
	}
	out := make([]int, 0, len(set))
	for vus := range set {
		out = append(out, vus)
	}
	sort.Ints(out)
	return out
}

func median(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	cp := append([]float64(nil), xs...)
	for i := 1; i < len(cp); i++ {
		for j := i; j > 0 && cp[j-1] > cp[j]; j-- {
			cp[j-1], cp[j] = cp[j], cp[j-1]
		}
	}
	n := len(cp)
	if n%2 == 1 {
		return cp[n/2]
	}
	return (cp[n/2-1] + cp[n/2]) / 2
}

// BestStep returns the VU step with the highest RPS that is within SLA and
// under the failure threshold, plus its latency percentiles.
func BestStep(samples []Sample, slaMs int) (vus int, rps, p95, medMs float64) {
	for _, s := range samples {
		if s.P95Ms <= float64(slaMs) && s.FailPct < 5 && s.RPS > rps {
			vus, rps, p95, medMs = s.VUs, s.RPS, s.P95Ms, s.MedMs
		}
	}
	return
}

// BestObserved returns the highest-RPS step regardless of SLA. Reports fall
// back to it when a cell never met the SLA, so the peak and its latency are
// still visible instead of showing zero.
func BestObserved(samples []Sample) (vus int, rps, p95, medMs float64) {
	for _, s := range samples {
		if s.RPS > rps {
			vus, rps, p95, medMs = s.VUs, s.RPS, s.P95Ms, s.MedMs
		}
	}
	return
}

// PassedSLA reports whether any step in the rep met the SLA and failure limit.
func (r Run) PassedSLA(slaMs int) bool {
	for _, s := range r.Samples {
		if s.P95Ms <= float64(slaMs) && s.FailPct < 5 {
			return true
		}
	}
	return false
}

// PassedSLA reports whether any step in any rep met the SLA and failure limit.
func (r Report) PassedSLA() bool {
	for _, run := range r.Runs {
		if run.PassedSLA(r.SLAms) {
			return true
		}
	}
	return false
}

// LowestVU returns the smallest tested VU step.
func (r Report) LowestVU() int {
	v := 0
	for _, run := range r.Runs {
		for _, s := range run.Samples {
			if s.VUs > 0 && (v == 0 || s.VUs < v) {
				v = s.VUs
			}
		}
	}
	if v == 0 {
		for _, x := range r.VUs {
			if x > 0 && (v == 0 || x < v) {
				v = x
			}
		}
	}
	return v
}

// Peak returns the highest-RPS step across all reps, regardless of SLA.
func (r Report) Peak() (vus int, rps, p95 float64) {
	var samples []Sample
	for _, run := range r.Runs {
		samples = append(samples, run.Samples...)
	}
	vus, rps, p95, _ = BestObserved(samples)
	return
}

// EstimateUsers applies Little's Law at the at-SLA capacity point:
// users ≈ RPS × (real think time + service time). It returns the estimated
// concurrent users, the median service time used, and the VU count at the
// at-SLA point for comparison.
func (r Report) EstimateUsers(realThinkSec float64) (users int, latencyMs float64, atSLAVus int) {
	atSLARPS, _ := r.Summary()
	if atSLARPS == 0 {
		return 0, 0, 0
	}
	var lats, vus []float64
	for _, run := range r.Runs {
		v, _, _, med := BestStep(run.Samples, r.SLAms)
		if v > 0 {
			lats = append(lats, med)
			vus = append(vus, float64(v))
		}
	}
	latencyMs = median(lats)
	u := atSLARPS * (realThinkSec + latencyMs/1000)
	return int(u + 0.5), latencyMs, int(median(vus) + 0.5)
}
