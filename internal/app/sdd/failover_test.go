package sdd

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/ninoamine/agent-factory/internal/app/configuration"
	"github.com/ninoamine/agent-factory/internal/app/execution"
)

// failFirst fails the calls to one model, after an optional chunk.
type failFirst struct {
	*fakeAdapter
	model, chunk string
}

func (f failFirst) Stream(ctx context.Context, model, prompt string, on func(string)) (execution.Response, error) {
	if model != f.model {
		return f.fakeAdapter.Stream(ctx, model, prompt, on)
	}
	f.mu.Lock()
	f.models = append(f.models, model)
	f.mu.Unlock()
	if f.chunk != "" {
		on(f.chunk)
	}
	return execution.Response{}, &execution.Error{Kind: execution.KindProviderFailure,
		Failure: execution.FailureStream, Retryable: true, Err: errors.New("stream failed")}
}

func failoverEnv(t *testing.T, failover bool, command, first, chunk string) *env {
	e := newEnv(t)
	e.project("ready")
	e.cfg.Strategies.Commands[command] = configuration.CommandAssignment{Enabled: true, Failover: failover, Models: []string{first, "m-fast"}}
	svc := e.svc.Runner.(execution.Service)
	svc.Providers = resolver{failFirst{e.adapter, first, chunk}}
	e.svc.Runner = svc
	return e
}

func TestSDD184_HIST14_ImplementWritesOnceFromTheSecondModel(t *testing.T) { // AC173
	e := failoverEnv(t, true, "/code", "m-code", "")
	r, err := e.run("implement AUTH", block("src/auth/new.go", "package auth\n"))
	if err != nil || !e.has("src/auth/new.go") || r.Report == nil || strings.Join(e.adapter.models, " ") != "m-code m-fast" {
		t.Fatal(err, joined(r), e.adapter.models)
	}
	h := string(e.hist.data)
	if strings.Count(h, "\n") != 2 || strings.Count(h, `"sdd":"implement"`) != 2 || !strings.Contains(h, `"status":"error"`) || !strings.Contains(h, `"status":"success"`) {
		t.Fatal(h)
	}
}

func TestSDD184_NoFailoverAfterHiddenContent(t *testing.T) { // AC174
	e := failoverEnv(t, true, "/code", "m-code", "=== FILE: src/auth/new.go ===\nx\n")
	e.run("implement AUTH")
	if strings.Join(e.adapter.models, " ") != "m-code" || e.has("src/auth/new.go") {
		t.Fatal(e.adapter.models)
	}
}

func TestSDD185_SDD186_StagedRunHasNoRetryUnderFailover(t *testing.T) { // AC175
	e := failoverEnv(t, true, "/reason", "m-reason", "some text")
	r, _ := e.run("spec-validate AUTH auto")
	if strings.Join(e.adapter.models, " ") != "m-reason" || strings.Contains(e.out.String(), "attempt") ||
		!strings.Contains(joined(r), "part rules failed") || !strings.Contains(e.out.String(), "rules\n") {
		t.Fatal(e.adapter.models, e.out.String(), joined(r))
	}
}

func TestSDD187_StagedRetryUnchangedWithoutFailover(t *testing.T) { // AC176
	e := failoverEnv(t, false, "/reason", "m-reason", "")
	e.run("spec-validate AUTH auto")
	if strings.Join(e.adapter.models, " ") != "m-reason m-reason" || !strings.Contains(e.out.String(), "rules, attempt 2/2") {
		t.Fatal(e.adapter.models, e.out.String())
	}
}

func TestSDD184_RedoStartsAgainAtTheFirstModel(t *testing.T) {
	e := failoverEnv(t, true, "/reason", "m-reason", "")
	proposal := block("specs/roadmap.md", "# Roadmap\n")
	if r, err := e.run("roadmap a plan", proposal); err != nil || !r.Waiting {
		t.Fatal(err, joined(r))
	}
	if r, err := e.answer("redo shorter", proposal); err != nil || !r.Waiting {
		t.Fatal(err, joined(r))
	}
	if got := strings.Join(e.adapter.models, " "); got != "m-reason m-fast m-reason m-fast" {
		t.Fatal(got)
	}
}

func TestSDD184_EachSpecStagedCallStartsAtTheFirstModel(t *testing.T) {
	e := failoverEnv(t, true, "/reason", "m-reason", "")
	e.project("draft")
	r, err := e.run("spec-staged a pipeline", sevenRules()...)
	if err != nil || !r.Waiting {
		t.Fatal(err, joined(r), e.out.String())
	}
	if got := strings.Join(e.adapter.models, " "); got != strings.TrimSpace(strings.Repeat("m-reason m-fast ", 5)) {
		t.Fatal(got)
	}
}
