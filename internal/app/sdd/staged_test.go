package sdd

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/ninoamine/agent-factory/internal/app/execution"
	"github.com/ninoamine/agent-factory/internal/app/history"
)

const (
	pass = "VERDICT: pass"
	fail = "=== PROBLEMS ===\n1. AUTH-1 is vague\n=== END PROBLEMS ===\nVERDICT: fail"
)

var (
	errStream = &execution.Error{Kind: execution.KindProviderFailure, Err: errors.New(`"p" stream failed: ended early`), Retryable: true}
	errHTTP   = &execution.Error{Kind: execution.KindProviderFailure, Err: errors.New(`"p" returned HTTP 500`)}
	errAuth   = &execution.Error{Kind: execution.KindAuth, Err: errors.New("rejected")}
)

type step struct {
	text   string
	err    error
	during func()
}

// scripted answers one step per call and records the part asked and the model.
type scripted struct {
	steps         []step
	parts, models []string
}

func (a *scripted) Execute(ctx context.Context, model, prompt string) (execution.Response, error) {
	part := ""
	for _, p := range validateParts {
		if strings.Contains(prompt, "You validate one part of a feature spec: "+p+".") {
			part = p
		}
	}
	a.parts, a.models = append(a.parts, part), append(a.models, model)
	st := step{text: pass}
	if len(a.steps) > 0 {
		st, a.steps = a.steps[0], a.steps[1:]
	}
	if st.during != nil {
		st.during()
	}
	return execution.Response{Text: st.text}, st.err
}

func (a *scripted) asked() string { return strings.Join(a.parts, " ") }

func stagedEnv(t *testing.T, status string, steps ...step) (*env, *scripted) {
	t.Helper()
	e := newEnv(t)
	e.partialProject(status)
	a := &scripted{steps: steps}
	e.svc.Runner = execution.Service{Providers: resolver{a}, History: &history.Service{Store: e.hist}}
	return e, a
}

const auto = "spec-validate AUTH auto"

func (e *env) auto(t *testing.T) Reply {
	t.Helper()
	r, err := e.run(auto)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestSDD146to158StagedRun(t *testing.T) {
	const all = "rules acceptance consistency"
	t.Run("SDD-146 SDD-148 SDD-154 three calls in order, then ready (AC121)", func(t *testing.T) {
		e, a := stagedEnv(t, "draft")
		r := e.auto(t)
		if a.asked() != all || !r.Waiting || r.Next != "" {
			t.Fatalf("%q %+v", a.asked(), r)
		}
		if r, _ = e.answer("yes"); r.Next != "next: /sdd implement AUTH" || !strings.Contains(e.read("specs/features/auth.md"), "status: ready") {
			t.Fatal(r.Next)
		}
	})
	t.Run("SDD-150 SDD-157 a stream failure is retried once (AC122 AC136)", func(t *testing.T) {
		e, a := stagedEnv(t, "draft", step{err: errStream})
		if r := e.auto(t); a.asked() != "rules "+all || !r.Waiting {
			t.Fatal(a.asked())
		}
		if !strings.Contains(e.out.String(), "rules, attempt 2/2") {
			t.Fatal(e.out.String())
		}
	})
	t.Run("SDD-151 two failures stop and name the part (AC123)", func(t *testing.T) {
		e, a := stagedEnv(t, "draft", step{err: errStream}, step{err: errStream})
		r := e.auto(t)
		if a.asked() != "rules rules" || r.Next != "next: /sdd "+auto || !strings.Contains(joined(r), "part rules failed") || r.Waiting {
			t.Fatalf("%q %+v", a.asked(), r)
		}
		if s := e.status("spec-validate AUTH status"); strings.Count(s, "not run") != 3 {
			t.Fatal(s)
		}
	})
	t.Run("SDD-149 a fail verdict or none stops without retry (AC124)", func(t *testing.T) {
		for _, text := range []string{fail, "no marker"} {
			e, a := stagedEnv(t, "draft", step{text: text})
			r := e.auto(t)
			if a.asked() != "rules" || r.Next != "next: /sdd spec AUTH <change>" {
				t.Fatalf("%q %+v", a.asked(), r)
			}
			if s := e.status("spec-validate AUTH status"); !strings.Contains(s, "rules: failed") {
				t.Fatal(s)
			}
		}
	})
	t.Run("SDD-149 a rejected answer stops without retry", func(t *testing.T) {
		e, a := stagedEnv(t, "draft", step{text: decisionBlock("x") + pass})
		r, err := e.run(auto)
		if err == nil || a.asked() != "rules" || r.Next != "next: /sdd "+auto {
			t.Fatalf("%v %q %+v", err, a.asked(), r)
		}
	})
	t.Run("SDD-150 other errors are not retried (AC125)", func(t *testing.T) {
		for _, err := range []error{errAuth, errHTTP, &execution.Error{Kind: execution.KindModelUnavailable}, errors.New("cannot reach")} {
			e, a := stagedEnv(t, "draft", step{err: err})
			e.auto(t)
			if a.asked() != "rules" {
				t.Fatalf("%v: %q", err, a.asked())
			}
		}
	})
	t.Run("SDD-151 a second error of any kind stops (AC126)", func(t *testing.T) {
		e, a := stagedEnv(t, "draft", step{err: errStream}, step{err: errAuth})
		if r := e.auto(t); a.asked() != "rules rules" || !strings.Contains(joined(r), "part rules failed") {
			t.Fatal(a.asked())
		}
	})
	t.Run("SDD-152 cancel stops at once (AC127)", func(t *testing.T) {
		for _, n := range []int{1, 2} {
			e, a := stagedEnv(t, "draft")
			ctx, cancel := context.WithCancel(context.Background())
			last := step{during: cancel, err: context.Canceled}
			if n == 1 {
				a.steps = []step{last}
			} else {
				a.steps = []step{{err: errStream}, last}
			}
			r, _ := e.svc.Run(ctx, auto, e.out)
			if len(a.parts) != n || r.Next != "next: /sdd "+auto {
				t.Fatalf("%q %+v", a.asked(), r)
			}
			if s := e.status("spec-validate AUTH status"); strings.Count(s, "not run") != 3 {
				t.Fatal(s)
			}
		}
	})
	t.Run("SDD-152 cancel between parts makes no further call", func(t *testing.T) {
		e, a := stagedEnv(t, "draft")
		ctx, cancel := context.WithCancel(context.Background())
		a.steps = []step{{text: pass, during: cancel}}
		if r, _ := e.svc.Run(ctx, auto, e.out); len(a.parts) != 1 || r.Waiting || r.Next != "next: /sdd "+auto {
			t.Fatalf("%q %+v", a.asked(), r)
		}
	})
	t.Run("SDD-150 SDD-152 six calls, one model, one history line each (AC128 AC135)", func(t *testing.T) {
		f := step{err: errStream}
		p := step{text: pass}
		e, a := stagedEnv(t, "draft", f, p, f, p, f, p)
		r := e.auto(t)
		if len(a.parts) != 6 || !r.Waiting || strings.Count(strings.Join(a.models, " "), "m-reason") != 6 {
			t.Fatal(a.asked(), a.models)
		}
		h := string(e.hist.data)
		if strings.Count(h, "\n") != 6 || strings.Count(h, `"sdd":"spec-validate"`) != 6 || strings.Contains(h, "VERDICT") || strings.Contains(h, "You validate") {
			t.Fatal(h)
		}
	})
	t.Run("SDD-147 passed parts are skipped, failed ones run again (AC129)", func(t *testing.T) {
		e, a := stagedEnv(t, "draft", step{text: pass}, step{err: errStream}, step{err: errStream}, step{text: fail})
		e.auto(t)
		if s := e.status("spec-validate AUTH status"); !strings.Contains(s, "rules: passed") || strings.Count(s, "not run") != 2 {
			t.Fatal(s)
		}
		a.parts = nil
		e.auto(t)
		e.auto(t)
		if a.asked() != "acceptance acceptance consistency" {
			t.Fatal(a.asked())
		}
	})
	t.Run("SDD-155 nothing left to run: no call, no record, no summary (AC130)", func(t *testing.T) {
		e, a := stagedEnv(t, "draft")
		e.auto(t)
		e.answer("no")
		e.vars["EDITOR"] = "ed"
		a.parts = nil
		hist := len(e.hist.data)
		r := e.auto(t)
		if len(a.parts) != 0 || len(e.hist.data) != hist || r.Summary != nil || !r.Waiting || !strings.Contains(joined(r), "all parts passed") {
			t.Fatalf("%q %+v", a.asked(), r)
		}
		e.answer("open")
		if !strings.Contains(e.editor.got, "status: ready") || strings.Contains(e.editor.got, "VERDICT") {
			t.Fatal(e.editor.got)
		}
		e.answer("no")
		e.run("last")
		if !strings.Contains(e.editor.got, "VERDICT") {
			t.Fatal("last result was replaced: " + e.editor.got)
		}
	})
	t.Run("SDD-154 on a ready feature the status stays (AC131)", func(t *testing.T) {
		e, a := stagedEnv(t, "ready")
		for i := 0; i < 2; i++ { // with calls, then with none
			r := e.auto(t)
			if r.Waiting || !strings.Contains(joined(r), "status stays ready") || r.Next != "next: /sdd implement AUTH" {
				t.Fatalf("%+v", r)
			}
		}
		if a.asked() != all {
			t.Fatal(a.asked())
		}
	})
	t.Run("SDD-153 a changed feature file stops the run (AC132)", func(t *testing.T) {
		for _, text := range []string{pass, fail} {
			e, a := stagedEnv(t, "draft")
			a.steps = []step{{text: text, during: func() {
				e.write("specs/features/auth.md", e.read("specs/features/auth.md")+"\nmore\n")
			}}}
			r := e.auto(t)
			if a.asked() != "rules" || r.Waiting || !strings.Contains(joined(r), "files changed during the run") || r.Next != "next: /sdd "+auto {
				t.Fatalf("%q %+v", a.asked(), r)
			}
		}
	})
	t.Run("SDD-153 also between two parts (AC132)", func(t *testing.T) {
		e, a := stagedEnv(t, "draft")
		out := &hookOut{recOut: e.out, hook: func() {
			e.write("specs/features/auth.md", e.read("specs/features/auth.md")+"\nmore\n")
		}}
		r, err := e.svc.Run(context.Background(), auto, out)
		if err != nil || a.asked() != "rules" || r.Next != "next: /sdd "+auto {
			t.Fatalf("%v %q %+v", err, a.asked(), r)
		}
	})
	t.Run("SDD-67 auto takes no other token (AC133)", func(t *testing.T) {
		for _, args := range []string{auto + " rules", auto + " status", "spec-validate AUTH rules auto"} {
			e, a := stagedEnv(t, "draft")
			if _, err := e.run(args); err == nil || len(a.parts) != 0 || len(e.hist.data) != 0 {
				t.Fatal(args, err)
			}
		}
	})
	t.Run("SDD-39 other runs never retry (AC134)", func(t *testing.T) {
		for _, args := range []string{"spec-validate AUTH rules", "spec-validate AUTH"} {
			e, a := stagedEnv(t, "draft", step{err: errStream})
			e.run(args)
			if len(a.parts) != 1 {
				t.Fatal(args, len(a.parts))
			}
		}
	})
	t.Run("SDD-158 one active run, also between calls (AC137)", func(t *testing.T) {
		e, _ := stagedEnv(t, "draft")
		var seen []error
		out := &hookOut{recOut: e.out, hook: func() {
			_, err := e.svc.Run(context.Background(), "review", e.out)
			seen = append(seen, err)
		}}
		e.svc.Run(context.Background(), auto, out)
		if len(seen) == 0 || seen[0] == nil || e.svc.Active() == "" {
			t.Fatal(seen)
		}
	})
}

// hookOut runs hook each time a part summary is shown, between two calls.
type hookOut struct {
	*recOut
	hook func()
}

func (h *hookOut) Summary([]string, bool) { h.hook() }

func TestSDD49OnlyRedoTakesText(t *testing.T) {
	for _, ans := range []string{"yes but rename it first", "y no", "no wait", "edit later", "show me", "open it"} {
		t.Run("SDD-49 "+ans, func(t *testing.T) {
			e := newEnv(t)
			e.project("draft")
			e.run("spec-validate AUTH", pass)
			r, err := e.answer(ans)
			if err != nil || !r.Waiting || !strings.Contains(joined(r), "valid answers") || strings.Contains(e.read("specs/features/auth.md"), "status: ready") {
				t.Fatalf("%v %+v", err, r)
			}
		})
	}
}

func TestSDD52StatusWriteKeepsCRLF(t *testing.T) {
	t.Run("SDD-52 CRLF survives a status write", func(t *testing.T) {
		e := newEnv(t)
		e.project("draft")
		for _, f := range []string{"specs/features/auth.md", "specs/index.md"} {
			e.write(f, strings.ReplaceAll(e.read(f), "\n", "\r\n"))
		}
		e.run("spec-validate AUTH", pass)
		e.answer("yes")
		for _, f := range []string{"specs/features/auth.md", "specs/index.md"} {
			if s := e.read(f); !strings.Contains(s, "ready") || strings.Count(s, "\n") != strings.Count(s, "\r\n") {
				t.Fatalf("%s: %q", f, s)
			}
		}
	})
	t.Run("SDD-52 an inserted status line uses CRLF", func(t *testing.T) {
		for _, in := range []string{"---\r\nid: A\r\n---\r\nx\r\n", "---\r\nid: A\r\nversion: V1\r\n---\r\n"} {
			got, err := setFeatureStatus(in, "ready")
			if err != nil || strings.Count(got, "\n") != strings.Count(got, "\r\n") {
				t.Fatalf("%q %v", got, err)
			}
		}
	})
}

func TestSDD156SummariesAndOneNextLine(t *testing.T) { // AC136
	t.Run("SDD-156 each part shows its summary and the run one next line", func(t *testing.T) {
		e, _ := stagedEnv(t, "draft", step{text: pass}, step{err: errStream}, step{text: pass}, step{text: fail})
		r := e.auto(t)
		screen := e.out.String() + joined(r) + "\n" + r.Next
		for _, want := range []string{"AUTH rules: PASS", "AUTH acceptance: PASS", "AUTH consistency: FAIL"} {
			if strings.Count(screen, want) != 1 {
				t.Fatalf("%q in %s", want, screen)
			}
		}
		if strings.Count(screen, "next: ") != 1 {
			t.Fatal(screen)
		}
	})
	t.Run("SDD-156 the last summary waits with the proposal", func(t *testing.T) {
		e, _ := stagedEnv(t, "draft")
		r := e.auto(t)
		if len(r.Summary) == 0 || !strings.Contains(r.Summary[0], "consistency: PASS") || r.Next != "" || strings.Contains(e.out.String(), "next: ") {
			t.Fatalf("%+v %s", r, e.out.String())
		}
		e.run("last")
	})
}

func TestAuditFollowUps(t *testing.T) {
	t.Run("SDD-152 SDD-157 no failure line on cancel, no label on a refusal (AC143)", func(t *testing.T) {
		e, a := stagedEnv(t, "draft")
		ctx, cancel := context.WithCancel(context.Background())
		a.steps = []step{{during: cancel, err: context.Canceled}}
		if r, _ := e.svc.Run(ctx, auto, e.out); strings.Contains(joined(r), "failed") {
			t.Fatal(joined(r))
		}
		e, a = stagedEnv(t, "draft")
		e.write("specs/decisions.md", strings.Repeat("x", SizeCap+1))
		if _, err := e.run(auto); err == nil || len(a.parts) != 0 || strings.Contains(e.out.String(), "attempt") {
			t.Fatal(err, e.out.String())
		}
	})
	t.Run("SDD-155 no usable model is needed with nothing to run (AC142)", func(t *testing.T) {
		e, _ := stagedEnv(t, "draft")
		e.auto(t)
		e.answer("no")
		delete(e.cfg.Strategies.Commands, "/reason")
		if r := e.auto(t); !r.Waiting {
			t.Fatalf("%+v", r)
		}
	})
	t.Run("SDD-38 SDD-150 with parts left an unusable model still refuses", func(t *testing.T) {
		e, a := stagedEnv(t, "draft")
		delete(e.cfg.Strategies.Commands, "/reason")
		if _, err := e.run(auto); err == nil || len(a.parts) != 0 {
			t.Fatal(err)
		}
	})
	t.Run("SDD-54 a whole pass keeps implemented (AC139)", func(t *testing.T) {
		e := newEnv(t)
		e.project("implemented")
		r, err := e.run("spec-validate AUTH", pass)
		if err != nil || r.Waiting || r.Next != "next: /sdd spec-review AUTH" || !strings.Contains(e.read("specs/features/auth.md"), "status: implemented") {
			t.Fatalf("%v %+v", err, r)
		}
		e.write("specs/index.md", strings.Replace(e.read("specs/index.md"), "| implemented |", "| ready |", 1))
		if r, _ := e.run("spec-validate AUTH", pass); !r.Waiting {
			t.Fatalf("%+v", r)
		}
		if r, _ := e.answer("yes"); r.Next != "next: /sdd spec-review AUTH" || !strings.Contains(e.read("specs/index.md"), "| implemented |") {
			t.Fatal(r.Next)
		}
	})
	t.Run("SDD-159 no argument for init, review and last (AC140)", func(t *testing.T) {
		for _, sub := range []string{"init", "review", "last"} {
			e := newEnv(t)
			e.project("draft")
			e.git.diff = "diff --git a/x b/x\n+a\n"
			r, err := e.run(sub + " extra")
			if err == nil || r.Confirm != nil || r.Next != "next: /sdd "+sub || e.adapter.calls() != 0 || e.svc.Active() != "" {
				t.Fatalf("%s: %v %+v", sub, err, r)
			}
		}
	})
	t.Run("SDD-61 implement never writes a diff as a file (AC141)", func(t *testing.T) {
		const d = "--- a/src/auth/x.go\n+++ b/src/auth/x.go\n@@ -1 +1 @@\n-package auth\n+package auth2\n"
		for name, body := range map[string]string{
			"plain":        d,
			"fenced":       "```diff\n" + d + "```\n",
			"after prose":  "Here is the patch:\n" + d,
			"after header": "// patch\ndiff --git a/x b/x\n" + d,
		} {
			e := newEnv(t)
			e.project("ready")
			e.write("src/auth/x.go", "package auth\n")
			r, err := e.run("implement AUTH", "=== FILE: src/auth/x.go ===\n"+body+"=== END FILE ===\n")
			if err == nil || r.Report != nil || e.read("src/auth/x.go") != "package auth\n" {
				t.Errorf("%s: a diff was accepted: %v", name, err)
			}
		}
	})
}
