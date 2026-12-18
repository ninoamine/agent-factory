package cli

import (
	"errors"
	"strings"
	"testing"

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
