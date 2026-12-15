package sdd

import (
	"strings"
	"testing"
)

const vagueProblem = "=== PROBLEMS ===\n1. AUTH-1 is vague\n=== END PROBLEMS ===\n"

const authRules = "- AUTH-1 a\n- AUTH-2 b\n- AUTH-3 (withdrawn) gone\n"

func (e *env) validateProject() string {
	e.t.Helper()
	e.withdrawnProject("draft", "src/auth", authRules)
	return e.read("specs/features/auth.md")
}

func fixedSpec(rules string) string {
	return block("specs/features/auth.md", authSpec("draft", "src/auth", rules))
}

func TestSDD144CorrectedSpecKeepsRules(t *testing.T) { // AC120
	cases := []struct {
		name, rules, reject string
	}{
		{"(a) drops AUTH-2", "- AUTH-1 a\n- AUTH-3 (withdrawn) gone\n", "AUTH-2"},
		{"(b) AUTH-2 moved out of ## Rules", "- AUTH-1 a\n- AUTH-3 (withdrawn) gone\n\n## Acceptance criteria\n\n- AUTH-2 b\n", "AUTH-2"},
		{"(c) reactivates AUTH-3", "- AUTH-1 a\n- AUTH-2 b\n- AUTH-3 back\n", "AUTH-3"},
		{"(d) reword, withdraw, add", "- AUTH-1 reworded\n- AUTH-2 (withdrawn) not needed\n- AUTH-3 (withdrawn) gone\n- AUTH-4 new\n", ""},
	}
	for _, c := range cases {
		t.Run("SDD-144 "+c.name, func(t *testing.T) {
			e := newEnv(t)
			before := e.validateProject()
			idx := e.read("specs/index.md")
			r, err := e.run("spec-validate AUTH", vagueProblem+fixedSpec(c.rules)+"VERDICT: fail\n")
			if c.reject != "" {
				if err == nil || !strings.Contains(err.Error(), c.reject) || r.Waiting {
					t.Fatalf("err=%v waiting=%v", err, r.Waiting)
				}
				if !strings.Contains(err.Error(), "nothing was written") || !strings.Contains(joined(r), "1. AUTH-1 is vague") || r.Next != "next: /sdd spec AUTH <change>" {
					t.Fatalf("SDD-116: %q %q next=%q", err, joined(r), r.Next)
				}
				if e.read("specs/features/auth.md") != before || e.read("specs/index.md") != idx {
					t.Fatal("nothing may be written")
				}
				return
			}
			if err != nil || !r.Waiting {
				t.Fatalf("err=%v", err)
			}
			e.answer("yes")
			if !strings.Contains(e.read("specs/features/auth.md"), "status: draft") || !strings.Contains(e.read("specs/features/auth.md"), "AUTH-4 new") {
				t.Fatal("the corrected spec must be written and stay draft")
			}
		})
	}
	t.Run("SDD-144 (b) no ## Rules section", func(t *testing.T) {
		e := newEnv(t)
		e.validateProject()
		_, err := e.run("spec-validate AUTH", vagueProblem+block("specs/features/auth.md", "---\nid: AUTH\nstatus: draft\nversion: V1\ndepends_on: []\nmodules: [src/auth]\n---\n# AUTH\n")+"VERDICT: fail\n")
		if err == nil || !strings.Contains(err.Error(), "AUTH-1") {
			t.Fatalf("err=%v", err)
		}
	})
	t.Run("SDD-144 (e) edit that removes AUTH-2 is refused", func(t *testing.T) {
		e := newEnv(t)
		before := e.validateProject()
		r, err := e.run("spec-validate AUTH", vagueProblem+fixedSpec("- AUTH-1 a2\n- AUTH-2 b\n- AUTH-3 (withdrawn) gone\n")+"VERDICT: fail\n")
		if err != nil || !r.Waiting {
			t.Fatalf("err=%v", err)
		}
		e.vars["EDITOR"] = "ed"
		e.editor.result = fixedSpec("- AUTH-1 a2\n- AUTH-3 (withdrawn) gone\n")
		if _, err := e.answer("edit"); err == nil || !strings.Contains(err.Error(), "AUTH-2") {
			t.Fatalf("err=%v", err)
		}
		if e.read("specs/features/auth.md") != before {
			t.Fatal("nothing may be written")
		}
	})
	t.Run("SDD-144 (f) pass ignores the file block", func(t *testing.T) {
		e := newEnv(t)
		e.validateProject()
		r, err := e.run("spec-validate AUTH", fixedSpec("- AUTH-1 a\n- AUTH-3 (withdrawn) gone\n")+"VERDICT: pass\n")
		if err != nil || !r.Waiting {
			t.Fatalf("err=%v", err)
		}
		e.answer("yes")
		got := e.read("specs/features/auth.md")
		if !strings.Contains(got, "status: ready") || !strings.Contains(got, "AUTH-2") {
			t.Fatalf("only the status may change:\n%s", got)
		}
	})
}

func TestSDD144BothKindsNamedAndRedo(t *testing.T) { // AC120
	t.Run("SDD-144 both kinds named, redo checked again", func(t *testing.T) {
		e := newEnv(t)
		before := e.validateProject()
		_, err := e.run("spec-validate AUTH", vagueProblem+fixedSpec("- AUTH-1 a\n- AUTH-3 back\n")+"VERDICT: fail\n")
		if err == nil || !strings.Contains(err.Error(), "AUTH-2") || !strings.Contains(err.Error(), "AUTH-3") {
			t.Fatalf("SDD-144 both ids must be named: %v", err)
		}
		r, err := e.run("spec-validate AUTH", vagueProblem+fixedSpec("- AUTH-1 z\n- AUTH-2 b\n- AUTH-3 (withdrawn) gone\n")+"VERDICT: fail\n")
		if err != nil || !r.Waiting {
			t.Fatalf("err=%v", err)
		}
		r, err = e.answer("redo drop it", vagueProblem+fixedSpec("- AUTH-1 z\n- AUTH-3 (withdrawn) gone\n")+"VERDICT: fail\n")
		if err == nil || !strings.Contains(err.Error(), "AUTH-2") || r.Waiting {
			t.Fatalf("SDD-144 redo must be checked again: %v", err)
		}
		if e.read("specs/features/auth.md") != before {
			t.Fatal("nothing may be written")
		}
	})
}

func TestSDD145CorrectedSpecInstruction(t *testing.T) { // AC120 (g)
	t.Run("SDD-145 whole prompt carries the text, parts and others do not", func(t *testing.T) {
		for _, phrase := range []string{"never delete, renumber or reuse a rule id", "(withdrawn) <reason>", "Never reactivate a withdrawn id", "after the highest existing rule id, withdrawn ones included"} {
			if !strings.Contains(correctedSpecRules, phrase) {
				t.Errorf("SDD-145 (AC120 g) the text lacks %q", phrase)
			}
		}
		for args, want := range map[string]bool{"spec-validate AUTH": true, "spec-validate AUTH rules": false, "spec-validate AUTH acceptance": false,
			"spec-validate AUTH consistency": false, "implement AUTH": false, "spec-review AUTH": false} {
			status := "draft"
			if args == "implement AUTH" || args == "spec-review AUTH" {
				status = "ready"
			}
			if got := strings.Contains(instructionFor(t, args, status, "src/auth", authRules), correctedSpecRules); got != want {
				t.Errorf("SDD-145 %s: carries the text = %v, want %v", args, got, want)
			}
		}
	})
}
