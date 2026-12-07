package cli

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ninoamine/agent-factory/internal/app/execution"
	"github.com/ninoamine/agent-factory/internal/app/history"
	"github.com/ninoamine/agent-factory/internal/infra/storage"
)

func (h *harness) typeText(s string) {
	h.feed(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)})
}

// press sends one key and checks the input box content afterwards.
func (h *harness) press(k tea.KeyType, want string) {
	h.t.Helper()
	h.key(k)
	if got := h.m.input.Value(); got != want {
		h.t.Fatalf("after %s: input %q, want %q", k, got, want)
	}
}

func (h *harness) submit(lines ...string) {
	for _, l := range lines {
		h.send(l)
		h.settle()
	}
}

func recallReady(t *testing.T) *harness {
	t.Helper()
	return ready(t, newBackend(newAdapter()))
}

func TestTUI37_TUI43_RefusedLineIsRecalled(t *testing.T) { // AC31
	t.Run("TUI-37 TUI-43 refused line is recalled", func(t *testing.T) {
		h := recallReady(t)
		h.submit("/ssd roadmap x")
		if !strings.Contains(h.all(), "unknown command") {
			t.Fatalf("expected a refusal:\n%s", h.all())
		}
		h.press(tea.KeyUp, "/ssd roadmap x")
	})
}

func TestTUI43_TUI44_UpAndDownWalkTheList(t *testing.T) { // AC32
	t.Run("TUI-43 TUI-44 up and down walk the list", func(t *testing.T) {
		h := recallReady(t)
		h.press(tea.KeyUp, "")
		h.typeText("kept")
		h.press(tea.KeyUp, "kept") // empty list
		h.m.input.SetValue("")
		h.submit("a", "b")
		h.press(tea.KeyUp, "b")
		h.press(tea.KeyUp, "a")
		h.press(tea.KeyUp, "a")
		h.press(tea.KeyDown, "b")
		h.press(tea.KeyDown, "")
	})
}

func TestTUI44_TUI45_DraftIsRestored(t *testing.T) { // AC33
	t.Run("TUI-44 TUI-45 draft is restored", func(t *testing.T) {
		h := recallReady(t)
		h.submit("a")
		h.typeText("dra")
		h.press(tea.KeyDown, "dra")
		h.press(tea.KeyUp, "a")
		h.press(tea.KeyDown, "dra")
	})
}

func TestTUI41_ConfirmationAnswerNotRecorded(t *testing.T) { // AC34
	t.Run("TUI-41 confirmation answer not recorded", func(t *testing.T) {
		h := recallReady(t)
		h.send("/history clear")
		h.waitScreen("Delete all history entries?")
		h.submit("n")
		h.press(tea.KeyUp, "/history clear")
	})
}

func TestTUI40_InMemoryOnly(t *testing.T) { // AC35
	t.Run("TUI-40 in memory only", func(t *testing.T) {
		dir := t.TempDir()
		t.Setenv("HOME", dir)
		t.Setenv("AGENT_FACTORY_HOME", dir)
		t.Chdir(dir)
		path := filepath.Join(dir, "history.jsonl")
		a := newAdapter()
		close(a.gate)
		b := newBackend(a)
		b.recorder = &history.Service{Store: storage.HistoryFile{Path: path, Writer: storage.Writer{}}}
		h := ready(t, b)
		h.send("/code secret-text")
		h.waitFor("the run to end", func() bool { return !h.m.running })
		h.press(tea.KeyUp, "/code secret-text")
		h.m.Wait()
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("history.jsonl not written: %v", err)
		}
		err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			data, err := os.ReadFile(p)
			if strings.Contains(string(data), "secret-text") {
				t.Errorf("%s holds the input text", p)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		recallReady(t).press(tea.KeyUp, "")
	})
}

func TestTUI39_BlankAndRepeatedLines(t *testing.T) { // AC36
	t.Run("TUI-39 blank and repeated lines", func(t *testing.T) {
		h := recallReady(t)
		h.submit("a", "a", "", "   ")
		h.press(tea.KeyUp, "a")
		h.press(tea.KeyUp, "a")
		if n := len(h.m.recall.entries); n != 1 {
			t.Fatalf("%d entries, want 1", n)
		}
		h.submit("b", "a")
		h.press(tea.KeyUp, "a")
		h.press(tea.KeyUp, "b")
		h.press(tea.KeyUp, "a")
	})
}

func TestTUI38_LineKeptAsTyped(t *testing.T) { // AC37
	t.Run("TUI-38 line kept as typed", func(t *testing.T) {
		h := recallReady(t)
		h.submit("  /models  ")
		h.press(tea.KeyUp, "  /models  ")
	})
}

func TestTUI46_TUI47_EditingARecalledLine(t *testing.T) { // AC38
	t.Run("TUI-46 TUI-47 editing a recalled line", func(t *testing.T) {
		h := recallReady(t)
		h.submit("a", "b")
		h.press(tea.KeyUp, "b")
		h.typeText("x")
		if got := h.m.input.Value(); got != "bx" {
			t.Fatalf("cursor not at the end: %q", got)
		}
		h.press(tea.KeyUp, "a")
		h.press(tea.KeyDown, "b")
		h.typeText("y")
		h.key(tea.KeyEnter)
		h.settle()
		if !strings.Contains(h.all(), "> by") {
			t.Fatalf("edited line not submitted:\n%s", h.all())
		}
		h.press(tea.KeyUp, "by")
		h.press(tea.KeyUp, "b")
	})
	t.Run("TUI-46 cursor moves to the end over a shorter draft", func(t *testing.T) {
		h := recallReady(t)
		h.submit("hello")
		h.typeText("d") // the cursor is after one character
		h.press(tea.KeyUp, "hello")
		h.typeText("!")
		if got := h.m.input.Value(); got != "hello!" {
			t.Fatalf("cursor not at the end: %q", got)
		}
	})
}

func TestTUI48_EnterEndsNavigation(t *testing.T) { // AC39
	t.Run("TUI-48 enter ends navigation", func(t *testing.T) {
		h := recallReady(t)
		h.submit("a", "b")
		h.press(tea.KeyUp, "b")
		h.press(tea.KeyUp, "a")
		h.key(tea.KeyEnter)
		h.settle()
		h.press(tea.KeyUp, "a")
		h.press(tea.KeyUp, "b")
		h.m.input.SetValue("")
		h.key(tea.KeyEnter) // an empty line ends navigation too
		h.press(tea.KeyUp, "a")
	})
}

func TestTUI37_RefusedAndFailedLinesRecorded(t *testing.T) { // AC40
	t.Run("TUI-37 refused during startup", func(t *testing.T) {
		b := newBackend(newAdapter())
		b.loadGate = make(chan struct{})
		defer close(b.loadGate)
		h := newHarness(t, b)
		h.send("/models")
		h.press(tea.KeyUp, "/models")
	})
	t.Run("TUI-37 refused while a request runs", func(t *testing.T) {
		a := newAdapter()
		h := ready(t, newBackend(a))
		h.send("/code first")
		h.waitScreen("Hel")
		h.send("/code hi")
		h.press(tea.KeyUp, "/code hi")
		close(a.gate)
		h.waitFor("the run to end", func() bool { return !h.m.running })
	})
	t.Run("TUI-37 failed run", func(t *testing.T) {
		a := newAdapter()
		a.err = &execution.Error{Kind: execution.KindProviderFailure, Err: errors.New("boom")}
		h := ready(t, newBackend(a))
		h.send("/code fails")
		h.waitScreen("provider_failure")
		h.press(tea.KeyUp, "/code fails")
	})
}

func TestTUI41_TUI42_Prompts(t *testing.T) { // AC41
	for _, tc := range []struct{ name, command, prompt string }{
		{"confirmation", "/history clear", "Delete all history entries?"},
		{"SDD approval", "/sdd spec x", "valid answers"},
	} {
		t.Run("TUI-41 TUI-42 "+tc.name, func(t *testing.T) {
			h := recallReady(t)
			h.send(tc.command)
			h.waitScreen(tc.prompt)
			h.typeText("ye")
			h.press(tea.KeyUp, "ye")
			h.press(tea.KeyDown, "ye")
			h.typeText("s")
			h.key(tea.KeyEnter)
			h.settle()
			h.press(tea.KeyUp, tc.command)
		})
	}
}

func TestTUI49_RecallDuringStream(t *testing.T) { // AC42
	t.Run("TUI-49 recall during stream", func(t *testing.T) {
		a := newAdapter()
		h := ready(t, newBackend(a))
		h.submit("a", "b")
		h.send("/code go")
		h.waitScreen("Hel")
		h.press(tea.KeyUp, "/code go")
		h.press(tea.KeyUp, "b")
		h.press(tea.KeyUp, "a")
		h.press(tea.KeyDown, "b")
		if !h.m.running {
			t.Fatal("the stream must keep going")
		}
		close(a.gate)
		h.waitScreen("Hello")
	})
}

func TestTUI49_ScrollingUnchanged(t *testing.T) { // AC43
	t.Run("TUI-49 scrolling unchanged", func(t *testing.T) {
		h := recallReady(t)
		h.submit("a")
		for i := 0; i < 100; i++ {
			h.m.add(kindInfo, "line")
		}
		h.m.add(kindInfo, "newest")
		h.typeText("dra")
		bottom := h.m.View()
		h.press(tea.KeyUp, "a")
		h.press(tea.KeyDown, "dra")
		if h.m.View() != bottom {
			t.Fatal("Up/Down must not scroll the output")
		}
		h.press(tea.KeyPgUp, "dra")
		if h.m.out.scroll != h.m.pageSize() {
			t.Fatalf("PgUp scrolled %d lines, want one page of %d", h.m.out.scroll, h.m.pageSize())
		}
		if strings.Contains(h.m.View(), "newest") {
			t.Fatal("PgUp must scroll up")
		}
		h.press(tea.KeyPgDown, "dra")
		if h.m.View() != bottom {
			t.Fatal("PgDn must return by one page")
		}
	})
}
