package tui

import (
	"context"
	"fmt"
	"net/url"
	osexec "os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"litebenchy/internal/config"
	"litebenchy/internal/creds"
	"litebenchy/internal/exec"
	"litebenchy/internal/litebin"
	"litebenchy/internal/report"
	"litebenchy/internal/runner"
	"litebenchy/internal/suite"
	"litebenchy/internal/targets"
)

type screen int

// urlToggleIndex is the focus index of the advanced-options toggle on scrURL.
const urlToggleIndex = 2

const (
	scrWelcome screen = iota
	scrURL
	scrSavedTargets
	scrSaveTarget
	scrQueue
	scrConnect
	scrConnectMode
	scrToken
	scrFresh
	scrPairing
	scrWhat
	scrRunMode
	scrRemember
	scrProjects
	scrProjectPath
	scrSuite
	scrDBLayout
	scrCustomSuite
	scrProfile
	scrCustomProfile
	scrReview
	scrRunning
	scrResults
)

type validatedMsg struct {
	meta litebin.Meta
	who  litebin.Whoami
	err  error
}

type projectsMsg struct {
	meta     litebin.Meta
	projects []litebin.Project
	err      error
}

type pairingStartedMsg struct {
	server string
	start  litebin.PairingStart
}

type pairingPollMsg struct{ status string }

type pairingDoneMsg struct {
	token string
	scope string
}

type pairingFailedMsg struct{ err error }

type customItem struct {
	group string
	key   string
	label string
}

type sampleRow struct {
	Cell  string
	Event runner.Event
}

// advDraft holds the optional request options shown by the URL form toggle.
type advDraft struct {
	Method        string
	Body          string
	Headers       string
	Cookies       string
	Basic         string
	PreAuthURL    string
	PreAuthMethod string
	PreAuthBody   string
	Hosts         string
}

type runEventMsg struct{ ev exec.Event }
type runDoneMsg struct {
	results []exec.Result
	elapsed time.Duration
	err     error
}

type tickMsg time.Time

func tickCmd() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func readNext(ch chan tea.Msg) tea.Cmd {
	return func() tea.Msg {
		msg, ok := <-ch
		if !ok {
			return nil
		}
		return msg
	}
}

type Model struct {
	cfg    config.Config
	width  int
	height int

	screen  screen
	history []screen
	path    string // url, litebin, fresh

	inputs      []textinput.Model
	inputLabels []string
	focus       int
	choices     []choice
	cursor      int

	err     string
	busy    bool
	spin    spinner.Model
	running bool

	server string
	token  string
	meta   litebin.Meta
	who    litebin.Whoami

	hasSaved       bool
	savedToken     string
	savedScope     string
	maybeSaveToken bool

	pairing       bool
	pairCancel    context.CancelFunc
	pairEvents    chan tea.Msg
	pairingServer string
	pairingStart  litebin.PairingStart
	pairingStatus string

	urlDraft    string
	labelDraft  string
	urlAdvanced bool
	urlAdv      advDraft
	targets     []exec.Target

	savedTargets      []targets.Saved
	saveTargetName    string
	saveIncludeAuth   bool
	saveOverwriteName string
	note              string

	projects      []litebin.Project
	selected      map[string]bool
	projectPath   string
	projectMethod string

	cells      []suite.Cell
	suiteScope string
	suiteLabel string
	profile    suite.Profile
	plan       exec.Plan

	customStacks  map[string]bool
	customDBs     map[string]bool
	customModes   map[string]bool
	customCombine bool
	customHello   bool
	customHeavy   bool

	events       chan tea.Msg
	cancel       context.CancelFunc
	startTime    time.Time
	now          time.Time
	current      exec.Event
	samples      []sampleRow
	results      []exec.Result
	resultCursor int
	combinedPath string
	totalElapsed time.Duration
	runErr       error
}

func New(cfg config.Config) Model {
	sp := spinner.New()
	sp.Spinner = spinner.Dot
	sp.Style = lipgloss.NewStyle().Foreground(copper)

	m := Model{
		cfg: cfg, width: 100, height: 30,
		spin:     sp,
		now:      time.Now(),
		urlAdv:   advDraft{Method: "GET", PreAuthMethod: "GET"},
		selected: map[string]bool{}, projectPath: "/", projectMethod: "GET",
	}
	m.setupScreen()
	return m
}

func (m Model) Init() tea.Cmd { return textinput.Blink }

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.setInputWidths()
		return m, nil

	case tea.KeyMsg:
		key := msg.String()
		if key == "ctrl+c" {
			if m.pairing {
				m.cancelPairing()
				m.back()
				return m, nil
			}
			if m.running && m.cancel != nil {
				m.cancel()
				m.err = "aborting — cleaning up the current cell…"
				return m, nil
			}
			return m, tea.Quit
		}
		switch m.screen {
		case scrWelcome, scrWhat, scrRunMode, scrSuite, scrDBLayout, scrProfile, scrQueue, scrConnectMode, scrSavedTargets:
			switch key {
			case "up", "k":
				if m.cursor > 0 {
					m.cursor--
				}
			case "down", "j":
				if m.cursor < len(m.choices)-1 {
					m.cursor++
				}
			case "enter":
				return m.choose()
			case "d", "x":
				if m.screen == scrQueue {
					return m.removeLastTarget()
				}
				if m.screen == scrSavedTargets && m.cursor > 0 {
					return m.deleteSavedTarget()
				}
			case "esc":
				if m.screen != scrWelcome {
					m.back()
				}
			}
		case scrRemember:
			switch key {
			case "up", "k":
				if m.cursor > 0 {
					m.cursor--
				}
			case "down", "j":
				if m.cursor < len(m.choices)-1 {
					m.cursor++
				}
			case "enter":
				return m.choose()
			case "esc":
				m.finishAuth()
				return m, nil
			}
		case scrProjects:
			switch key {
			case "up", "k":
				if m.cursor > 0 {
					m.cursor--
				}
			case "down", "j":
				if m.cursor < len(m.choices)-1 {
					m.cursor++
				}
			case " ", "space":
				return m.toggleProject()
			case "enter":
				return m.submitProjects()
			case "esc":
				m.back()
			}
		case scrURL, scrSaveTarget, scrConnect, scrToken, scrFresh, scrProjectPath, scrCustomProfile:
			// With advanced options collapsed, Enter on the label submits; use
			// Tab/Down to reach the toggle.
			if m.screen == scrURL && !m.urlAdvanced && key == "enter" && m.focus == 1 {
				return m.submitForm()
			}
			if m.screen == scrURL && len(m.inputs) > urlToggleIndex && m.focus == urlToggleIndex {
				switch key {
				case " ", "left", "right":
					return m.toggleURLAdvanced()
				case "enter":
					if m.urlAdvanced {
						return m.submitForm()
					}
					return m.toggleURLAdvanced()
				case "tab", "down":
					m.focus = (m.focus + 1) % len(m.inputs)
					m.applyFocus()
					return m, nil
				case "shift+tab", "up":
					m.focus = (m.focus - 1 + len(m.inputs)) % len(m.inputs)
					m.applyFocus()
					return m, nil
				case "esc":
					m.back()
				}
				return m, nil
			}
			if m.screen == scrSaveTarget && m.focus == 1 {
				switch key {
				case " ", "left", "right":
					m.saveIncludeAuth = !m.saveIncludeAuth
					return m, nil
				case "enter":
					return m.submitForm()
				case "tab", "down", "shift+tab", "up":
					m.focus = 0
					m.applyFocus()
					return m, nil
				case "esc":
					m.back()
				}
				return m, nil
			}
			switch key {
			case "tab", "down", "enter":
				if key == "enter" && m.focus == len(m.inputs)-1 {
					return m.submitForm()
				}
				m.focus = (m.focus + 1) % len(m.inputs)
				m.applyFocus()
			case "shift+tab", "up":
				m.focus = (m.focus - 1 + len(m.inputs)) % len(m.inputs)
				m.applyFocus()
			case "esc":
				m.back()
			default:
				var cmd tea.Cmd
				m.inputs[m.focus], cmd = m.inputs[m.focus].Update(msg)
				return m, cmd
			}
		case scrPairing:
			switch key {
			case "esc":
				m.cancelPairing()
				m.back()
			case "enter":
				if m.pairingStart.UserCode != "" {
					openBrowser(m.pairingStart.ApprovalURL(m.pairingServer))
				}
			}
		case scrCustomSuite:
			items := m.customItems()
			switch key {
			case "up", "k":
				if m.cursor > 0 {
					m.cursor--
				}
			case "down", "j":
				if m.cursor < len(items)-1 {
					m.cursor++
				}
			case " ":
				if len(items) > 0 {
					m.toggleCustomItem(items[m.cursor])
				}
			case "a":
				m.selectAllCustom()
			case "enter":
				return m.buildCustomSuite()
			case "esc":
				m.back()
			}
		case scrReview:
			switch key {
			case "enter":
				return m.startPlan()
			case "esc":
				m.back()
			}
		case scrRunning:
			// ctrl+c is handled above; ignore other keys while the plan runs.
		case scrResults:
			switch key {
			case "up", "k":
				if m.resultCursor > 0 {
					m.resultCursor--
					m.err = ""
				}
			case "down", "j":
				if m.resultCursor < len(m.results)-1 {
					m.resultCursor++
					m.err = ""
				}
			case "enter", "o":
				return m.openSelectedReport()
			case "c":
				if m.combinedPath != "" {
					if err := openReport(m.combinedPath); err != nil {
						m.err = "could not open combined report: " + err.Error()
					} else {
						m.err = ""
					}
				}
			case "n":
				return m.newRun()
			case "q", "esc":
				return m, tea.Quit
			}
		}
		return m, nil

	case tickMsg:
		if m.running {
			m.now = time.Time(msg)
			return m, tickCmd()
		}
		return m, nil

	case spinner.TickMsg:
		if m.busy || m.running || m.pairing {
			var cmd tea.Cmd
			m.spin, cmd = m.spin.Update(msg)
			return m, cmd
		}
		return m, nil

	case validatedMsg:
		m.busy = false
		if msg.err != nil {
			m.err = msg.err.Error()
			return m, nil
		}
		m.meta, m.who = msg.meta, msg.who
		m.err = ""
		wasAuth := m.screen == scrPairing || m.screen == scrToken
		if m.maybeSaveToken {
			m.maybeSaveToken = false
			m.goTo(scrRemember)
		} else {
			m.goTo(scrRunMode)
		}
		if wasAuth {
			m.history = []screen{scrWelcome}
		}
		return m, nil

	case projectsMsg:
		m.busy = false
		if msg.err != nil {
			m.err = "could not load projects: " + msg.err.Error()
			m.setupScreen()
			return m, nil
		}
		if msg.meta.Domain != "" {
			m.meta = msg.meta
		}
		m.projects = msg.projects
		m.err = ""
		m.cursor = 0
		m.setupScreen()
		if len(msg.projects) == 0 {
			m.err = "this server has no projects yet"
		}
		return m, nil

	case pairingStartedMsg:
		m.pairingServer = msg.server
		m.pairingStart = msg.start
		m.pairingStatus = "waiting for approval"
		openBrowser(msg.start.ApprovalURL(msg.server))
		return m, readNext(m.pairEvents)

	case pairingPollMsg:
		m.pairingStatus = msg.status
		return m, readNext(m.pairEvents)

	case pairingDoneMsg:
		m.pairing = false
		m.pairCancel = nil
		m.token = msg.token
		m.pairingStatus = "approved"
		m.busy = true
		return m, tea.Batch(m.spin.Tick, validateCmd(m.server, m.token, m.cfg.Insecure))

	case pairingFailedMsg:
		m.pairing = false
		m.pairCancel = nil
		m.busy = false
		m.err = msg.err.Error()
		return m, nil

	case runEventMsg:
		m.current = msg.ev
		if msg.ev.Sample != nil {
			m.samples = append(m.samples, sampleRow{
				Cell:  msg.ev.Cell,
				Event: runner.Event{Rep: msg.ev.Rep, Sample: msg.ev.Sample},
			})
		}
		return m, readNext(m.events)

	case runDoneMsg:
		m.running = false
		m.cancel = nil
		m.results = msg.results
		m.resultCursor = 0
		for i, r := range msg.results {
			if r.Err == nil && r.ReportPath != "" {
				m.resultCursor = i
				break
			}
		}
		m.runErr = msg.err
		m.err = ""
		m.combinedPath = ""
		m.totalElapsed = msg.elapsed
		if m.plan.Mode == exec.ModeQuick {
			if sc := m.quickScore(); sc != nil {
				entries := make([]report.QuickEntry, 0, len(msg.results))
				for _, r := range msg.results {
					at, br := r.Report.Summary()
					achieved := r.AchievedRPS
					if !r.Gate {
						achieved = at
					}
					autoStop := ""
					if r.Report.Auto != nil {
						autoStop = r.Report.Auto.StoppedReason
					}
					breakRate := 0.0
					for _, run := range r.Report.Runs {
						if run.BreakRate > 0 && (breakRate == 0 || run.BreakRate < breakRate) {
							breakRate = run.BreakRate
						}
					}
					entries = append(entries, report.QuickEntry{
						Cell: r.Cell, ReportPath: r.ReportPath, Elapsed: r.Elapsed,
						Gate: r.Gate, Rate: r.Rate, AchievedRPS: achieved,
						Pass: r.Pass, RunnerLimited: r.RunnerLimited, BreakVUs: br,
						BreakRate: breakRate, AutoStop: autoStop, Err: r.Err,
					})
				}
				if path, err := report.WriteQuick(m.cfg.OutDir, msg.elapsed, entries, *sc); err == nil {
					m.combinedPath = path
				} else {
					m.err = "quick report: " + err.Error()
				}
			}
		} else if len(msg.results) > 1 {
			entries := make([]report.CombinedEntry, 0, len(msg.results))
			for _, r := range msg.results {
				entries = append(entries, report.CombinedEntry{
					Cell: r.Cell, ReportPath: r.ReportPath, Report: r.Report,
					Elapsed: r.Elapsed, Aborted: r.Aborted, Err: r.Err,
				})
			}
			if path, err := report.WriteCombined(m.cfg.OutDir, msg.elapsed, entries); err == nil {
				m.combinedPath = path
			} else {
				m.err = "combined report: " + err.Error()
			}
		}
		m.screen = scrResults
		return m, nil
	}
	return m, nil
}

func (m Model) View() string {
	width := m.width
	if width <= 0 {
		width = 100
	}
	if width < 48 {
		return "\n  terminal too narrow\n\n  resize to at least 48 columns\n"
	}
	steps, active := m.steps()
	header := renderHeader(width, m.modeLabel(), m.headerDetail())
	rail := renderSteps(steps, active, width)
	body := m.viewScreen(width)
	footer := renderFooter(m.footerHints(), width)
	return lipgloss.JoinVertical(lipgloss.Left,
		header,
		"",
		rail,
		"",
		body,
		"",
		footer,
	)
}

func (m *Model) modeLabel() string {
	switch m.path {
	case "url":
		return "URL benchmark"
	case "project":
		return "LiteBin benchmark"
	case "litebin":
		return "LiteBin benchmark"
	case "fresh":
		return "LiteBin setup"
	default:
		return ""
	}
}

func (m *Model) headerDetail() string {
	if m.server != "" {
		return m.server
	}
	if len(m.targets) > 0 {
		return fit(m.targets[0].URL, 46)
	}
	return ""
}

func (m *Model) steps() ([]string, int) {
	switch m.path {
	case "url":
		return []string{"Target", "Queue", "Profile", "Review", "Run", "Results"}, screenStep(m.screen, map[screen]int{
			scrSavedTargets: 0, scrURL: 0, scrQueue: 1, scrSaveTarget: 1, scrProfile: 2, scrCustomProfile: 2, scrReview: 3, scrRunning: 4, scrResults: 5,
		})
	case "project":
		return []string{"Connect", "Project", "Target", "Profile", "Review", "Run", "Results"}, screenStep(m.screen, map[screen]int{
			scrConnect: 0, scrConnectMode: 0, scrToken: 0, scrPairing: 0, scrWhat: 0, scrRemember: 0, scrProjects: 1, scrURL: 2, scrProjectPath: 2, scrProfile: 3, scrCustomProfile: 3, scrReview: 4, scrRunning: 5, scrResults: 6,
		})
	case "litebin":
		return []string{"Connect", "Mode", "Suite", "Profile", "Review", "Run", "Results"}, screenStep(m.screen, map[screen]int{
			scrConnect: 0, scrConnectMode: 0, scrToken: 0, scrPairing: 0, scrWhat: 1, scrRemember: 1, scrRunMode: 1, scrSuite: 2, scrDBLayout: 2, scrCustomSuite: 2, scrProfile: 3, scrCustomProfile: 3, scrReview: 4, scrRunning: 5, scrResults: 6,
		})
	case "fresh":
		return []string{"Install", "Connect", "Mode", "Suite", "Profile", "Review", "Run", "Results"}, screenStep(m.screen, map[screen]int{
			scrFresh: 0, scrConnect: 1, scrConnectMode: 1, scrToken: 1, scrPairing: 1, scrWhat: 2, scrRemember: 2, scrRunMode: 2, scrSuite: 3, scrDBLayout: 3, scrCustomSuite: 3, scrProfile: 4, scrCustomProfile: 4, scrReview: 5, scrRunning: 6, scrResults: 7,
		})
	default:
		return []string{"Start"}, 0
	}
}

func screenStep(s screen, steps map[screen]int) int {
	if v, ok := steps[s]; ok {
		return v
	}
	return 0
}

func (m Model) footerHints() string {
	switch m.screen {
	case scrWelcome, scrWhat, scrRunMode, scrSuite, scrDBLayout, scrProfile, scrConnectMode:
		return "↑↓ move   enter select   esc back   ctrl+c quit"
	case scrRemember:
		return "↑↓ move   enter select   esc skip   ctrl+c quit"
	case scrSavedTargets:
		return "↑↓ move   enter load   d delete   esc back   ctrl+c quit"
	case scrQueue:
		return "↑↓ move   enter select   d remove last   esc back   ctrl+c quit"
	case scrProjects:
		return "↑↓ move   space toggle   enter continue   esc back   ctrl+c quit"
	case scrCustomSuite:
		return "↑↓ move   space toggle   a select all   enter build plan   esc back"
	case scrPairing:
		return "enter open approval page   esc cancel   ctrl+c cancel"
	case scrURL:
		return "tab next   space toggles advanced   enter continue   esc back   ctrl+c quit"
	case scrSaveTarget:
		return "tab next   space toggles auth values   enter save   esc back"
	case scrConnect, scrToken, scrFresh, scrProjectPath, scrCustomProfile:
		return "tab next   shift+tab prev   enter continue   esc back   ctrl+c quit"
	case scrReview:
		return "enter run plan   esc back   ctrl+c quit"
	case scrRunning:
		return "ctrl+c abort + cleanup"
	case scrResults:
		if m.plan.Mode == exec.ModeQuick {
			return "enter/o quick report   c summary   n new run   q quit"
		}
		return "↑↓ select   enter/o report   c summary   n new run   q quit"
	default:
		return "ctrl+c quit"
	}
}

func (m *Model) goTo(s screen) {
	if m.screen != s {
		m.history = append(m.history, m.screen)
	}
	m.screen = s
	m.err = ""
	m.cursor = 0
	m.setupScreen()
}

// goToReplace moves to s without stacking duplicate hops when the user loops
// through the same screen (for example, adding several URL targets).
func (m *Model) goToReplace(s screen) {
	if n := len(m.history); n > 0 && m.history[n-1] == s {
		m.history = m.history[:n-1]
	} else if m.screen != s {
		m.history = append(m.history, m.screen)
	}
	m.screen = s
	m.err = ""
	m.cursor = 0
	m.setupScreen()
}

func (m *Model) back() {
	if len(m.history) == 0 {
		return
	}
	m.screen = m.history[len(m.history)-1]
	m.history = m.history[:len(m.history)-1]
	m.err = ""
	m.cursor = 0
	m.setupScreen()
}

func (m *Model) loadSavedCredential(server string) {
	m.hasSaved, m.savedToken, m.savedScope = false, "", ""
	store, err := creds.Load()
	if err != nil {
		return
	}
	if server == "" {
		if m.server == "" && store.LastServer != "" {
			m.server = store.LastServer
		}
		server = m.server
	}
	if e, ok := store.Get(server); ok {
		m.hasSaved = true
		m.savedToken = e.Token
		m.savedScope = e.Scope
	}
}

func (m *Model) finishAuth() {
	m.screen = scrRunMode
	m.history = []screen{scrWelcome}
	m.err = ""
	m.cursor = 0
	m.setupScreen()
}

func (m *Model) newRun() (tea.Model, tea.Cmd) {
	cfg := m.cfg
	*m = New(cfg)
	return m, textinput.Blink
}

func (m *Model) setupScreen() {
	m.inputs, m.inputLabels, m.focus = nil, nil, 0
	m.choices, m.cursor = nil, 0
	switch m.screen {
	case scrWelcome:
		m.choices = []choice{
			{Title: "Benchmark a URL", Desc: "Use an app that is already deployed and reachable"},
			{Title: "Benchmark on LiteBin", Desc: "Use an already installed LiteBin and benchmark on it."},
			{Title: "New VPS fast lane", Desc: "Install LiteBin and benchmark."},
		}
	case scrURL:
		labels := []string{"Target URL", "Run label", "Advanced request options (space toggles)"}
		values := []string{m.urlDraft, m.labelDraft, toggleText(m.urlAdvanced)}
		if m.urlAdvanced {
			labels = append(labels,
				"HTTP method", "Request body", "Headers", "Cookies",
				"Basic auth", "Pre-auth URL", "Pre-auth method", "Pre-auth body", "Host overrides")
			values = append(values,
				m.urlAdv.Method, m.urlAdv.Body, m.urlAdv.Headers, m.urlAdv.Cookies,
				m.urlAdv.Basic, m.urlAdv.PreAuthURL, m.urlAdv.PreAuthMethod, m.urlAdv.PreAuthBody, m.urlAdv.Hosts)
		}
		m.setForm(labels, values, -1)
	case scrSavedTargets:
		m.choices = []choice{{Title: "+ New target", Desc: "Configure a URL from scratch"}}
		for _, saved := range m.savedTargets {
			method := saved.Target.Method
			if method == "" {
				method = "GET"
			}
			m.choices = append(m.choices, choice{
				Title: saved.Name,
				Desc:  method + " " + saved.Target.URL,
			})
		}
	case scrSaveTarget:
		name := m.saveTargetName
		if name == "" && len(m.targets) > 0 {
			name = m.targets[len(m.targets)-1].Label
		}
		m.setForm([]string{"Target name", "Include auth values"},
			[]string{name, toggleText(m.saveIncludeAuth)}, -1)
	case scrQueue:
		if len(m.targets) > 0 {
			m.choices = append(m.choices, choice{Title: fmt.Sprintf("Continue with %d target(s)", len(m.targets)), Desc: "Choose a load profile next"})
		}
		m.choices = append(m.choices, choice{Title: "Add another target", Desc: "Queue another URL; targets run one after another"})
		if len(m.targets) > 0 {
			m.choices = append(m.choices, choice{Title: "Save last target as…", Desc: "Name it and reuse the URL plus advanced settings"})
		}

	case scrConnect:
		m.setForm([]string{"LiteBin server URL"}, []string{m.server}, -1)
	case scrConnectMode:
		if m.hasSaved {
			desc := "Saved on this machine"
			if m.savedScope != "" {
				desc += " · scope " + m.savedScope
			}
			m.choices = append(m.choices, choice{Title: "Use saved token", Desc: desc})
		}
		m.choices = append(m.choices,
			choice{Title: "Pair this machine", Desc: "Open the browser, approve this client, and pick the token scope"},
			choice{Title: "Paste an admin token", Desc: "Use a token you already created in the dashboard"},
		)
		if m.hasSaved {
			m.choices = append(m.choices, choice{Title: "Forget saved token", Desc: "Remove it from this machine"})
		}
	case scrRemember:
		m.choices = []choice{
			{Title: "Save token for next time", Desc: "Stored under your user config directory with user-only permissions"},
			{Title: "Don't save", Desc: "You will need to pair or paste a token next time"},
		}
	case scrToken:
		m.setForm([]string{"Admin token"}, []string{m.token}, 0)
	case scrFresh:
		m.setForm([]string{"LiteBin server URL"}, []string{m.server}, -1)
	case scrWhat:
		m.choices = []choice{
			{Title: "Run the fixture suite", Desc: "Deploy the fixture images, run the cells, delete each one"},
			{Title: "Benchmark existing projects", Desc: "Benchmark apps already deployed on this server"},
		}
	case scrRunMode:
		m.choices = []choice{
			{Title: "Run litebenchy", Desc: "Quick score · best run from your local machine"},
			{Title: "Run litebenchy (uncapped)", Desc: "Test until it breaks · best run from a server near the target"},
			{Title: "Advanced", Desc: "Pick suites, stacks, databases, and load profiles"},
		}
	case scrProjects:
		m.buildProjectChoices()
	case scrProjectPath:
		if m.projectPath == "" {
			m.projectPath = "/"
		}
		if m.projectMethod == "" {
			m.projectMethod = "GET"
		}
		m.setForm([]string{"Path on the project", "Method"},
			[]string{m.projectPath, m.projectMethod}, -1)
	case scrSuite:
		m.choices = []choice{
			{Title: "Table A — stacks only", Desc: "5 cells, no database", Tag: "5 cells"},
			{Title: "Table B — DB reads + writes", Desc: "Go × SQLite / MySQL / Postgres, read and write", Tag: "6 cells"},
			{Title: "All A + B", Desc: "Stacks plus database reads and writes", Tag: "11 cells"},
			{Title: "All stacks × all DBs", Desc: "Every stack against every database, read + write", Tag: "35 cells"},
			{Title: "Table C — heavy workload", Desc: "Every stack on heavy workload, no database", Tag: "5 cells"},
			{Title: "Custom matrix", Desc: "Pick exactly which stacks, databases, and modes to run", Tag: "build your own"},
		}
	case scrDBLayout:
		separate, combined := suiteVariants(m.suiteScope)
		sd, sr := cellStats(separate)
		cd, cr := cellStats(combined)
		m.choices = []choice{
			{Title: "Combined per database", Desc: "One container per stack × DB; read then write", Tag: fmt.Sprintf("%d runs · %d deploys", cr, cd)},
			{Title: "Separate read/write cells", Desc: "Each workload gets a fresh container and volume", Tag: fmt.Sprintf("%d runs · %d deploys", sr, sd)},
		}
	case scrProfile:
		profs := suite.Profiles()
		for _, p := range profs {
			m.choices = append(m.choices, choice{
				Title: p.Name,
				Desc:  fmt.Sprintf("%s VUs · %s · %d rep(s) · p95 ≤ %dms", ints(p.VUs), p.Duration, p.Reps, p.SLAms),
			})
		}
		m.choices = append(m.choices, choice{Title: "Custom", Desc: "Choose SLA, VUs, duration, reps, and sample cap"})
		if m.profile.Name == "" {
			m.cursor = 1
			if m.suiteLabel == "Table C" {
				for i, p := range profs {
					if p.Name == "Heavy" {
						m.cursor = i
						break
					}
				}
			}
		}
	case scrCustomProfile:
		m.setForm([]string{"SLA p95 (ms)", "Think (s)", "VU steps", "Duration", "Reps", "Sample cap (KB)"},
			[]string{
				strconv.Itoa(m.profile.SLAms),
				fmt.Sprintf("%g", m.profile.Think),
				ints(m.profile.VUs),
				m.profile.Duration,
				strconv.Itoa(m.profile.Reps),
				strconv.Itoa(m.profile.SampleLimit),
			}, -1)
	}
	m.setInputWidths()
}

func (m *Model) setForm(labels, values []string, passwordIndex int) {
	m.inputLabels = labels
	m.inputs = make([]textinput.Model, len(labels))
	for i, label := range labels {
		ti := textinput.New()
		ti.Placeholder = placeholderFor(label)
		ti.CharLimit = 300
		ti.Width = 64
		ti.Prompt = "› "
		ti.PromptStyle = lipgloss.NewStyle().Foreground(copper)
		ti.TextStyle = lipgloss.NewStyle().Foreground(ink)
		ti.PlaceholderStyle = lipgloss.NewStyle().Foreground(faint)
		ti.Cursor.Style = lipgloss.NewStyle().Foreground(copper)
		if i < len(values) {
			ti.SetValue(values[i])
		}
		if i == passwordIndex {
			ti.EchoMode = textinput.EchoPassword
			ti.EchoCharacter = '•'
		}
		m.inputs[i] = ti
	}
	m.focus = 0
	m.applyFocus()
	m.setInputWidths()
}

func placeholderFor(label string) string {
	l := strings.ToLower(label)
	switch {
	case strings.Contains(l, "server url"):
		return "https://your-litebin.example.com"
	case strings.Contains(l, "token"):
		return "paste the admin token"
	case strings.Contains(l, "target url"):
		return "https://app.example.com/hello"
	case strings.Contains(l, "run label"):
		return "defaults to the URL host"
	case strings.Contains(l, "pre-auth url"):
		return "https://app.example.com/login"
	case strings.Contains(l, "pre-auth method"):
		return "GET"
	case strings.Contains(l, "pre-auth body"):
		return "{\"user\":\"bench\"} (optional)"
	case strings.Contains(l, "host overrides"):
		return "app.local=127.0.0.1"
	case strings.Contains(l, "headers"):
		return "Authorization: Bearer $TOKEN"
	case strings.Contains(l, "cookies"):
		return "session=abc123"
	case strings.Contains(l, "basic"):
		return "user:pass"
	case strings.Contains(l, "method"):
		return "GET"
	case strings.Contains(l, "body"):
		return "{\"key\":\"value\"} (optional)"
	case strings.Contains(l, "path"):
		return "/"
	default:
		return ""
	}
}

func (m *Model) setInputWidths() {
	w := m.width - 12
	if w < 32 {
		w = 32
	}
	if w > 74 {
		w = 74
	}
	for i := range m.inputs {
		wi := w
		if m.screen == scrURL && m.urlAdvanced && i > urlToggleIndex {
			wi = w - 22
			if wi < 20 {
				wi = 20
			}
		}
		m.inputs[i].Width = wi
	}
}

func (m *Model) applyFocus() {
	for i := range m.inputs {
		if i == m.focus {
			m.inputs[i].Focus()
		} else {
			m.inputs[i].Blur()
		}
	}
}

func (m *Model) buildProjectChoices() {
	m.choices = nil
	if m.busy && len(m.projects) == 0 {
		return
	}
	if len(m.projects) == 0 {
		m.choices = []choice{{Title: "No projects returned", Desc: "Deploy an app on this server first, then come back.", Disabled: true}}
		return
	}
	for _, p := range m.projects {
		mark := "○ "
		if m.selected[p.ID] {
			mark = "◉ "
		}
		title := mark + p.ID
		if p.Name != nil && strings.TrimSpace(*p.Name) != "" && *p.Name != p.ID {
			title += "  " + strings.TrimSpace(*p.Name)
		}
		desc := p.Status
		if p.CustomDomain != nil && strings.TrimSpace(*p.CustomDomain) != "" {
			desc += " · " + strings.TrimSpace(*p.CustomDomain)
		} else if m.meta.Domain != "" {
			desc += " · " + fit(litebin.ProjectURL(m.meta, p), 52)
		}
		m.choices = append(m.choices, choice{Title: title, Desc: desc, Tag: p.Status})
	}
}

func (m Model) toggleProject() (tea.Model, tea.Cmd) {
	if m.busy || len(m.projects) == 0 || m.cursor < 0 || m.cursor >= len(m.projects) {
		return m, nil
	}
	if m.selected == nil {
		m.selected = map[string]bool{}
	}
	id := m.projects[m.cursor].ID
	m.selected[id] = !m.selected[id]
	cur := m.cursor
	m.buildProjectChoices()
	m.cursor = cur
	return m, nil
}

func (m Model) submitProjects() (tea.Model, tea.Cmd) {
	if m.busy {
		return m, nil
	}
	count := 0
	for _, p := range m.projects {
		if m.selected[p.ID] {
			count++
		}
	}
	if count == 0 {
		m.err = "select at least one project (space toggles)"
		return m, nil
	}
	m.err = ""
	m.goTo(scrProjectPath)
	return m, nil
}

func (m Model) removeLastTarget() (tea.Model, tea.Cmd) {
	if len(m.targets) == 0 {
		return m, nil
	}
	m.targets = m.targets[:len(m.targets)-1]
	m.cursor = 0
	if len(m.targets) == 0 {
		m.resetURLDraft()
		m.goTo(scrURL)
		return m, nil
	}
	m.setupScreen()
	return m, nil
}

func (m *Model) loadSavedTargets() {
	list, err := targets.Load()
	if err != nil {
		m.err = "could not load saved targets: " + err.Error()
		m.savedTargets = nil
		return
	}
	m.savedTargets = list
}

func (m *Model) loadTarget(t targets.Target) {
	m.urlDraft, m.labelDraft = t.URL, t.Label
	method := t.Method
	if method == "" {
		method = "GET"
	}
	preMethod := t.PreAuthMethod
	if preMethod == "" {
		preMethod = "GET"
	}
	m.urlAdv = advDraft{
		Method: method, Body: t.Body, Headers: joinList(t.Headers), Cookies: joinList(t.Cookies),
		Basic: t.Basic, PreAuthURL: t.PreAuthURL, PreAuthMethod: preMethod,
		PreAuthBody: t.PreAuthBody, Hosts: joinList(t.Hosts),
	}
	m.urlAdvanced = method != "GET" || t.Body != "" || len(t.Headers) > 0 || len(t.Cookies) > 0 ||
		t.Basic != "" || t.PreAuthURL != "" || len(t.Hosts) > 0
	m.err = ""
}

func (m Model) deleteSavedTarget() (tea.Model, tea.Cmd) {
	if m.cursor <= 0 || m.cursor > len(m.savedTargets) {
		return m, nil
	}
	name := m.savedTargets[m.cursor-1].Name
	if err := targets.Delete(name); err != nil {
		m.err = "could not delete saved target: " + err.Error()
		return m, nil
	}
	m.loadSavedTargets()
	m.cursor = 0
	m.setupScreen()
	m.note = "deleted target " + name
	return m, nil
}

func (m *Model) resetURLDraft() {
	m.urlDraft, m.labelDraft = "", ""
	m.urlAdvanced = false
	m.urlAdv = advDraft{Method: "GET", PreAuthMethod: "GET"}
}

func toggleText(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

// captureURLForm stores the current form values before the advanced fields are
// expanded or collapsed.
func (m *Model) captureURLForm() {
	if len(m.inputs) >= 2 {
		m.urlDraft = m.inputs[0].Value()
		m.labelDraft = m.inputs[1].Value()
	}
	if m.urlAdvanced && len(m.inputs) >= urlToggleIndex+10 {
		m.urlAdv.Method = m.inputs[3].Value()
		m.urlAdv.Body = m.inputs[4].Value()
		m.urlAdv.Headers = m.inputs[5].Value()
		m.urlAdv.Cookies = m.inputs[6].Value()
		m.urlAdv.Basic = m.inputs[7].Value()
		m.urlAdv.PreAuthURL = m.inputs[8].Value()
		m.urlAdv.PreAuthMethod = m.inputs[9].Value()
		m.urlAdv.PreAuthBody = m.inputs[10].Value()
		m.urlAdv.Hosts = m.inputs[11].Value()
	}
}

func (m Model) toggleURLAdvanced() (tea.Model, tea.Cmd) {
	m.captureURLForm()
	m.urlAdvanced = !m.urlAdvanced
	m.setupScreen()
	m.focus = urlToggleIndex
	m.applyFocus()
	return m, nil
}

func joinList(xs []string) string { return strings.Join(xs, "; ") }

// splitKV splits a semicolon-separated list and keeps entries that contain sep.
func splitKV(s, sep string) []string {
	var out []string
	for _, part := range strings.Split(s, ";") {
		part = strings.TrimSpace(part)
		if part == "" || !strings.Contains(part, sep) {
			continue
		}
		out = append(out, part)
	}
	return out
}

func (m *Model) initCustomSuite() {
	if m.customStacks != nil {
		return
	}
	m.customStacks = map[string]bool{}
	m.customDBs = map[string]bool{}
	m.customModes = map[string]bool{}
	for _, s := range suite.Stacks {
		m.customStacks[s] = true
	}
	for _, d := range suite.DBs {
		m.customDBs[d] = true
	}
	for _, mode := range suite.Modes {
		m.customModes[mode] = true
	}
	m.customHello = true
	m.customHeavy = false
	m.customCombine = true
}

func (m *Model) customItems() []customItem {
	items := make([]customItem, 0, len(suite.Stacks)+len(suite.DBs)+len(suite.Modes)+3)
	// Combined read+write is the default, so keep it first.
	items = append(items,
		customItem{group: "OPTIONS", key: "combine", label: "Combine read+write in one deployment"},
	)
	for _, s := range suite.Stacks {
		items = append(items, customItem{group: "STACKS", key: s, label: s})
	}
	items = append(items,
		customItem{group: "WORKLOAD", key: "standard", label: "standard (/hello)"},
		customItem{group: "WORKLOAD", key: "heavy", label: "heavy (/heavy)"},
	)
	for _, d := range suite.DBs {
		items = append(items, customItem{group: "DATABASES", key: d, label: d})
	}
	for _, mode := range suite.Modes {
		items = append(items, customItem{group: "MODES", key: mode, label: mode})
	}
	return items
}

func (m *Model) customSelected(it customItem) bool {
	switch it.group {
	case "STACKS":
		return m.customStacks[it.key]
	case "DATABASES":
		return m.customDBs[it.key]
	case "MODES":
		return m.customModes[it.key]
	case "WORKLOAD":
		if it.key == "heavy" {
			return m.customHeavy
		}
		return m.customHello
	case "OPTIONS":
		return m.customCombine
	}
	return false
}

func (m *Model) toggleCustomItem(it customItem) {
	m.initCustomSuite()
	switch it.group {
	case "STACKS":
		m.customStacks[it.key] = !m.customStacks[it.key]
	case "DATABASES":
		m.customDBs[it.key] = !m.customDBs[it.key]
	case "MODES":
		m.customModes[it.key] = !m.customModes[it.key]
	case "WORKLOAD":
		if it.key == "heavy" {
			m.customHeavy = !m.customHeavy
		} else {
			m.customHello = !m.customHello
		}
	case "OPTIONS":
		m.customCombine = !m.customCombine
	}
	m.err = ""
}

func (m *Model) selectAllCustom() {
	m.initCustomSuite()
	for _, s := range suite.Stacks {
		m.customStacks[s] = true
	}
	for _, d := range suite.DBs {
		m.customDBs[d] = true
	}
	for _, mode := range suite.Modes {
		m.customModes[mode] = true
	}
	m.customHello = true
	m.customHeavy = true
	m.err = ""
}

func countSelected(all []string, selected map[string]bool) int {
	n := 0
	for _, v := range all {
		if selected[v] {
			n++
		}
	}
	return n
}

func selectedInOrder(all []string, selected map[string]bool) []string {
	out := make([]string, 0, len(all))
	for _, v := range all {
		if selected[v] {
			out = append(out, v)
		}
	}
	return out
}

func (m Model) customCounts() (deployments, runs int) {
	stacks := countSelected(suite.Stacks, m.customStacks)
	dbs := countSelected(suite.DBs, m.customDBs)
	modes := countSelected(suite.Modes, m.customModes)
	dbRuns := stacks * dbs * modes
	dbDeploy := dbRuns
	if m.customCombine {
		dbDeploy = stacks * dbs
	}
	if modes == 0 {
		dbDeploy = 0
	}
	noDB := 0
	if m.customHello {
		noDB += stacks
	}
	if m.customHeavy {
		noDB += stacks
	}
	return dbDeploy + noDB, dbRuns + noDB
}

func (m Model) buildCustomSuite() (tea.Model, tea.Cmd) {
	stacks := selectedInOrder(suite.Stacks, m.customStacks)
	dbs := selectedInOrder(suite.DBs, m.customDBs)
	modes := selectedInOrder(suite.Modes, m.customModes)
	if len(stacks) == 0 {
		m.err = "select at least one stack"
		return m, nil
	}
	cells := suite.Custom(stacks, dbs, modes, m.customHello, m.customHeavy, m.customCombine)
	if len(cells) == 0 {
		m.err = "select at least one database + mode, or include /hello or /heavy cells"
		return m, nil
	}
	m.cells = cells
	m.suiteLabel = "Custom matrix"
	if m.customCombine {
		m.suiteLabel += " (combined)"
	}
	m.goTo(scrProfile)
	return m, nil
}

func suiteVariants(scope string) (separate, combined []suite.Cell) {
	switch scope {
	case "tableB":
		return suite.TableB(), suite.CombinedTableB()
	case "all":
		return suite.All(), suite.CombinedAll()
	case "full":
		return suite.AllStacksAllDBs(), suite.CombinedAllStacksAllDBs()
	}
	return nil, nil
}

func cellStats(cells []suite.Cell) (deploys, runs int) {
	deploys = len(cells)
	for _, c := range cells {
		runs += c.Runs()
	}
	return deploys, runs
}

func (m *Model) buildSuite(combined bool) {
	base := strings.TrimSuffix(m.suiteLabel, " (combined)")
	if combined {
		m.suiteLabel = base + " (combined)"
	} else {
		m.suiteLabel = base
	}
	separate, comb := suiteVariants(m.suiteScope)
	if combined {
		m.cells = comb
	} else {
		m.cells = separate
	}
}

func (m Model) choose() (tea.Model, tea.Cmd) {
	switch m.screen {
	case scrWelcome:
		switch m.cursor {
		case 0:
			m.path = "url"
			m.targets = nil
			m.note = ""
			m.loadSavedTargets()
			if len(m.savedTargets) > 0 {
				m.goTo(scrSavedTargets)
			} else {
				m.goTo(scrURL)
			}
		case 1:
			m.path = "litebin"
			m.loadSavedCredential("")
			m.goTo(scrConnect)
		case 2:
			m.path = "fresh"
			m.goTo(scrFresh)
		}
	case scrSavedTargets:
		if m.cursor == 0 || len(m.savedTargets) == 0 {
			m.resetURLDraft()
			m.goTo(scrURL)
			return m, nil
		}
		m.loadTarget(m.savedTargets[m.cursor-1].Target)
		m.goTo(scrURL)
		return m, nil
	case scrConnectMode:
		idx := m.cursor
		if m.hasSaved {
			if idx == 0 {
				m.token = m.savedToken
				m.maybeSaveToken = false
				m.busy = true
				m.err = ""
				return m, tea.Batch(m.spin.Tick, validateCmd(m.server, m.token, m.cfg.Insecure))
			}
			idx--
		}
		switch idx {
		case 0:
			return m.beginPairing()
		case 1:
			m.goTo(scrToken)
		default:
			if m.hasSaved {
				if err := creds.Delete(m.server); err != nil {
					m.err = "could not forget saved token: " + err.Error()
					return m, nil
				}
				m.hasSaved, m.savedToken, m.savedScope = false, "", ""
				m.cursor = 0
				m.setupScreen()
			}
		}
	case scrRemember:
		if m.cursor == 0 {
			if err := creds.Save(m.server, m.token, m.who.ScopeValue()); err != nil {
				m.err = "could not save token: " + err.Error()
				return m, nil
			}
			m.hasSaved = true
			m.savedToken = m.token
			m.savedScope = m.who.ScopeValue()
		}
		m.finishAuth()
		return m, nil
	case scrWhat:
		switch m.cursor {
		case 0:
			if !m.who.HasAdmin() {
				m.err = "the benchmark suite needs an admin-scope token to delete projects and volumes"
				return m, nil
			}
			m.goTo(scrSuite)
		case 1:
			m.path = "project"
			m.projects = nil
			m.selected = map[string]bool{}
			m.busy = true
			m.err = ""
			m.goTo(scrProjects)
			return m, tea.Batch(m.spin.Tick, loadProjectsCmd(m.server, m.token, m.cfg.Insecure))
		}
	case scrRunMode:
		switch m.cursor {
		case 0, 1:
			if !m.who.HasAdmin() {
				m.err = "the quick run needs an admin-scope token to deploy and delete the fixture"
				return m, nil
			}
			m.buildQuickPlan(m.cursor == 1)
			m.goTo(scrReview)
		case 2:
			if !m.who.HasAdmin() {
				m.err = "the benchmark suite needs an admin-scope token to delete projects and volumes"
				return m, nil
			}
			m.goTo(scrSuite)
		}
	case scrQueue:
		switch m.cursor {
		case 0:
			if len(m.targets) > 0 {
				m.goTo(scrProfile)
				return m, nil
			}
			// No targets yet: add one.
			m.resetURLDraft()
			m.goTo(scrURL)
		case 1:
			m.resetURLDraft()
			m.goTo(scrURL)
		case 2:
			if len(m.targets) > 0 {
				m.saveTargetName = m.targets[len(m.targets)-1].Label
				m.saveIncludeAuth = false
				m.saveOverwriteName = ""
				m.goTo(scrSaveTarget)
			}
		}
	case scrSuite:
		switch m.cursor {
		case 0:
			m.cells = suite.TableA()
			m.suiteLabel = "Table A"
			m.goTo(scrProfile)
		case 1:
			m.suiteScope = "tableB"
			m.suiteLabel = "Table B"
			m.goTo(scrDBLayout)
		case 2:
			m.suiteScope = "all"
			m.suiteLabel = "Table A + B"
			m.goTo(scrDBLayout)
		case 3:
			m.suiteScope = "full"
			m.suiteLabel = "All stacks × all DBs"
			m.goTo(scrDBLayout)
		case 4:
			m.cells = suite.Heavy()
			m.suiteLabel = "Table C"
			m.profile = suite.Profile{}
			m.goTo(scrProfile)
		case 5:
			m.initCustomSuite()
			m.goTo(scrCustomSuite)
		}
		return m, nil
	case scrDBLayout:
		// Combined per database is the top choice and the default.
		m.buildSuite(m.cursor == 0)
		m.goTo(scrProfile)
	case scrProfile:
		profs := suite.Profiles()
		if m.cursor == len(profs) {
			m.profile = profs[1]
			m.goTo(scrCustomProfile)
			return m, nil
		}
		m.profile = profs[m.cursor]
		m.buildPlan()
		m.goTo(scrReview)
	}
	return m, nil
}

func (m Model) submitForm() (tea.Model, tea.Cmd) {
	switch m.screen {
	case scrURL:
		raw := strings.TrimSpace(m.inputs[0].Value())
		if raw == "" {
			m.err = "target URL is required"
			return m, nil
		}
		if !strings.Contains(raw, "://") {
			raw = "https://" + raw
		}
		u, err := url.Parse(raw)
		if err != nil || u.Host == "" {
			m.err = "enter a valid http(s) URL"
			return m, nil
		}
		m.urlDraft = raw
		m.labelDraft = strings.TrimSpace(m.inputs[1].Value())
		if m.labelDraft == "" || m.labelDraft == "target" {
			m.labelDraft = u.Host
		}
		if m.labelDraft == "" {
			m.labelDraft = "litebenchy run"
		}
		target := exec.Target{URL: raw, Label: m.labelDraft, Method: "GET"}
		if m.urlAdvanced && len(m.inputs) >= urlToggleIndex+10 {
			target.Method = strings.ToUpper(strings.TrimSpace(m.inputs[3].Value()))
			if target.Method == "" {
				target.Method = "GET"
			}
			target.Body = strings.TrimSpace(m.inputs[4].Value())
			target.Headers = splitKV(m.inputs[5].Value(), ":")
			target.Cookies = splitKV(m.inputs[6].Value(), "=")
			target.Basic = strings.TrimSpace(m.inputs[7].Value())
			target.PreAuthURL = strings.TrimSpace(m.inputs[8].Value())
			target.PreAuthMethod = strings.ToUpper(strings.TrimSpace(m.inputs[9].Value()))
			if target.PreAuthMethod == "" {
				target.PreAuthMethod = "GET"
			}
			target.PreAuthBody = strings.TrimSpace(m.inputs[10].Value())
			target.Hosts = splitKV(m.inputs[11].Value(), "=")
		}
		if m.path == "project" {
			m.targets = []exec.Target{target}
			m.goTo(scrProfile)
			return m, nil
		}
		m.targets = append(m.targets, target)
		m.resetURLDraft()
		m.goToReplace(scrQueue)
		return m, nil
	case scrProjectPath:
		path := strings.TrimSpace(m.inputs[0].Value())
		if path == "" {
			path = "/"
		}
		if !strings.HasPrefix(path, "/") {
			path = "/" + path
		}
		method := strings.ToUpper(strings.TrimSpace(m.inputs[1].Value()))
		if method == "" {
			method = "GET"
		}
		m.projectPath, m.projectMethod = path, method
		m.targets = nil
		for _, p := range m.projects {
			if !m.selected[p.ID] {
				continue
			}
			label := p.ID
			if p.Name != nil && strings.TrimSpace(*p.Name) != "" {
				label = strings.TrimSpace(*p.Name)
			}
			m.targets = append(m.targets, exec.Target{
				URL:    strings.TrimRight(litebin.ProjectURL(m.meta, p), "/") + path,
				Label:  label,
				Method: method,
			})
		}
		if len(m.targets) == 0 {
			m.err = "select at least one project (space toggles)"
			return m, nil
		}
		m.goTo(scrProfile)
		return m, nil
	case scrSaveTarget:
		if len(m.targets) == 0 {
			m.err = "no target to save"
			return m, nil
		}
		name := strings.TrimSpace(m.inputs[0].Value())
		if name == "" {
			m.err = "target name is required"
			return m, nil
		}
		includeAuth := m.saveIncludeAuth
		m.saveTargetName = name
		list, err := targets.Load()
		if err != nil {
			m.err = "could not read saved targets: " + err.Error()
			return m, nil
		}
		exists := false
		for _, saved := range list {
			if saved.Name == name {
				exists = true
				break
			}
		}
		if exists && m.saveOverwriteName != name {
			m.saveOverwriteName = name
			m.err = "saved target '" + name + "' exists; press enter again to overwrite"
			return m, nil
		}
		last := m.targets[len(m.targets)-1]
		t := targets.Target{
			URL: last.URL, Label: last.Label, Method: last.Method, Body: last.Body,
			Headers: last.Headers, Cookies: last.Cookies, Basic: last.Basic,
			PreAuthURL: last.PreAuthURL, PreAuthMethod: last.PreAuthMethod,
			PreAuthBody: last.PreAuthBody, Hosts: last.Hosts,
		}
		if !includeAuth {
			t.Headers, t.Cookies, t.Basic = nil, nil, ""
			t.PreAuthURL, t.PreAuthMethod, t.PreAuthBody = "", "", ""
		}
		if err := targets.Save(name, t); err != nil {
			m.err = "could not save target: " + err.Error()
			return m, nil
		}
		m.loadSavedTargets()
		m.saveOverwriteName = ""
		m.note = "saved target " + name
		m.screen = scrQueue
		m.cursor = 0
		m.setupScreen()
		return m, nil
	case scrConnect, scrFresh:
		server := strings.TrimSpace(m.inputs[0].Value())
		if server == "" {
			m.err = "LiteBin server URL is required"
			return m, nil
		}
		m.server, m.token = server, ""
		m.loadSavedCredential(server)
		m.goTo(scrConnectMode)
		return m, nil
	case scrToken:
		token := strings.TrimSpace(m.inputs[0].Value())
		if token == "" {
			m.err = "admin token is required"
			return m, nil
		}
		m.token = token
		m.maybeSaveToken = true
		m.busy = true
		m.err = ""
		return m, tea.Batch(m.spin.Tick, validateCmd(m.server, token, m.cfg.Insecure))
	case scrCustomProfile:
		p := suite.Profile{Name: "Custom", SLAms: m.profile.SLAms, Think: m.profile.Think, RealThink: m.profile.RealThink, Duration: m.profile.Duration, Reps: m.profile.Reps, SampleLimit: m.profile.SampleLimit, VUs: m.profile.VUs}
		if v, err := strconv.Atoi(strings.TrimSpace(m.inputs[0].Value())); err == nil && v > 0 {
			p.SLAms = v
		}
		if v, err := strconv.ParseFloat(strings.TrimSpace(m.inputs[1].Value()), 64); err == nil && v >= 0 {
			p.Think = v
		}
		if v, err := parseVUs(m.inputs[2].Value()); err == nil && len(v) > 0 {
			p.VUs = v
		}
		if v := strings.TrimSpace(m.inputs[3].Value()); v != "" {
			p.Duration = v
		}
		if v, err := strconv.Atoi(strings.TrimSpace(m.inputs[4].Value())); err == nil && v > 0 {
			p.Reps = v
		}
		if v, err := strconv.Atoi(strings.TrimSpace(m.inputs[5].Value())); err == nil && v >= 0 {
			p.SampleLimit = v
		}
		m.profile = p
		m.buildPlan()
		m.goTo(scrReview)
	}
	return m, nil
}

func (m *Model) buildQuickPlan(uncapped bool) {
	q := exec.DefaultQuick()
	q.Uncapped = uncapped
	m.plan = exec.Plan{
		Mode:  exec.ModeQuick,
		Quick: &q,
		Profile: suite.Profile{
			Name:        "Auto",
			SLAms:       q.SLAms,
			Think:       0.2,
			RealThink:   q.ThinkSec,
			VUs:         []int{q.Auto.Start},
			Duration:    q.Duration,
			Reps:        1,
			SampleLimit: q.SampleLimit,
		},
		Server: m.server, Token: m.token, Meta: m.meta,
		OutDir: m.cfg.OutDir, K6Path: m.cfg.K6Path, Insecure: m.cfg.Insecure,
		Cleanup: true,
	}
}

func (m *Model) buildPlan() {
	m.plan = exec.Plan{
		Profile:  m.profile,
		OutDir:   m.cfg.OutDir,
		K6Path:   m.cfg.K6Path,
		Insecure: m.cfg.Insecure,
		Cleanup:  true,
	}
	if m.path == "url" || m.path == "project" {
		m.plan.Mode = exec.ModeURL
		m.plan.Targets = m.targets
		m.plan.Cleanup = false
	} else {
		m.plan.Mode = exec.ModeSuite
		m.plan.Cells = m.cells
		m.plan.Server = m.server
		m.plan.Token = m.token
		m.plan.Meta = m.meta
	}
}

func (m Model) startPlan() (tea.Model, tea.Cmd) {
	if m.plan.Mode != exec.ModeQuick && len(m.plan.Cells) == 0 && len(m.plan.Targets) == 0 {
		m.err = "nothing to run"
		return m, nil
	}
	m.screen = scrRunning
	m.running = true
	m.busy = false
	m.err = ""
	m.current = exec.Event{}
	m.samples = nil
	m.results = nil
	m.resultCursor = 0
	m.combinedPath = ""
	m.totalElapsed = 0
	m.runErr = nil
	m.startTime, m.now = time.Now(), time.Now()
	m.events = make(chan tea.Msg, 128)
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	plan := m.plan
	ch := m.events
	go func() {
		defer close(ch)
		started := time.Now()
		results, err := exec.Run(ctx, plan, func(ev exec.Event) {
			ch <- runEventMsg{ev: ev}
		})
		ch <- runDoneMsg{results: results, elapsed: time.Since(started), err: err}
	}()
	return m, tea.Batch(m.spin.Tick, tickCmd(), readNext(m.events))
}

func validateCmd(server, token string, insecure bool) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		c, err := litebin.New(server, token, insecure)
		if err != nil {
			return validatedMsg{err: err}
		}
		meta, who, err := c.Validate(ctx)
		return validatedMsg{meta: meta, who: who, err: err}
	}
}

// beginPairing starts LiteBin's device flow: the user approves in the browser
// and the token arrives over the channel without being pasted into the TUI.
func (m *Model) beginPairing() (tea.Model, tea.Cmd) {
	m.goTo(scrPairing)
	m.pairing = true
	m.busy = false
	m.pairingServer = m.server
	m.pairingStart = litebin.PairingStart{}
	m.pairingStatus = "starting pairing…"
	m.maybeSaveToken = true
	m.err = ""
	ctx, cancel := context.WithCancel(context.Background())
	m.pairCancel = cancel
	ch := make(chan tea.Msg, 32)
	m.pairEvents = ch
	server, insecure := m.server, m.cfg.Insecure
	go func() {
		defer close(ch)
		pairLoop(ctx, server, "litebenchy TUI", "admin", insecure, ch)
	}()
	return m, tea.Batch(m.spin.Tick, readNext(ch))
}

func (m *Model) cancelPairing() {
	if m.pairCancel != nil {
		m.pairCancel()
		m.pairCancel = nil
	}
	m.pairing = false
	m.pairEvents = nil
}

func pairLoop(ctx context.Context, server, clientName, scope string, insecure bool, ch chan<- tea.Msg) {
	client, err := litebin.New(server, "", insecure)
	if err != nil {
		ch <- pairingFailedMsg{err: err}
		return
	}
	start, err := client.StartPairing(ctx, clientName, scope)
	if err != nil {
		ch <- pairingFailedMsg{err: err}
		return
	}
	ch <- pairingStartedMsg{server: client.BaseURL, start: start}

	interval := time.Duration(start.Interval) * time.Second
	if interval < time.Second {
		interval = 3 * time.Second
	}
	if interval > 10*time.Second {
		interval = 10 * time.Second
	}
	expires := time.Duration(start.ExpiresIn) * time.Second
	if expires <= 0 {
		expires = 10 * time.Minute
	}
	deadline := time.Now().Add(expires)

	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
		}
		if time.Now().After(deadline) {
			ch <- pairingFailedMsg{err: fmt.Errorf("pairing expired; start again")}
			return
		}
		poll, err := client.PollPairing(ctx, start.DeviceCode)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			continue // transient network or rate-limit error
		}
		switch poll.Status {
		case "ok":
			if poll.Token == "" {
				continue
			}
			ch <- pairingDoneMsg{token: poll.Token, scope: poll.Scope}
			return
		case "denied":
			ch <- pairingFailedMsg{err: fmt.Errorf("pairing was denied in the dashboard")}
			return
		case "expired":
			ch <- pairingFailedMsg{err: fmt.Errorf("pairing expired; start again")}
			return
		default:
			ch <- pairingPollMsg{status: "waiting for approval"}
		}
	}
}

func openBrowser(rawURL string) error {
	if rawURL == "" {
		return fmt.Errorf("empty open target")
	}
	var cmd *osexec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = osexec.Command("rundll32", "url.dll,FileProtocolHandler", rawURL)
	case "darwin":
		cmd = osexec.Command("open", rawURL)
	default:
		cmd = osexec.Command("xdg-open", rawURL)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

func openReport(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	return openBrowser(abs)
}

func (m Model) openSelectedReport() (tea.Model, tea.Cmd) {
	if m.plan.Mode == exec.ModeQuick {
		if m.combinedPath == "" {
			m.err = "the quick report was not written; no score is available"
			return m, nil
		}
		if err := openReport(m.combinedPath); err != nil {
			m.err = "could not open the quick report: " + err.Error()
			return m, nil
		}
		m.err = ""
		return m, nil
	}
	if len(m.results) == 0 {
		return m, nil
	}
	cursor := m.resultCursor
	if cursor < 0 {
		cursor = 0
	}
	if cursor >= len(m.results) {
		cursor = len(m.results) - 1
	}
	r := m.results[cursor]
	if r.Err != nil {
		m.err = "this cell failed before a report was written: " + r.Err.Error()
		return m, nil
	}
	if r.ReportPath == "" {
		m.err = "no report was written for this run"
		return m, nil
	}
	if err := openReport(r.ReportPath); err != nil {
		m.err = "could not open report: " + err.Error()
		return m, nil
	}
	m.err = ""
	return m, nil
}

func loadProjectsCmd(server, token string, insecure bool) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		c, err := litebin.New(server, token, insecure)
		if err != nil {
			return projectsMsg{err: err}
		}
		meta, err := c.Meta(ctx)
		if err != nil {
			return projectsMsg{err: err}
		}
		projects, err := c.ListProjects(ctx)
		return projectsMsg{meta: meta, projects: projects, err: err}
	}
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

func ints(xs []int) string {
	parts := make([]string, len(xs))
	for i, x := range xs {
		parts[i] = strconv.Itoa(x)
	}
	return strings.Join(parts, ",")
}
