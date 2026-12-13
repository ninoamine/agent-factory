package cli

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestTUI78_79_ShortListAndAnswers(t *testing.T) {
	b := newBackend(newAdapter())
	b.v26 = true
	h := ready(t, b)
	h.send("/sdd spec-validate AUTH")
	h.waitFor("approval", func() bool { return h.m.approval })
	view := h.m.screen()
	if !strings.Contains(view, "changed specs/index.md (+1 -1)") || strings.Contains(view, "- old") {
		t.Fatalf("TUI-78 short list, no diff:\n%s", view)
	}
	if got := h.m.prompt(); got != "(yes/no/redo/edit/show/open) > " {
		t.Fatalf("TUI-79 %q", got)
	}
	h.send("show")
	h.waitFor("diff", func() bool { return strings.Contains(h.m.screen(), "+ new") })
	if !h.m.approval || h.m.working || h.m.prompt() != "(yes/no/redo/edit/show/open) > " {
		t.Fatalf("TUI-79 show keeps the prompt without a working line: %q", h.m.prompt())
	}
	h.send("open")
	h.waitScreen("no editor: set VISUAL or EDITOR")
	if !h.m.approval {
		t.Fatal("TUI-80 open keeps the approval prompt")
	}
}

func TestTUI79_StatusOnlyPrompt(t *testing.T) {
	b := newBackend(newAdapter())
	b.v26, b.noRedo = true, true
	h := ready(t, b)
	h.send("/sdd spec-validate AUTH")
	h.waitFor("approval", func() bool { return h.m.approval })
	if got := h.m.prompt(); got != "(yes/no/edit/show/open) > " {
		t.Fatalf("TUI-79 %q", got)
	}
}

func TestTUI81_NextLineIsLastAndHelpListsLast(t *testing.T) {
	b := newBackend(newAdapter())
	b.v26 = true
	h := ready(t, b)
	h.send("/sdd spec-validate AUTH")
	h.waitFor("approval", func() bool { return h.m.approval })
	h.send("yes")
	h.waitFor("idle", func() bool { return h.m.sdd == "" })
	view := strings.TrimRight(h.m.screen(), "\n ")
	if !strings.Contains(view, "next: /sdd implement AUTH") || h.m.prompt() != idlePrompt {
		t.Fatalf("TUI-81:\n%s", view)
	}
	if strings.Index(view, "written: specs/features/x.md") > strings.Index(view, "next: /sdd implement AUTH") {
		t.Fatalf("TUI-81 the next line comes last:\n%s", view)
	}
	h.send("/help")
	if !strings.Contains(h.m.screen(), "review, last") {
		t.Fatalf("TUI-81 /help lists last:\n%s", h.m.screen())
	}
}

func TestTUI82_InitDeclineShowsNextLine(t *testing.T) {
	b := newBackend(newAdapter())
	h := ready(t, b)
	h.m.confirm = &Confirmation{Prompt: "Create them? (yes/no)", Decline: "next: /sdd init"}
	h.send("no")
	view := h.m.screen()
	if !strings.Contains(view, "cancelled") || !strings.Contains(view, "next: /sdd init") {
		t.Fatalf("TUI-82 declined init:\n%s", view)
	}
}

func TestTUI82_CtrlCAndPlainConfirmation(t *testing.T) {
	h := ready(t, newBackend(newAdapter()))
	h.m.confirm = &Confirmation{Prompt: "Create them? (yes/no)", Decline: "next: /sdd init"}
	h.key(tea.Key{Code: 'c', Mod: tea.ModCtrl})
	view := strings.TrimRight(h.m.screen(), "\n ")
	if h.m.confirm != nil || strings.Index(view, "cancelled") > strings.Index(view, "next: /sdd init") || strings.Contains(view, "next: /sdd init") == false {
		t.Fatalf("TUI-82 Ctrl+C:\n%s", view)
	}
	h.m.confirm = &Confirmation{Prompt: "Delete? (yes/no)"}
	h.send("no")
	if strings.Count(h.m.screen(), "next: /sdd init") != 1 {
		t.Fatalf("TUI-82 a confirmation without a decline line shows none:\n%s", h.m.screen())
	}
}

func TestTUI79_71_NarrowFallbackAndOpenLast(t *testing.T) {
	b := newBackend(newAdapter())
	b.v26 = true
	h := ready(t, b)
	h.send("/sdd spec-validate AUTH")
	h.waitFor("approval", func() bool { return h.m.approval })
	for w, want := range map[int]string{52: "(yes/no/redo/edit/show/open) > ", 51: idlePrompt, 50: idlePrompt} {
		h.feed(tea.WindowSizeMsg{Width: w, Height: 24})
		if got := h.m.prompt(); got != want {
			t.Fatalf("TUI-71 TUI-79 at %d columns: %q", w, got)
		}
	}
	h.send("show")
	h.waitFor("diff", func() bool { return strings.Contains(h.m.screen(), "+ new") })
	h.send("open")
	h.waitScreen("no editor: set VISUAL or EDITOR")
	if h.m.working || !h.m.approval {
		t.Fatal("TUI-79 open shows no working indicator and keeps the approval")
	}
}

func TestTUI80_LastShowsServiceLinesWithoutWorking(t *testing.T) {
	h := ready(t, newBackend(newAdapter()))
	h.send("/sdd last")
	h.waitScreen("no editor: set VISUAL or EDITOR")
	if h.m.working || h.m.approval || h.m.sdd != "" || h.m.prompt() != idlePrompt {
		t.Fatalf("TUI-80: idle, no working line, no approval: %q", h.m.prompt())
	}
}

// TestTUI_IDLabelsIssue26 gives every issue #26 rule a label to grep (TEST-1).
func TestTUI_IDLabelsIssue26(t *testing.T) {
	for id, fn := range map[string]func(*testing.T){
		"TUI-78 short list before the answers":      TestTUI78_79_ShortListAndAnswers,
		"TUI-79 prompt lists show and open":         TestTUI79_StatusOnlyPrompt,
		"TUI-80 last and open show service lines":   TestTUI80_LastShowsServiceLinesWithoutWorking,
		"TUI-81 the next line is last":              TestTUI81_NextLineIsLastAndHelpListsLast,
		"TUI-82 a declined confirmation shows next": TestTUI82_InitDeclineShowsNextLine,
	} {
		t.Run(id, fn)
	}
}
