package sdd

import (
	"errors"
	"strings"
	"testing"

	"github.com/ninoamine/agent-factory/internal/app/execution"
	"github.com/ninoamine/agent-factory/internal/app/history"
)

var errLimit = &execution.Error{Kind: execution.KindProviderFailure,
	Err: errors.New(`"p" stopped at the output limit; raise maxOutputTokens for this model or use a model with a larger context`)}

func TestPROV40OutputLimitInSDD(t *testing.T) {
	t.Run("PROV-40 SDD-103 implement writes nothing (AC144)", func(t *testing.T) {
		e := implEnv(t)
		a := &scripted{steps: []step{{text: block("src/auth/new.go", "package auth\n"), err: errLimit}}}
		e.svc.Runner = execution.Service{Providers: resolver{a}, History: &history.Service{Store: e.hist}}
		r, _ := e.run("implement AUTH")
		if e.has("src/auth/new.go") || r.Report != nil || r.Waiting || r.Next != "next: /sdd implement AUTH" {
			t.Fatalf("%+v", r)
		}
		if h := string(e.hist.data); strings.Count(h, "\n") != 1 || !strings.Contains(h, `"status":"error"`) || strings.Contains(h, "package auth") {
			t.Fatalf("history: %q", h)
		}
	})
	t.Run("PROV-40 SDD-71 a partial run records no result (AC145)", func(t *testing.T) {
		e, _ := stagedEnv(t, "draft", step{text: pass}, step{text: pass, err: errLimit})
		e.run("spec-validate AUTH acceptance")
		e.run("spec-validate AUTH rules")
		if h := string(e.hist.data); strings.Count(h, "\n") != 2 {
			t.Fatalf("history: %q", h)
		}
		s := e.status("spec-validate AUTH status")
		if !strings.Contains(s, "acceptance: passed") || !strings.Contains(s, "rules: not run") {
			t.Fatal(s)
		}
	})
	t.Run("PROV-41 SDD-150 a staged run does not retry (AC146)", func(t *testing.T) {
		e, a := stagedEnv(t, "draft", step{err: errLimit})
		r := e.auto(t)
		if a.asked() != "rules" || r.Waiting || r.Next != "next: /sdd spec-validate AUTH auto" {
			t.Fatalf("%q %+v", a.asked(), r)
		}
		if !strings.Contains(joined(r)+e.out.String(), "rules") {
			t.Fatal("the failed part is not named")
		}
	})
}
