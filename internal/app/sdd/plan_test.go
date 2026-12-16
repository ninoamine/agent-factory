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
		r, err := e.run("plan a pipeline", features("DB | database | none\nDEPLOY | deployment | DB, AUTH\n"))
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
