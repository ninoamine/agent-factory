package sdd

import (
	"context"
	"strings"
	"testing"
)

// withdrawnProject sets up AUTH with rules 1..3 active and AUTH-4 given by line.
func (e *env) withdrawnProject(status, modules, rules string) {
	e.t.Helper()
	e.project(status)
	e.write("specs/features/auth.md", authSpec(status, modules, rules))
}

func authSpec(status, modules, rules string) string {
	return "---\nid: AUTH\nstatus: " + status + "\nversion: V1\ndepends_on: []\nmodules: [" + modules + "]\n---\n# AUTH\n\n## Rules\n\n" + rules + "\n## Out of scope\n"
}

const threeRules = "- AUTH-1 a\n- AUTH-2 b\n- AUTH-3 c\n"
const withGone = threeRules + "- AUTH-4 (withdrawn)\r\n"

func TestSDD93WithdrawnForm(t *testing.T) {
	for line, gone := range map[string]bool{
		"- AUTH-4 (withdrawn)":          true,
		"- AUTH-4 (withdrawn) why  \r":  true,
		"- AUTH-4 (Withdrawn) why":      false,
		"- AUTH-4 [withdrawn]":          false,
		"- AUTH-4(withdrawn)":           false,
		"- AUTH-4  (withdrawn)":         false,
		"- AUTH-4 (withdrawn)why":       false,
		"- AUTH-4 MUST (withdrawn) not": false,
	} {
		_, w := splitRules(authSpec("ready", "src/auth", line+"\n"), "AUTH")
		if (len(w) == 1) != gone {
			t.Errorf("SDD-93 %q: withdrawn=%v", line, w)
		}
	}
}

func TestSDD94ChangeInstruction(t *testing.T) {
	for _, want := range []string{"(withdrawn)", "never delete a rule line", "reactivate", "highest existing rule id"} {
		if !strings.Contains(instructions["spec-change"], want) {
			t.Errorf("SDD-94 (AC60) missing %q", want)
		}
	}
}

func TestSDD95ChangeProposal(t *testing.T) {
	cases := []struct {
		name, old, new, reject string
	}{
		{"withdraw (AC61)", threeRules + "- AUTH-4 d\n", threeRules + "- AUTH-4 (withdrawn) why\n", ""},
		{"delete (AC61)", threeRules + "- AUTH-4 d\n", threeRules, "AUTH-4"},
		{"reactivate (AC62)", withGone, threeRules + "- AUTH-4 d\n", "AUTH-4"},
		{"wrong case (AC62)", withGone, threeRules + "- AUTH-4 (Withdrawn) x\n", "AUTH-4"},
		{"second active line", withGone, withGone + "- AUTH-4 d\n", "AUTH-4"},
		{"new rule (AC62)", withGone, withGone + "- AUTH-5 e\n", ""},
	}
	for _, c := range cases {
		t.Run("SDD-95 "+c.name, func(t *testing.T) {
			e := newEnv(t)
			e.withdrawnProject("ready", "src/auth", c.old)
			r, err := e.run("spec AUTH change", block("specs/features/auth.md", authSpec("ready", "src/auth", c.new)))
			if c.reject != "" {
				if err == nil || !strings.Contains(err.Error(), c.reject) || r.Waiting {
					t.Fatalf("err=%v", err)
				}
				return
			}
			if err != nil || !r.Waiting {
				t.Fatalf("err=%v", err)
			}
			if _, err := e.answer("yes"); err != nil || !strings.Contains(e.read("specs/features/auth.md"), "status: draft") {
				t.Fatal(err)
			}
		})
	}
}

func TestSDD96PartialReview(t *testing.T) {
	e := newEnv(t)
	e.withdrawnProject("ready", "src/auth", withGone)
	_, err := e.run("spec-review AUTH AUTH-4")
	if err == nil || !strings.Contains(err.Error(), "AUTH-4 is withdrawn. Rule ids: AUTH-1, AUTH-2, AUTH-3") ||
		e.adapter.calls() != 0 || len(e.hist.data) != 0 {
		t.Fatalf("SDD-96 (AC64) err=%v", err)
	}
	if got := e.status("spec-review AUTH status"); strings.Contains(got, "AUTH-4") || !strings.Contains(got, "AUTH-3") {
		t.Fatalf("SDD-96 (AC64) %s", got)
	}
	r, err := e.run("spec-review AUTH AUTH-1 AUTH-2 AUTH-3", "VERDICT: pass")
	if err != nil || !r.Waiting || !strings.Contains(r.diff, "implemented") {
		t.Fatalf("SDD-96 (AC64) err=%v %s", err, joined(r))
	}

	e = newEnv(t)
	e.withdrawnProject("ready", "src/auth", "- AUTH-1 (withdrawn)\n")
	for _, args := range []string{"spec-review AUTH AUTH-1", "spec-review AUTH status"} {
		if _, err := e.run(args); err == nil || !strings.Contains(err.Error(), "no rule ids") || e.adapter.calls() != 0 {
			t.Fatalf("SDD-96 (AC65) %s: %v", args, err)
		}
	}
}

func TestSDD97WholeReview(t *testing.T) {
	e := newEnv(t)
	e.withdrawnProject("ready", "src/auth", withGone)
	r, err := e.run("spec-review AUTH", "VERDICT: pass")
	if err != nil || !r.Waiting || !strings.Contains(r.diff, "implemented") ||
		!strings.Contains(e.adapter.lastPrompt(), "Withdrawn rules: AUTH-4. They need no coverage") {
		t.Fatalf("SDD-97 (AC63) err=%v", err)
	}
}

// instructionFor returns the instruction a command sends with its prompt.
func instructionFor(t *testing.T, args, status, modules, rules string) string {
	t.Helper()
	e := newEnv(t)
	e.withdrawnProject(status, modules, rules)
	rows, err := e.svc.loadRows()
	if err != nil {
		t.Fatal(err)
	}
	sub, rest := splitFirst(args)
	j, _, err := e.svc.prepare(context.Background(), sub, rest, rows)
	if err != nil {
		t.Fatalf("%s: %v", args, err)
	}
	return j.instr
}

func TestSDD97_99NotesComeBeforeTheAnswerFormat(t *testing.T) {
	for args, format := range map[string]string{
		"spec-validate AUTH":       proposalFormat,
		"spec-validate AUTH rules": problemsFormat,
		"spec-review AUTH":         problemsFormat,
		"implement AUTH":           proposalFormat,
	} {
		got := instructionFor(t, args, "ready", "src/auth", withGone)
		note, at := strings.Index(got, "Withdrawn rules:"), strings.Index(got, format)
		if note < 0 || at < note || strings.Contains(got[at:], "Withdrawn rules:") {
			t.Errorf("SDD-97..99 %s: notes must precede the format: %s", args, got)
		}
	}
}

func TestSDD98ValidateAndImplementNameWithdrawn(t *testing.T) {
	for _, args := range []string{"spec-validate AUTH", "spec-validate AUTH rules", "spec-validate AUTH acceptance", "spec-validate AUTH consistency", "implement AUTH"} {
		if got := instructionFor(t, args, "ready", "src/auth", withGone); !strings.Contains(got, "Withdrawn rules: AUTH-4.") {
			t.Errorf("SDD-98 (AC66) %s: %s", args, got)
		}
		got := instructionFor(t, args, "ready", "src/auth", threeRules)
		if args == "spec-validate AUTH" { // only the whole run carries the SDD-145 text
			got = strings.ReplaceAll(got, correctedSpecRules, "")
		}
		if strings.Contains(got, "ithdrawn") {
			t.Errorf("SDD-98 (AC66) %s mentions withdrawn: %s", args, got)
		}
	}
}

func TestSDD99CheckableRules(t *testing.T) {
	for _, args := range []string{"spec-validate AUTH", "spec-validate AUTH rules"} {
		got := instructionFor(t, args, "draft", "pyproject.toml, .python-version", threeRules)
		for _, want := range []string{"pyproject.toml, .python-version", "can be checked", "reword the rule", "add the path to modules", "Out of scope"} {
			if !strings.Contains(got, want) {
				t.Errorf("SDD-99 (AC67) %s missing %q", args, want)
			}
		}
		if got := instructionFor(t, args, "draft", "", threeRules); !strings.Contains(got, "modules entries are: none") {
			t.Errorf("SDD-99 (AC67) %s empty modules: %s", args, got)
		}
	}
	for _, args := range []string{"spec-validate AUTH acceptance", "spec-validate AUTH consistency"} {
		if got := instructionFor(t, args, "draft", "src/auth", threeRules); strings.Contains(got, "can be checked") {
			t.Errorf("SDD-99 (AC67) %s asks it", args)
		}
	}
}

func TestSDD100Templates(t *testing.T) {
	n := 0
	for _, f := range initFiles {
		if f.Path == "specs/templates/feature.md" || f.Path == "specs/templates/change.md" {
			if strings.Contains(f.Content, "(withdrawn)") {
				n++
			}
		}
	}
	if n != 2 {
		t.Fatalf("SDD-100 (AC68) templates with the form: %d", n)
	}
}
