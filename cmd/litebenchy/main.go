package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"litebenchy/internal/config"
	"litebenchy/internal/report"
	"litebenchy/internal/runner"
	"litebenchy/internal/suite"
	"litebenchy/internal/tui"
)

// version is overridden at release time with -X main.version=<tag>.
var version = "dev"

func main() {
	suite.ImageVersion = version
	cfg := config.Default()
	var vusRaw string

	flag.StringVar(&cfg.K6Path, "k6", cfg.K6Path, "path to k6 (default: auto-detect next to litebenchy, then PATH)")
	flag.StringVar(&cfg.TargetURL, "url", "", "target URL (enables non-interactive mode)")
	flag.StringVar(&cfg.Cell, "cell", "", "run label, e.g. go:mysql")
	flag.IntVar(&cfg.SLAms, "sla", cfg.SLAms, "target p95 in milliseconds")
	flag.Float64Var(&cfg.Think, "think", cfg.Think, "think time between requests, in seconds")
	flag.Float64Var(&cfg.RealThink, "real-think", cfg.RealThink, "assumed real-user think time for the users estimate, in seconds")
	flag.IntVar(&cfg.SampleLimit, "sample-limit", cfg.SampleLimit, "max response-body KB to embed per step (0 = full body)")
	flag.StringVar(&vusRaw, "vus", joinInts(cfg.VUs), "comma-separated VU steps")
	flag.StringVar(&cfg.Duration, "duration", cfg.Duration, "duration per VU step")
	flag.IntVar(&cfg.Reps, "reps", cfg.Reps, "repetitions")
	flag.BoolVar(&cfg.AutoVUs, "auto", false, "auto VUs: double, confirm, step up from the last pass")
	flag.IntVar(&cfg.VUStart, "vu-start", cfg.VUStart, "auto mode: first VU step (doubles from here)")
	flag.IntVar(&cfg.VUStep, "vu-step", cfg.VUStep, "auto mode: max refinement resolution (VUs)")
	flag.IntVar(&cfg.VUMax, "vu-max", cfg.VUMax, "auto mode: hard VU ceiling")
	flag.IntVar(&cfg.VUConfirm, "vu-confirm", cfg.VUConfirm, "auto mode: reruns of a failing step before the break is accepted")
	flag.IntVar(&cfg.AutoBudgetSec, "auto-budget", cfg.AutoBudgetSec, "auto mode: time budget in seconds")
	flag.BoolVar(&cfg.AutoRPS, "auto-rate", false, "auto rates: ramp arrival rate (double, confirm, step up from the last pass)")
	flag.BoolVar(&cfg.RateLinear, "rate-linear", false, "auto-rate: add --rate-step each time instead of doubling")
	flag.IntVar(&cfg.RateStart, "rate-start", cfg.RateStart, "auto-rate: first rate in req/s")
	flag.IntVar(&cfg.RateStep, "rate-step", cfg.RateStep, "auto-rate: max refinement resolution (req/s; 0 disables refinement)")
	flag.IntVar(&cfg.RateMax, "rate-max", cfg.RateMax, "auto-rate: hard req/s ceiling")
	flag.Float64Var(&cfg.Rate, "rate", 0, "constant arrival rate in req/s (snapshot mode; 0 = fixed VUs)")
	flag.IntVar(&cfg.PreVUs, "pre-vus", cfg.PreVUs, "arrival-rate preallocated VUs")
	flag.IntVar(&cfg.MaxVUs, "max-vus", cfg.MaxVUs, "arrival-rate max VUs")
	flag.StringVar(&cfg.OutDir, "out", cfg.OutDir, "output directory for reports")
	flag.BoolVar(&cfg.NonInteractive, "yes", false, "run without the TUI")
	flag.BoolVar(&cfg.Insecure, "insecure", false, "skip TLS verification (self-signed / private CA)")
	flag.StringVar(&cfg.Method, "method", cfg.Method, "HTTP method (GET, POST, ...)")
	flag.StringVar(&cfg.Body, "body", "", "request body (defaults Content-Type to application/json)")

	var headers, cookies stringList
	flag.Var(&headers, "header", "request header 'Name: value' (repeatable; $ENV expanded)")
	flag.Var(&cookies, "cookie", "cookie 'name=value' (repeatable; $ENV expanded)")
	flag.StringVar(&cfg.Basic, "basic", "", "basic auth 'user:pass'")
	flag.StringVar(&cfg.PreAuthURL, "pre-auth-url", "", "URL hit once to establish a session (captures Set-Cookie)")
	flag.StringVar(&cfg.PreAuthMethod, "pre-auth-method", cfg.PreAuthMethod, "HTTP method for --pre-auth-url")
	flag.StringVar(&cfg.PreAuthBody, "pre-auth-body", "", "request body for --pre-auth-url")

	var hosts stringList
	flag.Var(&hosts, "host", "DNS override 'host=ip' (repeatable; for *.localhost / no-DNS)")
	flag.Parse()

	cfg.Headers = headers
	cfg.Cookies = cookies
	cfg.Hosts = hosts

	if parsed, err := parseVUs(vusRaw); err == nil && len(parsed) > 0 {
		cfg.VUs = parsed
	}

	if cfg.TargetURL != "" || cfg.NonInteractive {
		if cfg.TargetURL == "" {
			fmt.Fprintln(os.Stderr, "error: --url is required in non-interactive mode")
			os.Exit(1)
		}
		if cfg.Cell == "" {
			cfg.Cell = "target"
		}
		if err := runOnce(cfg); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
		return
	}

	p := tea.NewProgram(tui.New(cfg), tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func runOnce(cfg config.Config) error {
	rep, err := runner.Run(context.Background(), cfg)
	if err != nil {
		return err
	}
	path, err := report.Write(cfg.OutDir, rep)
	if err != nil {
		return err
	}
	at, br := rep.Summary()
	if rep.Auto != nil && rep.Auto.Unit == "rps" {
		fmt.Printf("cell=%s  at-SLA(p95<=%dms)=%.2f rps  last-pass=%g rps  stop=%s\n",
			rep.Cell, rep.SLAms, at, rep.Auto.LastPassRate, rep.Auto.StoppedReason)
		if rep.Auto.RunnerLimited {
			fmt.Println("runner-limited: k6 could not drive the requested rate; capacity is a lower bound")
		}
	} else {
		fmt.Printf("cell=%s  at-SLA(p95<=%dms)=%.2f rps  break=%d VUs\n", rep.Cell, rep.SLAms, at, br)
	}
	fmt.Println("report:", path)
	return nil
}

func parseVUs(s string) ([]int, error) {
	parts := strings.Split(s, ",")
	out := make([]int, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		v, err := strconv.Atoi(p)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

func joinInts(xs []int) string {
	parts := make([]string, len(xs))
	for i, x := range xs {
		parts[i] = strconv.Itoa(x)
	}
	return strings.Join(parts, ",")
}

// stringList is a repeatable string flag.
type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }

func (s *stringList) Set(v string) error {
	*s = append(*s, v)
	return nil
}
