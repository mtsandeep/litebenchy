package results

import (
	"sort"
	"time"
)

// Sample is one k6 step (a fixed VU count for cfg.Duration).
type Sample struct {
	VUs     int             `json:"vus"`
	Reqs    int             `json:"reqs"`
	RPS     float64         `json:"rps"`
	MedMs   float64         `json:"med_ms"`
	P95Ms   float64         `json:"p95_ms"`
	P99Ms   float64         `json:"p99_ms"`
	MaxMs   float64         `json:"max_ms"`
	FailPct float64         `json:"fail_pct"`
	Resp    *SampleResponse `json:"resp,omitempty"`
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
}

// Report is the top-level artifact written to JSON and rendered to HTML.
type Report struct {
	GeneratedAt  time.Time `json:"generated_at"`
	Target       string    `json:"target"`
	Cell         string    `json:"cell"`
	K6Version    string    `json:"k6_version,omitempty"`
	SLAms        int       `json:"sla_ms"`
	ThinkSec     float64   `json:"think_sec"`
	RealThinkSec float64   `json:"real_think_sec"`
	SampleLimit  int       `json:"sample_limit"`
	Method       string    `json:"method,omitempty"`
	AuthMode     string    `json:"auth_mode,omitempty"`
	HeaderNames  []string  `json:"header_names,omitempty"`
	CookieNames  []string  `json:"cookie_names,omitempty"`
	PreAuthURL   string    `json:"pre_auth_url,omitempty"`
	Insecure     bool      `json:"insecure,omitempty"`
	VUs          []int     `json:"vus"`
	Duration     string    `json:"duration"`
	Reps         int       `json:"reps"`
	Runs         []Run     `json:"runs"`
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
