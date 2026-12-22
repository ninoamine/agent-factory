package sdd

import (
	"strings"
	"testing"
)

func TestSDD141FullRuns(t *testing.T) { // AC112
	for _, id := range []string{"AUTH", "USER-AUTH", "auth"} {
		front := "---\nid: " + id + "\nstatus: draft\nversion: V1\ndepends_on: []\nmodules: [src/auth]\n---\n# A\n\n"
		old := "## Rules\n\n- " + id + "-1 a\n- " + id + "-2 b\n"
		cases := map[string]struct {
			text string
			ok   bool
		}{
			"drops rule 2":           {"## Rules\n\n- " + id + "-1 a\n", false},
			"moves it to acceptance": {"## Rules\n\n- " + id + "-1 a\n\n## Acceptance criteria\n\n- " + id + "-2 b\n", false},
			"renames the heading":    {"## Rule list\n\n- " + id + "-1 a\n- " + id + "-2 b\n", false},
			"keeps it withdrawn":     {"## Rules\n\n- " + id + "-1 a\n- " + id + "-2 (withdrawn) x\n", true},
			"star kept":              {"## Rules\n\n* " + id + "-1 a\n* " + id + "-2 b\n", true},
			"adds a rule":            {old + "- " + id + "-3 c\n", true},
		}
		for name, c := range cases {
			t.Run("SDD-141 "+id+" "+name, func(t *testing.T) {
				e := newEnv(t)
				e.project("draft")
				e.write("specs/features/auth.md", front+old)
				e.write("specs/index.md", strings.Replace(e.read("specs/index.md"), "| AUTH |", "| "+id+" |", 1))
				r, err := e.run("spec "+id+" change", block("specs/features/auth.md", front+c.text))
				if c.ok != (err == nil && r.Waiting) {
					t.Fatalf("accepted=%v err=%v", r.Waiting, err)
				}
				if !c.ok && (err == nil || !strings.Contains(err.Error(), id+"-2")) {
					t.Fatalf("the rejection must name the rule: %v", err)
				}
			})
		}
	}
	t.Run("SDD-141 star rules are protected, indented notes are not rules", func(t *testing.T) {
		if got := missingRuleIDs("## Rules\n\n- A-1 x\n* A-2 y\n  - A-9 note\n", "## Rules\n\n- A-1 x\n", "A"); len(got) != 1 || got[0] != "A-2" {
			t.Fatal(got)
		}
	})
}

func TestSDD136BlankLineCounts(t *testing.T) { // AC114
	a := "---\nid: A\nstatus: draft\n---\nx"
	if stripStatus(a) != stripStatus("---\nid: A\nstatus: ready\n---\nx") {
		t.Fatal("status counted")
	}
	if stripStatus("---\nid: A\n\n---\nx") == stripStatus("---\nid: A\n---\nx") {
		t.Fatal("a blank line at the end of the front matter was ignored")
	}
	if stripStatus("---\nid: A\n\nstatus: x\n---\nx") == stripStatus("---\nid: A\nstatus: x\n---\nx") {
		t.Fatal("a blank line before the status line was ignored")
	}
}

func TestSDD143FilesChangedSinceTheProposal(t *testing.T) { // AC115
	front := "---\nid: AUTH\nstatus: draft\nversion: V1\ndepends_on: []\nmodules: [src/auth]\n---\n# AUTH\n\n## Rules\n\n"
	newRule := func(e *env) string {
		return block("specs/features/auth.md", front+"- AUTH-1 a\n- AUTH-2 b\n- AUTH-3 c\n") + block("specs/index.md", e.read("specs/index.md"))
	}
	setup := func(t *testing.T) *env {
		e := newEnv(t)
		e.project("ready")
		e.write("specs/features/auth.md", front+"- AUTH-1 a\n- AUTH-2 b\n")
		return e
	}
	t.Run("SDD-143 an edited target file is refused and the proposal is out of date", func(t *testing.T) {
		e := setup(t)
		r, err := e.run("spec AUTH change", newRule(e))
		if err != nil || !r.Waiting {
			t.Fatalf("err=%v r=%v", err, r.Lines)
		}
		mine := e.read("specs/index.md") + "| NEW | features/new.md | draft | V1 | none | x |\n"
		e.write("specs/index.md", mine)
		before, calls := e.read("specs/features/auth.md"), e.adapter.calls()
		r, err = e.answer("yes")
		if err != nil || !r.Waiting || r.Next != "" || !strings.Contains(joined(r), "the files changed since the proposal was built: specs/index.md; nothing was written") {
			t.Fatalf("err=%v waiting=%v next=%q r=%v", err, r.Waiting, r.Next, r.Lines)
		}
		if got := e.svc.Answers(); strings.Join(got, ",") != "no,show,open" || e.svc.AnswerRunsModel("redo") {
			t.Fatalf("answers %v", got)
		}
		for _, a := range []string{"yes", "redo again", "edit"} { // none of them may run, write or lose the edit
			r, err = e.answer(a, newRule(e))
			if err != nil || !r.Waiting || !strings.Contains(joined(r), "the proposal is out of date: answer no, then run /sdd spec AUTH change again") {
				t.Fatalf("%s: err=%v r=%v", a, err, r.Lines)
			}
		}
		if r, _ = e.answer("show"); !r.Waiting || r.Diff == "" {
			t.Fatal("show must work")
		}
		if e.adapter.calls() != calls || e.read("specs/features/auth.md") != before || e.read("specs/index.md") != mine {
			t.Fatal("a model ran, something was written, or the edit was lost")
		}
		if r, err := e.answer("no"); err != nil || r.Waiting || e.svc.Active() != "" {
			t.Fatalf("no must end the run: %v", err)
		}
		r, err = e.run("spec AUTH change", block("specs/features/auth.md", front+"- AUTH-1 a\n- AUTH-2 b\n- AUTH-3 c\n")+block("specs/index.md", mine))
		if err != nil || !r.Waiting {
			t.Fatalf("err=%v", err)
		}
		if _, err := e.answer("yes"); err != nil || !strings.Contains(e.read("specs/features/auth.md"), "AUTH-3") || !strings.Contains(e.read("specs/index.md"), "| NEW |") {
			t.Fatalf("err=%v", err)
		}
	})
	for _, first := range []string{"redo shorter", "edit"} {
		t.Run("SDD-143 "+first+" first is refused, not obeyed", func(t *testing.T) {
			e := setup(t)
			e.run("spec AUTH change", newRule(e))
			mine := front + "- AUTH-1 MY EDIT\n"
			e.write("specs/features/auth.md", mine)
			e.svc.Getenv = func(string) string { return "ed" }
			calls := e.adapter.calls()
			r, err := e.answer(first, newRule(e))
			if err != nil || !r.Waiting || !strings.Contains(joined(r), "the files changed since the proposal was built: specs/features/auth.md") {
				t.Fatalf("err=%v r=%v", err, r.Lines)
			}
			if e.adapter.calls() != calls || e.read("specs/features/auth.md") != mine {
				t.Fatal("a model ran or the edit was lost")
			}
			if _, err := e.answer("yes"); err != nil || e.read("specs/features/auth.md") != mine {
				t.Fatalf("yes overwrote the edit: %v", err)
			}
		})
	}
	t.Run("SDD-143 a file edited while the model runs gives an out-of-date proposal at once", func(t *testing.T) {
		e := setup(t)
		mine := front + "- AUTH-1 MY EDIT\n"
		e.adapter.during = func() { e.write("specs/features/auth.md", mine) }
		r, err := e.run("spec AUTH change", newRule(e))
		e.adapter.during = nil
		if err != nil || !r.Waiting || !strings.Contains(joined(r), "the files changed since the proposal was built: specs/features/auth.md") {
			t.Fatalf("err=%v r=%v", err, r.Lines)
		}
		if got := strings.Join(e.svc.Answers(), ","); got != "no,show,open" || !strings.Contains(r.Prompt, "no | show | open") {
			t.Fatalf("answers %q prompt %q", got, r.Prompt)
		}
		if _, err := e.answer("yes"); err != nil || e.read("specs/features/auth.md") != mine {
			t.Fatalf("yes overwrote the edit: %v", err)
		}
	})
	t.Run("SDD-143 no ends the run after a refusal", func(t *testing.T) {
		e := setup(t)
		e.run("spec AUTH change", newRule(e))
		e.write("specs/index.md", e.read("specs/index.md")+"\n")
		e.answer("yes")
		if r, err := e.answer("no"); err != nil || r.Waiting || e.svc.Active() != "" {
			t.Fatalf("err=%v", err)
		}
	})
	t.Run("SDD-143 a target file created meanwhile is refused", func(t *testing.T) {
		e := newEnv(t)
		e.project("ready")
		nf := block("specs/features/n.md", featureText("N", "draft", "src/n")) + block("specs/index.md", e.read("specs/index.md")+"| N | features/n.md | draft | V1 | none | src/n |\n")
		r, err := e.run("spec add n", nf)
		if err != nil || !r.Waiting {
			t.Fatalf("err=%v r=%v", err, r.Lines)
		}
		e.write("specs/features/n.md", "mine\n")
		if r, err := e.answer("yes"); err != nil || !r.Waiting || !strings.Contains(joined(r), "specs/features/n.md") || e.read("specs/features/n.md") != "mine\n" {
			t.Fatalf("err=%v r=%v", err, r.Lines)
		}
	})
}

func TestSDD67BulletAndIndentedRules(t *testing.T) { // AC116
	const rules = "## Rules\n\n- A-1 one\n* A-2 two\n  - A-9 a nested note\n"
	front := "---\nid: A\nstatus: ready\nversion: V1\ndepends_on: []\nmodules: [src/a]\n---\n# A\n\n"
	setup := func(t *testing.T, body string) *env {
		e := newEnv(t)
		e.project("ready")
		e.write("specs/features/auth.md", front+body)
		e.write("specs/index.md", strings.Replace(e.read("specs/index.md"), "| AUTH |", "| A |", 1))
		return e
	}
	t.Run("SDD-67 SDD-93 every form is a rule id", func(t *testing.T) {
		if a, w := splitRules(front+rules+"* A-4 (withdrawn) x\n", "A"); strings.Join(a, ",") != "A-1,A-2" || strings.Join(w, ",") != "A-4" {
			t.Fatal(a, w)
		}
		e := setup(t, rules)
		if s := e.status("spec-review A status"); strings.Count(s, ": not run") != 2 {
			t.Fatal(s)
		}
		if _, err := e.run("spec-review A A-2", "VERDICT: pass"); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("SDD-93 SDD-95 a - rule may become a * rule; a withdrawn * rule stays withdrawn", func(t *testing.T) {
		e := setup(t, rules)
		if r, err := e.run("spec A change", block("specs/features/auth.md", front+strings.Replace(rules, "- A-1", "* A-1", 1))); err != nil || !r.Waiting {
			t.Fatalf("err=%v", err)
		}
		e.answer("no")
		if r, err := e.run("spec A change", block("specs/features/auth.md", front+"## Rules\n\n- A-1 one\n* A-2 two\n")); err != nil || !r.Waiting {
			t.Fatalf("dropping a nested note must be accepted: %v", err)
		}
		e = setup(t, "## Rules\n\n- A-1 one\n* A-2 (withdrawn) x\n  - A-2 an indented mention\n")
		if _, err := e.run("spec A change", block("specs/features/auth.md", front+"## Rules\n\n- A-1 one\n* A-2 two\n")); err == nil || !strings.Contains(err.Error(), "A-2") {
			t.Fatalf("a reactivated rule must be rejected: %v", err)
		}
	})
}

func TestSDD114RejectedAnswerNextLines(t *testing.T) { // AC117
	const bad = "=== DECISIONS ===\nx\n=== END DECISIONS ===\n"
	for _, c := range []struct{ sub, status, verdict, next string }{
		{"spec-validate", "draft", "pass", "next: /sdd spec-validate AUTH"},
		{"spec-validate", "draft", "fail", "next: /sdd spec AUTH <change>"},
		{"spec-review", "ready", "pass", "next: /sdd spec-review AUTH"},
		{"spec-review", "ready", "fail", "next: /sdd spec AUTH <change>"},
	} {
		t.Run("SDD-114 "+c.sub+" "+c.verdict+" rejected", func(t *testing.T) {
			e := newEnv(t)
			e.partialProject(c.status)
			r, err := e.run(c.sub+" AUTH", bad+"VERDICT: "+c.verdict+"\n")
			if err == nil || r.Next != c.next {
				t.Fatalf("err=%v next=%q", err, r.Next)
			}
		})
	}
}

func TestSDD139StatusFallsToDraft(t *testing.T) { // AC118
	e := newEnv(t)
	e.partialProject("ready")
	e.run("spec-review AUTH AUTH-1", "VERDICT: pass")
	e.adapter.during = func() {
		e.write("specs/features/auth.md", strings.Replace(e.read("specs/features/auth.md"), "status: ready", "status: draft", 1))
	}
	r, err := e.run("spec-review AUTH AUTH-2", "VERDICT: pass")
	e.adapter.during = nil
	if err != nil || r.Waiting || !strings.Contains(joined(r), "status stays draft") {
		t.Fatalf("err=%v r=%v", err, r.Lines)
	}
}

func TestSDD136TwoStatusLines(t *testing.T) { // AC119
	a := "---\nid: A\nstatus: x\nmodules: [m]\nstatus: y\n---\nb"
	for _, b := range []string{"---\nid: A\nstatus: z\nmodules: [m]\nstatus: y\n---\nb", "---\nid: A\nstatus: x\nmodules: [m]\nstatus: z\n---\nb", "---\nid: A\nmodules: [m]\n---\nb"} {
		if stripStatus(a) != stripStatus(b) {
			t.Fatalf("%q counted", b)
		}
	}
}

func TestSDD61_BarePatch(t *testing.T) { // AC170
	patches := []string{
		"@@ -1,2 +1,2 @@\n-a\n+b", "\n@@ -1 +1 @@ func x()", "  @@ -1 +1 @@\n-a", "@@\n-a\n+b",
		"*** Begin Patch", "--- a/x.go\n+++ b/x.go\n-a\n+b", "```diff\n@@ -1 +1 @@\n-a\n```",
		"```patch\ndiff --git a/x b/x\n```",
	}
	for _, body := range patches {
		e := implEnv(t)
		before := e.read("src/auth/a.go")
		r, err := e.run("implement AUTH", block("src/auth/a.go", body+"\n"))
		if !strings.Contains(errText(err), "diff") || r.Report != nil || e.read("src/auth/a.go") != before {
			t.Errorf("SDD-61 %q: %v %+v", body, err, r)
		}
	}
	for _, body := range []string{"Example:\n@@ -1 +1 @@", "---\nid: A\n---", "```diff\nsome text\n```", "@@count = 0"} {
		if _, _, err := parseProposal(block("a.md", body+"\n")); err != nil {
			t.Errorf("SDD-61 %q: %v", body, err)
		}
	}
}

func TestSDD83_RejectedPassHeader(t *testing.T) {
	bad := "=== DECISIONS ===\nx\n=== END DECISIONS ===\nVERDICT: pass\n"
	for _, args := range []string{"spec-validate AUTH", "spec-review AUTH", "review"} {
		t.Run("SDD-83 "+args+" (AC189)", func(t *testing.T) {
			e := newEnv(t)
			e.project("ready")
			e.git.diff = "diff --git a/src/auth/login.go b/src/auth/login.go\n+x\n"
			r, _ := e.run(args, bad)
			if len(r.Summary) == 0 || !strings.Contains(r.Summary[0], ": REJECTED ") || r.Pass || r.Waiting {
				t.Fatalf("%+v\n%s", r, e.out.String())
			}
		})
	}
}
