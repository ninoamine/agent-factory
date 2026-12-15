package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ninoamine/agent-factory/internal/app/history"
	"github.com/ninoamine/agent-factory/internal/infra/storage"
)

const (
	runningPrompt  = "(running, Ctrl+C to cancel) > "
	approvalPrompt = "(yes/no/redo/edit) > "
	confirmPrompt  = "(y/n) > "
)

// inputRow is the rendered input box, without styling.
func inputRow(h *harness) string {
	rows := strings.Split(h.m.screen(), "\n")
	return ansi.Strip(rows[len(rows)-1])
}

func wantPrompt(h *harness, p string) {
	h.t.Helper()
	row := inputRow(h)
	if !strings.HasPrefix(row, p) || (p == idlePrompt && strings.HasPrefix(row, "(")) {
		h.t.Fatalf("want prompt %q, got row %q", p, row)
	}
}

func waitIdle(h *harness) {
	h.t.Helper()
	h.waitFor("run to end", func() bool { return !h.m.running })
}

func waitApproval(h *harness) {
	h.t.Helper()
	h.waitFor("approval prompt", func() bool { return h.m.approval })
}

func TestTUI63_64_66_PromptFollowsRun(t *testing.T) { // AC59
	t.Run("TUI-64 idle while loading", func(t *testing.T) {
		b := newBackend(newAdapter())
		b.loadGate = make(chan struct{})
		h := newHarness(t, b)
		wantPrompt(h, idlePrompt)
		close(b.loadGate)
	})
	t.Run("TUI-63 TUI-66 running until success", func(t *testing.T) {
		a := newAdapter()
		h := ready(t, newBackend(a))
		h.send("/code hi")
		wantPrompt(h, runningPrompt) // before the first chunk is processed
		h.waitScreen("Hel")
		wantPrompt(h, runningPrompt)
		close(a.gate)
		waitIdle(h)
		wantPrompt(h, idlePrompt)
	})
	t.Run("TUI-66 idle after provider_failure", func(t *testing.T) {
		a := newAdapter()
		a.err = errors.New("boom")
		h := ready(t, newBackend(a))
		h.send("/code hi")
		waitIdle(h)
		wantPrompt(h, idlePrompt)
	})
	t.Run("TUI-66 idle after Ctrl+C", func(t *testing.T) {
		h := ready(t, newBackend(newAdapter()))
		h.send("/code hi")
		h.waitScreen("Hel")
		h.key(keyCtrlC)
		waitIdle(h)
		wantPrompt(h, idlePrompt)
	})
}

func TestTUI62_63_ApprovalPrompt(t *testing.T) { // AC60, AC61
	for _, answer := range []string{"yes", "no", "edit"} {
		t.Run("TUI-62 TUI-63 "+answer, func(t *testing.T) {
			b := newBackend(newAdapter())
			h := ready(t, b)
			h.send("/sdd spec x")
			waitApproval(h)
			wantPrompt(h, approvalPrompt)
			h.send("maybe")
			waitApproval(h)
			wantPrompt(h, approvalPrompt)
			b.answerGate = make(chan struct{})
			h.send(answer)
			wantPrompt(h, runningPrompt)
			if strings.Contains(h.m.screen(), "working") {
				t.Fatal("no working indicator for this answer")
			}
			close(b.answerGate)
			waitIdle(h)
			if answer == "edit" {
				wantPrompt(h, approvalPrompt)
			} else {
				wantPrompt(h, idlePrompt)
			}
		})
	}
	t.Run("TUI-66 redo goes to running and back", func(t *testing.T) {
		b := newBackend(newAdapter())
		h := ready(t, b)
		h.send("/sdd spec x")
		waitApproval(h)
		b.sddGate = make(chan struct{})
		h.send("redo")
		wantPrompt(h, runningPrompt)
		close(b.sddGate)
		waitApproval(h)
		wantPrompt(h, approvalPrompt)
	})
	t.Run("TUI-62 TUI-78 an out-of-date proposal lists only no, show, open", func(t *testing.T) {
		b := newBackend(newAdapter())
		b.v26, b.stale = true, true
		h := ready(t, b)
		h.send("/sdd spec x")
		waitApproval(h)
		wantPrompt(h, "(no/show/open) > ")
	})
	t.Run("TUI-62 status-only proposal", func(t *testing.T) { // AC62
		b := newBackend(newAdapter())
		b.noRedo = true
		h := ready(t, b)
		h.send("/sdd spec x")
		waitApproval(h)
		wantPrompt(h, "(yes/no/edit) > ")
		h.send("redo")
		waitApproval(h)
		wantPrompt(h, "(yes/no/edit) > ")
	})
}

func TestTUI61_65_ConfirmationPrompt(t *testing.T) { // AC63, AC64
	for _, cmd := range []string{"/history clear", "/sdd init"} {
		t.Run("TUI-61 "+cmd, func(t *testing.T) {
			h := ready(t, newBackend(newAdapter()))
			h.send(cmd)
			h.waitFor("confirmation", func() bool { return h.m.confirm != nil })
			wantPrompt(h, confirmPrompt)
			h.send("n")
			wantPrompt(h, idlePrompt)
		})
	}
	t.Run("TUI-64 the action after a confirmation is not a run", func(t *testing.T) {
		h := ready(t, newBackend(newAdapter()))
		h.send("/sdd init")
		h.waitFor("confirmation", func() bool { return h.m.confirm != nil })
		h.send("yes")
		wantPrompt(h, idlePrompt) // before the files are reported as created
		h.waitScreen("created specs/index.md")
		wantPrompt(h, idlePrompt)
	})
	t.Run("TUI-65 confirmation wins over a run", func(t *testing.T) {
		b := newBackend(newAdapter())
		b.historyGate = make(chan struct{})
		h := ready(t, b)
		h.send("/history clear")
		h.send("/code hi")
		close(b.historyGate)
		h.waitFor("confirmation", func() bool { return h.m.confirm != nil })
		wantPrompt(h, confirmPrompt)
		h.send("n")
		wantPrompt(h, runningPrompt)
		h.key(keyCtrlC)
		waitIdle(h)
	})
}

func TestTUI72_73_RefusalsDuringRun(t *testing.T) { // AC65, AC66
	const still = "error: a run is still in progress"
	t.Run("TUI-72 routing run", func(t *testing.T) {
		a := newAdapter()
		h := ready(t, newBackend(a))
		h.send("hello")
		if strings.Contains(h.all(), "still in progress") {
			t.Fatal("idle refusal must not mention a run")
		}
		h.send("/code hi")
		h.waitScreen("Hel")
		for _, line := range []string{"hello", "/code"} {
			n := len(h.m.out.lines)
			h.send(line)
			added := h.m.out.lines[n:]
			want := h.m.backend.Route(line).Message
			if len(added) < 3 || added[1].text != "error: "+strings.Split(want, "\n")[0] || added[len(added)-1].text != still {
				t.Fatalf("%q: %v", line, added)
			}
		}
		if a.calls.Load() != 1 {
			t.Fatalf("provider calls: %d", a.calls.Load())
		}
		h.key(keyCtrlC)
		waitIdle(h)
	})
	t.Run("TUI-72 sdd run names the subcommand", func(t *testing.T) {
		a := newAdapter()
		b := newBackend(a)
		b.sddGate = make(chan struct{})
		h := ready(t, b)
		h.send("/sdd spec x")
		h.send("hello")
		if !strings.Contains(h.all(), still+" (/sdd spec)\n") {
			t.Fatal(h.all())
		}
		b.sddMu.Lock()
		calls := len(b.sddCalls)
		b.sddMu.Unlock()
		if calls > 1 || a.calls.Load() != 0 {
			t.Fatal("nothing else may run")
		}
		close(b.sddGate)
		waitApproval(h)
	})
	t.Run("TUI-73 existing refusals keep their wording", func(t *testing.T) {
		h := ready(t, newBackend(newAdapter()))
		h.send("/code hi")
		for _, line := range []string{"/code hi", "/refresh", "/history clear", "/sdd review"} {
			h.send(line)
		}
		if !strings.Contains(h.all(), "error: a request is already running") || strings.Contains(h.all(), "still in progress") {
			t.Fatal(h.all())
		}
		h.key(keyCtrlC)
		waitIdle(h)
	})
}

func TestTUI67_68_69_PromptLeavesInputAlone(t *testing.T) { // AC67, AC68
	typeText := func(h *harness, s string) { h.feed(keyText(s)) }
	for _, cmd := range []string{"/code hi", "/sdd spec x"} {
		t.Run("TUI-68 text and cursor kept: "+cmd, func(t *testing.T) {
			a := newAdapter()
			h := ready(t, newBackend(a))
			h.send(cmd)
			typeText(h, "abc")
			h.key(keyLeft)
			h.key(keyLeft)
			if cmd == "/code hi" {
				close(a.gate)
			}
			waitIdle(h)
			typeText(h, "X")
			if got := h.m.input.Value(); got != "aXbc" {
				t.Fatal(got)
			}
		})
	}
	t.Run("TUI-68 recall navigation continues", func(t *testing.T) {
		a := newAdapter()
		h := ready(t, newBackend(a))
		h.send("a")
		h.send("/code hi")
		h.key(keyUp)
		close(a.gate)
		waitIdle(h)
		h.key(keyUp)
		if got := h.m.input.Value(); got != "a" {
			t.Fatal(got)
		}
	})
	t.Run("TUI-67 TUI-69 prompt is text only and never stored", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "history.jsonl")
		a := newAdapter()
		close(a.gate)
		b := newBackend(a)
		b.recorder = &history.Service{Store: storage.HistoryFile{Path: path, Writer: storage.Writer{}}}
		h := ready(t, b)
		h.send("/code hi")
		waitIdle(h)
		h.send("/sdd spec x")
		waitApproval(h)
		h.send("no")
		waitIdle(h)
		h.send("/history clear")
		h.waitFor("confirmation", func() bool { return h.m.confirm != nil })
		h.send("n")
		h.m.Wait()
		record, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		stored := h.all() + strings.Join(h.m.recall.entries, "\n") + string(record)
		for _, s := range []string{"(running", "(yes/no", "(y/n)"} {
			if strings.Contains(stored, s) {
				t.Fatalf("%q stored:\n%s", s, stored)
			}
		}
		for _, s := range []string{"> /sdd spec x\n", "> no\n", "> n\n"} {
			if !strings.Contains(h.all(), s) {
				t.Fatalf("missing echo %q", s)
			}
		}
	})
}

func TestTUI70_71_InputFitsWindow(t *testing.T) { // AC69, AC70
	long := strings.Repeat("x", 197) + "END"
	check := func(h *harness, width int, visible string) {
		h.t.Helper()
		row := inputRow(h)
		if len(strings.Split(h.m.screen(), "\n")) != 24 || ansi.StringWidth(row) > width || !strings.Contains(row, visible) {
			h.t.Fatalf("width %d: row %q (%d)", width, row, ansi.StringWidth(row))
		}
	}
	t.Run("TUI-70 every state at 80 columns", func(t *testing.T) {
		b := newBackend(newAdapter())
		b.sddGate = make(chan struct{})
		h := ready(t, b)
		h.m.input.SetValue(long)
		check(h, 80, "END")
		h.m.input.SetValue("")
		h.send("/sdd spec x")
		h.m.input.SetValue(long)
		h.feed(tea.KeyPressMsg{Code: tea.KeyEnd})
		check(h, 80, "END")
		close(b.sddGate)
		waitApproval(h)
		check(h, 80, "END")
		h.send("no")
		waitIdle(h)
		h.send("/history clear")
		h.m.input.SetValue(long)
		h.waitFor("confirmation", func() bool { return h.m.confirm != nil })
		check(h, 80, "END")
	})
	t.Run("TUI-71 fallback under 20 typing columns", func(t *testing.T) {
		h := ready(t, newBackend(newAdapter()))
		h.send("/code hi")
		h.m.input.SetValue(long)
		h.m.input.CursorEnd()
		for _, w := range []int{51, 50, 51, 20, 3, 80} {
			h.feed(tea.WindowSizeMsg{Width: w, Height: 24})
			visible := "D"
			if w >= 20 {
				visible = "END"
			}
			check(h, w, visible)
			if w == 51 {
				wantPrompt(h, runningPrompt)
			}
			if w == 50 {
				wantPrompt(h, idlePrompt)
			}
		}
		h.key(keyCtrlC)
		waitIdle(h)
		h.feed(tea.WindowSizeMsg{Width: 50, Height: 24})
		h.m.input.SetValue("")
		h.send("/history clear")
		h.waitFor("confirmation", func() bool { return h.m.confirm != nil })
		wantPrompt(h, confirmPrompt)
	})
	t.Run("TUI-70 cursor in the middle survives a narrower box", func(t *testing.T) {
		h := ready(t, newBackend(newAdapter()))
		h.m.input.SetValue(strings.Repeat("x", 100) + "MID" + strings.Repeat("y", 100))
		h.m.input.SetCursor(101)
		for _, w := range []int{80, 51, 30, 3} {
			h.feed(tea.WindowSizeMsg{Width: w, Height: 24})
			check(h, w, "I") // the character under the cursor
		}
	})
}
