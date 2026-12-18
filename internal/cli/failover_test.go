package cli

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ninoamine/agent-factory/internal/app/configuration"
	"github.com/ninoamine/agent-factory/internal/app/execution"
)

type limitedAdapter struct{ calls *atomic.Int32 }

func (a limitedAdapter) Execute(context.Context, string, string) (execution.Response, error) {
	a.calls.Add(1)
	wait := 20 * time.Second
	return execution.Response{}, &execution.Error{Kind: execution.KindProviderFailure, Failure: execution.FailureRateLimit, Wait: &wait}
}

func TestTUI85_IndicatorStaysThroughTheWait(t *testing.T) { // AC83
	a := limitedAdapter{calls: new(atomic.Int32)}
	b := newBackend(a)
	b.cfg.Strategies.Commands["/code"] = configuration.CommandAssignment{Enabled: true, Failover: true, Models: []string{"m2", "m1"}}
	h := ready(t, b)
	c := withClock(h)
	h.send("/code hi")
	h.waitScreen("waiting 20s")
	c.t = c.t.Add(7 * time.Second)
	if !strings.Contains(statusRow(h), "working... 7s") {
		t.Fatalf("TUI-85: %s", h.m.screen())
	}
	h.key(keyCtrlC)
	h.waitFor("idle", func() bool { return !h.m.running })
	if a.calls.Load() != 1 || !strings.Contains(h.all(), "interrupted") || strings.Contains(h.m.screen(), "working") {
		t.Fatalf("TUI-85 / EXEC-20: %d\n%s", a.calls.Load(), h.all())
	}
}
