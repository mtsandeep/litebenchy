package config

// Config is the fully-resolved run configuration (defaults + flags + TUI input).
type Config struct {
	TargetURL      string
	Cell           string
	SLAms          int
	Think          float64
	RealThink      float64
	SampleLimit    int
	VUs            []int
	Duration       string
	Reps           int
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
		OutDir:        "results",
		K6Path:        "k6",
		PreAuthMethod: "GET",
		Method:        "GET",
	}
}
