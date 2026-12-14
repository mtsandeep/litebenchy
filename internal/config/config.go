package config

// Config is the fully-resolved run configuration (defaults + flags + TUI input).
type Config struct {
	TargetURL   string
	Cell        string
	SLAms       int
	Think       float64
	RealThink   float64
	SampleLimit int
	VUs         []int
	Duration    string
	Reps        int

	// AutoVUs doubles from VUStart (1, 2, 4…) until the SLA breaks, then steps
	// up from the last pass by min(VUStep, 10% of the last pass) until the next
	// step fails. VUMax is the safety ceiling; VUConfirm reruns a failing step
	// that many times before the break is accepted (0 disables confirmation).
	// AutoBudgetSec bounds the whole sweep.
	AutoVUs       bool
	VUStart       int
	VUStep        int
	VUMax         int
	VUConfirm     int
	AutoBudgetSec int

	// Rate > 0 switches the run to a constant-arrival-rate snapshot at that
	// many requests/sec instead of a fixed VU count.
	Rate   float64
	PreVUs int
	MaxVUs int

	// AutoRPS ramps request rate instead of VUs: double from RateStart until
	// the SLA breaks, confirm a failure, then step up by
	// min(RateStep, 10% of the last pass) until the next step fails. RateLinear
	// steps by RateStep instead of doubling and skips refinement (a bounded
	// 10, 20, 30… ramp). RateStep 0 disables refinement. RateMax is the safety
	// ceiling. PreVUs/MaxVUs are sized per step from the rate.
	AutoRPS    bool
	RateLinear bool
	RateStart  int
	RateStep   int
	RateMax    int

	OutDir         string
	K6Path         string
	NonInteractive bool
	Insecure       bool
	Method         string
	Body           string

	// Auth (tier 1: static, tier 2: pre-auth URL)
	Headers       []string
	Cookies       []string
	Basic         string
	PreAuthURL    string
	PreAuthMethod string
	PreAuthBody   string
	Hosts         []string
}

// Default returns sensible defaults for a quick run.
func Default() Config {
	return Config{
		SLAms:         1000,
		Think:         0.2,
		RealThink:     5,
		SampleLimit:   16,
		VUs:           []int{10, 25, 50, 100, 200},
		Duration:      "10s",
		Reps:          3,
		VUStart:       1,
		VUStep:        25,
		VUMax:         2000,
		VUConfirm:     1,
		AutoBudgetSec: 1800,
		PreVUs:        50,
		MaxVUs:        300,
		RateStart:     10,
		RateStep:      50,
		RateMax:       5000,
		OutDir:        "results",
		K6Path:        "k6",
		PreAuthMethod: "GET",
		Method:        "GET",
	}
}
