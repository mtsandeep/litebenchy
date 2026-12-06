package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// Adaptive palette: warm paper / warm black, matching the public pages.
var (
	copper = lipgloss.AdaptiveColor{Light: "#B8431D", Dark: "#E0602F"}
	ink    = lipgloss.AdaptiveColor{Light: "#17150F", Dark: "#F8F2E7"}
	muted  = lipgloss.AdaptiveColor{Light: "#6D675A", Dark: "#B9AD9C"}
	faint  = lipgloss.AdaptiveColor{Light: "#9C927F", Dark: "#8B8071"}
	line   = lipgloss.AdaptiveColor{Light: "#D6CBB6", Dark: "#2A2620"}
	panel  = lipgloss.AdaptiveColor{Light: "#FFFDF7", Dark: "#12100E"}
	good   = lipgloss.AdaptiveColor{Light: "#2F7A4D", Dark: "#6FCF97"}
	info   = lipgloss.AdaptiveColor{Light: "#2F5F9E", Dark: "#7FB2E5"}
	warn   = lipgloss.AdaptiveColor{Light: "#8A5A14", Dark: "#D9A441"}
	bad    = lipgloss.AdaptiveColor{Light: "#B23A2A", Dark: "#E06A4F"}
	tint   = lipgloss.AdaptiveColor{Light: "#F1E5D5", Dark: "#1A1511"}
)

var (
	wordmarkStyle = lipgloss.NewStyle().Bold(true).Foreground(ink)
	modeStyle     = lipgloss.NewStyle().Foreground(muted)
	dimStyle      = lipgloss.NewStyle().Foreground(faint)
	mutedStyle    = lipgloss.NewStyle().Foreground(muted)
	accentStyle   = lipgloss.NewStyle().Foreground(copper)
	goodStyle     = lipgloss.NewStyle().Foreground(good)
	warnStyle     = lipgloss.NewStyle().Foreground(warn)
	badStyle      = lipgloss.NewStyle().Foreground(bad)
	infoStyle     = lipgloss.NewStyle().Foreground(info)

	headerRule = lipgloss.NewStyle().
			Border(lipgloss.NormalBorder(), false, false, true, false).
			BorderForeground(copper).
			PaddingBottom(1)

	cardStyle = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(line).
			Background(panel).
			Padding(1, 2)

	rowStyle = lipgloss.NewStyle().Padding(0, 1)
	selRow   = lipgloss.NewStyle().Padding(0, 1).Background(tint).Foreground(ink)

	labelStyle = lipgloss.NewStyle().Foreground(faint).Bold(true)
	helpStyle  = lipgloss.NewStyle().Foreground(faint)

	badgeGood   = lipgloss.NewStyle().Foreground(good).Bold(true)
	badgeWarn   = lipgloss.NewStyle().Foreground(warn).Bold(true)
	badgeBad    = lipgloss.NewStyle().Foreground(bad).Bold(true)
	badgeInfo   = lipgloss.NewStyle().Foreground(info).Bold(true)
	badgeCopper = lipgloss.NewStyle().Foreground(copper).Bold(true)
)

type choice struct {
	Title    string
	Desc     string
	Tag      string
	Disabled bool
}

func renderHeader(width int, mode, detail string) string {
	if width < 40 {
		width = 40
	}
	left := wordmarkStyle.Render("litebenchy")
	if mode != "" {
		left += "  " + modeStyle.Render(mode)
	}
	right := ""
	if detail != "" {
		right = dimStyle.Render(detail)
	}
	gap := width - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		gap = 1
	}
	return headerRule.Width(width).Render(left + strings.Repeat(" ", gap) + right)
}

func renderSteps(steps []string, active, width int) string {
	if len(steps) == 0 {
		return ""
	}
	if width < 64 || len(steps) > 5 {
		// Compact: only the current step and position.
		if active < 0 {
			active = 0
		}
		return accentStyle.Render(fmt.Sprintf("%02d", active+1)) +
			mutedStyle.Render(fmt.Sprintf(" / %02d  %s", len(steps), steps[active]))
	}
	var parts []string
	for i, s := range steps {
		switch {
		case i < active:
			parts = append(parts, goodStyle.Render("✓ ")+mutedStyle.Render(s))
		case i == active:
			parts = append(parts, accentStyle.Render("● "+s))
		default:
			parts = append(parts, dimStyle.Render("○ "+s))
		}
	}
	return strings.Join(parts, dimStyle.Render("  ─  "))
}

func renderCard(title, subtitle, body string, width int) string {
	if width < 20 {
		width = 20
	}
	var b strings.Builder
	b.WriteString(accentStyle.Bold(true).Render(title))
	if subtitle != "" {
		b.WriteString("\n")
		b.WriteString(mutedStyle.Render(subtitle))
	}
	if body != "" {
		b.WriteString("\n\n")
		b.WriteString(body)
	}
	// cardStyle width is outer width; inner content is width-6 (border+padding).
	return cardStyle.Width(width).Render(b.String())
}

func renderChoices(items []choice, cursor, width int) string {
	var b strings.Builder
	inner := width - 6
	if inner < 20 {
		inner = 20
	}
	for i, it := range items {
		selected := i == cursor
		marker := "  "
		if selected {
			marker = "▸ "
		}
		title := it.Title
		desc := it.Desc
		tag := it.Tag
		if it.Disabled {
			title = dimStyle.Render(title)
			desc = dimStyle.Render(desc)
		} else if selected {
			title = accentStyle.Bold(true).Render(title)
			desc = mutedStyle.Render(desc)
		} else {
			title = wordmarkStyle.Render(title)
			desc = dimStyle.Render(desc)
		}
		line := marker + title
		if tag != "" {
			line += "  " + dimStyle.Render(tag)
		}
		if desc != "" {
			line += "\n    " + desc
		}
		if selected && !it.Disabled {
			line = selRow.Width(inner).Render(line)
		} else {
			line = rowStyle.Width(inner).Render(line)
		}
		b.WriteString(line)
		if i < len(items)-1 {
			b.WriteString("\n")
		}
	}
	return b.String()
}

func renderField(label, value string, focused bool, width int) string {
	inner := width - 6
	if inner < 10 {
		inner = 10
	}
	marker := "  "
	if focused {
		marker = "▸ "
	}
	ls := labelStyle
	if focused {
		ls = accentStyle.Bold(true)
	}
	v := value
	if v == "" {
		v = dimStyle.Render("(empty)")
	}
	return ls.Render(strings.ToUpper(label)) + "\n" +
		rowStyle.Width(inner).Render(marker+v)
}

func renderFooter(hints string, width int) string {
	if width < 24 {
		width = 24
	}
	rule := dimStyle.Render(strings.Repeat("─", width))
	if hints == "" {
		return rule
	}
	return rule + "\n" + helpStyle.Render(hints)
}

func renderKeyValue(k, v string) string {
	return labelStyle.Render(strings.ToUpper(k)) + "  " + wordmarkStyle.Render(v)
}

func badge(kind, text string) string {
	switch kind {
	case "good":
		return badgeGood.Render("● " + text)
	case "warn":
		return badgeWarn.Render("! " + text)
	case "bad":
		return badgeBad.Render("✕ " + text)
	case "info":
		return badgeInfo.Render("● " + text)
	default:
		return badgeCopper.Render("● " + text)
	}
}

func fit(s string, width int) string {
	if width <= 0 {
		return s
	}
	// Rough visual clipping for user-entered strings. Keeps the shell intact.
	r := []rune(s)
	if len(r) <= width {
		return s
	}
	if width <= 1 {
		return "…"
	}
	return string(r[:width-1]) + "…"
}

func joinColumns(left, right string, gap int) string {
	return lipgloss.JoinHorizontal(lipgloss.Top, left, strings.Repeat(" ", gap), right)
}
