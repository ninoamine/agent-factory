package sdd

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/ninoamine/agent-factory/internal/app/execution"
	"github.com/ninoamine/agent-factory/internal/app/history"
)

func outlineAnswer(n int) string {
	s := "=== OUTLINE ===\nid: PIPE\nname: pipeline\ntitle: Pipeline\ngoal: run it\nversion: V1\ndepends_on: [AUTH]\nmodules: [src/pipe]\nrules:\n"
	for i := 1; i <= n; i++ {
		s += fmt.Sprintf("- PIPE-%d title\n", i)
	}
	return s + "out of scope:\n- deploys\nopen questions:\n- none\n=== END OUTLINE ===\n"
}

func groupAnswer(kind, format string, from, to int) string {
	s := "=== " + kind + " ===\n"
	for i := from; i <= to; i++ {
		s += fmt.Sprintf(format, i)
	}
	return s + "=== END " + kind + " ===\n"
}

const ruleLine, critLine = "- PIPE-%d MUST work\n", "- PIPE-%d: in gives out\n"

// sevenRules are the five answers of a staged run with 7 rules.
func sevenRules() []string {
	return []string{outlineAnswer(7), groupAnswer("RULES", ruleLine, 1, 5), groupAnswer("RULES", ruleLine, 6, 7),
		groupAnswer("CRITERIA", critLine, 1, 5), groupAnswer("CRITERIA", critLine, 6, 7)}
}

func steps(e *env, list ...step) *scripted {
	a := &scripted{steps: list}
	e.svc.Runner = execution.Service{Providers: resolver{a}, History: &history.Service{Store: e.hist}}
	return a
}

func ok(texts ...string) []step {
	var out []step
	for _, t := range texts {
		out = append(out, step{text: t})
	}
	return out
}

func stagedProject(t *testing.T) *env {
	e := newEnv(t)
	e.project("draft")
	return e
}

func text(r Reply, e *env) string { return joined(r) + "\n" + e.out.String() }

func TestSDD168_178_SpecStaged(t *testing.T) {
	t.Run("SDD-168 SDD-169 SDD-170 SDD-177 SDD-178 writes one spec (AC153 AC158)", func(t *testing.T) {
		e := stagedProject(t)
		steps(e, ok(sevenRules()...)...)
		r, err := e.run("spec-staged a secret pipeline")
		if err != nil || !r.Waiting || e.has("specs/features/pipeline.md") || strings.Contains(r.Prompt, "redo") {
			t.Fatalf("%v %s", err, text(r, e))
		}
		if h := string(e.hist.data); strings.Count(h, "\n") != 5 || strings.Count(h, `"sdd":"spec-staged"`) != 5 || strings.Contains(h, "secret") {
			t.Fatalf("history: %q", h)
		}
		for _, want := range []string{"outline", "rules 2/2", "criteria 2/2"} { // SDD-176
			if !strings.Contains(e.out.String(), want) {
				t.Errorf("SDD-176: missing step %q", want)
			}
		}
		if r, _ := e.answer("redo"); !r.Waiting || !strings.Contains(joined(r), "redo is not available") {
			t.Fatalf("%+v", r)
		}
		r, err = e.answer("yes")
		if err != nil || r.Next != "next: /sdd spec-validate PIPE auto" {
			t.Fatalf("%v %+v", err, r)
		}
		f := e.read("specs/features/pipeline.md")
		for _, want := range []string{"status: draft", "- PIPE-7 MUST work", "- AC7 (PIPE-7): in gives out", "## Out of scope\n\n- deploys", "## Open questions\n\nNone."} {
			if !strings.Contains(f, want) {
				t.Errorf("missing %q in %s", want, f)
			}
		}
		if !strings.Contains(e.read("specs/index.md"), "| PIPE | features/pipeline.md | draft | V1 | AUTH | src/pipe |") || e.svc.draft != nil {
			t.Fatal(e.read("specs/index.md"))
		}
	})
	t.Run("SDD-173 SDD-174 a failed step is resumed, never retried (AC154)", func(t *testing.T) {
		e := stagedProject(t)
		all := sevenRules()
		a := steps(e, step{text: all[0]}, step{text: all[1]}, step{err: errBroken})
		r, _ := e.run("spec-staged x")
		if len(a.steps) != 0 || r.Waiting || r.Next != "next: /sdd spec-staged x" || !strings.Contains(joined(r), "rules 2/2") {
			t.Fatalf("%s", text(r, e))
		}
		a = steps(e, ok(all[2:]...)...)
		r, _ = e.run("spec-staged x")
		if !r.Waiting || len(a.steps) != 0 || !strings.Contains(e.out.String(), "resuming: 2 of 5 steps kept") {
			t.Fatalf("%s", text(r, e))
		}
	})
	t.Run("SDD-171 SDD-172 bad answers fail the step (AC155)", func(t *testing.T) {
		for name, answers := range map[string][]string{
			"missing":    {outlineAnswer(2), groupAnswer("RULES", ruleLine, 1, 1)},
			"extra":      {outlineAnswer(2), groupAnswer("RULES", ruleLine, 1, 3)},
			"renumbered": {outlineAnswer(2), groupAnswer("RULES", ruleLine, 2, 3)},
			"criteria":   {outlineAnswer(2), groupAnswer("RULES", ruleLine, 1, 2), groupAnswer("CRITERIA", critLine, 1, 1)},
			"too many":   {outlineAnswer(31)},
			"no block":   {"nothing"},
		} {
			e := stagedProject(t)
			steps(e, ok(answers...)...)
			r, _ := e.run("spec-staged x")
			if r.Waiting || !strings.HasPrefix(r.Lines[0], "rejected: ") {
				t.Errorf("%s: %s", name, text(r, e))
			}
			kept := 0
			if e.svc.draft != nil {
				kept = e.svc.draft.done
			}
			if kept != len(answers)-1 {
				t.Errorf("%s: kept %d steps", name, kept)
			}
		}
	})
	t.Run("SDD-173 Ctrl+C keeps the accepted steps (AC156)", func(t *testing.T) {
		e := stagedProject(t)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		a := steps(e, ok(sevenRules()...)...)
		a.steps[1].during, a.steps[1].err = cancel, context.Canceled
		r, _ := e.svc.Run(ctx, "spec-staged x", e.out)
		if r.Waiting || e.has("specs/features/pipeline.md") || e.svc.draft == nil || e.svc.draft.done != 1 {
			t.Fatalf("%s", text(r, e))
		}
	})
	t.Run("SDD-174 SDD-175 changes start over; reset drops (AC157)", func(t *testing.T) {
		e := stagedProject(t)
		steps(e, step{text: outlineAnswer(2)}, step{err: errBroken})
		e.run("spec-staged x")
		steps(e, step{err: errBroken})
		e.run("spec-staged y")
		if !strings.Contains(e.out.String(), "starting over") || e.svc.draft != nil {
			t.Fatal(e.out.String())
		}
		steps(e, step{text: outlineAnswer(2)}, step{err: errBroken})
		e.run("spec-staged y")
		a := steps(e)
		r, _ := e.run("spec-staged reset")
		if e.svc.draft != nil || len(a.parts) != 0 || !strings.Contains(joined(r), "dropped") || ModelSubcommand("spec-staged reset") != "" {
			t.Fatalf("%+v", r)
		}
	})
	t.Run("SDD-168 an existing id is refused", func(t *testing.T) {
		e := stagedProject(t)
		a := steps(e)
		r, err := e.run("spec-staged AUTH more")
		if err == nil || r.Next != "next: /sdd spec AUTH <change>" || len(a.parts) != 0 {
			t.Fatalf("%v %+v", err, r)
		}
	})
}

func TestSDD171_LenientLines(t *testing.T) { // AC159
	for _, answer := range []string{
		"- **PIPE-1** MUST work", "- **PIPE-1:** MUST work", "- `PIPE-1`: MUST work", "- PIPE-1: MUST work",
		"* PIPE-1 MUST work", "- PIPE-1 MUST\n  work",
	} {
		d := &draft{rules: map[string]string{}, crit: map[string][]string{}}
		st := draftStep{kind: "rules", ids: []string{"PIPE-1"}}
		err := (&Service{}).accept(nil, d, st, "=== RULES ===\n"+answer+"\n=== END RULES ===")
		if err != nil || d.rules["PIPE-1"] != "MUST work" {
			t.Errorf("SDD-171 %q: %v %q", answer, err, d.rules["PIPE-1"])
		}
	}
	for _, answer := range []string{"- **PIPE-2** MUST work", "intro\n- PIPE-1 MUST work", "- PIPE-1 MUST work\nmore"} {
		d := &draft{rules: map[string]string{}, crit: map[string][]string{}}
		st := draftStep{kind: "rules", ids: []string{"PIPE-1"}}
		if (&Service{}).accept(nil, d, st, "=== RULES ===\n"+answer+"\n=== END RULES ===") == nil {
			t.Errorf("SDD-171 %q must fail", answer)
		}
	}
}

func TestSDD177_RowGoesInTheFeatureTable(t *testing.T) { // AC160
	e := stagedProject(t)
	e.write("specs/index.md", e.read("specs/index.md")+"\n## Notes\n\n| Term | Meaning |\n|---|---|\n| x | y |\n")
	steps(e, ok(sevenRules()...)...)
	e.run("spec-staged x")
	if _, err := e.answer("yes"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(e.read("specs/index.md"), "| src/auth |\n| PIPE |") {
		t.Fatal(e.read("specs/index.md"))
	}
}

func TestSDD123_StagedLastResult(t *testing.T) { // AC171
	e := newEnv(t)
	e.project("draft")
	e.run("plan first", features("A | a | none | none\n"))
	e.run("spec-staged build x", "bad outline answer")
	e.vars["EDITOR"] = "ed"
	e.run("last")
	if !strings.Contains(e.editor.got, "bad outline answer") {
		t.Fatalf("SDD-123: %q", e.editor.got)
	}
}
