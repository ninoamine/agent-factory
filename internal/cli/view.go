package cli

import (
	"fmt"
	"regexp"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ninoamine/agent-factory/internal/app/configuration"
	"github.com/ninoamine/agent-factory/internal/app/sdd"
	"github.com/ninoamine/agent-factory/internal/app/usage"
	"github.com/ninoamine/agent-factory/internal/domain"
)

type lineKind int

const (
	kindPlain   lineKind = iota // model and tool output, shown as is
	kindInfo                    // loading line, summary, notices
	kindEcho                    // the user's own submitted line
	kindWarning                 // prefixed `warning: ` (TUI-6)
	kindError                   // prefixed `error: ` (TUI-6)
	kindChunk                   // streamed text (never stored as a line kind)
	kindAdded                   // added line of an SDD diff (TUI-75)
	kindRemoved                 // removed line of an SDD diff (TUI-75)
	kindFrame                   // summary closing line: one row (TUI-74)
	kindPass                    // summary header of a pass: one row (TUI-74, TUI-75)
	kindFail                    // summary header of a fail: one row (TUI-74, TUI-75)
)

type line struct {
	kind lineKind
	text string
}

// toLines splits text into lines, prefixing every warning and error line (TUI-6).
func toLines(k lineKind, text string) []line {
	if text == "" {
		return nil
	}
	prefix := map[lineKind]string{kindWarning: "warning: ", kindError: "error: "}[k]
	parts := strings.Split(text, "\n")
	out := make([]line, len(parts))
	for i, p := range parts {
		out[i] = line{kind: k, text: prefix + p}
	}
	return out
}

// diffLines marks the added and removed lines of an SDD diff (TUI-75).
func diffLines(text string) []line {
	out := toLines(kindInfo, text)
	for i, l := range out {
		switch {
		case strings.HasPrefix(l.text, "+"):
			out[i].kind = kindAdded
		case strings.HasPrefix(l.text, "-"):
			out[i].kind = kindRemoved
		}
	}
	return out
}

// reportLines renders the write report of implement (SDD-112, TUI-77).
func reportLines(r *sdd.Report) []line {
	if r == nil {
		return nil
	}
	head := line{kind: kindPass, text: r.Header}
	if r.Failed {
		head.kind = kindFail
	}
	out := append([]line{head}, toLines(kindInfo, strings.Join(r.Files, "\n"))...)
	out = append(out, toLines(kindInfo, r.Warning)...)
	out = append(out, toLines(kindInfo, r.Next)...)
	return append(out, line{kind: kindFrame, text: r.Footer})
}

// summaryLines marks the header and closing line of a result summary by their
// position (TUI-74).
func summaryLines(summary []string, pass bool) []line {
	out := toLines(kindInfo, strings.Join(summary, "\n"))
	if len(out) == 0 {
		return nil
	}
	out[0].kind = kindFail
	if pass {
		out[0].kind = kindPass
	}
	out[len(out)-1].kind = kindFrame
	return out
}

func toRawLines(k lineKind, text string) []line { return toLines(k, text) }

var execErrorRe = regexp.MustCompile(`(?s)^error \(([a-z_]+)\): (.*)`)

// formatError turns execution's `error (kind): detail` into `kind: detail`
// (the screen adds the `error: ` prefix) and drops a repeated kind.
func formatError(s string) string {
	m := execErrorRe.FindStringSubmatch(s)
	if m == nil {
		return s
	}
	kind, rest := m[1], m[2]
	return kind + ": " + strings.TrimPrefix(rest, kind+": ")
}

// output holds the output area: logical lines plus the scroll position.
type output struct {
	lines  []line
	open   bool // the last line is a streamed line still being written
	scroll int  // wrapped lines hidden below the view; 0 means at the bottom

	// The last result of wrapped, because every scroll step needs it again.
	cache      []line
	cacheWidth int // width of cache; 0 means there is none
}

func (o *output) addAll(width int, ls []line) {
	if len(ls) == 0 {
		return
	}
	o.mutate(width, func() {
		o.open = false
		o.lines = append(o.lines, ls...)
	})
}

func (o *output) closeLine() { o.open = false }

// appendText adds streamed text to the current line (TUI-4).
func (o *output) appendText(width int, text string) {
	if text == "" {
		return
	}
	o.mutate(width, func() {
		parts := strings.Split(text, "\n")
		for i, p := range parts {
			last := i == len(parts)-1
			if last && p == "" && i > 0 {
				o.open = false
				return
			}
			if o.open {
				o.lines[len(o.lines)-1].text += p
			} else {
				o.lines = append(o.lines, line{kind: kindPlain, text: p})
			}
			o.open = last
		}
	})
}

// mutate changes the lines and keeps the view still when it is scrolled up (TUI-20).
func (o *output) mutate(width int, change func()) {
	if o.scroll == 0 {
		change()
		o.cacheWidth = 0
		return
	}
	before := len(o.wrapped(width))
	change()
	o.cacheWidth = 0
	o.scroll += len(o.wrapped(width)) - before
}

func (o *output) scrollUp(width, page int) {
	limit := max(0, len(o.wrapped(width))-page)
	o.scroll = min(o.scroll+page, limit)
}

func (o *output) scrollDown(page int) { o.scroll = max(0, o.scroll-page) }

// scrollLines moves the view by n wrapped lines, up when n is positive, between
// the oldest and the newest line (TUI-50).
func (o *output) scrollLines(width, page, n int) {
	limit := max(0, len(o.wrapped(width))-page)
	o.scroll = max(0, min(o.scroll+n, limit))
}

// wrapped soft-wraps every line to the width without adding anything (TUI-22, TUI-23).
// It breaks at spaces first, so a JSON line breaks between tokens (still valid
// JSON when copied); only a word longer than the width is split.
func (o *output) wrapped(width int) []line {
	width = max(1, width)
	if o.cacheWidth == width {
		return o.cache
	}
	var out []line
	for _, l := range o.lines {
		if l.text == "" {
			out = append(out, l)
			continue
		}
		if l.kind == kindFrame || l.kind == kindPass || l.kind == kindFail { // TUI-74: cut, never wrapped
			out = append(out, line{kind: l.kind, text: ansi.Truncate(l.text, width, "")})
			continue
		}
		for _, w := range strings.Split(ansi.Wrap(l.text, width, ""), "\n") {
			out = append(out, line{kind: l.kind, text: w})
		}
	}
	o.cache, o.cacheWidth = out, width
	return out
}

var (
	warnStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("3"))
	errStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("1"))
	dimStyle  = lipgloss.NewStyle().Faint(true)
	goodStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("2"))
)

func (l line) render(noColor bool) string {
	if noColor { // TUI-75; color never changes the text (TUI-76)
		return l.text
	}
	switch l.kind {
	case kindWarning:
		return warnStyle.Render(l.text)
	case kindError:
		return errStyle.Render(l.text)
	case kindEcho:
		return dimStyle.Render(l.text)
	}
	switch l.kind {
	case kindAdded:
		return goodStyle.Render(l.text)
	case kindRemoved:
		return errStyle.Render(l.text)
	case kindPass:
		return colorWord(l.text, "PASS", goodStyle)
	case kindFail:
		return colorWord(colorWord(l.text, "FAIL", errStyle), "REJECTED", errStyle)
	}
	return l.text
}

// colorWord colors the verdict, the last `: word` of a summary header. A header
// cut before it stays plain.
func colorWord(text, word string, style lipgloss.Style) string {
	i := strings.LastIndex(text, ": "+word)
	if i < 0 {
		return text
	}
	i += len(": ")
	return text[:i] + style.Render(word) + text[i+len(word):]
}

// View is the full-screen view; mouse capture follows TUI-54.
func (m *Model) View() tea.View {
	v := tea.NewView(m.screen())
	v.AltScreen = true
	if c := m.input.Cursor(); c != nil {
		c.Y = m.pageSize()
		if m.showStatus() {
			c.Y++
		}
		c.X = max(0, c.X-m.inputCut())
		v.Cursor = c
	}
	if !m.noMouse {
		v.MouseMode = tea.MouseModeCellMotion
	}
	return v
}

// screen draws the output area above a one-line input box (TUI-1).
func (m *Model) screen() string {
	h := m.pageSize()
	rl := m.out.wrapped(m.width)
	scroll := min(m.out.scroll, max(0, len(rl)-h))
	end := len(rl) - scroll
	start := max(0, end-h)
	rows := make([]string, 0, h)
	for _, l := range rl[start:end] {
		rows = append(rows, l.render(m.noColor))
	}
	for len(rows) < h {
		rows = append(rows, "")
	}
	if m.showStatus() { // TUI-32, TUI-59: status line, never part of the output area
		if m.noColor {
			rows = append(rows, m.statusLine())
		} else {
			rows = append(rows, dimStyle.Render(m.statusLine()))
		}
	}
	return strings.Join(rows, "\n") + "\n" + m.inputView()
}

// inputView is the one-row input box. In a window too narrow for the prompt and
// the cursor it drops columns from the left, so the cursor stays (TUI-70).
func (m *Model) inputView() string {
	v := m.input.View()
	if over := m.inputCut(); over > 0 {
		v = ansi.TruncateLeft(v, over, "")
	}
	return v
}

// inputCut is how many columns inputView drops from the left.
func (m *Model) inputCut() int {
	return max(0, ansi.StringWidth(m.input.View())-m.width)
}

var routingHelp = map[domain.RoutingCommand]string{
	domain.CmdFast:     "answer quickly",
	domain.CmdCode:     "coding tasks",
	domain.CmdReason:   "reasoning tasks",
	domain.CmdCreative: "creative writing",
}

var toolHelp = map[string]string{
	"/refresh": "reload models.json and strategies.json, refresh metadata",
	"/suggest": "suggest a strategies.json: /suggest <cost|speed|capability>",
	"/models":  "list configured models and their commands",
	"/history": "list runs; /history delete <id>; /history clear",
	"/usage":   "your use per model, declared limits, remaining and rate-limit status",
	"/help":    "show this help",
	"/sdd":     "spec-driven development: init, roadmap, plan, spec, spec-staged, spec-validate, implement, spec-review, review, last (/sdd lists them)",
}

// helpLines lists all tool commands and routing commands (TUI-8).
func helpLines() []line {
	var b strings.Builder
	b.WriteString("Tool commands:\n")
	for _, t := range domain.ToolCommands {
		fmt.Fprintf(&b, "  %-10s %s\n", t, toolHelp[t])
	}
	b.WriteString("Routing commands (start a request with one, then your prompt):\n")
	for _, c := range domain.RoutingCommands {
		fmt.Fprintf(&b, "  %-10s %s\n", c, routingHelp[c])
	}
	return toLines(kindInfo, strings.TrimRight(b.String(), "\n"))
}

// usageLines renders the /usage table with aligned columns; no cell is cut
// (TUI-89).
func usageLines(r usage.Report, err error) []line {
	var ls []line
	for _, w := range r.Warnings {
		ls = append(ls, toLines(kindWarning, w)...)
	}
	ls = append(ls, tableLines(r.Rows)...)
	if r.Message != "" {
		ls = append(ls, toLines(kindInfo, r.Message)...)
	}
	if len(r.EndpointRows) > 0 { // TUI-93
		ls = append(ls, toLines(kindInfo, r.EndpointTitle)...)
		ls = append(ls, tableLines(r.EndpointRows)...)
	}
	for _, n := range r.EndpointNotes {
		ls = append(ls, toLines(kindInfo, n)...)
	}
	return withErr(ls, err)
}

// tableLines pads each column to its widest cell (TUI-89, TUI-93).
func tableLines(rows [][]string) []line {
	var ls []line
	var widths []int
	for _, row := range rows {
		for i, c := range row {
			if i == len(widths) {
				widths = append(widths, 0)
			}
			widths[i] = max(widths[i], ansi.StringWidth(c))
		}
	}
	for _, row := range rows {
		var b strings.Builder
		for i, c := range row {
			b.WriteString(c)
			if i < len(row)-1 {
				b.WriteString(strings.Repeat(" ", widths[i]-ansi.StringWidth(c)+2))
			}
		}
		ls = append(ls, toLines(kindInfo, b.String())...)
	}
	return ls
}

// modelsLines lists each configured model with its id, provider and assigned
// routing commands (TUI-9). It never reads API keys (TUI-7).
func modelsLines(cfg configuration.Config) []line {
	if cfg.Models == nil || len(cfg.Models.Models) == 0 {
		return toLines(kindInfo, "no models configured")
	}
	var out []string
	for _, m := range cfg.Models.Models {
		cmds := cfg.AssignedCommands(m.ID)
		assigned := "none"
		if len(cmds) > 0 {
			assigned = strings.Join(cmds, ", ")
		}
		out = append(out, fmt.Sprintf("%s | provider: %s | commands: %s", m.ID, m.Provider, assigned))
	}
	return toLines(kindInfo, strings.Join(out, "\n"))
}

// refreshLines renders a /refresh outcome (REFRESH-4, REFRESH-6).
func refreshLines(o configuration.RefreshOutcome, err error) []line {
	if err != nil {
		return toLines(kindError, err.Error())
	}
	var out []line
	if !o.Applied {
		out = append(out, toLines(kindError, "refresh failed: the previous configuration stays active")...)
		for _, p := range o.Problems {
			out = append(out, toLines(kindError, p.String())...)
		}
	}
	for _, w := range o.Warnings {
		out = append(out, toLines(kindWarning, w)...)
	}
	if o.Applied {
		out = append(out, toLines(kindInfo, "refresh done")...)
		out = append(out, toLines(kindInfo, strings.TrimRight(o.Summary, "\n"))...)
	}
	return out
}
