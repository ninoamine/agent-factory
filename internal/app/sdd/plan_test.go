package sdd

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/ninoamine/agent-factory/internal/app/execution"
)

var (
	errBroken = &execution.Error{Kind: execution.KindProviderFailure, Retryable: true, Err: errors.New("stream failed: ended early")}
	errOut    = &execution.Error{Kind: execution.KindProviderFailure, OutputLimit: true, Err: errors.New("output limit")}
	errServer = &execution.Error{Kind: execution.KindProviderFailure, Err: errors.New("HTTP 500")}
)

const hintLine = "the request may be too large for this model"

// cut fails after streaming part of a file block.
type cutAdapter struct {
	text string
	err  error
}

func (c cutAdapter) Execute(context.Context, string, string) (execution.Response, error) {
	return execution.Response{}, c.err
}

func (c cutAdapter) Stream(_ context.Context, _, _ string, on func(string)) (execution.Response, error) {
	on(c.text)
	return execution.Response{}, c.err
}

func failingEnv(t *testing.T, text string, err error) *env {
	e := newEnv(t)
	e.project("draft")
	e.svc.Runner = execution.Service{Providers: resolver{cutAdapter{text, err}}}
	return e
}

func TestSDD160_162_Hint(t *testing.T) {
	t.Run("SDD-160 SDD-161 SDD-162 new spec (AC147)", func(t *testing.T) {
		e := failingEnv(t, "=== FILE: specs/features/p.md ===\n"+strings.Repeat("x\n", 36), errBroken)
		r, _ := e.run("spec build a pipeline")
		got := strings.Join(r.Lines, "\n")
		for _, want := range []string{hintLine + " (output so far: 36 lines)", "nothing was written", "one /sdd spec per feature", "/sdd plan <input>"} {
			if !strings.Contains(got, want) {
				t.Errorf("missing %q in %q", want, got)
			}
		}
		if strings.Contains(got, "were hidden") || r.Next != "next: /sdd plan build a pipeline" || e.has("specs/features/p.md") {
			t.Fatalf("%q %q", got, r.Next)
		}
	})
	t.Run("SDD-160 only typed failures (AC148)", func(t *testing.T) {
		for _, c := range []struct {
			err  error
			want bool
		}{{errBroken, true}, {errOut, true}, {errServer, false}, {&execution.Error{Kind: execution.KindAuth}, false}, {&execution.Error{Kind: execution.KindInterrupted}, false}} {
			r, _ := failingEnv(t, "", c.err).run("spec x")
			got := strings.Join(r.Lines, "\n")
			if strings.Contains(got, hintLine) != c.want || strings.Contains(got, "(output so far") {
				t.Errorf("%v: %q", c.err, got)
			}
		}
	})
	t.Run("SDD-161 SDD-162 change and roadmap (AC149)", func(t *testing.T) {
		r, _ := failingEnv(t, "", errBroken).run("spec AUTH add limit")
		got := strings.Join(r.Lines, "\n")
		if !strings.Contains(got, "/sdd spec AUTH <change>") || strings.Contains(got, "plan") || r.Next != "next: /sdd spec AUTH add limit" {
			t.Fatalf("%q %q", got, r.Next)
		}
		r, _ = failingEnv(t, "", errBroken).run("roadmap x")
		if !strings.Contains(strings.Join(r.Lines, "\n"), "make the request shorter") || r.Next != "next: /sdd roadmap x" {
			t.Fatalf("%+v", r)
		}
	})
}

func TestSDD163_SizeWarning(t *testing.T) { // AC150
	list := func(n int) string {
		s := ""
		for i := range n {
			s += strconv.Itoa(i+1) + ". item\n"
		}
		return s
	}
	for _, c := range []struct {
		name, args, file string
		warn             bool
	}{
		{"SDD-163 long text", "spec " + strings.Repeat("a", 1501), "", true},
		{"SDD-163 limit", "spec " + strings.Repeat("a", 1500), "", false},
		{"SDD-163 four items", "spec in.txt", list(4), true},
		{"SDD-163 three items", "spec in.txt", list(3), false},
		{"SDD-163 change never warns", "spec AUTH " + strings.Repeat("a", 1501), "", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			e.project("draft")
			if c.file != "" {
				e.write("in.txt", c.file)
			}
			e.run(c.args, "nothing")
			if strings.Contains(e.out.String(), "may be too large") != c.warn || e.adapter.calls() != 1 {
				t.Fatalf("calls %d: %s", e.adapter.calls(), e.out.String())
			}
		})
	}
}

func features(lines string) string { return "=== FEATURES ===\n" + lines + "=== END FEATURES ===\n" }

func TestSDD164_167_Plan(t *testing.T) {
	t.Run("SDD-164 SDD-167 lists and writes nothing (AC151)", func(t *testing.T) {
		e := newEnv(t)
		e.project("draft")
		index := e.read("specs/index.md")
		r, err := e.run("plan a pipeline", features("DB | database | none | none\nDEPLOY | deployment | DB, AUTH | none\n"))
		if err != nil || r.Waiting || e.adapter.calls() != 1 || e.read("specs/index.md") != index {
			t.Fatalf("%v %+v", err, r)
		}
		got := strings.Join(r.Lines, "\n")
		if !strings.Contains(got, "/sdd spec DEPLOY: deployment (depends on DB, AUTH)") || r.Next != "next: /sdd spec DB: database" {
			t.Fatalf("%q %q", got, r.Next)
		}
		if h := string(e.hist.data); strings.Count(h, "\n") != 1 || !strings.Contains(h, `"sdd":"plan"`) || strings.Contains(h, "pipeline") {
			t.Fatalf("history: %q", h)
		}
		if p := e.adapter.lastPrompt(); strings.Contains(p, "=== AGENTS.md ===") || !strings.Contains(p, "=== specs/index.md ===") {
			t.Fatal(p)
		}
	})
	t.Run("SDD-165 SDD-166 rejected lists (AC152)", func(t *testing.T) {
		for _, answer := range []string{
			"no block",
			features(""),
			features("A | a\n"),
			features("A | a | none\nA | b | none\n"),
			features("AUTH | a | none\n"),
			features("A | a | NOPE\n"),
			features("A | a | B\nB | b | A\n"),
		} {
			e := newEnv(t)
			e.project("draft")
			r, _ := e.run("plan x", answer)
			got := strings.Join(r.Lines, "\n")
			if !strings.HasPrefix(got, "rejected: ") || !strings.Contains(got, "nothing was written") || r.Next != "next: /sdd plan x" {
				t.Errorf("%q: %q %q", answer, got, r.Next)
			}
		}
	})
}

const singleNotice = `the plan has a single feature; run /sdd plan again with "into <N>"`

func planRun(t *testing.T, args, answer string) (*env, []string, string) {
	t.Helper()
	e := newEnv(t)
	e.project("draft")
	index := e.read("specs/index.md")
	r, err := e.run(args, answer)
	if err != nil || r.Waiting || e.adapter.calls() != 1 || e.read("specs/index.md") != index {
		t.Fatalf("SDD-164: %v %+v", err, r) // AC169
	}
	return e, r.Lines, r.Next
}

func TestSDD182_SingleFeature(t *testing.T) {
	one := features("A | do it | none | none\n")
	for _, c := range []struct {
		name, input string
		notice      bool
	}{
		{"SDD-182 four actions (AC161)", "create a database, run the migrations, build an image and deploy the app", true},
		{"SDD-182 short single action (AC162)", "add a logout button", false},
		{"SDD-182 two joins", "a, b and c", false},
		{"SDD-182 three joins", "a, b, c AND d", true},
		{"SDD-182 android brand", "a, b, android brand", false},
		{"SDD-182 300 characters", strings.Repeat("é", 300), false},
		{"SDD-182 301 characters", strings.Repeat("é", 301), true},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, lines, next := planRun(t, "plan "+c.input, one)
			got := strings.Join(lines, "\n")
			if !strings.Contains(got, "A | do it | depends on: none | modules: none") {
				t.Fatal(got)
			}
			if strings.Contains(got, singleNotice) != c.notice || strings.Contains(got, "/sdd spec") == c.notice {
				t.Fatal(got)
			}
			want := "next: /sdd spec A: do it"
			if c.notice {
				want = "next: /sdd plan <input> into <N>"
			}
			if next != want {
				t.Fatal(next)
			}
		})
	}
}

func TestSDD167_183_Commands(t *testing.T) {
	t.Run("SDD-167 order, depends and modules (AC163)", func(t *testing.T) {
		_, lines, next := planRun(t, "plan pipeline", features("PIPE-DB | db | none | none\nPIPE-IMG | image | none | none\nPIPE-DEPLOY | deploy | PIPE-DB, PIPE-IMG | deploy\n"))
		got := strings.Join(lines, "\n")
		want := "commands:\n  /sdd spec PIPE-DB: db\n  /sdd spec PIPE-IMG: image\n  /sdd spec PIPE-DEPLOY: deploy (depends on PIPE-DB, PIPE-IMG) (modules deploy)"
		if !strings.HasSuffix(got, want) || next != "next: /sdd spec PIPE-DB: db" {
			t.Fatal(got, next)
		}
	})
	t.Run("SDD-183 cut (AC164)", func(t *testing.T) {
		exact := strings.Repeat("a", 80)
		for in, want := range map[string]string{
			exact:                                   exact,
			strings.Repeat("é", 75) + " bbbbbbbbbb": strings.Repeat("é", 75),
			exact + " tail":                         exact,
			strings.Repeat("a", 100):                exact,
		} {
			if got := shortDesc(in); got != want {
				t.Errorf("shortDesc(%q) = %q", in, got)
			}
		}
	})
	t.Run("SDD-167 never the whole request (AC164)", func(t *testing.T) {
		req := strings.TrimSpace(strings.Repeat("word ", 80))
		_, lines, next := planRun(t, "plan "+req, features("A | "+req+" | none | none\nB | b | none | none\n"))
		for _, l := range append(lines, next) {
			if strings.Contains(l, "/sdd spec") && strings.Contains(l, req) {
				t.Fatal(l)
			}
		}
	})
}

func TestSDD179_Instruction(t *testing.T) { // AC165
	for _, want := range []string{"one feature does one job", "at most about 6 rules", "split by action", "hints for the split", "PIPELINE-DB"} {
		if !strings.Contains(strings.ToLower(instructions["plan"]), strings.ToLower(want)) {
			t.Errorf("SDD-179: missing %q", want)
		}
	}
}

func TestSDD165_166_Modules(t *testing.T) { // AC166
	for _, m := range []string{"none", "NONE", "deploy, .gitlab-ci.yml"} {
		if _, err := parsePlan(features("A | a | none | "+m+"\n"), nil); err != nil {
			t.Errorf("SDD-166 %q: %v", m, err)
		}
	}
	for _, line := range []string{"A | a | none", "A | a | none | ", "A | a | none | /etc", "A | a | none | C:\\x", "A | a | none | ../x", "A | a | none | a/.git/b", "A | a | none | x,,y"} {
		_, lines, _ := planRun(t, "plan x", features(line+"\n"))
		if !strings.HasPrefix(lines[0], "rejected: ") {
			t.Errorf("SDD-165 SDD-166 %q: %v", line, lines)
		}
	}
}

func TestSDD180_181_Into(t *testing.T) {
	two := features("A | a | none | none\nB | b | none | none\n")
	t.Run("SDD-180 free text (AC167)", func(t *testing.T) {
		e, _, _ := planRun(t, "plan build and deploy into 3", two)
		p := e.adapter.lastPrompt()
		if !strings.Contains(p, "build and deploy") || strings.Contains(p, "into 3") || !strings.Contains(p, "exactly 3 features") {
			t.Fatal(p)
		}
		e, _, _ = planRun(t, "plan deploy into prod", two)
		if p := e.adapter.lastPrompt(); !strings.Contains(p, "deploy into prod") || strings.Contains(p, "exactly") {
			t.Fatal(p)
		}
	})
	t.Run("SDD-180 file (AC167)", func(t *testing.T) {
		e := newEnv(t)
		e.project("draft")
		e.write("req.md", "FILE-REQUEST a, b, c, d")
		r, _ := e.run("plan req.md into 3", features("A | a | none | none\n"))
		got := strings.Join(r.Lines, "\n")
		if p := e.adapter.lastPrompt(); !strings.Contains(p, "FILE-REQUEST") {
			t.Fatal(p)
		}
		if !strings.Contains(got, "asked for 3 features, the plan has 1") || !strings.Contains(got, singleNotice) {
			t.Fatalf("SDD-181 SDD-182: %s", got)
		}
	})
	t.Run("SDD-180 range (AC167)", func(t *testing.T) {
		for _, n := range []string{"1", "11", "99999999999999999999"} {
			e := newEnv(t)
			e.project("draft")
			r, err := e.run("plan x into " + n)
			if err == nil || err.Error() != "into <N> must be from 2 to 10" || r.Next != "next: /sdd plan <input> into <N>" || e.adapter.calls() != 0 {
				t.Fatalf("%s: %v %+v", n, err, r)
			}
		}
	})
	t.Run("SDD-181 other count (AC168)", func(t *testing.T) {
		_, lines, next := planRun(t, "plan x into 3", two)
		got := strings.Join(lines, "\n")
		if !strings.Contains(got, "asked for 3 features, the plan has 2") || !strings.Contains(got, "/sdd spec B: b") || next != "next: /sdd spec A: a" {
			t.Fatal(got, next)
		}
	})
}

func TestSDD162_IntoSuffix(t *testing.T) { // AC172
	r, _ := failingEnv(t, "", errBroken).run("spec merge tables into 12")
	if r.Next != "next: /sdd plan merge tables into 12." {
		t.Fatal(r.Next)
	}
	e, _, _ := planRun(t, "plan merge tables into 12.", features("A | a | none | none\n"))
	if p := e.adapter.lastPrompt(); !strings.Contains(p, "merge tables into 12.") {
		t.Fatal(p)
	}
}

func TestSDD167_FailedPlanKeepsInto(t *testing.T) {
	r, _ := failingEnv(t, "", errBroken).run("plan build it into 4")
	if r.Next != "next: /sdd plan build it into 4" {
		t.Fatal(r.Next)
	}
}
