// Package cli is the terminal screen (Bubble Tea, D-016). It does presentation
// and dispatch only; all logic lives in the application layer (ARCH-3).
package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ninoamine/agent-factory/internal/app/configuration"
	"github.com/ninoamine/agent-factory/internal/app/execution"
	"github.com/ninoamine/agent-factory/internal/app/history"
	"github.com/ninoamine/agent-factory/internal/app/routing"
	"github.com/ninoamine/agent-factory/internal/app/sdd"
	"github.com/ninoamine/agent-factory/internal/app/usage"
	"github.com/ninoamine/agent-factory/internal/domain"
)

// Startup is the result of loading configuration and metadata (TUI-11).
type Startup struct {
	Warnings         []string                // missing-file and other config warnings (CFG-2)
	Problems         []configuration.Problem // configuration errors
	MetadataWarnings []string                // META-8
	Summary          string                  // CFG-7
}

// Confirmation is a question the application asks before a destructive action
// (TUI-19). The only one in V1 is /history clear, so the type comes from history.
type Confirmation = history.Confirmation

// HistoryReply is the outcome of a /history command.
type HistoryReply = history.Reply

// SDDReply is the outcome of a /sdd command or an approval answer.
type SDDReply = sdd.Reply

// Backend is what the screen needs from the application layer. It is defined
// here, where it is consumed (CONV-4), and wired in cmd/agent-factory.
type Backend interface {
	Load(ctx context.Context) (Startup, error)
	Config() configuration.Config
	Route(input string) routing.Decision
	// Execute runs a routed decision and blocks until it ends.
	Execute(ctx context.Context, d routing.Decision, out execution.Output)
	Suggest(ctx context.Context, args string) (string, error)
	Refresh(ctx context.Context) (configuration.RefreshOutcome, error)
	History(ctx context.Context, args string) (HistoryReply, error)
	// HistoryMutates reports whether the /history arguments delete data (TUI-15).
	HistoryMutates(args string) bool
	// UsageCallsEndpoints reports whether /usage with these arguments calls at
	// least one usage endpoint (USAGE-20).
	UsageCallsEndpoints(args string) bool
	// Usage runs /usage; it calls no model (USAGE-1).
	Usage(ctx context.Context, args string) (usage.Report, error)
	// SDDKind returns the subcommand name when /sdd args run a model, else "" (SDD-40).
	SDDKind(args string) string
	// SDD runs a /sdd command; out receives streamed model output.
	SDD(ctx context.Context, args string, out execution.Output) (SDDReply, error)
	// SDDAnswerRunsModel reports whether an approval answer calls a model (TUI-35).
	SDDAnswerRunsModel(line string) bool
	// SDDAnswers lists the answers the waiting proposal accepts (SDD-80, TUI-62).
	SDDAnswers() []string
	// SDDAnswer answers the approval prompt of a waiting proposal (SDD-49).
	SDDAnswer(ctx context.Context, line string, out execution.Output) (SDDReply, error)
}

// Model is the Bubble Tea model of the screen.
type Model struct {
	backend Backend
	send    func(tea.Msg)

	width, height int
	input         textinput.Model
	recall        recall // Up/Down input recall (TUI-37..49)
	out           output
	noMouse       bool // mouse capture is off (TUI-54); only changes the scroll hint
	noColor       bool // NO_COLOR is set: no diff or verdict color (TUI-75)

	loaded     bool
	loadFailed bool
	loadCancel context.CancelFunc

	running   bool
	runCancel context.CancelFunc
	inflight  sync.WaitGroup // in-flight request goroutines, see Wait

	confirm *Confirmation
	quit    bool

	// /usage waiting on usage endpoints (TUI-90..92).
	usageWaiting   bool
	usageCancelled bool
	usageCancel    context.CancelFunc
	refreshes      int // /refresh commands that have not ended (TUI-92, REFRESH-11)

	sdd      string // SDD subcommand running or waiting for approval (TUI-27)
	approval bool   // the next submitted line answers the SDD approval prompt (TUI-25)
	answers  string // answers the waiting proposal accepts, as shown in the prompt (TUI-62)

	// Working indicator (TUI-29..36).
	now      func() time.Time // injectable clock (TUI-34)
	working  bool
	runStart time.Time
	frame    int
	tickID   int
}

// indicatorFrames and indicatorTick drive the working indicator (TUI-29).
var (
	indicatorFrames = spinner.Dot.Frames
	indicatorTick   = spinner.Dot.FPS
)

// New builds the screen. Call SetSender before the program starts.
func New(b Backend) *Model {
	in := textinput.New()
	in.Prompt = idlePrompt
	// A plain input box: no colors, and the terminal's own cursor (see View).
	in.SetStyles(textinput.Styles{})
	in.SetVirtualCursor(false)
	in.Focus()
	return &Model{backend: b, width: 80, height: 24, input: in, now: time.Now}
}

// SetSender sets how background work delivers messages (Program.Send).
func (m *Model) SetSender(send func(tea.Msg)) { m.send = send }

// Wait blocks until an in-flight request has finished, including its history
// record (EXEC-8). Call it after the program exits.
func (m *Model) Wait() { m.inflight.Wait() }

// Quitting reports whether the screen asked to exit.
func (m *Model) Quitting() bool { return m.quit }

func (m *Model) post(msg tea.Msg) {
	if m.send != nil {
		m.send(msg)
	}
}

// Messages sent by background work.
type (
	loadedMsg struct {
		s   Startup
		err error
	}
	outMsg struct {
		kind lineKind
		text string
	}
	runDoneMsg struct{}
	tickMsg    struct{ id int } // advances the working indicator (TUI-34)
	toolMsg    struct{ lines []line }
	usageMsg   struct{ lines []line } // the output of a waiting /usage
	refreshMsg struct{ lines []line }
	confirmMsg struct{ c *Confirmation }
	summaryMsg struct { // a completed part of a staged run (SDD-156)
		lines []string
		pass  bool
	}
	sddMsg struct {
		r   SDDReply
		err error
	}
)

// Init opens the screen first and starts loading in the background (TUI-10).
func (m *Model) Init() tea.Cmd {
	m.add(kindInfo, "loading configuration and model metadata...")
	ctx, cancel := context.WithCancel(context.Background())
	m.loadCancel = cancel
	b := m.backend
	return func() tea.Msg {
		s, err := b.Load(ctx)
		return loadedMsg{s: s, err: err}
	}
}

// Update handles messages.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	defer m.clampScroll()
	defer m.syncInput() // TUI-66: every state change arrives as a message
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		if msg.Width <= 0 || msg.Height <= 0 {
			break
		}
		m.width, m.height = msg.Width, msg.Height
	case tea.KeyPressMsg:
		return m.key(msg)
	case tea.PasteMsg: // Bubble Tea v2 sends pasted text apart from key presses
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		return m, cmd
	case tea.MouseMsg:
		m.mouse(msg)
	case loadedMsg:
		m.onLoaded(msg)
	case outMsg:
		m.onOut(msg)
	case runDoneMsg:
		m.running, m.runCancel = false, nil
		m.working = false // TUI-31
		m.out.closeLine()
	case toolMsg:
		m.addLines(msg.lines)
	case refreshMsg:
		m.refreshes--
		m.addLines(msg.lines)
	case usageMsg:
		m.usageCancel()
		m.usageWaiting, m.usageCancelled, m.usageCancel = false, false, nil
		m.addLines(msg.lines)
	case sddMsg:
		m.onSDD(msg)
	case summaryMsg:
		m.out.closeLine()
		m.addLines(summaryLines(msg.lines, msg.pass))
	case tickMsg:
		return m, m.onTick(msg)
	case confirmMsg:
		m.confirm = msg.c
		m.addLines(toLines(kindInfo, msg.c.Prompt))
	}
	return m, nil
}

const (
	idlePrompt = "> "
	// minTyping is the fewest typing columns a state prompt may leave (TUI-71).
	minTyping = 20
)

// prompt is the input box prompt for the current state. The order of the cases
// is what Enter and Ctrl+C act on (TUI-65).
func (m *Model) prompt() string {
	p := idlePrompt
	switch {
	case m.confirm != nil:
		p = "(y/n) > " // TUI-61
	case m.approval:
		p = "(" + m.answers + ") > " // TUI-62
	case m.usageWaiting && !m.usageCancelled:
		p = "(usage, Ctrl+C to cancel) > " // TUI-90
	case m.running:
		p = "(running, Ctrl+C to cancel) > " // TUI-63
	}
	if p != idlePrompt && m.width-ansi.StringWidth(p)-1 < minTyping {
		return idlePrompt // TUI-71
	}
	return p
}

// syncInput applies the prompt and the width left beside it, keeping the typed
// text and the cursor (TUI-68, TUI-70).
func (m *Model) syncInput() {
	p := m.prompt()
	w := max(1, m.width-ansi.StringWidth(p)-1) // one column for the cursor
	if p == m.input.Prompt && w == m.input.Width() {
		return
	}
	pos := m.input.Position()
	m.input.Prompt = p
	// textinput keeps its old visible window when the width shrinks, so show
	// everything first, then narrow it from the end and move back to the cursor.
	m.input.SetWidth(0)
	m.input.CursorEnd()
	m.input.SetWidth(w)
	m.input.CursorEnd()
	m.input.SetCursor(pos)
}

// clampScroll drops a scroll position the view can no longer show, for example
// after a resize or when the status line goes away. Otherwise a view that is at
// the bottom would not follow new output (TUI-20).
func (m *Model) clampScroll() {
	if m.out.scroll > 0 {
		m.out.scroll = min(m.out.scroll, max(0, len(m.out.wrapped(m.width))-m.pageSize()))
	}
}

// wheelStep is how many wrapped lines one wheel step scrolls (TUI-50).
const wheelStep = 3

// mouse scrolls the output area on wheel steps, in any state (TUI-50, TUI-51).
// It touches nothing else, and other mouse events are ignored (TUI-52, TUI-53).
func (m *Model) mouse(e tea.MouseMsg) {
	switch e.Mouse().Button {
	case tea.MouseWheelUp:
		m.out.scrollLines(m.width, m.pageSize(), wheelStep)
	case tea.MouseWheelDown:
		m.out.scrollLines(m.width, m.pageSize(), -wheelStep)
	}
}

// NoColor reports whether NO_COLOR turns color off (TUI-75).
func NoColor(getenv func(string) string) bool { return getenv("NO_COLOR") != "" }

// DisableColor stops the screen from coloring diffs and verdicts (TUI-75).
func (m *Model) DisableColor() { m.noColor = true }

// MouseCapture reports whether the app should capture the mouse (TUI-54).
func MouseCapture(getenv func(string) string) bool {
	return getenv("AGENT_FACTORY_NO_MOUSE") != "1"
}

// DisableMouse tells the screen that mouse capture is off (TUI-55).
func (m *Model) DisableMouse() { m.noMouse = true }

func (m *Model) key(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch k.String() {
	case "ctrl+c":
		switch {
		case m.confirm != nil: // TUI-19: cancels the prompt, does not exit
			decline := m.confirm.Decline // TUI-82
			m.confirm = nil
			m.add(kindInfo, "cancelled")
			if decline != "" {
				m.add(kindInfo, decline)
			}
		case m.approval: // TUI-25: Ctrl+C answers no
			m.add(kindEcho, "> no")
			return m, m.sddAnswer("no")
		case m.usageWaiting && !m.usageCancelled: // TUI-91: only the endpoint calls
			m.usageCancelled = true
			m.usageCancel()
		case m.running: // TUI-5
			if m.runCancel != nil {
				m.runCancel()
			}
		default: // TUI-17, also during startup
			return m.exit()
		}
		return m, nil
	case "ctrl+d":
		if m.input.Value() == "" { // TUI-18
			return m.exit()
		}
		return m, nil
	case "pgup":
		m.out.scrollUp(m.width, m.pageSize())
		return m, nil
	case "pgdown":
		m.out.scrollDown(m.pageSize())
		return m, nil
	case "up", "down":
		m.recallKey(k.String())
		return m, nil
	case "enter":
		text := m.input.Value()
		m.input.SetValue("")
		if !m.prompting() { // TUI-37, TUI-41: recorded whatever the outcome
			m.recall.add(text)
		}
		m.recall.stop() // TUI-48
		return m.submit(text)
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(k)
	return m, cmd
}

// prompting reports whether the next submitted line answers a prompt.
func (m *Model) prompting() bool { return m.confirm != nil || m.approval }

// recallKey replaces the input box content on Up or Down (TUI-43..47).
func (m *Model) recallKey(k string) {
	if m.prompting() { // TUI-42
		return
	}
	var text string
	var ok bool
	if k == "up" {
		text, ok = m.recall.older(m.input.Value())
	} else {
		text, ok = m.recall.newer()
	}
	if !ok {
		return
	}
	m.input.SetValue(text)
	m.input.CursorEnd() // TUI-46
}

func (m *Model) exit() (tea.Model, tea.Cmd) {
	if m.loadCancel != nil {
		m.loadCancel()
	}
	if m.runCancel != nil {
		m.runCancel()
	}
	if m.usageCancel != nil {
		m.usageCancel()
	}
	m.quit = true
	return m, tea.Quit
}

// pageSize is the output area height: one row less while the status line is
// shown (TUI-33, TUI-58).
func (m *Model) pageSize() int {
	h := m.height - 1
	if m.showStatus() {
		h--
	}
	return max(1, h)
}

// overflow reports whether the output has more rows than the output area would
// have without the scroll hint, so showing the hint cannot change the answer.
func (m *Model) overflow() bool {
	h := m.height - 1
	if m.working {
		h--
	}
	// Every line takes at least one row, so a long output needs no wrapping.
	return len(m.out.lines) > h || len(m.out.wrapped(m.width)) > h
}

// showStatus reports whether the status line is drawn. A window too short for
// output, status and input rows leaves it out, so the screen never exceeds the
// window height (TUI-36).
func (m *Model) showStatus() bool { return m.height >= 3 && (m.working || m.overflow()) }

// startWorking shows the working indicator from now on, with elapsed time at 0
// (TUI-30, TUI-31). Older tick loops stop because their id no longer matches.
func (m *Model) startWorking() tea.Cmd {
	m.working, m.runStart, m.frame = true, m.now(), 0
	m.tickID++
	return m.tick()
}

func (m *Model) tick() tea.Cmd {
	id := m.tickID
	return tea.Tick(indicatorTick, func(time.Time) tea.Msg { return tickMsg{id: id} })
}

func (m *Model) onTick(t tickMsg) tea.Cmd {
	if !m.working || t.id != m.tickID {
		return nil
	}
	m.frame = (m.frame + 1) % len(indicatorFrames)
	return m.tick()
}

// statusLine is the working indicator (TUI-29), the scroll hint (TUI-55), or
// both (TUI-57). Cutting at the right end drops the hint first (TUI-58).
func (m *Model) statusLine() string {
	var parts []string
	if m.working {
		// The word "working" keeps the state readable without animation or color.
		secs := int(m.now().Sub(m.runStart) / time.Second)
		parts = append(parts, fmt.Sprintf("%s working... %ds (Ctrl+C to cancel)", strings.TrimSpace(indicatorFrames[m.frame]), max(0, secs)))
	}
	if m.overflow() {
		parts = append(parts, m.scrollHint())
	}
	return ansi.Truncate(strings.Join(parts, " | "), max(0, m.width), "") // TUI-36: cut by display width, never wraps
}

// scrollHint says how to scroll, and whether newer output is below (TUI-56).
func (m *Model) scrollHint() string {
	hint := "PgUp/PgDn or mouse wheel to scroll"
	if m.noMouse {
		hint = "PgUp/PgDn to scroll"
	}
	if m.out.scroll > 0 {
		hint = "newer output below | " + hint
	}
	return hint
}

func (m *Model) onLoaded(l loadedMsg) {
	if l.err != nil {
		m.loadFailed = true // stay not-loaded: nothing may be dispatched without a configuration
		m.add(kindError, "startup failed: "+l.err.Error()+" (press Ctrl+C to exit)")
		return
	}
	m.loaded = true
	for _, w := range l.s.Warnings { // TUI-11 order
		m.addLines(toLines(kindWarning, w))
	}
	for _, p := range l.s.Problems {
		m.addLines(toLines(kindError, p.String()))
	}
	for _, w := range l.s.MetadataWarnings {
		m.addLines(toLines(kindWarning, w))
	}
	if l.s.Summary != "" {
		m.addLines(toLines(kindInfo, strings.TrimRight(l.s.Summary, "\n")))
	}
}

func (m *Model) onOut(o outMsg) {
	switch o.kind {
	case kindChunk:
		m.out.appendText(m.width, o.text)
	case kindError:
		m.out.closeLine()
		m.addLines(toLines(kindError, formatError(o.text)))
	default:
		m.out.closeLine()
		m.addLines(toLines(o.kind, o.text))
	}
}

// submit classifies a line by its first word only (TUI-2).
func (m *Model) submit(text string) (tea.Model, tea.Cmd) {
	line := strings.TrimLeftFunc(text, unicode.IsSpace)
	if strings.TrimSpace(line) == "" {
		return m, nil
	}
	if m.confirm != nil { // TUI-19: the answer is never dispatched as a command
		return m.answer(line)
	}
	if m.approval { // TUI-25: the answer is never dispatched as a command
		m.add(kindEcho, "> "+line)
		return m, m.sddAnswer(line)
	}
	m.add(kindEcho, "> "+text)
	if !m.loaded { // TUI-12
		if m.loadFailed {
			m.add(kindError, "startup failed, nothing can run; press Ctrl+C to exit")
		} else {
			m.add(kindError, "startup is in progress; try again when loading has finished")
		}
		return m, nil
	}
	first, rest := splitFirst(line)
	if isTool(first) {
		return m.tool(first, rest)
	}
	return m.routed(line)
}

func (m *Model) answer(line string) (tea.Model, tea.Cmd) {
	c := m.confirm
	m.confirm = nil
	m.add(kindEcho, "> "+line)
	if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
		m.add(kindInfo, "cancelled")
		if c.Decline != "" { // TUI-82: the decline line comes last
			m.add(kindInfo, c.Decline)
		}
		return m, nil
	}
	if m.running { // TUI-15: a request started after the prompt was asked
		m.add(kindError, "the confirmation is refused while a request is running; nothing was changed")
		return m, nil
	}
	return m, func() tea.Msg {
		lines, err := c.Run(context.Background())
		return toolMsg{lines: withErr(toLines(kindInfo, strings.Join(lines, "\n")), err)}
	}
}

func (m *Model) routed(line string) (tea.Model, tea.Cmd) {
	d := m.backend.Route(line)
	switch d.Kind {
	case routing.Routed:
	case routing.Refused:
		m.addLines(toLines(kindError, d.Message))
		if m.running { // TUI-72
			msg := "a run is still in progress"
			if m.sdd != "" {
				msg += " (/sdd " + m.sdd + ")"
			}
			m.add(kindError, msg)
		}
		return m, nil
	default:
		return m, nil
	}
	if m.sdd != "" { // TUI-27
		m.add(kindError, "/sdd "+m.sdd+" is active: routing requests are refused until it finishes")
		return m, nil
	}
	if m.running { // TUI-14
		m.add(kindError, "a request is already running")
		return m, nil
	}
	if m.refreshes > 0 { // REFRESH-11
		m.add(kindError, "routing requests are refused while /refresh is running")
		return m, nil
	}
	m.running = true
	ctx, cancel := context.WithCancel(context.Background())
	m.runCancel = cancel
	m.add(kindInfo, string(d.Model)+":") // model label (TUI-3)
	b, sink := m.backend, sink{post: m.post}
	m.inflight.Add(1)
	return m, tea.Batch(func() tea.Msg {
		defer m.inflight.Done()
		b.Execute(ctx, d, sink)
		return runDoneMsg{}
	}, m.startWorking()) // TUI-30
}

func (m *Model) tool(name, args string) (tea.Model, tea.Cmd) {
	b := m.backend
	switch name {
	case "/help":
		m.addLines(helpLines())
	case "/models":
		m.addLines(modelsLines(b.Config()))
	case "/suggest":
		return m, func() tea.Msg {
			s, err := b.Suggest(context.Background(), args)
			return toolMsg{lines: withErr(toRawLines(kindPlain, s), err)} // TUI-23: no decoration
		}
	case "/sdd":
		return m, m.sddStart(args)
	case "/usage": // runs during requests and SDD runs (TUI-88)
		return m, m.usageStart(args)
	case "/refresh":
		if m.usageWaiting { // TUI-92
			m.add(kindError, "/refresh is refused while /usage is running")
			return m, nil
		}
		if m.sdd != "" {
			m.add(kindError, "/refresh is refused while /sdd "+m.sdd+" is active")
			return m, nil
		}
		if m.running { // TUI-15, REFRESH-9
			m.add(kindError, "/refresh is refused while a request is running")
			return m, nil
		}
		m.refreshes++
		return m, func() tea.Msg {
			o, err := b.Refresh(context.Background())
			return refreshMsg{lines: refreshLines(o, err)}
		}
	case "/history":
		if m.sdd != "" && b.HistoryMutates(args) {
			m.add(kindError, "/history delete and /history clear are refused while /sdd "+m.sdd+" is active")
			return m, nil
		}
		if m.running && b.HistoryMutates(args) {
			m.add(kindError, "/history delete and /history clear are refused while a request is running")
			return m, nil
		}
		return m, func() tea.Msg {
			r, err := b.History(context.Background(), args)
			if err == nil && r.Confirm != nil {
				return confirmMsg{c: r.Confirm}
			}
			var ls []line
			for _, w := range r.Warnings {
				ls = append(ls, toLines(kindWarning, w)...)
			}
			ls = append(ls, toLines(kindInfo, strings.Join(r.Lines, "\n"))...)
			return toolMsg{lines: withErr(ls, err)}
		}
	}
	return m, nil
}

// usageStart runs /usage. It waits, and can be cancelled, only when endpoints
// are called (TUI-90).
func (m *Model) usageStart(args string) tea.Cmd {
	if m.usageWaiting { // TUI-92
		m.add(kindError, "/usage is already running")
		return nil
	}
	b := m.backend
	if !b.UsageCallsEndpoints(args) {
		return func() tea.Msg {
			r, err := b.Usage(context.Background(), args)
			return toolMsg{lines: usageLines(r, err)}
		}
	}
	if m.refreshes > 0 { // TUI-92: the adapters may already be the new ones
		m.add(kindError, "/usage is refused while /refresh is running")
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.usageWaiting, m.usageCancel = true, cancel
	return func() tea.Msg {
		r, err := b.Usage(ctx, args)
		return usageMsg{lines: usageLines(r, err)}
	}
}

func (m *Model) add(k lineKind, text string) { m.addLines(toLines(k, text)) }
func (m *Model) addLines(ls []line)          { m.out.addAll(m.width, ls) }
func isTool(first string) bool {
	for _, t := range domain.ToolCommands {
		if first == t {
			return true
		}
	}
	return false
}

func splitFirst(s string) (string, string) {
	i := strings.IndexFunc(s, unicode.IsSpace)
	if i < 0 {
		return s, ""
	}
	return s[:i], strings.TrimLeftFunc(s[i:], unicode.IsSpace)
}

func withErr(ls []line, err error) []line {
	if err != nil && !errors.Is(err, context.Canceled) {
		ls = append(ls, toLines(kindError, err.Error())...)
	}
	return ls
}

// sink adapts execution.Output to screen messages. It is safe to call from
// the request goroutine.
type sink struct{ post func(tea.Msg) }

func (s sink) Chunk(t string)  { s.post(outMsg{kind: kindChunk, text: t}) }
func (s sink) Final(t string)  { s.post(outMsg{kind: kindPlain, text: t}) }
func (s sink) Notice(t string) { s.post(outMsg{kind: kindInfo, text: t}) }
func (s sink) Error(t string)  { s.post(outMsg{kind: kindError, text: t}) }

var _ sdd.SummaryOutput = sink{}

// Summary shows a result summary while the run goes on (SDD-156).
func (s sink) Summary(lines []string, pass bool) { s.post(summaryMsg{lines: lines, pass: pass}) }

// sddStart dispatches a /sdd command. A model-using subcommand makes the screen
// busy until it finishes or its proposal is answered (TUI-27, SDD-40).
func (m *Model) sddStart(args string) tea.Cmd {
	if m.sdd != "" {
		m.add(kindError, "/sdd "+m.sdd+" is already running or waiting for approval")
		return nil
	}
	kind := m.backend.SDDKind(args)
	if m.running { // TUI-14
		m.add(kindError, "a request is already running")
		return nil
	}
	if kind != "" && m.refreshes > 0 { // REFRESH-11
		m.add(kindError, "/sdd "+kind+" is refused while /refresh is running")
		return nil
	}
	return m.sddRun(kind, kind != "", func(ctx context.Context, out execution.Output) (SDDReply, error) {
		return m.backend.SDD(ctx, args, out)
	})
}

// sddAnswer sends the approval answer (SDD-49). It may stream again for `redo`.
func (m *Model) sddAnswer(line string) tea.Cmd {
	m.approval = false
	return m.sddRun(m.sdd, m.backend.SDDAnswerRunsModel(line), func(ctx context.Context, out execution.Output) (SDDReply, error) {
		return m.backend.SDDAnswer(ctx, line, out)
	})
}

// sddRun runs an SDD step. model reports whether it calls a model, which alone
// shows the working indicator (TUI-35).
func (m *Model) sddRun(kind string, model bool, run func(context.Context, execution.Output) (SDDReply, error)) tea.Cmd {
	ctx, cancel := context.WithCancel(context.Background())
	if kind != "" {
		m.sdd = kind
	}
	m.running, m.runCancel = true, cancel
	sk := sink{post: m.post}
	m.inflight.Add(1)
	cmd := func() tea.Msg {
		defer m.inflight.Done()
		r, err := run(ctx, sk)
		return sddMsg{r: r, err: err}
	}
	if !model { // TUI-35: yes, no, edit, invalid answers and non-model subcommands
		return cmd
	}
	return tea.Batch(cmd, m.startWorking()) // TUI-30, TUI-31 (also on redo)
}

func (m *Model) onSDD(msg sddMsg) {
	m.running, m.runCancel = false, nil
	m.working = false // TUI-31: also while waiting for approval
	m.out.closeLine()
	for _, l := range msg.r.Lines {
		m.addLines(toLines(kindInfo, l))
	}
	m.addLines(toLines(kindInfo, strings.Join(msg.r.Changes, "\n"))) // TUI-78
	m.addLines(diffLines(msg.r.Diff))
	if msg.err != nil && !errors.Is(msg.err, context.Canceled) {
		m.addLines(toLines(kindError, msg.err.Error()))
	}
	m.addLines(summaryLines(msg.r.Summary, msg.r.Pass)) // SDD-84: after any error
	m.addLines(toLines(kindInfo, msg.r.Prompt))
	m.addLines(reportLines(msg.r.Report))
	if msg.r.Next != "" { // TUI-81: the last line of the run's output
		m.addLines(toLines(kindInfo, msg.r.Next))
	}
	switch {
	case msg.r.Waiting: // TUI-25
		m.approval = true
		m.answers = strings.Join(m.backend.SDDAnswers(), "/")
		return
	case msg.r.Confirm != nil: // TUI-28
		m.confirm = msg.r.Confirm
		m.addLines(toLines(kindInfo, msg.r.Confirm.Prompt))
	}
	m.sdd, m.approval = "", false
}
