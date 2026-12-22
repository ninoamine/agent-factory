package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/charmbracelet/x/ansi"
	"github.com/ninoamine/agent-factory/internal/app/configuration"
	"github.com/ninoamine/agent-factory/internal/app/execution"
	"github.com/ninoamine/agent-factory/internal/app/metadata"
	"github.com/ninoamine/agent-factory/internal/app/routing"
	"github.com/ninoamine/agent-factory/internal/app/sdd"
	"github.com/ninoamine/agent-factory/internal/app/strategies"
	"github.com/ninoamine/agent-factory/internal/app/usage"
)

const secret = "sk-test-SECRET"

// ---- fakes ----

// fakeAdapter streams "Hel", waits for the gate, then streams "lo" (usage 3/2/5).
type fakeAdapter struct {
	gate     chan struct{}
	first    chan struct{}
	calls    atomic.Int32
	err      error
	onceChnk sync.Once
}

func newAdapter() *fakeAdapter {
	return &fakeAdapter{gate: make(chan struct{}), first: make(chan struct{})}
}

func (a *fakeAdapter) Execute(ctx context.Context, model, prompt string) (execution.Response, error) {
	return execution.Response{}, errors.New("not used")
}

func (a *fakeAdapter) Stream(ctx context.Context, model, prompt string, onChunk func(string)) (execution.Response, error) {
	a.calls.Add(1)
	if a.err != nil {
		return execution.Response{}, a.err
	}
	onChunk("Hel")
	a.onceChnk.Do(func() { close(a.first) })
	select {
	case <-a.gate:
	case <-ctx.Done():
		return execution.Response{}, ctx.Err()
	}
	onChunk("lo")
	i, o, t := 3, 2, 5
	return execution.Response{Text: "Hello", Usage: execution.Usage{Input: &i, Output: &o, Total: &t}}, nil
}

func (a *fakeAdapter) Cancel() error { return nil }

// plainAdapter has no Cancel method (EXEC-3 notice).
type plainAdapter struct{ a *fakeAdapter }

func (p plainAdapter) Execute(ctx context.Context, m, pr string) (execution.Response, error) {
	return p.a.Execute(ctx, m, pr)
}

func (p plainAdapter) Stream(ctx context.Context, m, pr string, f func(string)) (execution.Response, error) {
	return p.a.Stream(ctx, m, pr, f)
}

type resolver struct{ a execution.Adapter }

func (r resolver) Executor(string) (execution.Adapter, bool) { return r.a, true }

type fakeBackend struct {
	cfg      configuration.Config
	startup  Startup
	loadGate chan struct{}
	loadErr  error
	adapter  execution.Adapter

	suggestText string
	usageReport usage.Report
	usageArgs   []string
	usageGate   chan struct{} // when set, /usage waits on it, as on an endpoint
	usageCalls  atomic.Int32
	usageEnded  atomic.Int32       // calls that saw their context cancelled
	refreshGate chan struct{}      // when set, the first /refresh blocks until it is closed
	recorder    execution.Recorder // run history, when a test needs it
	noRedo      bool               // redo is refused at the prompt (SDD-77)
	stale       bool               // the proposal is out of date (SDD-143)
	v26         bool               // the fake follows issue #26: short list, show, open, next line

	configCalls  atomic.Int32
	refreshCalls atomic.Int32
	historyCalls atomic.Int32
	cleared      atomic.Bool
	historyGate  chan struct{} // when set, History blocks until it is closed

	sddMu      sync.Mutex
	sddCalls   []string
	sddAnswers []string
	sddGate    chan struct{} // when set, SDD blocks (after streaming) until it is closed
	answerGate chan struct{} // when set, SDDAnswer blocks until it is closed
}

func fixtureConfig() configuration.Config {
	return configuration.Config{
		Dir: "/tmp/af",
		Models: &configuration.ModelsFile{
			Providers: map[string]configuration.ProviderEntry{"p": {APIKey: secret}},
			Models:    []configuration.ModelEntry{{ID: "m1", Provider: "p"}, {ID: "m2", Provider: "p"}},
		},
		Strategies: &configuration.StrategiesFile{
			Strategy: "cost",
			Commands: map[string]configuration.CommandAssignment{
				"/fast":     {Enabled: true, Models: []string{"m1"}},
				"/code":     {Enabled: true, Models: []string{"m2"}},
				"/reason":   {Enabled: true, Models: []string{"m2"}},
				"/creative": {Enabled: false},
			},
		},
	}
}

func newBackend(a execution.Adapter) *fakeBackend {
	cfg := fixtureConfig()
	return &fakeBackend{cfg: cfg, adapter: a, startup: Startup{Summary: cfg.Summary()}}
}

func (b *fakeBackend) UsageCallsEndpoints(string) bool { return b.usageGate != nil }

func (b *fakeBackend) Usage(ctx context.Context, args string) (usage.Report, error) {
	b.usageArgs = append(b.usageArgs, args)
	if b.usageGate != nil { // a stalled usage endpoint
		b.usageCalls.Add(1)
		select {
		case <-b.usageGate:
		case <-ctx.Done():
			b.usageEnded.Add(1)
			r := b.usageReport
			r.Warnings = []string{`usage endpoint of "a" cancelled`}
			return r, nil
		}
	}
	return b.usageReport, nil
}

func (b *fakeBackend) Load(ctx context.Context) (Startup, error) {
	if b.loadErr != nil {
		return Startup{}, b.loadErr
	}
	if b.loadGate != nil {
		select {
		case <-b.loadGate:
		case <-ctx.Done():
			return Startup{}, ctx.Err()
		}
	}
	return b.startup, nil
}

func (b *fakeBackend) Config() configuration.Config {
	b.configCalls.Add(1)
	return b.cfg
}

func (b *fakeBackend) Route(input string) routing.Decision { return routing.Route(b.cfg, input) }

func (b *fakeBackend) Execute(ctx context.Context, d routing.Decision, out execution.Output) {
	execution.Service{Providers: resolver{b.adapter}, History: b.recorder}.Run(ctx, b.cfg, d, out)
}

func (b *fakeBackend) Suggest(ctx context.Context, args string) (string, error) {
	return b.suggestText, nil
}

func (b *fakeBackend) Refresh(ctx context.Context) (configuration.RefreshOutcome, error) {
	if n := b.refreshCalls.Add(1); b.refreshGate != nil {
		if n > 1 { // as the manager does
			return configuration.RefreshOutcome{}, configuration.ErrRefreshInProgress
		}
		<-b.refreshGate
	}
	return configuration.RefreshOutcome{Applied: true, Summary: b.cfg.Summary()}, nil
}

func (b *fakeBackend) History(ctx context.Context, args string) (HistoryReply, error) {
	b.historyCalls.Add(1)
	if b.historyGate != nil {
		<-b.historyGate
	}
	if strings.HasPrefix(args, "clear") {
		return HistoryReply{Confirm: &Confirmation{
			Prompt: "Delete all history entries? Type y or yes to confirm.",
			Run: func(ctx context.Context) ([]string, error) {
				b.cleared.Store(true)
				return []string{"history cleared"}, nil
			},
		}}, nil
	}
	return HistoryReply{Lines: []string{"entry-1"}}, nil
}

func (b *fakeBackend) HistoryMutates(args string) bool {
	return strings.HasPrefix(args, "delete") || strings.HasPrefix(args, "clear")
}

func (b *fakeBackend) SDDKind(args string) string { return sdd.ModelSubcommand(args) }

// SDD fakes /sdd: init asks a confirmation, implement returns a write report,
// others stream and wait for approval.
func (b *fakeBackend) SDD(ctx context.Context, args string, out execution.Output) (SDDReply, error) {
	b.sddMu.Lock()
	b.sddCalls = append(b.sddCalls, args)
	b.sddMu.Unlock()
	switch {
	case strings.HasPrefix(args, "init"):
		return SDDReply{Confirm: &Confirmation{Prompt: "SDD init will create files. Create them? (yes/no)",
			Run: func(context.Context) ([]string, error) { return []string{"created specs/index.md"}, nil }}}, nil
	case args == "last": // SDD-122: the fake has no editor
		return SDDReply{Lines: []string{"no editor: set VISUAL or EDITOR to open the result"}}, nil
	case args == "":
		return SDDReply{Lines: []string{"SDD subcommands: init, roadmap"}}, nil
	}
	out.Chunk("proposal-stream")
	if b.sddGate != nil {
		select {
		case <-b.sddGate:
		case <-ctx.Done():
			return SDDReply{Lines: []string{"nothing was written"}}, nil
		}
	}
	if strings.HasPrefix(args, "implement") { // no approval (SDD-101)
		return SDDReply{Report: &sdd.Report{Header: head("implement AUTH: written"),
			Files: []string{"  created a.go (+1 -0)"}, Next: "Next: x", Footer: strings.Repeat("─", 60)}}, nil
	}
	if b.v26 { // SDD-119: a short list, no diff
		return SDDReply{Changes: []string{"  changed specs/index.md (+1 -1)"}, Summary: []string{"── spec-validate AUTH: FAIL ──"},
			Prompt: "Write these files? valid answers: yes | no | redo [feedback] | edit | show | open", Waiting: true}, nil
	}
	return SDDReply{Lines: []string{"new file: specs/features/x.md\n+ hello\nWrite these files? valid answers: yes | no | redo [feedback] | edit"}, Waiting: true}, nil
}

// SDDAnswerRunsModel mirrors the application: only redo calls a model, except
// when the fake is set to refuse it (SDD-77).
func (b *fakeBackend) SDDAnswerRunsModel(line string) bool {
	first, _ := splitFirst(strings.TrimSpace(line))
	return !b.noRedo && strings.EqualFold(first, "redo")
}

func (b *fakeBackend) SDDAnswers() []string {
	switch {
	case b.stale:
		return []string{"no", "show", "open"}
	case b.v26 && b.noRedo:
		return []string{"yes", "no", "edit", "show", "open"}
	case b.v26:
		return []string{"yes", "no", "redo", "edit", "show", "open"}
	case b.noRedo:
		return []string{"yes", "no", "edit"}
	}
	return []string{"yes", "no", "redo", "edit"}
}

func (b *fakeBackend) SDDAnswer(ctx context.Context, line string, out execution.Output) (SDDReply, error) {
	b.sddMu.Lock()
	b.sddAnswers = append(b.sddAnswers, line)
	b.sddMu.Unlock()
	if b.answerGate != nil {
		<-b.answerGate
	}
	switch strings.Fields(line)[0] {
	case "redo":
		if !b.noRedo {
			return b.SDD(ctx, "spec x", out)
		}
		return SDDReply{Lines: []string{"redo is not available"}, Waiting: true}, nil
	case "maybe":
		return SDDReply{Lines: []string{"valid answers: yes | no | redo [feedback] | edit"}, Waiting: true}, nil
	case "edit":
		return SDDReply{Lines: []string{"edited proposal shown again"}, Waiting: true}, nil
	case "show":
		return SDDReply{Changes: []string{"  changed specs/index.md (+1 -1)"}, Diff: "changed file: specs/index.md\n- old\n+ new", Waiting: true}, nil
	case "open":
		return SDDReply{Lines: []string{"no editor: set VISUAL or EDITOR to open the result"}, Waiting: true}, nil
	case "yes":
		return SDDReply{Lines: []string{"written: specs/features/x.md"}, Next: "next: /sdd implement AUTH"}, nil
	}
	return SDDReply{Lines: []string{"discarded; nothing was written"}}, nil
}

func (b *fakeBackend) answers() []string {
	b.sddMu.Lock()
	defer b.sddMu.Unlock()
	return append([]string(nil), b.sddAnswers...)
}

// ---- harness: drives the model without a terminal ----

type harness struct {
	t    *testing.T
	m    *Model
	msgs chan tea.Msg
}

func newHarness(t *testing.T, b *fakeBackend) *harness {
	t.Helper()
	h := &harness{t: t, msgs: make(chan tea.Msg, 1024)}
	h.m = New(b)
	h.m.SetSender(func(msg tea.Msg) { h.msgs <- msg })
	h.run(h.m.Init())
	h.feed(tea.WindowSizeMsg{Width: 80, Height: 24})
	return h
}

func (h *harness) run(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	go func() {
		msg := cmd()
		// A batch runs each part in its own goroutine, in no fixed order, as
		// Bubble Tea does; no test relies on the order.
		if batch, ok := msg.(tea.BatchMsg); ok {
			for _, c := range batch {
				h.run(c)
			}
			return
		}
		if msg != nil {
			h.msgs <- msg
		}
	}()
}

func (h *harness) feed(msg tea.Msg) {
	_, cmd := h.m.Update(msg)
	h.run(cmd)
}

func (h *harness) send(text string) {
	h.m.input.SetValue(text)
	h.feed(tea.KeyPressMsg{Code: tea.KeyEnter})
}

func (h *harness) key(k tea.Key) { h.feed(tea.KeyPressMsg(k)) }

// keyText is a key press that types s.
func keyText(s string) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: []rune(s)[0], Text: s}
}

var (
	keyCtrlC = tea.Key{Code: 'c', Mod: tea.ModCtrl}
	keyCtrlD = tea.Key{Code: 'd', Mod: tea.ModCtrl}
	keyEnter = tea.Key{Code: tea.KeyEnter}
	keyUp    = tea.Key{Code: tea.KeyUp}
	keyDown  = tea.Key{Code: tea.KeyDown}
	keyLeft  = tea.Key{Code: tea.KeyLeft}
	keyPgUp  = tea.Key{Code: tea.KeyPgUp}
	keyPgDn  = tea.Key{Code: tea.KeyPgDown}
)

// waitFor processes messages until cond holds (2 s limit).
func (h *harness) waitFor(what string, cond func() bool) {
	h.t.Helper()
	deadline := time.After(2 * time.Second)
	for !cond() {
		select {
		case msg := <-h.msgs:
			h.feed(msg)
		case <-time.After(5 * time.Millisecond):
		case <-deadline:
			h.t.Fatalf("timed out waiting for %s; screen:\n%s", what, h.m.screen())
		}
	}
}

func (h *harness) waitScreen(sub string) {
	h.t.Helper()
	h.waitFor("screen to contain "+sub, func() bool { return strings.Contains(h.m.screen(), sub) })
}

// settle processes pending messages for a short moment.
func (h *harness) settle() {
	for {
		select {
		case msg := <-h.msgs:
			h.feed(msg)
		case <-time.After(30 * time.Millisecond):
			return
		}
	}
}

func (h *harness) all() string {
	var b strings.Builder
	for _, l := range h.m.out.lines {
		b.WriteString(l.text + "\n")
	}
	return b.String()
}

func ready(t *testing.T, b *fakeBackend) *harness {
	t.Helper()
	h := newHarness(t, b)
	h.waitFor("startup to finish", func() bool { return h.m.loaded })
	return h
}

func lineIndex(s, sub string) int { return strings.Index(s, sub) }

// ---- tests ----

func TestTUI1_LayoutOutputAboveOneLineInput(t *testing.T) { // AC1
	t.Run("TUI-1", func(t *testing.T) {
		h := ready(t, newBackend(newAdapter()))
		rows := strings.Split(h.m.screen(), "\n")
		if len(rows) != 24 {
			t.Fatalf("want 24 rows, got %d", len(rows))
		}
		if !strings.HasPrefix(rows[23], "> ") {
			t.Fatalf("last row should be the input box, got %q", rows[23])
		}
		if !strings.Contains(strings.Join(rows[:23], "\n"), "Providers (1)") {
			t.Fatal("startup summary should be in the output area above the input")
		}
	})
}

func TestTUI3_TUI4_StreamedOutputLabelAndUsage(t *testing.T) { // AC2
	t.Run("TUI-3 TUI-4", func(t *testing.T) {
		a := newAdapter()
		h := ready(t, newBackend(a))
		h.send("/code hi")
		h.waitScreen("Hel")
		if scr := h.m.screen(); strings.Contains(scr, "Hello") || !strings.Contains(scr, "m2:") {
			t.Fatalf("TUI-3/4: want label and partial chunk before the rest arrives:\n%s", scr)
		}
		close(a.gate)
		h.waitScreen("Hello")
		h.waitScreen("model: m2 | input tokens: 3 | output tokens: 2 | total tokens: 5")
		all := h.all()
		if !(lineIndex(all, "m2:") < lineIndex(all, "Hello") && lineIndex(all, "Hello") < lineIndex(all, "input tokens: 3")) {
			t.Fatalf("TUI-3: order must be label, text, usage:\n%s", all)
		}
	})
}

func TestTUI5_TUI16_CtrlCCancelsAndReturnsToIdle(t *testing.T) { // AC3
	t.Run("TUI-5 TUI-16", func(t *testing.T) {
		for _, tc := range []struct {
			name     string
			adapter  func(*fakeAdapter) execution.Adapter
			wantNote bool
		}{
			{"cancellable", func(a *fakeAdapter) execution.Adapter { return a }, false},
			{"non-cancellable", func(a *fakeAdapter) execution.Adapter { return plainAdapter{a} }, true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				a := newAdapter()
				h := ready(t, newBackend(tc.adapter(a)))
				h.send("/code hi")
				h.waitScreen("Hel")
				h.key(keyCtrlC)
				h.waitScreen("error: interrupted")
				h.waitFor("idle input", func() bool { return !h.m.running })
				if h.m.Quitting() {
					t.Fatal("TUI-5: Ctrl+C while a request runs must not exit")
				}
				if got := strings.Contains(h.all(), "could not be cancelled"); got != tc.wantNote {
					t.Fatalf("TUI-16: notice shown = %v, want %v\n%s", got, tc.wantNote, h.all())
				}
			})
		}
	})
}

func TestTUI9_TUI7_ModelsListsFieldsWithoutKeys(t *testing.T) { // AC4
	t.Run("TUI-9 TUI-7", func(t *testing.T) {
		h := ready(t, newBackend(newAdapter()))
		h.send("/models")
		h.waitScreen("m1 | provider: p | commands: /fast")
		h.waitScreen("m2 | provider: p | commands: /code, /reason")
		if strings.Contains(h.all(), secret) || strings.Contains(h.m.screen(), secret) {
			t.Fatal("TUI-7: the key must never be displayed")
		}
	})
}

func TestTUI7_NoKeyInSummaryErrorOrHelp(t *testing.T) { // AC5
	t.Run("TUI-7", func(t *testing.T) {
		a := newAdapter()
		a.err = &execution.Error{Kind: execution.KindAuth, Err: errors.New("rejected key " + secret)}
		h := ready(t, newBackend(a))
		h.send("/code hi")
		h.waitScreen("auth")
		h.send("/help")
		h.waitScreen("/refresh")
		if strings.Contains(h.all(), secret) {
			t.Fatalf("TUI-7: key leaked:\n%s", h.all())
		}
	})
}

func TestTUI6_WarningAndErrorPrefixesWithoutColor(t *testing.T) { // AC6
	t.Run("TUI-6", func(t *testing.T) {
		t.Setenv("NO_COLOR", "1")
		a := newAdapter()
		a.err = &execution.Error{Kind: execution.KindProviderFailure, Err: errors.New("boom")}
		b := newBackend(a)
		b.startup.Warnings = []string{"/tmp/af/models.json is missing"}
		h := ready(t, b)
		h.waitScreen("warning: /tmp/af/models.json is missing")
		h.send("/code hi")
		h.waitScreen("error: provider_failure: boom")
		if strings.Contains(h.all(), "provider_failure: provider_failure") {
			t.Fatal("the error kind must not repeat")
		}
	})
}

func TestTUI2_DispatchByFirstWord(t *testing.T) { // AC7
	t.Run("TUI-2", func(t *testing.T) {
		a := newAdapter()
		b := newBackend(a)
		h := ready(t, b)
		h.send("hello")
		h.waitScreen("error: input must start with a routing command")
		before := b.configCalls.Load()
		h.send("/models extra")
		h.waitScreen("m1 | provider")
		if b.configCalls.Load() == before {
			t.Fatal("TUI-2: /models should reach its handler")
		}
		if a.calls.Load() != 0 {
			t.Fatal("TUI-2: neither line may reach the provider")
		}
	})
}

func TestTUI8_HelpListsAllCommands(t *testing.T) { // AC8
	t.Run("TUI-8", func(t *testing.T) {
		h := ready(t, newBackend(newAdapter()))
		h.send("/help")
		h.waitScreen("/creative")
		for _, c := range []string{"/refresh", "/suggest", "/models", "/history", "/help", "/fast", "/code", "/reason", "/creative"} {
			if !strings.Contains(h.all(), c) {
				t.Errorf("TUI-8: /help misses %s", c)
			}
		}
	})
}

func TestTUI10_TUI11_LoadingLineThenOrderedResults(t *testing.T) { // AC9
	t.Run("TUI-10 TUI-11", func(t *testing.T) {
		b := newBackend(newAdapter())
		b.loadGate = make(chan struct{})
		b.startup = Startup{
			Warnings:         []string{"models.json is missing"},
			Problems:         []configuration.Problem{{File: "strategies.json", Path: "$.strategy", Reason: "bad"}},
			MetadataWarnings: []string{"metadata fetch failed for m1"},
			Summary:          "SUMMARY-LINE",
		}
		h := newHarness(t, b)
		if !strings.Contains(h.m.screen(), "loading") {
			t.Fatalf("TUI-10: want a loading line:\n%s", h.m.screen())
		}
		close(b.loadGate)
		h.waitScreen("SUMMARY-LINE")
		all := h.all()
		order := []string{"warning: models.json is missing", "error: strategies.json", "warning: metadata fetch failed", "SUMMARY-LINE"}
		last := -1
		for _, s := range order {
			i := lineIndex(all, s)
			if i <= last {
				t.Fatalf("TUI-11: %q out of order in:\n%s", s, all)
			}
			last = i
		}
	})
}

func TestTUI12_LineBeforeLoadingFinishesIsRefused(t *testing.T) { // AC10
	t.Run("TUI-12", func(t *testing.T) {
		b := newBackend(newAdapter())
		b.loadGate = make(chan struct{})
		h := newHarness(t, b)
		h.send("/models")
		if !strings.Contains(h.m.screen(), "startup is in progress") {
			t.Fatalf("want a refusal:\n%s", h.m.screen())
		}
		if b.configCalls.Load() != 0 {
			t.Fatal("TUI-12: nothing may be dispatched")
		}
	})
}

func TestTUI13_TUI14_WhileRequestRuns(t *testing.T) { // AC11
	t.Run("TUI-13 TUI-14", func(t *testing.T) {
		a := newAdapter()
		h := ready(t, newBackend(a))
		h.send("/code hi")
		h.waitScreen("Hel")
		h.send("/models")
		h.waitScreen("m1 | provider")
		h.send("/help")
		h.waitScreen("Tool commands:")
		h.send("/history")
		h.waitScreen("entry-1")
		h.send("/suggest cost")
		h.settle()
		if !h.m.running {
			t.Fatal("TUI-13: the stream must keep going")
		}
		h.send("/code again")
		h.waitScreen("error: a request is already running")
		if a.calls.Load() != 1 {
			t.Fatalf("TUI-14: provider called %d times, want 1", a.calls.Load())
		}
		close(a.gate)
		h.waitScreen("total tokens: 5")
	})
}

func TestTUI15_MutatingCommandsRefusedWhileRunning(t *testing.T) { // AC12
	t.Run("TUI-15", func(t *testing.T) {
		a := newAdapter()
		b := newBackend(a)
		h := ready(t, b)
		h.send("/code hi")
		h.waitScreen("Hel")
		h.send("/history clear")
		h.send("/history delete abc")
		h.send("/refresh")
		h.settle()
		if b.historyCalls.Load() != 0 || b.refreshCalls.Load() != 0 {
			t.Fatal("TUI-15: neither command may reach the application")
		}
		if !strings.Contains(h.all(), "refused") {
			t.Fatalf("TUI-15: want a refusal message:\n%s", h.all())
		}
		close(a.gate)
		h.waitScreen("total tokens: 5")
	})
}

func TestTUI15_ConfirmAnsweredAfterRequestStartedIsRefused(t *testing.T) {
	t.Run("TUI-15 clear confirmed while a request runs", func(t *testing.T) {
		a := newAdapter()
		b := newBackend(a)
		b.historyGate = make(chan struct{})
		h := ready(t, b)
		h.send("/history clear") // the prompt is still being fetched
		h.send("/code hi")       // a request starts before the prompt arrives
		h.waitScreen("Hel")
		close(b.historyGate)
		h.waitScreen("Type y or yes")
		h.send("y")
		h.settle()
		if b.cleared.Load() {
			t.Fatal("TUI-15: history must not be cleared while a request runs")
		}
		if !strings.Contains(h.all(), "refused") {
			t.Fatalf("want a refusal:\n%s", h.all())
		}
		close(a.gate)
		h.waitScreen("total tokens: 5")
	})
}

func TestTUI17_TUI18_ExitKeys(t *testing.T) { // AC13
	t.Run("TUI-17 TUI-18", func(t *testing.T) {
		t.Run("TUI-17 Ctrl+C idle", func(t *testing.T) {
			h := ready(t, newBackend(newAdapter()))
			h.key(keyCtrlC)
			if !h.m.Quitting() {
				t.Fatal("want exit")
			}
		})
		t.Run("TUI-17 Ctrl+C during startup", func(t *testing.T) {
			b := newBackend(newAdapter())
			b.loadGate = make(chan struct{})
			h := newHarness(t, b)
			h.key(keyCtrlC)
			if !h.m.Quitting() {
				t.Fatal("want exit")
			}
		})
		t.Run("TUI-18 Ctrl+D empty", func(t *testing.T) {
			h := ready(t, newBackend(newAdapter()))
			h.key(keyCtrlD)
			if !h.m.Quitting() {
				t.Fatal("want exit")
			}
		})
		t.Run("TUI-18 Ctrl+D with text", func(t *testing.T) {
			h := ready(t, newBackend(newAdapter()))
			h.m.input.SetValue("abc")
			h.key(keyCtrlD)
			if h.m.Quitting() {
				t.Fatal("must do nothing")
			}
		})
	})
}

func TestTUI19_ConfirmationPrompt(t *testing.T) { // AC14
	t.Run("TUI-19", func(t *testing.T) {
		t.Run("n cancels", func(t *testing.T) {
			b := newBackend(newAdapter())
			h := ready(t, b)
			h.send("/history clear")
			h.waitFor("prompt", func() bool { return h.m.confirm != nil })
			h.send("n")
			h.settle()
			if b.cleared.Load() {
				t.Fatal("history must stay")
			}
		})
		t.Run("yes confirms", func(t *testing.T) {
			b := newBackend(newAdapter())
			h := ready(t, b)
			h.send("/history clear")
			h.waitFor("prompt", func() bool { return h.m.confirm != nil })
			h.send("yes")
			h.waitScreen("history cleared")
			if !b.cleared.Load() {
				t.Fatal("history should be cleared")
			}
		})
		t.Run("a command is an answer, not dispatched", func(t *testing.T) {
			b := newBackend(newAdapter())
			h := ready(t, b)
			h.send("/history clear")
			h.waitFor("prompt", func() bool { return h.m.confirm != nil })
			before := b.configCalls.Load()
			h.send("/models")
			h.settle()
			if b.cleared.Load() || b.configCalls.Load() != before || h.m.confirm != nil {
				t.Fatal("TUI-19: /models must cancel the prompt and not run")
			}
		})
		t.Run("Ctrl+C cancels the prompt only", func(t *testing.T) {
			h := ready(t, newBackend(newAdapter()))
			h.send("/history clear")
			h.waitFor("prompt", func() bool { return h.m.confirm != nil })
			h.key(keyCtrlC)
			if h.m.confirm != nil || h.m.Quitting() {
				t.Fatal("TUI-19: the prompt is cancelled and the app keeps running")
			}
		})
	})
}

func TestTUI20_TUI21_Scrolling(t *testing.T) { // AC15
	t.Run("TUI-20 TUI-21", func(t *testing.T) {
		b := newBackend(newAdapter())
		var sb strings.Builder
		for i := 1; i <= 100; i++ {
			fmt.Fprintf(&sb, "row-%03d\n", i)
		}
		b.suggestText = sb.String()
		h := ready(t, b)
		h.send("/suggest x")
		h.waitScreen("row-100")
		h.key(keyPgUp)
		if strings.Contains(h.m.screen(), "row-100") {
			t.Fatal("TUI-21: PgUp should move the view up")
		}
		before := h.m.screen()
		h.feed(outMsg{kind: kindInfo, text: "NEWEST"})
		if h.m.screen() != before {
			t.Fatal("TUI-20: new output must not move a scrolled-up view")
		}
		for range 10 {
			h.key(keyPgDn)
		}
		h.feed(outMsg{kind: kindInfo, text: "NEWEST-2"})
		if !strings.Contains(h.m.screen(), "NEWEST-2") {
			t.Fatal("TUI-20: at the bottom the newest line must show")
		}
	})
}

func TestTUI23_LongModelIDKeepsJSONValid(t *testing.T) {
	t.Run("TUI-23 long id breaks between tokens", func(t *testing.T) {
		long := "provider/" + strings.Repeat("m", 66)
		sug, err := strategies.Suggest("capability", []metadata.Entry{
			{ID: long, Capabilities: []string{"code", "reasoning", "creative"}, Speed: "fast"},
		})
		if err != nil {
			t.Fatal(err)
		}
		text, err := sug.Render("/tmp/af")
		if err != nil {
			t.Fatal(err)
		}
		b := newBackend(newAdapter())
		b.suggestText = text
		h := ready(t, b)
		h.feed(tea.WindowSizeMsg{Width: 80, Height: 60})
		h.send("/suggest capability")
		h.waitScreen("Paste into")
		var block []string
		in := false
		for _, r := range strings.Split(h.m.screen(), "\n") {
			switch {
			case strings.HasPrefix(r, "```json"):
				in = true
			case strings.HasPrefix(r, "```") && in:
				in = false
			case in:
				block = append(block, r)
			}
		}
		var f configuration.StrategiesFile
		if err := json.Unmarshal([]byte(strings.Join(block, "\n")), &f); err != nil {
			t.Fatalf("copied block is not JSON: %v\n%s", err, strings.Join(block, "\n"))
		}
		if errs := f.Validate(); len(errs) > 0 {
			t.Fatalf("fails strategies.json schema: %v", errs)
		}
	})
}

func TestTUI22_SoftWrapAndReflow(t *testing.T) { // AC16
	t.Run("TUI-22", func(t *testing.T) {
		b := newBackend(newAdapter())
		b.suggestText = strings.Repeat("a", 200)
		h := ready(t, b)
		h.send("/suggest x")
		h.waitScreen(strings.Repeat("a", 40))
		widths := func() []int {
			var w []int
			for _, r := range strings.Split(h.m.screen(), "\n") {
				if r != "" && strings.Trim(r, "a") == "" {
					w = append(w, len(r))
				}
			}
			return w
		}
		if got := fmt.Sprint(widths()); got != "[80 80 40]" {
			t.Fatalf("want wrap at 80, got %s", got)
		}
		h.feed(tea.WindowSizeMsg{Width: 120, Height: 24})
		if got := fmt.Sprint(widths()); got != "[120 80]" {
			t.Fatalf("want reflow at 120, got %s", got)
		}
	})
	t.Run("TUI-22 wraps at a space, not inside a word", func(t *testing.T) {
		b := newBackend(newAdapter())
		b.suggestText = strings.TrimSpace(strings.Repeat("words ", 40))
		h := ready(t, b)
		h.send("/suggest x")
		h.waitScreen("words")
		rows := 0
		for _, r := range strings.Split(h.m.screen(), "\n") {
			if !strings.Contains(r, "words") || strings.HasPrefix(r, "> ") {
				continue
			}
			rows++
			for _, w := range strings.Fields(r) {
				if w != "words" {
					t.Fatalf("a word was split: %q in %q", w, r)
				}
			}
		}
		if rows < 3 {
			t.Fatalf("want the 239-character line wrapped over several rows, got %d", rows)
		}
	})
}

func TestTUI23_SuggestJSONCopiesAsValidJSON(t *testing.T) { // AC17
	t.Run("TUI-23", func(t *testing.T) {
		sug, err := strategies.Suggest("capability", []metadata.Entry{
			{ID: "m1", Capabilities: []string{"code", "reasoning"}, Speed: "fast"},
			{ID: "m2", Capabilities: []string{"creative"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		text, err := sug.Render("/tmp/af")
		if err != nil {
			t.Fatal(err)
		}
		b := newBackend(newAdapter())
		b.suggestText = text
		h := ready(t, b)
		h.feed(tea.WindowSizeMsg{Width: 80, Height: 60})
		h.send("/suggest capability")
		h.waitScreen("Paste into")

		rows := strings.Split(h.m.screen(), "\n")
		var block []string
		in := false
		for _, r := range rows {
			switch {
			case strings.HasPrefix(r, "```json"):
				in = true
			case strings.HasPrefix(r, "```") && in:
				in = false
			case in:
				block = append(block, r)
			}
		}
		var f configuration.StrategiesFile
		if err := json.Unmarshal([]byte(strings.Join(block, "\n")), &f); err != nil {
			t.Fatalf("TUI-23: copied block is not JSON: %v\n%s", err, strings.Join(block, "\n"))
		}
		if errs := f.Validate(); len(errs) > 0 {
			t.Fatalf("TUI-23: fails strategies.json schema: %v", errs)
		}
		// No added prefix, border or indentation: identical to the application text.
		want := strings.Split(text, "\n")
		for _, l := range block {
			found := false
			for _, w := range want {
				if w == l {
					found = true
				}
			}
			if !found {
				t.Fatalf("TUI-23: line %q was altered", l)
			}
		}
	})
}

func TestTUI6_ExecutionErrorFormat(t *testing.T) {
	t.Run("TUI-6", func(t *testing.T) {
		if got := formatError("error (auth): bad"); got != "auth: bad" {
			t.Fatalf("got %q", got)
		}
	})
}

func TestTUI12_FailedLoadKeepsLinesRefused(t *testing.T) {
	t.Run("TUI-12 failed startup", func(t *testing.T) {
		b := newBackend(newAdapter())
		b.loadErr = errors.New("disk on fire")
		h := newHarness(t, b)
		h.waitScreen("error: startup failed: disk on fire")
		h.send("/models")
		h.settle()
		if !strings.Contains(h.all(), "startup failed, nothing can run") || b.configCalls.Load() != 0 {
			t.Fatalf("nothing may be dispatched after a failed load:\n%s", h.all())
		}
		h.key(keyCtrlC)
		if !h.m.Quitting() {
			t.Fatal("TUI-17: Ctrl+C must still exit")
		}
	})
}

func TestTUI17_WaitBlocksUntilRequestFinishes(t *testing.T) {
	t.Run("TUI-17 Wait lets an interrupted request finish (EXEC-8)", func(t *testing.T) {
		a := newAdapter()
		h := ready(t, newBackend(a))
		h.send("/code hi")
		h.waitScreen("Hel")
		done := make(chan struct{})
		go func() { h.m.Wait(); close(done) }()
		select {
		case <-done:
			t.Fatal("Wait returned while the request was still running")
		case <-time.After(50 * time.Millisecond):
		}
		close(a.gate)
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("Wait did not return after the request finished")
		}
	})
}

func TestTUI24_HelpListsSDD(t *testing.T) { // AC18
	h := ready(t, newBackend(newAdapter()))
	h.send("/help")
	h.settle()
	for _, want := range []string{"/sdd", "init", "plan", "spec-staged", "spec-validate", "implement", "spec-review", "review"} {
		if !strings.Contains(h.all(), want) {
			t.Errorf("TUI-24: /help lacks %q", want)
		}
	}
}

func TestTUI25_26_ApprovalPrompt(t *testing.T) { // AC19
	b := newBackend(newAdapter())
	h := ready(t, b)
	h.send("/sdd spec add x")
	h.waitFor("approval prompt", func() bool { return h.m.approval })
	if !strings.Contains(h.all(), "+ hello") || !strings.Contains(h.all(), "yes | no | redo [feedback] | edit") {
		t.Fatalf("TUI-25: diff and the four answers expected:\n%s", h.all())
	}
	h.send("maybe") // an invalid answer re-shows the answers and is never dispatched as a command
	h.waitFor("re-shown", func() bool { return len(b.answers()) == 1 && h.m.approval })
	h.send("edit") // TUI-26: handled by the application behind the editor interface
	h.waitFor("edit", func() bool { return len(b.answers()) == 2 && h.m.approval })
	h.send("/models") // TUI-25: the answer is never dispatched as a command
	h.waitFor("answer", func() bool { return len(b.answers()) == 3 })
	h.settle()
	if b.configCalls.Load() != 0 {
		t.Fatal("TUI-25: /models typed at the prompt must not run")
	}
	h.waitFor("discarded", func() bool { return !h.m.approval && h.m.sdd == "" })
	if !strings.Contains(h.all(), "nothing was written") {
		t.Fatalf("an unknown answer is handled by the application:\n%s", h.all())
	}
}

func TestTUI84_StagedSpecScreen(t *testing.T) { // AC82
	b := newBackend(newAdapter())
	b.v26, b.noRedo, b.sddGate = true, true, make(chan struct{})
	h := ready(t, b)
	h.send("/sdd spec-staged x")
	h.waitScreen("working")
	close(b.sddGate)
	h.waitFor("approval prompt", func() bool { return h.m.approval })
	h.waitScreen("(yes/no/edit/show/open) > ")
}

func TestTUI25_CtrlCAnswersNoAndKeepsRunning(t *testing.T) { // AC19
	b := newBackend(newAdapter())
	h := ready(t, b)
	h.send("/sdd spec add x")
	h.waitFor("approval prompt", func() bool { return h.m.approval })
	h.key(keyCtrlC)
	h.waitFor("no answered", func() bool { return len(b.answers()) == 1 && h.m.sdd == "" })
	if b.answers()[0] != "no" || h.m.Quitting() {
		t.Fatalf("TUI-25: Ctrl+C answers no and does not exit: %v", b.answers())
	}
}

func TestTUI27_BusyWhileSDDRunsOrWaits(t *testing.T) { // AC20
	a := newAdapter()
	b := newBackend(a)
	b.sddGate = make(chan struct{})
	h := ready(t, b)
	h.send("/sdd spec x")
	h.waitScreen("proposal-stream")
	for _, cmd := range []string{"/code hi", "/sdd review", "/history clear", "/history delete a", "/refresh"} {
		h.send(cmd)
	}
	h.send("/models")
	h.settle()
	if a.calls.Load() != 0 || b.historyCalls.Load() != 0 || b.refreshCalls.Load() != 0 {
		t.Fatal("TUI-27: nothing refused may reach the application")
	}
	b.sddMu.Lock()
	n := len(b.sddCalls)
	b.sddMu.Unlock()
	if n != 1 {
		t.Fatalf("TUI-27: only one /sdd call expected, got %d", n)
	}
	if got := strings.Count(h.all(), "error: "); got < 5 {
		t.Fatalf("TUI-27: five refusals expected, got %d:\n%s", got, h.all())
	}
	if !strings.Contains(h.all(), "/sdd spec") || b.configCalls.Load() == 0 {
		t.Fatalf("TUI-27: refusals name the active subcommand and /models still runs:\n%s", h.all())
	}
	close(b.sddGate)
	h.waitFor("approval", func() bool { return h.m.approval })
	if h.m.sdd != "spec" {
		t.Fatal("TUI-27: a proposal waiting for approval keeps the busy state")
	}
	h.send("/code hi") // at the approval prompt this line is the answer, never a request
	h.waitFor("answered", func() bool { return len(b.answers()) == 1 && h.m.sdd == "" })
	if a.calls.Load() != 0 || b.answers()[0] != "/code hi" {
		t.Fatal("TUI-25: the answer must not be dispatched as a command")
	}
}

func TestTUI28_InitUsesConfirmationPrompt(t *testing.T) {
	t.Run("TUI-28 init uses the confirmation prompt", testTUI28)
}

func testTUI28(t *testing.T) {
	b := newBackend(newAdapter())
	h := ready(t, b)
	h.send("/sdd init")
	h.waitFor("confirmation", func() bool { return h.m.confirm != nil })
	h.send("yes")
	h.waitScreen("created specs/index.md")
	if h.m.sdd != "" {
		t.Fatal("init does not hold the busy state")
	}
}

func TestSDD40_Label(t *testing.T) {
	t.Run("SDD-40 one subcommand at a time; routing, refresh and history mutations refused", TestTUI27_BusyWhileSDDRunsOrWaits)
}

// ---- working indicator (TUI-29..34) ----

type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time { return c.t }

func withClock(h *harness) *fakeClock {
	c := &fakeClock{t: time.Unix(1000, 0)}
	h.m.now = c.now
	return c
}

func statusRow(h *harness) string {
	rows := strings.Split(h.m.screen(), "\n")
	return rows[len(rows)-2]
}

// silentAdapter sends no chunk until released.
type silentAdapter struct{ gate chan struct{} }

func (a silentAdapter) Execute(context.Context, string, string) (execution.Response, error) {
	return execution.Response{}, errors.New("not used")
}

func (a silentAdapter) Stream(ctx context.Context, m, p string, f func(string)) (execution.Response, error) {
	select {
	case <-a.gate:
	case <-ctx.Done():
		return execution.Response{}, ctx.Err()
	}
	return execution.Response{Text: ""}, nil
}

func (a silentAdapter) Cancel() error { return nil }

func TestTUI29_TUI30_IndicatorBeforeFirstChunkAndFrameAdvances(t *testing.T) { // AC21
	a := silentAdapter{gate: make(chan struct{})}
	defer close(a.gate)
	h := ready(t, newBackend(a))
	withClock(h)
	h.send("/code hi")
	st := statusRow(h)
	if !strings.Contains(st, "working...") || !strings.Contains(st, "(Ctrl+C to cancel)") {
		t.Fatalf("TUI-29/30: indicator above the input before any chunk, got %q", st)
	}
	if rows := strings.Split(h.m.screen(), "\n"); len(rows) != 24 || !strings.HasPrefix(rows[23], runningPrompt) {
		t.Fatalf("TUI-29: status line must sit directly above the input box:\n%s", h.m.screen())
	}
	before := h.m.frame
	h.feed(tickMsg{id: h.m.tickID})
	if h.m.frame == before || statusRow(h) == st {
		t.Fatalf("TUI-34: a tick must change the frame: %q -> %q", st, statusRow(h))
	}
	h.feed(tickMsg{id: h.m.tickID - 1}) // a stale tick loop is ignored
}

func TestTUI30_IndicatorStaysWhileStreaming(t *testing.T) {
	a := newAdapter()
	h := ready(t, newBackend(a))
	h.send("/code hi")
	h.waitScreen("Hel")
	if !strings.Contains(statusRow(h), "working") {
		t.Fatalf("TUI-30: indicator must stay while text streams, got %q", statusRow(h))
	}
	close(a.gate)
	h.waitFor("run done", func() bool { return !h.m.running })
}

func TestTUI29_TUI34_ElapsedFromFakeClock(t *testing.T) { // AC22
	a := silentAdapter{gate: make(chan struct{})}
	defer close(a.gate)
	h := ready(t, newBackend(a))
	c := withClock(h)
	h.send("/code hi")
	if !strings.Contains(statusRow(h), " 0s ") {
		t.Fatalf("want 0s at start, got %q", statusRow(h))
	}
	c.t = c.t.Add(12 * time.Second)
	if !strings.Contains(statusRow(h), "working... 12s") {
		t.Fatalf("TUI-29: want 12s, got %q", statusRow(h))
	}
}

func TestTUI31_IndicatorGoneAfterSuccessFailureCancel(t *testing.T) { // AC23
	gone := func(h *harness, what string) {
		t.Helper()
		if strings.Contains(h.m.screen(), "working") {
			t.Fatalf("TUI-31: indicator must be gone after %s:\n%s", what, h.m.screen())
		}
	}
	t.Run("success", func(t *testing.T) {
		a := newAdapter()
		close(a.gate)
		h := ready(t, newBackend(a))
		h.send("/code hi")
		h.waitFor("done", func() bool { return !h.m.running })
		h.settle()
		gone(h, "success")
	})
	t.Run("provider_failure", func(t *testing.T) {
		a := newAdapter()
		a.err = errors.New("boom") // normalized to provider_failure
		h := ready(t, newBackend(a))
		h.send("/code hi")
		h.waitFor("done", func() bool { return !h.m.running })
		h.settle()
		gone(h, "provider_failure")
	})
	t.Run("ctrl+c", func(t *testing.T) {
		a := newAdapter()
		h := ready(t, newBackend(a))
		h.send("/code hi")
		h.waitScreen("Hel")
		h.key(keyCtrlC)
		h.waitFor("done", func() bool { return !h.m.running })
		h.settle()
		gone(h, "Ctrl+C")
	})
}

func TestTUI31_NoIndicatorWhileApprovalWaitsAndBackOnRedo(t *testing.T) { // AC24
	b := newBackend(newAdapter())
	h := ready(t, b)
	c := withClock(h)
	h.send("/sdd spec add x")
	if !strings.Contains(statusRow(h), "working") {
		t.Fatalf("TUI-29: SDD model run shows the indicator, got %q", statusRow(h))
	}
	h.waitFor("approval prompt", func() bool { return h.m.approval })
	if strings.Contains(h.m.screen(), "working") {
		t.Fatalf("TUI-31: no indicator while waiting for approval:\n%s", h.m.screen())
	}
	c.t = c.t.Add(30 * time.Second)
	h.send("redo shorter")
	if st := statusRow(h); !strings.Contains(st, "working... 0s") {
		t.Fatalf("TUI-31: redo shows the indicator again from 0s, got %q", st)
	}
	h.waitFor("answered", func() bool { return !h.m.running })
}

func TestTUI32_IndicatorNeverInOutput(t *testing.T) { // AC25
	a := newAdapter()
	b := newBackend(a)
	h := ready(t, b)
	h.send("/code hi")
	h.waitScreen("Hel")
	for i := 0; i < 5; i++ {
		h.feed(tickMsg{id: h.m.tickID})
	}
	close(a.gate)
	h.waitFor("done", func() bool { return !h.m.running })
	h.settle()
	out := h.all()
	if strings.Contains(out, "working") {
		t.Fatalf("TUI-32: output area must not contain the indicator:\n%s", out)
	}
	for _, f := range indicatorFrames {
		if strings.Contains(out, strings.TrimSpace(f)) {
			t.Fatalf("TUI-32: output area contains spinner frame %q:\n%s", f, out)
		}
	}
}

func TestTUI33_InputAndScrollingWithIndicator(t *testing.T) { // AC26
	a := silentAdapter{gate: make(chan struct{})}
	defer close(a.gate)
	h := ready(t, newBackend(a))
	for i := 0; i < 100; i++ {
		h.m.add(kindInfo, fmt.Sprintf("line %03d", i))
	}
	h.send("/code hi")
	if rows := strings.Split(h.m.screen(), "\n"); len(rows) != 24 {
		t.Fatalf("TUI-33: screen must stay 24 rows, got %d", len(rows))
	}
	if h.m.pageSize() != 22 {
		t.Fatalf("TUI-33: page size must be 22 with the indicator, got %d", h.m.pageSize())
	}
	h.key(keyPgUp)
	if h.m.out.scroll != 22 {
		t.Fatalf("TUI-33: PgUp must scroll by the reduced page, got %d", h.m.out.scroll)
	}
	h.feed(keyText("abc"))
	if h.m.input.Value() != "abc" {
		t.Fatalf("TUI-33: input must stay editable, got %q", h.m.input.Value())
	}
}

func TestTUI35_ApprovalAnswersWithoutModelShowNoIndicator(t *testing.T) { // AC27
	for _, ans := range []string{"yes", "no", "edit", "maybe"} {
		t.Run("TUI-35 "+ans, func(t *testing.T) {
			h := ready(t, newBackend(newAdapter()))
			h.send("/sdd spec add x")
			h.waitFor("approval prompt", func() bool { return h.m.approval })
			h.send(ans)
			if h.m.working || strings.Contains(h.m.screen(), "working") {
				t.Fatalf("TUI-35: %q must not show the indicator:\n%s", ans, h.m.screen())
			}
			h.settle()
		})
	}
	t.Run("TUI-35 redo", func(t *testing.T) {
		h := ready(t, newBackend(newAdapter()))
		h.send("/sdd spec add x")
		h.waitFor("approval prompt", func() bool { return h.m.approval })
		h.send("redo")
		if !strings.Contains(statusRow(h), "working") {
			t.Fatalf("TUI-35: redo must show the indicator, got %q", statusRow(h))
		}
		h.settle()
	})
}

func TestTUI36_StatusLineCutToWidth(t *testing.T) { // AC28
	a := silentAdapter{gate: make(chan struct{})}
	defer close(a.gate)
	h := ready(t, newBackend(a))
	h.feed(tea.WindowSizeMsg{Width: 20, Height: 24})
	h.send("/code hi")
	rows := strings.Split(h.m.screen(), "\n")
	if len(rows) != 24 {
		t.Fatalf("TUI-36: want 24 rows, got %d", len(rows))
	}
	if w := lipgloss.Width(statusRow(h)); w > 20 || !h.m.working {
		t.Fatalf("TUI-36: status line must be at most 20 columns, got %d: %q", w, statusRow(h))
	}
}

func TestTUI29_ElapsedRoundsDown(t *testing.T) { // AC29
	a := silentAdapter{gate: make(chan struct{})}
	defer close(a.gate)
	h := ready(t, newBackend(a))
	c := withClock(h)
	h.send("/code hi")
	c.t = c.t.Add(12900 * time.Millisecond)
	if st := statusRow(h); !strings.Contains(st, "working... 12s") {
		t.Fatalf("TUI-29: 12.9 s must show 12s, got %q", st)
	}
}

func TestTUI35_RefusedRedoShowsNoIndicator(t *testing.T) {
	b := newBackend(newAdapter())
	b.noRedo = true // the SDD-77 status-only proposal
	h := ready(t, b)
	h.send("/sdd spec add x")
	h.waitFor("approval prompt", func() bool { return h.m.approval })
	h.send("redo")
	if h.m.working || strings.Contains(h.m.screen(), "working") {
		t.Fatalf("TUI-35: a refused redo calls no model and shows no indicator:\n%s", h.m.screen())
	}
	h.settle()
}

func TestTUI36_TinyWindowNeverExceedsHeight(t *testing.T) { // AC30
	a := silentAdapter{gate: make(chan struct{})}
	defer close(a.gate)
	h := ready(t, newBackend(a))
	h.send("/code hi")
	// At height 1 the idle screen is already 2 rows (one output row plus the
	// input box, V1 behavior); the indicator must add nothing on top of it.
	for _, ht := range []int{1, 2, 3} {
		h.feed(tea.WindowSizeMsg{Width: 20, Height: ht})
		if rows := strings.Split(h.m.screen(), "\n"); len(rows) > max(ht, 2) {
			t.Fatalf("TUI-36: height %d gives %d rows", ht, len(rows))
		}
		if ht < 3 && strings.Contains(h.m.screen(), "working") {
			t.Fatalf("TUI-36: no status line below 3 rows (height %d)", ht)
		}
	}
}

func TestSDD84_SummaryComesAfterTheError(t *testing.T) {
	h := ready(t, newBackend(newAdapter()))
	h.feed(sddMsg{r: SDDReply{Lines: []string{"outcome-line"}, Summary: []string{"summary-line"}}, err: errors.New("rejected-line")})
	all := h.all()
	o, e, s := strings.Index(all, "outcome-line"), strings.Index(all, "rejected-line"), strings.Index(all, "summary-line")
	if o < 0 || e < o || s < e {
		t.Fatalf("SDD-84: want outcome, error, summary:\n%s", all)
	}
}

func TestTUI83_IndicatorStaysThroughAStagedRun(t *testing.T) { // AC81
	b := newBackend(newAdapter())
	b.sddGate = make(chan struct{})
	h := ready(t, b)
	c := withClock(h)
	h.send("/sdd spec-validate AUTH auto")
	h.waitScreen("proposal-stream")
	c.t = c.t.Add(7 * time.Second)
	h.feed(summaryMsg{lines: []string{"── spec-validate AUTH rules: PASS ──"}, pass: true})
	if !strings.Contains(h.m.screen(), "rules: PASS") || !strings.Contains(statusRow(h), "working... 7s") {
		t.Fatalf("TUI-83 / SDD-156: %s", h.m.screen())
	}
	close(b.sddGate)
	h.waitFor("approval", func() bool { return h.m.approval })
	if strings.Contains(h.m.screen(), "working") {
		t.Fatal(h.m.screen())
	}
}

func TestSDD158RoutingRefusedDuringAStagedRun(t *testing.T) { // AC137
	a := newAdapter()
	b := newBackend(a)
	b.sddGate = make(chan struct{})
	h := ready(t, b)
	h.send("/sdd spec-validate AUTH auto")
	h.waitScreen("proposal-stream")
	h.feed(summaryMsg{lines: []string{"── part ──"}, pass: true}) // between two calls
	h.send("/code hi")
	if !strings.Contains(h.m.screen(), "/sdd spec-validate is active: routing requests are refused") {
		t.Fatalf("SDD-158: %s", h.m.screen())
	}
	if a.calls.Load() != 0 {
		t.Fatal("the routing request reached the provider")
	}
	close(b.sddGate)
	h.waitFor("approval", func() bool { return h.m.approval })
}

func TestSDD156SummaryReachesTheScreenThroughTheSink(t *testing.T) {
	t.Run("SDD-156 TUI-74 a part summary is cut to the window like any other", func(t *testing.T) {
		h := ready(t, newBackend(newAdapter()))
		h.feed(tea.WindowSizeMsg{Width: 30, Height: 24})
		var out execution.Output = sink{post: h.m.post}
		so, ok := out.(sdd.SummaryOutput)
		if !ok {
			t.Fatal("the screen output cannot show a part summary")
		}
		so.Summary([]string{"── spec-validate AUTH rules: PASS " + strings.Repeat("─", 30)}, true)
		h.waitScreen("rules: P")
		for _, row := range strings.Split(h.m.screen(), "\n") {
			if strings.Contains(row, "rules:") && ansi.StringWidth(row) > 30 {
				t.Fatalf("not cut: %q", row)
			}
		}
	})
}

func TestTUI83_OneIndicatorForParallelParts(t *testing.T) { // AC93
	b := newBackend(newAdapter())
	b.sddGate = make(chan struct{})
	h := ready(t, b)
	h.send("/sdd spec-validate AUTH auto")
	h.waitScreen("proposal-stream")
	for _, label := range []string{"rules, attempt 1/2", "acceptance, attempt 1/2", "consistency, attempt 1/2"} {
		h.feed(outMsg{kind: kindInfo, text: label})
	}
	h.feed(summaryMsg{lines: []string{"── rules ──"}, pass: true}) // a block while others run
	if n := strings.Count(h.m.screen(), "working"); n != 1 {
		t.Fatalf("TUI-83: %d indicators:\n%s", n, h.m.screen())
	}
	close(b.sddGate)
	h.waitFor("approval", func() bool { return h.m.approval })
	if strings.Contains(h.m.screen(), "working") {
		t.Fatal(h.m.screen())
	}
}
