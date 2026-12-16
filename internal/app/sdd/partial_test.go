package sdd

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/ninoamine/agent-factory/internal/app/configuration"
)

// partialProject sets up feature AUTH with three rules and a ## Rules section.
func (e *env) partialProject(status string) {
	e.t.Helper()
	e.project(status)
	e.write("specs/features/auth.md", "---\nid: AUTH\nstatus: "+status+"\nversion: V1\ndepends_on: []\nmodules: [src/auth]\n---\n# AUTH\n\n## Rules\n\n### Login\n\n- AUTH-1 first rule\n- AUTH-2 second rule\n\n## Acceptance criteria\n\n- AUTH-9 is not a rule here\n")
}

func (e *env) status(args string) string {
	e.t.Helper()
	before := e.adapter.calls()
	r, err := e.run(args)
	if err != nil {
		e.t.Fatalf("%s: %v", args, err)
	}
	if e.adapter.calls() != before {
		e.t.Fatalf("%s called the provider", args)
	}
	return joined(r)
}

func TestSDD66PartialRunSyntax(t *testing.T) {
	t.Run("SDD-66 spec-validate part runs once and writes nothing (AC24)", func(t *testing.T) {
		e := newEnv(t)
		e.partialProject("draft")
		before := e.read("specs/features/auth.md")
		r, err := e.run("spec-validate AUTH rules", "looks fine\nVERDICT: pass")
		if err != nil || r.Waiting {
			t.Fatalf("err=%v waiting=%v", err, r.Waiting)
		}
		if e.adapter.calls() != 1 {
			t.Fatalf("calls=%d", e.adapter.calls())
		}
		if e.read("specs/features/auth.md") != before || e.svc.Active() != "" {
			t.Fatal("partial pass changed a file or kept the run busy")
		}
	})
	t.Run("SDD-66 help lists the partial syntax", func(t *testing.T) {
		if !strings.Contains(subcommandList(), "spec-validate <id> [rules|acceptance|consistency|status|auto]") ||
			!strings.Contains(subcommandList(), "spec-review <id> [rule-id ...|status]") {
			t.Fatal(subcommandList())
		}
	})
	t.Run("SDD-66 implement still takes exactly one id", func(t *testing.T) {
		e := newEnv(t)
		e.partialProject("ready")
		if _, err := e.run("implement AUTH rules"); err == nil || e.adapter.calls() != 0 {
			t.Fatalf("err=%v calls=%d", err, e.adapter.calls())
		}
	})
}

func TestSDD67RefusesUnknownItems(t *testing.T) {
	e := newEnv(t)
	e.partialProject("draft")
	cases := map[string]string{
		"spec-review AUTH AUTH-9":             "AUTH-1, AUTH-2",
		"spec-validate AUTH style":            "rules, acceptance, consistency",
		"spec-validate AUTH rules acceptance": "at most one",
		"spec-review AUTH status AUTH-1":      "no other argument",
		"spec-review AUTH AUTH-1 status":      "no other argument",
	}
	for args, want := range cases {
		t.Run("SDD-67 "+args+" (AC28)", func(t *testing.T) {
			_, err := e.run(args)
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("err=%v want %q", err, want)
			}
			if e.adapter.calls() != 0 {
				t.Fatal("provider called")
			}
		})
	}
	t.Run("SDD-67 rule ids come from the Rules section only", func(t *testing.T) {
		got := ruleIDs(e.read("specs/features/auth.md"), "AUTH")
		if strings.Join(got, ",") != "AUTH-1,AUTH-2" {
			t.Fatal(got)
		}
	})
}

func TestSDD68PartInstructions(t *testing.T) {
	for _, p := range validateParts {
		t.Run("SDD-68 "+p, func(t *testing.T) {
			e := newEnv(t)
			e.partialProject("draft")
			if _, err := e.run("spec-validate AUTH "+p, "VERDICT: pass"); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(e.adapter.lastPrompt(), partChecks[p]) {
				t.Fatal("part check missing from prompt")
			}
		})
	}
}

func TestSDD69PartialPrompt(t *testing.T) {
	e := newEnv(t)
	e.partialProject("ready")
	if _, err := e.run("spec-review AUTH AUTH-2", "VERDICT: fail"); err != nil {
		t.Fatal(err)
	}
	p := e.adapter.lastPrompt()
	t.Run("SDD-69 same context, limited instruction, no spec copy (AC24)", func(t *testing.T) {
		if !strings.Contains(p, "=== src/auth/login.go ===") || !strings.Contains(p, "=== specs/features/auth.md ===") {
			t.Fatal("context missing")
		}
		if !strings.Contains(p, "these rules of its spec only: AUTH-2") || strings.Contains(p, "=== FILE:") ||
			!strings.Contains(p, "do not copy") || !strings.Contains(p, "VERDICT: pass") {
			t.Fatal("instruction not limited:\n" + p[:300])
		}
	})
	t.Run("SDD-69 one model on /reason and one history record", func(t *testing.T) {
		if e.adapter.calls() != 1 || e.adapter.models[0] != "m-reason" {
			t.Fatalf("calls=%d models=%v", e.adapter.calls(), e.adapter.models)
		}
		h := string(e.hist.data)
		if strings.Count(h, "\n") != 1 || !strings.Contains(h, `"sdd":"spec-review"`) {
			t.Fatal(h)
		}
	})
}

func TestSDD70PartialFailWritesNothing(t *testing.T) {
	e := newEnv(t)
	e.partialProject("draft")
	before := e.read("specs/features/auth.md")
	r, err := e.run("spec-validate AUTH acceptance", "AUTH-2 has no criterion\n"+block("specs/features/auth.md", "x\n")+"VERDICT: fail")
	t.Run("SDD-70 failed part shows problems, proposes no corrected spec", func(t *testing.T) {
		if err != nil || r.Waiting || !strings.Contains(joined(r), "problems are shown above") {
			t.Fatalf("err=%v r=%v", err, r.Lines)
		}
		if e.read("specs/features/auth.md") != before {
			t.Fatal("file changed")
		}
	})
}

func TestSDD71Results(t *testing.T) {
	t.Run("SDD-71 editing the spec clears results (AC26)", func(t *testing.T) {
		e := newEnv(t)
		e.partialProject("draft")
		e.run("spec-validate AUTH rules", "VERDICT: pass")
		e.run("spec-validate AUTH acceptance", "VERDICT: pass")
		if s := e.status("spec-validate AUTH status"); !strings.Contains(s, "rules: passed") || !strings.Contains(s, "consistency: not run") {
			t.Fatal(s)
		}
		e.write("specs/features/auth.md", e.read("specs/features/auth.md")+"- extra\n")
		s := e.status("spec-validate AUTH status")
		if strings.Count(s, "not run") != 3 {
			t.Fatal(s)
		}
	})
	t.Run("SDD-71 a run that ends early records nothing (AC27)", func(t *testing.T) {
		e := newEnv(t)
		e.partialProject("draft")
		e.run("spec-validate AUTH acceptance", "VERDICT: pass")
		e.adapter.err = errors.New("stream failed: ended early")
		e.run("spec-validate AUTH rules", "VERDICT: pass")
		e.adapter.err = nil
		s := e.status("spec-validate AUTH status")
		if !strings.Contains(s, "acceptance: passed") || !strings.Contains(s, "rules: not run") {
			t.Fatal(s)
		}
	})
	t.Run("SDD-71 no marker records fail", func(t *testing.T) {
		e := newEnv(t)
		e.partialProject("draft")
		e.run("spec-validate AUTH rules", "fine")
		if s := e.status("spec-validate AUTH status"); !strings.Contains(s, "rules: failed") {
			t.Fatal(s)
		}
	})
	t.Run("SDD-71 a module file change clears spec-review results (AC29)", func(t *testing.T) {
		e := newEnv(t)
		e.partialProject("ready")
		e.run("spec-review AUTH AUTH-1", "VERDICT: pass")
		if s := e.status("spec-review AUTH status"); !strings.Contains(s, "AUTH-1: passed") {
			t.Fatal(s)
		}
		e.write("src/auth/login.go", "package auth\n\nfunc X() {}\n")
		if s := e.status("spec-review AUTH status"); strings.Count(s, "not run") != 2 {
			t.Fatal(s)
		}
	})
}

func TestSDD72AllPassProposesStatus(t *testing.T) {
	t.Run("SDD-72 three passed parts propose ready (AC25)", func(t *testing.T) {
		e := newEnv(t)
		e.partialProject("draft")
		r1, _ := e.run("spec-validate AUTH rules", "VERDICT: pass")
		r2, _ := e.run("spec-validate AUTH acceptance", "VERDICT: pass")
		if r1.Waiting || r2.Waiting {
			t.Fatal("a single partial pass proposed a change")
		}
		r, err := e.run("spec-validate AUTH consistency", "VERDICT: pass")
		if err != nil || !r.Waiting {
			t.Fatalf("err=%v r=%v", err, r.Lines)
		}
		if _, err := e.answer("no"); err != nil || strings.Contains(e.read("specs/index.md"), "| ready |") {
			t.Fatal("no wrote something")
		}
		r, _ = e.run("spec-validate AUTH rules", "VERDICT: pass")
		if !r.Waiting {
			t.Fatal("no proposal after all passed again")
		}
		if _, err := e.answer("yes"); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(e.read("specs/features/auth.md"), "status: ready") || !strings.Contains(e.read("specs/index.md"), "| ready |") {
			t.Fatal("status not ready")
		}
	})
	t.Run("SDD-72 all rules passed propose implemented", func(t *testing.T) {
		e := newEnv(t)
		e.partialProject("ready")
		e.run("spec-review AUTH AUTH-1", "VERDICT: pass")
		r, err := e.run("spec-review AUTH AUTH-2", "VERDICT: pass")
		if err != nil || !r.Waiting {
			t.Fatalf("err=%v r=%v", err, r.Lines)
		}
		e.answer("y")
		if !strings.Contains(e.read("specs/index.md"), "| implemented |") {
			t.Fatal("not implemented")
		}
	})
	t.Run("SDD-72 a failed part blocks the proposal", func(t *testing.T) {
		e := newEnv(t)
		e.partialProject("draft")
		e.run("spec-validate AUTH rules", "VERDICT: fail")
		e.run("spec-validate AUTH acceptance", "VERDICT: pass")
		if r, _ := e.run("spec-validate AUTH consistency", "VERDICT: pass"); r.Waiting {
			t.Fatal("proposed with a failed part")
		}
	})
}

func TestSDD73Status(t *testing.T) {
	e := newEnv(t)
	e.partialProject("ready")
	e.cfg.Strategies.Commands["/reason"] = configuration.CommandAssignment{} // disabled: status needs no model
	s := e.status("spec-review AUTH status")
	t.Run("SDD-73 lists every rule, no model, no history", func(t *testing.T) {
		if !strings.Contains(s, "AUTH-1: not run") || !strings.Contains(s, "AUTH-2: not run") || len(e.hist.data) != 0 {
			t.Fatalf("%s hist=%q", s, e.hist.data)
		}
	})
}

func TestSDD74WholeRunIndependent(t *testing.T) {
	e := newEnv(t)
	e.partialProject("draft")
	e.run("spec-validate AUTH rules", "VERDICT: pass")
	e.run("spec-validate AUTH acceptance", "VERDICT: fail")
	r, err := e.run("spec-validate AUTH", "all good\nVERDICT: pass")
	t.Run("SDD-74 whole run behaves as before after partial runs (AC30)", func(t *testing.T) {
		if err != nil || !r.Waiting {
			t.Fatalf("err=%v r=%v", err, r.Lines)
		}
		if strings.Contains(e.adapter.lastPrompt(), "one part of a feature spec") {
			t.Fatal("whole run used a partial instruction")
		}
		e.answer("no")
		if s := e.status("spec-validate AUTH status"); !strings.Contains(s, "rules: passed") || !strings.Contains(s, "acceptance: failed") {
			t.Fatal(s)
		}
	})
}

func TestSDD71CancelRecordsNothing(t *testing.T) {
	e := newEnv(t)
	e.partialProject("draft")
	e.run("spec-validate AUTH acceptance", "VERDICT: pass")
	e.adapter.gate = make(chan struct{})
	e.adapter.err = context.Canceled // a real adapter returns the context error on cancel
	e.adapter.replies = append(e.adapter.replies, "VERDICT: pass")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		e.svc.Run(ctx, "spec-validate AUTH rules", e.out)
		close(done)
	}()
	for e.adapter.calls() < 2 {
		time.Sleep(time.Millisecond)
	}
	cancel()
	close(e.adapter.gate)
	<-done
	e.adapter.gate, e.adapter.err = nil, nil
	t.Run("SDD-71 a cancelled run records nothing (EXEC-3)", func(t *testing.T) {
		s := e.status("spec-validate AUTH status")
		if !strings.Contains(s, "acceptance: passed") || !strings.Contains(s, "rules: not run") {
			t.Fatal(s)
		}
		if !strings.Contains(string(e.hist.data), `"interrupted"`) {
			t.Fatalf("run was not interrupted: %s", e.hist.data)
		}
	})
}

func TestSDD72EditKeepsStatusOnly(t *testing.T) {
	e := newEnv(t)
	e.partialProject("draft")
	e.vars["EDITOR"] = "fake-editor"
	e.run("spec-validate AUTH rules", "VERDICT: pass")
	e.run("spec-validate AUTH acceptance", "VERDICT: pass")
	if r, _ := e.run("spec-validate AUTH consistency", "VERDICT: pass"); !r.Waiting {
		t.Fatal("no proposal")
	}
	t.Run("SDD-72 edit on the all-passed proposal still proposes ready only", func(t *testing.T) {
		e.editor.result = block("specs/features/auth.md", e.read("specs/features/auth.md")+"- edited\n")
		r, err := e.answer("edit")
		if err != nil || !r.Waiting {
			t.Fatalf("err=%v r=%v", err, r.Lines)
		}
		if _, err := e.answer("yes"); err != nil {
			t.Fatal(err)
		}
		feat := e.read("specs/features/auth.md")
		if !strings.Contains(feat, "status: ready") || strings.Contains(feat, "- edited") ||
			!strings.Contains(e.read("specs/index.md"), "| ready |") {
			t.Fatal(feat)
		}
	})
}
