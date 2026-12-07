package cli

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/ninoamine/agent-factory/internal/app/history"
	"github.com/ninoamine/agent-factory/internal/infra/storage"
)

const (
	hintMouse = "PgUp/PgDn or mouse wheel to scroll"
	hintKeys  = "PgUp/PgDn to scroll"
	newer     = "newer output below | "
)

func (h *harness) wheel(b tea.MouseButton, steps int) {
	for range steps {
		h.feed(tea.MouseMsg{Button: b, Action: tea.MouseActionPress})
	}
}

func (h *harness) up(n int)   { h.wheel(tea.MouseButtonWheelUp, n) }
func (h *harness) down(n int) { h.wheel(tea.MouseButtonWheelDown, n) }

func (h *harness) rows() []string { return strings.Split(ansi.Strip(h.m.View()), "\n") }

// status is the row directly above the input box.
func (h *harness) status() string { r := h.rows(); return r[len(r)-2] }

func (h *harness) first(want string) {
	h.t.Helper()
	if got := h.rows()[0]; got != want {
		h.t.Fatalf("first row %q, want %q", got, want)
	}
}

// numbered replaces the output with the lines 1 to n.
func (h *harness) numbered(n int) {
	h.m.out = output{}
	for i := 1; i <= n; i++ {
		h.m.add(kindPlain, strconv.Itoa(i))
	}
}

func TestTUI50_WheelScrollsThreeLines(t *testing.T) { // AC44, AC45
	t.Run("TUI-50 three lines per step, clamped", func(t *testing.T) {
		h := recallReady(t)
		h.numbered(100)
		h.first("79")
		h.up(1)
		h.first("76")
		h.down(1)
		h.first("79")
		h.down(3)
		h.first("79")
		if h.rows()[21] != "100" {
			t.Fatalf("last output row %q", h.rows()[21])
		}
		h.up(40)
		h.first("1")
		h.up(1)
		h.first("1")
		h.down(1)
		h.first("4")
	})
	t.Run("TUI-50 new output does not move a scrolled view", func(t *testing.T) {
		h := recallReady(t)
		h.numbered(100)
		h.up(2)
		h.m.add(kindPlain, "101")
		h.first("73")
		h.down(10)
		h.m.add(kindPlain, "102")
		if h.rows()[21] != "102" {
			t.Fatalf("newest line hidden: %q", h.rows()[21])
		}
	})
}

func TestTUI51_WheelWhileRunningAndAtPrompts(t *testing.T) { // AC46, AC47
	t.Run("TUI-51 during a stream", func(t *testing.T) {
		a := newAdapter()
		h := ready(t, newBackend(a))
		h.numbered(100)
		h.send("/code hi")
		h.waitScreen("Hel")
		bottom := h.rows()[0]
		h.up(2)
		top := h.rows()[0]
		if top == bottom {
			t.Fatal("the wheel must move the view during a stream")
		}
		if !h.m.running {
			t.Fatal("stream stopped")
		}
		close(a.gate)
		h.waitFor("the run to end", func() bool { return !h.m.running && strings.Contains(h.all(), "total tokens: 5") })
		h.first(top)
	})
	t.Run("TUI-51 at the confirmation prompt", func(t *testing.T) {
		b := newBackend(newAdapter())
		h := ready(t, b)
		h.numbered(100)
		h.send("/history clear")
		h.waitFor("prompt", func() bool { return h.m.confirm != nil })
		bottom := h.rows()[0]
		h.up(1)
		if h.rows()[0] == bottom || h.m.confirm == nil {
			t.Fatal("wheel must scroll and leave the prompt waiting")
		}
		h.down(1)
		h.first(bottom)
		h.submit("n")
		if b.cleared.Load() {
			t.Fatal("history must stay untouched")
		}
		if h.m.confirm != nil || !strings.Contains(h.all(), "cancelled") {
			t.Fatalf("prompt not answered:\n%s", h.all())
		}
	})
	t.Run("TUI-51 at the SDD approval prompt", func(t *testing.T) {
		b := newBackend(newAdapter())
		h := ready(t, b)
		h.numbered(100)
		h.send("/sdd roadmap x")
		h.waitFor("approval", func() bool { return h.m.approval })
		bottom := h.rows()[0]
		h.up(1)
		if h.rows()[0] == bottom || !h.m.approval || len(b.answers()) != 0 {
			t.Fatal("wheel must scroll and leave the approval waiting")
		}
		h.down(1)
		h.first(bottom)
		h.send("no")
		h.waitFor("answer", func() bool { return len(b.answers()) == 1 })
	})
}

func TestTUI52_WheelLeavesInputAndRecall(t *testing.T) { // AC48
	t.Run("TUI-52 input and recall unchanged", func(t *testing.T) {
		h := recallReady(t)
		h.submit("a", "b")
		h.numbered(100)
		h.typeText("dra")
		h.up(2)
		h.down(1)
		if h.m.input.Value() != "dra" {
			t.Fatalf("input %q", h.m.input.Value())
		}
		h.press(tea.KeyUp, "b")
	})
	t.Run("TUI-52 wheel in the middle of recall navigation", func(t *testing.T) {
		h := recallReady(t)
		h.submit("a", "b")
		h.numbered(100)
		h.typeText("dra")
		h.press(tea.KeyUp, "b")
		h.up(1)
		h.down(1)
		h.press(tea.KeyUp, "a")
		h.press(tea.KeyDown, "b")
		h.press(tea.KeyDown, "dra")
	})
}

func TestTUI53_OtherMouseEventsIgnored(t *testing.T) { // AC49
	t.Run("TUI-53 click, drag, motion, horizontal wheel", func(t *testing.T) {
		h := recallReady(t)
		h.numbered(100)
		h.up(2)
		h.typeText("dra")
		before := h.m.View()
		for _, e := range []tea.MouseMsg{
			{Button: tea.MouseButtonLeft, Action: tea.MouseActionPress},
			{Button: tea.MouseButtonLeft, Action: tea.MouseActionMotion, X: 5, Y: 5},
			{Button: tea.MouseButtonNone, Action: tea.MouseActionMotion},
			{Button: tea.MouseButtonWheelLeft},
			{Button: tea.MouseButtonWheelRight},
		} {
			h.feed(e)
		}
		if h.m.View() != before || h.m.input.Value() != "dra" {
			t.Fatal("ignored mouse event changed the screen")
		}
	})
}

func TestTUI54_CaptureSetting(t *testing.T) { // AC50
	for value, want := range map[string]bool{"": true, "0": true, "true": true, "1": false} {
		t.Run("TUI-54 value "+value, func(t *testing.T) {
			got := MouseCapture(func(k string) string {
				if k != "AGENT_FACTORY_NO_MOUSE" {
					t.Fatalf("read %s", k)
				}
				return value
			})
			if got != want {
				t.Fatalf("capture=%v, want %v", got, want)
			}
		})
	}
}

func TestTUI55_HintOnlyOnOverflow(t *testing.T) { // AC51
	t.Run("TUI-55 fits, overflows, capture off", func(t *testing.T) {
		h := recallReady(t)
		h.numbered(23)
		if strings.Contains(h.m.View(), "to scroll") || h.rows()[0] != "1" || h.rows()[22] != "23" {
			t.Fatalf("unexpected screen:\n%s", h.m.View())
		}
		h.numbered(24)
		if h.status() != hintMouse || h.m.pageSize() != 22 || len(h.rows()) != 24 {
			t.Fatalf("status %q, page %d", h.status(), h.m.pageSize())
		}
		h.m.DisableMouse()
		if h.status() != hintKeys || strings.Contains(h.m.View(), "mouse") {
			t.Fatalf("status %q", h.status())
		}
	})
}

func TestTUI56_NewerOutputBelow(t *testing.T) { // AC52, AC53
	t.Run("TUI-56 scrolled up and at the oldest line", func(t *testing.T) {
		h := recallReady(t)
		h.numbered(100)
		h.up(1)
		if h.status() != newer+hintMouse {
			t.Fatalf("status %q", h.status())
		}
		h.up(100)
		h.first("1")
		if h.status() != newer+hintMouse {
			t.Fatalf("status at top %q", h.status())
		}
		h.down(100)
		if h.status() != hintMouse {
			t.Fatalf("status at bottom %q", h.status())
		}
	})
	t.Run("TUI-55 TUI-56 resize so that everything fits", func(t *testing.T) {
		h := recallReady(t)
		h.numbered(30)
		h.up(1)
		h.feed(tea.WindowSizeMsg{Width: 80, Height: 40})
		if v := h.m.View(); strings.Contains(v, "to scroll") || strings.Contains(v, "newer output below") {
			t.Fatalf("hint left:\n%s", v)
		}
	})
}

func TestTUI57_TUI58_HintWithIndicator(t *testing.T) { // AC54, AC55
	t.Run("TUI-57 TUI-58 one row, cut from the right, tiny windows", func(t *testing.T) {
		h := ready(t, newBackend(newAdapter()))
		h.numbered(100)
		h.send("/code hi")
		st := h.status()
		w, sep := strings.Index(st, "working"), strings.Index(st, " | "+hintMouse)
		if w < 0 || sep < w || len(h.rows()) != 24 {
			t.Fatalf("status %q, rows %d", st, len(h.rows()))
		}
		h.feed(tea.WindowSizeMsg{Width: 40, Height: 24})
		st = h.status()
		if ansi.StringWidth(st) > 40 || !strings.Contains(st, "working... 0s (Ctrl+C to cancel)") {
			t.Fatalf("status %q", st)
		}
		for _, height := range []int{2, 1} {
			h.feed(tea.WindowSizeMsg{Width: 20, Height: height})
			if v := h.m.View(); strings.Contains(v, "working") || strings.Contains(v, "PgUp") {
				t.Fatalf("height %d draws a status line:\n%s", height, v)
			}
		}
		h.key(tea.KeyCtrlC)
		h.settle()
	})
}

func TestTUI58_PageSizeWithHint(t *testing.T) { // AC56
	t.Run("TUI-58 PgUp and PgDn use the reduced page", func(t *testing.T) {
		h := recallReady(t)
		h.numbered(100)
		h.key(tea.KeyPgUp)
		h.first("57")
		h.key(tea.KeyPgDown)
		h.first("79")
	})
}

func TestTUI59_HintNeverInOutput(t *testing.T) { // AC57
	t.Run("TUI-59 output and history stay free of the hint", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "history.jsonl")
		a := newAdapter()
		close(a.gate)
		b := newBackend(a)
		b.recorder = &history.Service{Store: storage.HistoryFile{Path: path, Writer: storage.Writer{}}}
		h := ready(t, b)
		h.numbered(100)
		h.send("/code hi")
		h.up(2)
		_ = h.m.View()
		h.waitFor("the run to end", func() bool { return !h.m.running })
		h.m.Wait()
		record, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, text := range []string{"to scroll", "newer output below"} {
			if strings.Contains(h.all(), text) || strings.Contains(string(record), text) {
				t.Fatalf("output or history contains %q", text)
			}
		}
	})
}

func TestTUI60_ReadmeDocumentsSelection(t *testing.T) { // AC58
	t.Run("TUI-60 README keys section", func(t *testing.T) {
		data, err := os.ReadFile("../../README.md")
		if err != nil {
			t.Fatal(err)
		}
		_, keys, _ := strings.Cut(string(data), "\nKeys:")
		keys, _, _ = strings.Cut(keys, "\n## ")
		for _, want := range []string{"Shift", "AGENT_FACTORY_NO_MOUSE=1"} {
			if !strings.Contains(keys, want) {
				t.Fatalf("keys section lacks %q", want)
			}
		}
	})
}

func TestTUI20_ViewThatFitsFollowsNewOutput(t *testing.T) {
	newest := func(h *harness) {
		for range 40 {
			h.feed(toolMsg{lines: toLines(kindPlain, "new")})
		}
		h.feed(toolMsg{lines: toLines(kindPlain, "NEWEST")})
		if !strings.Contains(h.m.View(), "NEWEST") {
			h.t.Fatalf("TUI-20: newest line hidden, scroll=%d", h.m.out.scroll)
		}
	}
	t.Run("TUI-20 after a resize shows everything", func(t *testing.T) {
		h := recallReady(t)
		h.numbered(30)
		h.up(1)
		h.feed(tea.WindowSizeMsg{Width: 80, Height: 40})
		newest(h)
	})
	t.Run("TUI-20 after the status line goes away", func(t *testing.T) {
		h := recallReady(t)
		h.numbered(23)
		h.m.working = true
		h.up(1)
		h.feed(runDoneMsg{})
		newest(h)
	})
}

func TestTUI22_WrappingFollowsTextAndWidth(t *testing.T) {
	t.Run("TUI-22 cached wrapping is dropped when text or width changes", func(t *testing.T) {
		o := &output{}
		check := func(width, want int) {
			t.Helper()
			if got := len(o.wrapped(width)); got != want {
				t.Fatalf("width %d: %d rows, want %d", width, got, want)
			}
		}
		o.appendText(10, "aaaa bbbb")
		check(10, 1)
		check(4, 2)
		o.appendText(4, " cccc")
		check(4, 3)
		o.addAll(4, toLines(kindPlain, "d"))
		check(4, 4)
		check(80, 2)
	})
}
