package cli

import (
	"io"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

const testDiff = "changed file: specs/features/setup.md\n  kept\n- old line\n+ new line"

func head(title string) string {
	h := "── " + title + " "
	return h + strings.Repeat("─", max(1, 60-ansi.StringWidth(h)))
}

// proposal shows a fake failed proposal at the given size.
func proposal(t *testing.T, width int, title string) *harness {
	t.Helper()
	h := ready(t, newBackend(newAdapter()))
	h.feed(tea.WindowSizeMsg{Width: width, Height: 24})
	top, bottom := head(title), strings.Repeat("─", 60)
	h.feed(sddMsg{r: SDDReply{Diff: testDiff, Summary: []string{top, "Problems:", "  1. x", bottom},
		Pass: strings.HasSuffix(title, "PASS"), Prompt: "Write these files?", Waiting: true}})
	return h
}

func frameRows(h *harness) (rows []string) {
	for _, l := range h.m.out.wrapped(h.m.width) {
		if l.kind == kindFrame || l.kind == kindPass || l.kind == kindFail {
			rows = append(rows, l.text)
		}
	}
	return rows
}

func TestTUI74_FrameLinesTakeOneRow(t *testing.T) {
	long := "spec-validate " + strings.Repeat("A", 50) + ": FAIL"
	for _, c := range []struct {
		width, columns int
		title          string
	}{{80, 60, "spec-validate SETUP: FAIL"}, {40, 40, "spec-validate SETUP: FAIL"}, {40, 40, long}} {
		rows := frameRows(proposal(t, c.width, c.title))
		if len(rows) != 2 {
			t.Fatalf("TUI-74: header and closing line, one row each: %q", rows)
		}
		for _, r := range rows {
			if ansi.StringWidth(r) != c.columns {
				t.Fatalf("TUI-74: %d columns wanted at width %d: %q", c.columns, c.width, r)
			}
		}
	}
	// the cut follows a resize
	h := proposal(t, 40, "review: PASS")
	h.feed(tea.WindowSizeMsg{Width: 80, Height: 24})
	if r := frameRows(h); ansi.StringWidth(r[0]) != 60 {
		t.Fatalf("TUI-74: %q", r)
	}
}

func TestTUI75_76_Color(t *testing.T) {
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI)
	t.Cleanup(func() { lipgloss.SetColorProfile(old) })

	h := proposal(t, 80, "spec-validate SETUP: FAIL")
	colorView := h.m.View()
	rendered := map[string]string{}
	for _, l := range h.m.out.wrapped(80) {
		rendered[l.text] = l.render(false)
	}
	for _, text := range []string{"+ new line", "- old line", head("spec-validate SETUP: FAIL")} {
		if rendered[text] == text || ansi.Strip(rendered[text]) != text {
			t.Fatalf("TUI-75/76: colored without changing the text: %q", rendered[text])
		}
	}
	if rendered["  kept"] != "  kept" || rendered["Problems:"] != "Problems:" {
		t.Fatal("TUI-75: only diff lines and the verdict are colored")
	}

	h.m.DisableColor()
	for _, l := range h.m.out.wrapped(80) {
		if l.kind != kindEcho && l.render(true) != l.text {
			t.Fatalf("TUI-75: no color with NO_COLOR: %q", l.render(true))
		}
	}
	if ansi.Strip(colorView) != ansi.Strip(h.m.View()) {
		t.Fatal("TUI-76: color must not change the text")
	}
}

func TestTUI75_NoColorScreen(t *testing.T) {
	h := proposal(t, 80, "spec-validate SETUP: FAIL")
	h.m.DisableColor()
	view := h.m.View()
	for _, want := range []string{"\n+ new line", "\n- old line", ": FAIL ─"} {
		if !strings.Contains(view, want) {
			t.Fatalf("TUI-75: missing %q:\n%s", want, view)
		}
	}
}

// AC72: with the app's own color detection on a color terminal, NO_COLOR leaves
// no escape code anywhere on the screen.
func TestTUI75_NoColorScreenHasNoEscapeCodes(t *testing.T) {
	old := lipgloss.ColorProfile()
	t.Cleanup(func() { lipgloss.SetColorProfile(old) })
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("CLICOLOR_FORCE", "")
	t.Setenv("CI", "")
	view := func(noColor string) string {
		t.Setenv("NO_COLOR", noColor)
		lipgloss.SetColorProfile(termenv.NewOutput(io.Discard, termenv.WithTTY(true)).EnvColorProfile())
		h := proposal(t, 80, "spec-validate SETUP: FAIL")
		h.send("maybe") // an echoed line, which is dimmed when color is on
		return h.m.View()
	}
	if !strings.Contains(view(""), "\x1b[") {
		t.Fatal("the check is meaningless: no color without NO_COLOR")
	}
	if v := view("1"); strings.Contains(v, "\x1b[") {
		t.Fatalf("TUI-75: escape codes with NO_COLOR: %q", v)
	}
}

func TestTUI75_NoColorSetting(t *testing.T) {
	for value, off := range map[string]bool{"": false, "1": true, "0": true} {
		if got := NoColor(func(string) string { return value }); got != off {
			t.Fatalf("TUI-75: NO_COLOR=%q: %v", value, got)
		}
	}
}
