package cli

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/ninoamine/agent-factory/internal/app/usage"
)

func usageFixture() usage.Report {
	return usage.Report{Warnings: []string{"odd history"}, Message: "note below", Rows: [][]string{
		{"model", "your use", "limit", "remaining", "status"},
		{"provider-a/model-x", "120k tokens / 1h (+2 calls without full token counts)", "1M", "unknown", "ok"},
		{"b", "0 tokens / 1h", "not set", "49 of 60 (12s ago)", "limited, retry in 40s"},
	}}
}

func TestTUI87_HelpListsUsage(t *testing.T) { // AC85
	h := ready(t, newBackend(newAdapter()))
	h.send("/help")
	h.waitScreen("/usage")
}

func TestTUI88_UsageDuringARequest(t *testing.T) { // AC86
	a := newAdapter()
	b := newBackend(a)
	b.usageReport = usageFixture()
	h := ready(t, b)
	h.send("/code hi")
	h.waitScreen("Hel")
	h.send("/usage")
	h.waitScreen("note below")
	if !h.m.running || a.calls.Load() != 1 || !strings.Contains(h.all(), "warning: odd history") {
		t.Fatalf("running=%v calls=%d\n%s", h.m.running, a.calls.Load(), h.all())
	}
	close(a.gate)
	h.waitScreen("total tokens: 5")
}

func TestTUI88_UsageDuringAnSDDRun(t *testing.T) { // AC86
	a := newAdapter()
	b := newBackend(a)
	b.usageReport = usageFixture()
	b.sddGate = make(chan struct{})
	h := ready(t, b)
	h.send("/sdd roadmap x")
	h.waitFor("the SDD run", func() bool { return h.m.sdd != "" })
	h.send("/usage")
	h.waitScreen("note below")
	if !h.m.running || a.calls.Load() != 0 {
		t.Fatalf("running=%v calls=%d", h.m.running, a.calls.Load())
	}
	close(b.sddGate)
	h.waitFor("the SDD run to end", func() bool { return !h.m.running })
}

func TestTUI88_UsageAtAPromptIsAnAnswer(t *testing.T) {
	b := newBackend(newAdapter())
	h := ready(t, b)
	h.send("/history clear")
	h.waitFor("the confirmation", func() bool { return h.m.confirm != nil })
	h.send("/usage")
	h.settle()
	h.m.sdd, h.m.approval = "spec", true
	h.send("/usage")
	h.waitFor("the answer", func() bool { b.sddMu.Lock(); defer b.sddMu.Unlock(); return len(b.sddAnswers) == 1 })
	if len(b.usageArgs) != 0 || b.cleared.Load() || b.sddAnswers[0] != "/usage" {
		t.Fatalf("usage=%v cleared=%v answers=%v", b.usageArgs, b.cleared.Load(), b.sddAnswers)
	}
}

func TestTUI89_AlignedColumnsNoCellCut(t *testing.T) { // AC87
	ls := usageLines(usageFixture(), nil)
	table := ls[1:4]
	for _, c := range [][3]string{{"your use", "120k", "0 tokens"}, {"limit", "1M", "not set"}, {"status", "ok", "limited"}} {
		col := strings.LastIndex(table[0].text, c[0])
		for i := 1; i < 3; i++ {
			if got := table[i].text[col:]; !strings.HasPrefix(got, c[i]) {
				t.Errorf("column %q row %d: %q", c[0], i, got)
			}
		}
	}
	o := output{}
	o.addAll(40, ls)
	var wrapped string
	for _, l := range o.wrapped(40) {
		wrapped += " " + l.text
	}
	wrapped = strings.Join(strings.Fields(wrapped), " ")
	for _, row := range usageFixture().Rows {
		for _, cell := range row {
			if !strings.Contains(wrapped, cell) {
				t.Errorf("%q cut", cell)
			}
		}
	}
	if got := usageLines(usage.Report{}, errors.New("usage: /usage")); len(got) != 1 || !strings.Contains(got[0].text, "usage: /usage") {
		t.Fatalf("USAGE-2: %+v", got)
	}
}

const usagePrompt = "(usage, Ctrl+C to cancel) > "

func stalledUsage(t *testing.T) (*harness, *fakeBackend, *fakeAdapter) {
	a := newAdapter()
	b := newBackend(a)
	b.usageReport = usageFixture()
	b.usageGate = make(chan struct{})
	return ready(t, b), b, a
}

func TestTUI90_PromptWhileWaiting(t *testing.T) { // AC88
	h, b, _ := stalledUsage(t)
	h.send("/usage")
	h.waitFor("the call", func() bool { return b.usageCalls.Load() == 1 })
	if h.m.input.Prompt != usagePrompt {
		t.Fatal(h.m.input.Prompt)
	}
	close(b.usageGate)
	h.waitScreen("note below")
	if h.m.input.Prompt != idlePrompt {
		t.Fatal(h.m.input.Prompt)
	}
}

func TestTUI91_CtrlCCancelsOnlyUsage(t *testing.T) { // AC89
	h, b, a := stalledUsage(t)
	h.send("/code hi")
	h.waitScreen("Hel")
	h.send("/usage")
	h.waitFor("the call", func() bool { return b.usageCalls.Load() == 1 })
	h.key(tea.Key{Code: 'c', Mod: tea.ModCtrl})
	h.waitScreen(`usage endpoint of "a" cancelled`)
	if !h.m.running || h.m.input.Prompt != "(running, Ctrl+C to cancel) > " || a.calls.Load() != 1 {
		t.Fatal(h.m.input.Prompt)
	}
	h.key(tea.Key{Code: 'c', Mod: tea.ModCtrl})
	h.waitFor("the cancel", func() bool { return !h.m.running })
}

func TestTUI91_IdleCtrlCAndConfirmationFirst(t *testing.T) { // AC89, AC90
	h, b, _ := stalledUsage(t)
	h.send("/usage")
	h.waitFor("the call", func() bool { return b.usageCalls.Load() == 1 })
	h.send("/history clear")
	h.waitFor("the confirmation", func() bool { return h.m.confirm != nil })
	h.key(tea.Key{Code: 'c', Mod: tea.ModCtrl})
	if h.m.confirm != nil || !h.m.usageWaiting || h.m.usageCancelled {
		t.Fatal("the confirmation comes first")
	}
	h.key(tea.Key{Code: 'c', Mod: tea.ModCtrl})
	h.waitScreen("cancelled")
	h.waitFor("the output", func() bool { return !h.m.usageWaiting })
	if h.m.Quitting() {
		t.Fatal("exited")
	}
	h.key(tea.Key{Code: 'c', Mod: tea.ModCtrl})
	if !h.m.Quitting() {
		t.Fatal("did not exit")
	}
}

func TestTUI92_RefusedWhileWaiting(t *testing.T) { // AC91
	h, b, a := stalledUsage(t)
	h.send("/usage")
	h.waitFor("the call", func() bool { return b.usageCalls.Load() == 1 })
	h.send("/usage")
	h.send("/refresh")
	h.waitScreen("error: /usage is already running")
	h.waitScreen("error: /refresh is refused while /usage is running")
	h.send("/code hi")
	h.waitScreen("Hel")
	if b.usageCalls.Load() != 1 || b.refreshCalls.Load() != 0 || a.calls.Load() != 1 {
		t.Fatal(b.usageCalls.Load(), b.refreshCalls.Load())
	}
	close(a.gate)
	close(b.usageGate)
}

func TestTUI93_EndpointTableAligned(t *testing.T) { // AC92
	r := usage.Report{EndpointTitle: "title:", EndpointRows: [][]string{
		{"provider", "model", "used"}, {"provider-long-name-a", "m", "1.2M"}, {"b", "a-much-longer-model-name", "40k"}}}
	ls := usageLines(r, nil)
	table := ls[1:]
	col := strings.Index(table[0].text, "used")
	if ls[0].text != "title:" || !strings.HasPrefix(table[1].text[col:], "1.2M") || !strings.HasPrefix(table[2].text[col:], "40k") {
		t.Fatalf("%+v", ls)
	}
	o := output{}
	o.addAll(40, ls)
	var all string
	for _, l := range o.wrapped(40) {
		all += l.text
	}
	all = strings.ReplaceAll(all, " ", "")
	for _, row := range r.EndpointRows {
		for _, cell := range row {
			if !strings.Contains(all, cell) {
				t.Errorf("%q cut", cell)
			}
		}
	}
}

func TestTUI92_UsageDuringARefresh(t *testing.T) { // AC91
	h, b, _ := stalledUsage(t)
	b.refreshGate = make(chan struct{})
	h.send("/refresh")
	h.waitFor("the refresh", func() bool { return b.refreshCalls.Load() == 1 })
	h.send("/refresh")
	h.waitScreen("a refresh is already running")
	h.send("/usage")
	h.waitScreen("error: /usage is refused while /refresh is running")
	if b.usageCalls.Load() != 0 || h.m.usageWaiting {
		t.Fatal("the endpoint was called")
	}
	close(b.refreshGate)
	h.waitScreen("refresh done")
	h.send("/usage")
	h.waitFor("the call", func() bool { return b.usageCalls.Load() == 1 })
	close(b.usageGate)
	h.waitScreen("note below")
}

func TestTUI92_UsageWithoutEndpointsDuringARefresh(t *testing.T) { // AC91
	b := newBackend(newAdapter())
	b.usageReport = usageFixture()
	b.refreshGate = make(chan struct{})
	h := ready(t, b)
	h.send("/refresh")
	h.send("/usage")
	h.waitScreen("note below")
	close(b.refreshGate)
	h.waitScreen("refresh done")
}

func TestTUI91_ExitCancelsTheCalls(t *testing.T) {
	h, b, _ := stalledUsage(t)
	h.send("/usage")
	h.waitFor("the call", func() bool { return b.usageCalls.Load() == 1 })
	h.key(tea.Key{Code: 'd', Mod: tea.ModCtrl})
	h.waitFor("the call to be cancelled", func() bool { return b.usageEnded.Load() == 1 })
	if !h.m.Quitting() {
		t.Fatal("did not exit")
	}
}

func TestTUI91_ApprovalPromptComesFirst(t *testing.T) {
	h, b, _ := stalledUsage(t)
	h.send("/usage")
	h.waitFor("the call", func() bool { return b.usageCalls.Load() == 1 })
	h.m.sdd, h.m.approval = "spec", true
	h.key(tea.Key{Code: 'c', Mod: tea.ModCtrl})
	h.waitFor("the answer", func() bool { b.sddMu.Lock(); defer b.sddMu.Unlock(); return len(b.sddAnswers) == 1 })
	if b.sddAnswers[0] != "no" || h.m.usageCancelled || b.usageEnded.Load() != 0 {
		t.Fatalf("answers=%v", b.sddAnswers)
	}
	close(b.usageGate)
}

func TestTUI90_PromptAfterACancel(t *testing.T) {
	h, b, _ := stalledUsage(t)
	h.send("/usage")
	h.waitFor("the call", func() bool { return b.usageCalls.Load() == 1 })
	_, _ = h.m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}) // the output is not there yet
	if h.m.input.Prompt != idlePrompt || !h.m.usageWaiting {
		t.Fatal(h.m.input.Prompt)
	}
}

func TestTUI90_NoUsagePromptWithoutEndpoints(t *testing.T) { // AC88
	b := newBackend(newAdapter())
	b.usageReport = usageFixture()
	h := ready(t, b)
	h.send("/usage")
	if h.m.usageWaiting || h.m.input.Prompt != idlePrompt {
		t.Fatal(h.m.input.Prompt)
	}
	h.waitScreen("note below")
}

func TestREFRESH11_NoModelRunDuringARefresh(t *testing.T) { // AC7
	a := newAdapter()
	b := newBackend(a)
	b.refreshGate = make(chan struct{})
	h := ready(t, b)
	h.send("/refresh")
	h.send("/code hi")
	h.send("/sdd roadmap x")
	h.waitScreen("error: routing requests are refused while /refresh is running")
	h.waitScreen("error: /sdd roadmap is refused while /refresh is running")
	if a.calls.Load() != 0 || h.m.running || len(b.sddCalls) != 0 {
		t.Fatal(a.calls.Load(), b.sddCalls)
	}
	close(b.refreshGate)
	h.waitScreen("refresh done")
	h.send("/code hi")
	h.waitScreen("Hel")
	close(a.gate)
}
