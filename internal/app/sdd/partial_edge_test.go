package sdd

import (
	"strings"
	"testing"
)

// Partial-run edge cases from issue #21 (SDD-75..78, D-046).

func TestSDD75NoRuleIDsRefused(t *testing.T) {
	e := newEnv(t)
	e.partialProject("ready")
	e.write("specs/features/auth.md", "---\nid: AUTH\nstatus: ready\nversion: V1\ndepends_on: []\nmodules: [src/auth]\n---\n# AUTH\n\n## Rules\n\nNo ids here.\n")
	for _, args := range []string{"spec-review AUTH AUTH-1", "spec-review AUTH status"} {
		t.Run("SDD-75 "+args+" is refused (AC31)", func(t *testing.T) {
			hist := len(e.hist.data)
			_, err := e.run(args)
			if err == nil || !strings.Contains(errText(err), "/sdd spec-review AUTH") {
				t.Fatalf("err=%v", err)
			}
			if e.adapter.calls() != 0 || len(e.hist.data) != hist {
				t.Fatal("provider called or history written")
			}
		})
	}
}

func TestSDD76SpecReviewNeedsReady(t *testing.T) {
	for _, args := range []string{"spec-review AUTH", "spec-review AUTH AUTH-1"} {
		t.Run("SDD-76 "+args+" on draft is refused (AC32)", func(t *testing.T) {
			e := newEnv(t)
			e.partialProject("draft")
			_, err := e.run(args)
			if err == nil || !strings.Contains(errText(err), "/sdd spec-validate AUTH") {
				t.Fatalf("err=%v", err)
			}
			if e.adapter.calls() != 0 || len(e.hist.data) != 0 {
				t.Fatal("provider called or history written")
			}
		})
	}
	for _, st := range []string{"ready", "implemented"} {
		t.Run("SDD-76 "+st+" calls the provider", func(t *testing.T) {
			e := newEnv(t)
			e.partialProject(st)
			if _, err := e.run("spec-review AUTH AUTH-1", "VERDICT: fail"); err != nil || e.adapter.calls() != 1 {
				t.Fatalf("err=%v calls=%d", err, e.adapter.calls())
			}
		})
	}
	t.Run("SDD-76 argument checks come before the status refusal (AC32)", func(t *testing.T) {
		e := newEnv(t)
		e.partialProject("draft")
		if _, err := e.run("spec-review AUTH AUTH-9"); err == nil || !strings.Contains(errText(err), "AUTH-1, AUTH-2") {
			t.Fatalf("err=%v", err)
		}
	})
	t.Run("SDD-76 status still works on draft", func(t *testing.T) {
		e := newEnv(t)
		e.partialProject("draft")
		if s := e.status("spec-review AUTH status"); !strings.Contains(s, "AUTH-1: not run") {
			t.Fatal(s)
		}
	})
}

func TestSDD77NoRedoOnAllPassed(t *testing.T) {
	e := newEnv(t)
	e.partialProject("draft")
	e.run("spec-validate AUTH rules", "VERDICT: pass")
	e.run("spec-validate AUTH acceptance", "VERDICT: pass")
	r, _ := e.run("spec-validate AUTH consistency", "VERDICT: pass")
	if !r.Waiting || strings.Contains(joined(r), "redo") {
		t.Fatalf("prompt offers redo: %v", r.Lines)
	}
	t.Run("SDD-77 redo keeps waiting with no provider call (AC33)", func(t *testing.T) {
		calls := e.adapter.calls()
		r, err := e.answer("redo please")
		if err != nil || !r.Waiting || !strings.Contains(joined(r), "yes | no | edit") || e.adapter.calls() != calls {
			t.Fatalf("err=%v r=%v", err, r.Lines)
		}
		if _, err := e.answer("yes"); err != nil || !strings.Contains(e.read("specs/index.md"), "| ready |") {
			t.Fatalf("yes did not write: %v", err)
		}
	})
	t.Run("SDD-77 a whole-run proposal still accepts redo", func(t *testing.T) {
		e := newEnv(t)
		e.partialProject("draft")
		r, _ := e.run("spec-validate AUTH", "VERDICT: pass")
		if !r.Waiting || !strings.Contains(joined(r), "redo") {
			t.Fatal(r.Lines)
		}
	})
}

func TestSDD79AnswerRunsModel(t *testing.T) { // AC35
	t.Run("SDD-79 whole-run proposal: only redo calls a model", func(t *testing.T) {
		e := newEnv(t)
		e.partialProject("draft")
		if r, _ := e.run("spec-validate AUTH", "VERDICT: pass"); !r.Waiting {
			t.Fatal(r.Lines)
		}
		for line, want := range map[string]bool{"redo": true, "REDO more": true, "yes": false, "no": false, "edit": false, "maybe": false} {
			if got := e.svc.AnswerRunsModel(line); got != want {
				t.Fatalf("AnswerRunsModel(%q) = %v, want %v", line, got, want)
			}
		}
	})
	t.Run("SDD-79 SDD-77 status-only proposal: redo calls no model", func(t *testing.T) {
		e := newEnv(t)
		e.partialProject("draft")
		e.run("spec-validate AUTH rules", "VERDICT: pass")
		e.run("spec-validate AUTH acceptance", "VERDICT: pass")
		if r, _ := e.run("spec-validate AUTH consistency", "VERDICT: pass"); !r.Waiting {
			t.Fatal(r.Lines)
		}
		if e.svc.AnswerRunsModel("redo please") {
			t.Fatal("AnswerRunsModel must be false when redo is refused")
		}
	})
	t.Run("SDD-79 nothing waiting", func(t *testing.T) {
		if newEnv(t).svc.AnswerRunsModel("redo") {
			t.Fatal("no proposal waiting: no model run")
		}
	})
}

func TestSDD78FingerprintRecheckedAtEnd(t *testing.T) {
	e := newEnv(t)
	e.partialProject("draft")
	e.run("spec-validate AUTH rules", "VERDICT: pass")
	e.run("spec-validate AUTH acceptance", "VERDICT: pass")
	e.adapter.during = func() {
		e.write("specs/features/auth.md", e.read("specs/features/auth.md")+"- changed\n")
	}
	r, err := e.run("spec-validate AUTH consistency", "VERDICT: pass")
	e.adapter.during = nil
	t.Run("SDD-78 a file changed during the run keeps no partial result (AC34)", func(t *testing.T) {
		if err != nil || r.Waiting || !strings.Contains(joined(r), "files changed") {
			t.Fatalf("err=%v r=%v", err, r.Lines)
		}
		if s := e.status("spec-validate AUTH status"); !strings.Contains(s, "consistency: not run") {
			t.Fatal(s)
		}
	})
	t.Run("SDD-78 a module file changed during spec-review keeps no partial result", func(t *testing.T) {
		e := newEnv(t)
		e.partialProject("ready")
		e.adapter.during = func() { e.write("src/auth/x.go", "package auth\n\nfunc Y() {}\n") }
		r, err := e.run("spec-review AUTH AUTH-1", "VERDICT: pass")
		e.adapter.during = nil
		if err != nil || r.Waiting || !strings.Contains(joined(r), "files changed") {
			t.Fatalf("err=%v r=%v", err, r.Lines)
		}
		if s := e.status("spec-review AUTH status"); !strings.Contains(s, "AUTH-1: not run") {
			t.Fatal(s)
		}
	})
}

func TestSDD80Answers(t *testing.T) { // AC36
	t.Run("SDD-80 whole-run proposal accepts redo", func(t *testing.T) {
		e := newEnv(t)
		e.partialProject("draft")
		if got := e.svc.Answers(); got != nil {
			t.Fatalf("nothing waiting: %v", got)
		}
		e.run("spec-validate AUTH", "VERDICT: pass")
		if got := strings.Join(e.svc.Answers(), ","); got != "yes,no,redo,edit,show,open" {
			t.Fatal(got)
		}
	})
	t.Run("SDD-80 status-only proposal does not accept redo", func(t *testing.T) {
		e := newEnv(t)
		e.partialProject("draft")
		for _, part := range []string{"rules", "acceptance", "consistency"} {
			e.run("spec-validate AUTH "+part, "VERDICT: pass")
		}
		if got := strings.Join(e.svc.Answers(), ","); got != "yes,no,edit,show,open" {
			t.Fatal(got)
		}
	})
}
