package sdd

import (
	"strings"
	"testing"
)

// validateAll passes the three spec-validate parts; the last one waits for approval.
func (e *env) validateAll() Reply {
	e.t.Helper()
	e.run("spec-validate AUTH rules", "VERDICT: pass")
	e.run("spec-validate AUTH acceptance", "VERDICT: pass")
	r, err := e.run("spec-validate AUTH consistency", "VERDICT: pass")
	if err != nil || !r.Waiting {
		e.t.Fatalf("err=%v r=%v", err, r.Lines)
	}
	return r
}

// reviewAll passes both AUTH rules; the last run waits for approval.
func (e *env) reviewAll() {
	e.t.Helper()
	e.run("spec-review AUTH AUTH-1", "VERDICT: pass")
	r, err := e.run("spec-review AUTH AUTH-2", "VERDICT: pass")
	if err != nil || !r.Waiting {
		e.t.Fatalf("err=%v r=%v", err, r.Lines)
	}
}

func TestSDD136FingerprintIgnoresStatusLine(t *testing.T) {
	front := "---\nid: AUTH\nstatus: draft\nmodules: [a]\n---\n# AUTH\n- AUTH-1 x\n"
	t.Run("SDD-136 only the front matter status line is ignored", func(t *testing.T) {
		same := strings.Replace(front, "status: draft", "status: implemented", 1)
		if stripStatus(front) != stripStatus(same) || stripStatus(front) != stripStatus(strings.Replace(front, "status: draft\n", "", 1)) {
			t.Fatal("status line counted")
		}
		for _, other := range []string{
			strings.Replace(front, "modules: [a]", "modules: [b]", 1),
			strings.Replace(front, "- AUTH-1 x", "- AUTH-1 y", 1),
			front + "status: ready\n",
		} {
			if stripStatus(front) == stripStatus(other) {
				t.Fatalf("change ignored: %q", other)
			}
		}
		if stripStatus("no front matter\nstatus: x\n") != "no front matter\nstatus: x\n" {
			t.Fatal("a file with no front matter must be hashed whole")
		}
	})
	t.Run("SDD-136 SDD-78 a status-only change during the run is not a change (AC104)", func(t *testing.T) {
		e := newEnv(t)
		e.partialProject("draft")
		e.run("spec-validate AUTH rules", "VERDICT: pass")
		e.run("spec-validate AUTH acceptance", "VERDICT: pass")
		e.adapter.during = func() {
			e.write("specs/features/auth.md", strings.Replace(e.read("specs/features/auth.md"), "status: draft", "status: ready", 1))
		}
		r, err := e.run("spec-validate AUTH consistency", "VERDICT: pass")
		e.adapter.during = nil
		if err != nil || r.Waiting || strings.Contains(joined(r), "files changed") || !strings.Contains(joined(r), "status stays ready") {
			t.Fatalf("err=%v r=%v", err, r.Lines)
		}
		if s := e.status("spec-validate AUTH status"); !strings.Contains(s, "consistency: passed") {
			t.Fatal(s)
		}
	})
}

func TestSDD139StatusAtCompletion(t *testing.T) {
	t.Run("SDD-139 a downgrade during the run is not proposed (AC108)", func(t *testing.T) {
		e := newEnv(t)
		e.partialProject("draft")
		e.run("spec-validate AUTH rules", "VERDICT: pass")
		e.run("spec-validate AUTH acceptance", "VERDICT: pass")
		e.adapter.during = func() {
			e.write("specs/features/auth.md", strings.Replace(e.read("specs/features/auth.md"), "status: draft", "status: implemented", 1))
		}
		r, err := e.run("spec-validate AUTH consistency", "VERDICT: pass")
		e.adapter.during = nil
		if err != nil || r.Waiting || !strings.Contains(joined(r), "status stays implemented") || !strings.Contains(e.read("specs/features/auth.md"), "status: implemented") {
			t.Fatalf("err=%v r=%v", err, r.Lines)
		}
	})
	t.Run("SDD-139 a missing status line proposes nothing and shows (none) (AC109)", func(t *testing.T) {
		e := newEnv(t)
		e.partialProject("draft")
		e.write("specs/features/auth.md", strings.Replace(e.read("specs/features/auth.md"), "status: draft\n", "", 1))
		e.run("spec-validate AUTH rules", "VERDICT: pass")
		e.run("spec-validate AUTH acceptance", "VERDICT: pass")
		r, err := e.run("spec-validate AUTH consistency", "VERDICT: pass")
		if err != nil || r.Waiting || !strings.Contains(joined(r), "status stays (none)") {
			t.Fatalf("err=%v r=%v", err, r.Lines)
		}
	})
}

func TestSDD136LineEndingsAndSelfSource(t *testing.T) {
	t.Run("SDD-136 CRLF: removing the last status line keeps other lines (AC110)", func(t *testing.T) {
		a := "---\r\nid: A\r\nstatus: draft\r\n---\r\nx"
		if stripStatus(a) != stripStatus("---\r\nid: A\r\n---\r\nx") || stripStatus(a) != stripStatus(strings.Replace(a, "draft", "ready", 1)) {
			t.Fatal("status line counted")
		}
		last := "---\r\nid: A\r\nmodules: [a]\r\nstatus: draft\r\n---\r\nx"
		if stripStatus(last) != stripStatus("---\r\nid: A\r\nmodules: [a]\r\n---\r\nx") || stripStatus(last) == stripStatus(strings.ReplaceAll(last, "\r\n", "\n")) {
			t.Fatal("line endings or last status line mishandled")
		}
		b, _ := setFeatureStatus(last, "ready")
		if stripStatus(last) != stripStatus(b) {
			t.Fatal("the tool's own write changed the fingerprint")
		}
	})
	t.Run("SDD-136 the feature file under its own modules is counted once (AC111)", func(t *testing.T) {
		e := newEnv(t)
		e.partialProject("ready")
		e.write("specs/features/auth.md", strings.Replace(e.read("specs/features/auth.md"), "modules: [src/auth]", "modules: [src/auth, specs/features]", 1))
		e.reviewAll()
		e.answer("yes")
		if s := e.status("spec-review AUTH status"); strings.Count(s, "passed") != 2 || !strings.Contains(s, "(status is now implemented)") {
			t.Fatal(s)
		}
		e.write("specs/features/auth.md", e.read("specs/features/auth.md")+"- more\n")
		if s := e.status("spec-review AUTH status"); strings.Count(s, "not run") != 2 {
			t.Fatal(s)
		}
	})
}

func TestSDD141RuleIDsOfTheFeature(t *testing.T) {
	two := func(id string) string {
		return "## Rules\n\n- " + id + "-1 a\n- " + id + "-2 b\n\n## Acceptance criteria\n\n- ok\n"
	}
	for _, id := range []string{"AUTH", "USER-AUTH", "auth"} {
		t.Run("SDD-141 a dropped rule of "+id+" is missing (AC112)", func(t *testing.T) {
			if got := missingRuleIDs(two(id), "## Rules\n\n- "+id+"-1 a\n", id); len(got) != 1 || got[0] != id+"-2" {
				t.Fatal(got)
			}
		})
	}
	t.Run("SDD-141 a rule moved out of ## Rules is missing (AC112)", func(t *testing.T) {
		moved := "## Rules\n\n- AUTH-1 a\n\n## Acceptance criteria\n\n- AUTH-2 b\n"
		if got := missingRuleIDs(two("AUTH"), moved, "AUTH"); len(got) != 1 || got[0] != "AUTH-2" {
			t.Fatal(got)
		}
	})
	t.Run("SDD-141 with no ## Rules section list items anywhere count", func(t *testing.T) {
		if got := missingRuleIDs("# A\n\n- A-1 x\n- A-2 y\n", "# A\n\n- A-1 x\n", "A"); len(got) != 1 || got[0] != "A-2" {
			t.Fatal(got)
		}
	})
	t.Run("SDD-141 an added ## Rules section does not hide the other rules", func(t *testing.T) {
		old := "# A\n\n## Behaviour\n\n- A-1 x\n"
		if got := missingRuleIDs(old, old+"\n## Rules\n\n- A-2 y\n", "A"); len(got) != 0 {
			t.Fatal(got)
		}
		if got := missingRuleIDs(old, "# A\n\n## Rules\n\n- A-2 y\n", "A"); len(got) != 1 || got[0] != "A-1" {
			t.Fatal(got)
		}
	})
}

func TestSDD137_138ResultsSurviveStatusWrite(t *testing.T) {
	t.Run("SDD-137 SDD-138 spec-review results and note after yes (AC96)", func(t *testing.T) {
		e := newEnv(t)
		e.partialProject("ready")
		e.reviewAll()
		if _, err := e.answer("yes"); err != nil {
			t.Fatal(err)
		}
		before := len(e.hist.data)
		s := e.status("spec-review AUTH status")
		if !strings.Contains(s, "AUTH-1: passed") || !strings.Contains(s, "AUTH-2: passed") || !strings.Contains(s, "(status is now implemented)") || len(e.hist.data) != before {
			t.Fatal(s)
		}
		t.Run("SDD-71 a module file change clears them (AC102)", func(t *testing.T) {
			e.write("src/auth/login.go", "package auth\n\nfunc Z() {}\n")
			s := e.status("spec-review AUTH status")
			if strings.Count(s, "not run") != 2 || strings.Contains(s, "status is now") {
				t.Fatal(s)
			}
		})
	})
	t.Run("SDD-137 SDD-138 spec-validate yes, edits, no (AC97, AC99..AC101)", func(t *testing.T) {
		edits := map[string]func(string) string{
			"a rule line (AC99)":       func(s string) string { return strings.Replace(s, "AUTH-1 first rule", "AUTH-1 changed", 1) },
			"modules (AC100)":          func(s string) string { return strings.Replace(s, "modules: [src/auth]", "modules: [src]", 1) },
			"body status line (AC101)": func(s string) string { return s + "\nstatus: draft\n" },
		}
		for name, edit := range edits {
			e := newEnv(t)
			e.partialProject("draft")
			e.validateAll()
			if _, err := e.answer("yes"); err != nil {
				t.Fatal(err)
			}
			s := e.status("spec-validate AUTH status")
			if strings.Count(s, "passed") != 3 || !strings.Contains(s, "(status is now ready)") {
				t.Fatal(s)
			}
			e.write("specs/features/auth.md", edit(e.read("specs/features/auth.md")))
			if s := e.status("spec-validate AUTH status"); strings.Count(s, "not run") != 3 || strings.Contains(s, "status is now") {
				t.Fatalf("%s: %s", name, s)
			}
		}
	})
	t.Run("SDD-138 answer no keeps results, no note (AC98)", func(t *testing.T) {
		e := newEnv(t)
		e.partialProject("draft")
		e.validateAll()
		e.answer("no")
		if s := e.status("spec-validate AUTH status"); strings.Count(s, "passed") != 3 || strings.Contains(s, "status is now") {
			t.Fatal(s)
		}
	})
	t.Run("SDD-74 SDD-137 a whole run ignores and keeps the results (AC103)", func(t *testing.T) {
		e := newEnv(t)
		e.partialProject("draft")
		e.validateAll()
		e.answer("yes")
		before := e.adapter.calls()
		e.run("spec-validate AUTH", "VERDICT: fail")
		if e.adapter.calls() != before+1 {
			t.Fatal("whole run did not call the provider")
		}
		if s := e.status("spec-validate AUTH status"); strings.Count(s, "passed") != 3 {
			t.Fatal(s)
		}
		r := newEnv(t)
		r.partialProject("ready")
		r.reviewAll()
		r.answer("yes")
		before = r.adapter.calls()
		r.run("spec-review AUTH", "VERDICT: fail")
		if r.adapter.calls() != before+1 {
			t.Fatal("whole spec-review did not call the provider")
		}
		if s := r.status("spec-review AUTH status"); strings.Count(s, "passed") != 2 {
			t.Fatal(s)
		}
	})
}

func TestSDD139_140ForwardMovesOnly(t *testing.T) {
	check := func(t *testing.T, r Reply, err error, stays, next string) {
		t.Helper()
		if err != nil || r.Waiting || !strings.Contains(joined(r), "passed on the current files; status stays "+stays) || r.Next != next {
			t.Fatalf("err=%v r=%v next=%q", err, r.Lines, r.Next)
		}
	}
	t.Run("SDD-139 SDD-140 spec-validate on ready (AC105)", func(t *testing.T) {
		e := newEnv(t)
		e.partialProject("draft")
		e.validateAll()
		e.answer("yes")
		r, err := e.run("spec-validate AUTH rules", "VERDICT: pass")
		check(t, r, err, "ready", "next: /sdd implement AUTH")
		if !strings.Contains(joined(r), "all parts passed") {
			t.Fatal(joined(r))
		}
	})
	t.Run("SDD-139 SDD-140 spec-validate on implemented never proposes ready (AC106)", func(t *testing.T) {
		e := newEnv(t)
		e.partialProject("ready")
		e.reviewAll()
		e.answer("yes")
		e.run("spec-validate AUTH rules", "VERDICT: pass")
		e.run("spec-validate AUTH acceptance", "VERDICT: pass")
		r, err := e.run("spec-validate AUTH consistency", "VERDICT: pass")
		check(t, r, err, "implemented", "next: /sdd spec-review AUTH")
		if !strings.Contains(e.read("specs/features/auth.md"), "status: implemented") || !strings.Contains(e.read("specs/index.md"), "| implemented |") {
			t.Fatal("status changed")
		}
	})
	t.Run("SDD-139 SDD-140 spec-review on implemented (AC107)", func(t *testing.T) {
		e := newEnv(t)
		e.partialProject("ready")
		e.reviewAll()
		e.answer("yes")
		r, err := e.run("spec-review AUTH AUTH-1", "VERDICT: pass")
		check(t, r, err, "implemented", "next: /sdd review")
		if !strings.Contains(joined(r), "all rules passed") {
			t.Fatal(joined(r))
		}
	})
	t.Run("SDD-139 spec-review on ready still proposes implemented", func(t *testing.T) {
		e := newEnv(t)
		e.partialProject("ready")
		e.run("spec-review AUTH AUTH-1", "VERDICT: pass")
		if r, err := e.run("spec-review AUTH AUTH-2", "VERDICT: pass"); err != nil || !r.Waiting || strings.Contains(joined(r), "status stays") {
			t.Fatalf("err=%v r=%v", err, r.Lines)
		}
	})
}
