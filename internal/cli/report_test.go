package cli

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func TestTUI77_ImplementReportWithoutApproval(t *testing.T) {
	b := newBackend(newAdapter())
	h := ready(t, b)
	b.sddGate = make(chan struct{})
	h.send("/sdd implement AUTH")
	if h.m.prompt() != runningPrompt {
		t.Fatalf("TUI-77: running prompt during the run: %q", h.m.prompt())
	}
	h.send("/sdd review")
	if !strings.Contains(h.m.View(), "/sdd implement is") {
		t.Fatalf("TUI-77: refusal names implement:\n%s", h.m.View())
	}
	close(b.sddGate)
	h.waitFor("report", func() bool { return h.m.sdd == "" })
	view := h.m.View()
	if h.m.approval || h.m.running || h.m.prompt() != idlePrompt || !strings.Contains(view, "created a.go") ||
		strings.Contains(view, "Write these files?") || strings.Contains(view, "(yes/no") {
		t.Fatalf("TUI-77: idle with the report and no approval:\n%s", view)
	}
	h.feed(tea.WindowSizeMsg{Width: 40, Height: 24})
	rows := frameRows(h)
	if len(rows) != 2 || ansi.StringWidth(rows[0]) != 40 || ansi.StringWidth(rows[1]) != 40 {
		t.Fatalf("TUI-77: %q", rows)
	}
}
