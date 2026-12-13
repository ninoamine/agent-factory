package sdd

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// depProject is AUTH (draft) depending on CORE (ready), AC80.
func (e *env) depProject() {
	e.t.Helper()
	e.project("draft")
	e.write("specs/index.md", "# Spec index\n\n| ID | File | Status | Version | depends_on | Modules |\n|---|---|---|---|---|---|\n"+
		"| AUTH | features/auth.md | draft | V1 | CORE | src/auth |\n| CORE | features/core.md | ready | V1 | none | src/core |\n")
	e.write("specs/features/auth.md", "---\nid: AUTH\nstatus: draft\nversion: V1\ndepends_on: [CORE]\nmodules: [src/auth]\n---\n# AUTH\n\n## Rules\n\n- AUTH-1 first rule\n")
	e.write("specs/features/core.md", featureText("CORE", "ready", "src/core"))
}

func TestSDD113_114_NextLines(t *testing.T) {
	t.Run("SDD-113 SDD-114 spec-validate fail then no", func(t *testing.T) {
		e := newEnv(t)
		e.project("draft")
		r, err := e.run("spec-validate AUTH", fixedAuth()+problems+"VERDICT: fail\n")
		if err != nil || !r.Waiting || r.Next != "" {
			t.Fatalf("no next line while the proposal waits: %v %q", err, r.Next)
		}
		r, _ = e.answer("no")
		if r.Next != "next: /sdd spec AUTH <change>" {
			t.Fatalf("%q", r.Next)
		}
	})
	t.Run("SDD-114 spec-validate pass then yes", func(t *testing.T) {
		e := newEnv(t)
		e.project("draft")
		e.run("spec-validate AUTH", "VERDICT: pass\n")
		if r, _ := e.answer("yes"); r.Next != "next: /sdd implement AUTH" {
			t.Fatalf("%q", r.Next)
		}
	})
	t.Run("SDD-114 roadmap, spec, init", func(t *testing.T) {
		e := newEnv(t)
		e.project("draft")
		e.run("roadmap add v3", block("specs/roadmap.md", "# Roadmap\nv3\n"))
		if r, _ := e.answer("yes"); r.Next != "next: /sdd spec <input>" {
			t.Fatalf("%q", r.Next)
		}
		e.run("roadmap again", block("specs/roadmap.md", "# Roadmap\nv4\n"))
		if r, _ := e.answer("no"); r.Next != "next: /sdd roadmap <input>" {
			t.Fatalf("%q", r.Next)
		}
		idx := e.read("specs/index.md") + "| LOGIN | features/login.md | draft | V1 | none | src/login |\n"
		e.run("spec add login", block("specs/features/login.md", featureText("LOGIN", "draft", "src/login"))+block("specs/index.md", idx))
		if r, _ := e.answer("yes"); r.Next != "next: /sdd spec-validate LOGIN" {
			t.Fatalf("%q", r.Next)
		}
		e2 := newEnv(t)
		r, err := e2.run("init")
		if err != nil || r.Confirm == nil {
			t.Fatalf("%v", err)
		}
		lines, _ := r.Confirm.Run(context.Background())
		if lines[len(lines)-1] != "next: /sdd roadmap <input>" || r.Confirm.Decline != "next: /sdd init" {
			t.Fatalf("%v %q", lines, r.Confirm.Decline)
		}
	})
	t.Run("SDD-114 spec-review and review", func(t *testing.T) {
		e := newEnv(t)
		e.project("ready")
		e.run("spec-review AUTH", "VERDICT: fail\n")
		r, _ := e.run("spec-review AUTH", "VERDICT: fail\n")
		if r.Next != "next: /sdd spec AUTH <change>" {
			t.Fatalf("%q", r.Next)
		}
		e.run("spec-review AUTH", "VERDICT: pass\n")
		if r, _ = e.answer("yes"); r.Next != "next: /sdd review" {
			t.Fatalf("%q", r.Next)
		}
		e.git.diff = "diff\n"
		if r, _ = e.run("review", "VERDICT: pass\n"); r.Next != "next: /sdd review" {
			t.Fatalf("%q", r.Next)
		}
	})
	t.Run("SDD-114 refusals, cancel and implement", func(t *testing.T) {
		e := newEnv(t)
		e.project("draft")
		r, err := e.run("implement AUTH")
		if err == nil || r.Next != "next: /sdd spec-validate AUTH" || e.adapter.calls() != 0 {
			t.Fatalf("%v %q", err, r.Next)
		}
		r, _ = e.run("spec-validate AUTH", "VERDICT: pass\n") // approval pending
		e.answer("no")
		e.adapter.err = context.Canceled
		if r, _ = e.run("spec-validate AUTH rules"); r.Next != "next: /sdd spec-validate AUTH rules" {
			t.Fatalf("%q", r.Next)
		}
		e.adapter.err = nil
		e.project("ready")
		e.git.statuses = [][]StatusEntry{{{Path: "src/auth/login.go"}}}
		if r, err = e.run("implement AUTH"); err == nil || r.Next != "next: git status" {
			t.Fatalf("%v %q", err, r.Next)
		}
		e.git.statuses = nil
		if r, err = e.run("implement AUTH", block("README.md", "x\n")); err == nil || r.Next != "next: /sdd implement AUTH" {
			t.Fatalf("%v %q", err, r.Next)
		}
		r, err = e.run("implement AUTH", block("src/auth/new.go", "package auth\n"))
		if err != nil || r.Report == nil || r.Next != "" || !strings.HasPrefix(r.Report.Next, "Next:") {
			t.Fatalf("implement keeps its own next line: %v %q", err, r.Next)
		}
	})
	t.Run("SDD-113 no next for the listing, status and a refusal for init", func(t *testing.T) {
		e := newEnv(t)
		e.project("draft")
		if r, _ := e.run(""); r.Next != "" {
			t.Fatal(r.Next)
		}
		e.partialProject("draft")
		if r, _ := e.run("spec-validate AUTH status"); r.Next != "" {
			t.Fatal(r.Next)
		}
		e2 := newEnv(t)
		if r, err := e2.run("spec-validate AUTH"); err == nil || r.Next != "next: /sdd init" {
			t.Fatalf("%v %q", err, r.Next)
		}
	})
	t.Run("SDD-114 partial passes", func(t *testing.T) {
		e := newEnv(t)
		e.partialProject("draft")
		r, _ := e.run("spec-validate AUTH rules", "VERDICT: pass\n")
		if r.Next != "next: /sdd spec-validate AUTH status" {
			t.Fatalf("%q", r.Next)
		}
	})
}

func TestSDD115_NoModelCallForHints(t *testing.T) {
	e := newEnv(t)
	e.project("draft")
	e.run("spec-validate AUTH", fixedAuth()+problems+"VERDICT: fail\n")
	e.answer("show")
	e.answer("open")
	e.answer("no")
	e.svc.Editor = e.editor
	e.vars["EDITOR"] = "ed"
	e.run("last")
	if e.adapter.calls() != 1 || strings.Count(string(e.hist.data), "\n") != 1 {
		t.Fatalf("SDD-115: one model call and one HIST record: %d %q", e.adapter.calls(), e.hist.data)
	}
	if strings.Contains(string(e.hist.data), "corrected-line") || strings.Contains(string(e.hist.data), "next:") {
		t.Fatal("SDD-115 history stores no text (HIST-3)")
	}
}

func TestSDD116_RejectionExplained(t *testing.T) {
	e := newEnv(t)
	e.project("draft")
	r, err := e.run("spec-validate AUTH", block("README.md", "x\n")+problems+"VERDICT: fail\n")
	if err == nil {
		t.Fatal("SDD-116 must reject")
	}
	text := err.Error()
	want(t, text, "rejected: ", "README.md", "not an allowed path", "\nnothing was written\n", "what to do: ")
	want(t, joined(r), "Problems:", "  1. no criteria")
	if r.Next != "next: /sdd spec AUTH <change>" || e.has("README.md") {
		t.Fatalf("SDD-116 next=%q", r.Next)
	}
	wantNot(t, text+joined(r), "x\n=== END")
}

func TestSDD117_118_DependencyProblems(t *testing.T) {
	e := newEnv(t)
	e.depProject()
	for _, sub := range []string{"spec-validate", "spec-review", "review"} {
		if !strings.Contains(instructions[sub], "[<ID>]") || !strings.Contains(instructions[sub], "Never return the file of a dependency feature") {
			t.Fatalf("SDD-117 instruction of %s", sub)
		}
	}
	deps := "=== PROBLEMS ===\n1. [CORE] CORE-3 does not define the lock file\n2. AUTH-2 has no criterion\n3. [X] odd\n=== END PROBLEMS ===\n"
	r, err := e.run("spec-validate AUTH", block("specs/features/core.md", "secret-core-text\n")+deps+"VERDICT: fail\n")
	if err == nil {
		t.Fatal("SDD-117 a dependency file must be rejected")
	}
	want(t, err.Error(), "rejected: specs/features/core.md belongs to dependency CORE", "nothing was written", "what to do: ")
	want(t, joined(r), "Problems:", "  1. AUTH-2 has no criterion", "  2. [X] odd", "Dependency problems:", "  1. CORE: CORE-3 does not define the lock file")
	wantNot(t, joined(r)+err.Error(), "secret-core-text")
	if r.Next != "next: /sdd spec CORE <change>" {
		t.Fatalf("SDD-118 %q", r.Next)
	}
	if e.read("specs/features/core.md") != featureText("CORE", "ready", "src/core") {
		t.Fatal("nothing written")
	}
	// SDD-118 only dependency problems: no Problems: line, verdict stays FAIL.
	r, _ = e.run("spec-validate AUTH", "=== PROBLEMS ===\n1. [CORE] x\n=== END PROBLEMS ===\nVERDICT: fail\n")
	wantNot(t, joined(r), "Problems:\n")
	want(t, joined(r), "FAIL", "Dependency problems:", "  1. CORE: x")
	if strings.Contains(strings.Join(r.Summary, "\n"), "\nProblems:") {
		t.Fatal("SDD-118 no own problems")
	}
}

func TestSDD119_120_ShortListAndShow(t *testing.T) {
	e := newEnv(t)
	e.project("ready")
	idx := e.read("specs/index.md") + "| LOGIN | features/login.md | draft | V1 | none | src/login |\n"
	r, err := e.run("spec add login", block("specs/features/login.md", featureText("LOGIN", "draft", "src/login"))+block("specs/index.md", idx))
	if err != nil || !r.Waiting || r.Diff != "" {
		t.Fatalf("SDD-119 no diff at the prompt: %v %q", err, r.Diff)
	}
	if len(r.Changes) != 2 || !strings.HasPrefix(r.Changes[0], "  new specs/features/login.md (+") || !strings.Contains(r.Changes[0], " -0)") ||
		!strings.HasPrefix(r.Changes[1], "  changed specs/index.md (+1 -0)") {
		t.Fatalf("SDD-119 %q", r.Changes)
	}
	calls := e.adapter.calls()
	s, err := e.answer("SHOW")
	if err != nil || !s.Waiting || !strings.Contains(s.Diff, "+ | LOGIN |") || s.Prompt == "" || s.Next != "" || e.adapter.calls() != calls || e.has("specs/features/login.md") {
		t.Fatalf("SDD-120 %v %+v", err, s)
	}
	if e.svc.AnswerRunsModel("show") || e.svc.AnswerRunsModel("open") {
		t.Fatal("SDD-121 show and open call no model")
	}
	e.answer("yes")
	if !e.has("specs/features/login.md") {
		t.Fatal("SDD-126 the same proposal is written after show")
	}
}

func TestSDD119_UnchangedAndRedoEdit(t *testing.T) {
	e := newEnv(t)
	e.project("draft")
	e.write("specs/roadmap.md", "# R\n")
	r, _ := e.run("roadmap x", block("specs/roadmap.md", "# R\n")+block("specs/decisions.md", "# Decisions\n\n- D-001 first\n- D-002 new\n"))
	want(t, strings.Join(r.Changes, "\n"), "  unchanged specs/roadmap.md", "  changed specs/decisions.md (+1 -0)")
	// after edit the short list is shown again for the edited proposal
	e.vars["EDITOR"] = "ed"
	e.editor.result = block("specs/decisions.md", "# Decisions\n\n- D-001 first\n- D-002 new\n- D-003 more\n")
	r, _ = e.answer("edit")
	if !r.Waiting || r.Diff != "" || len(r.Changes) != 1 || !strings.Contains(r.Changes[0], "(+2 -0)") {
		t.Fatalf("SDD-119 %+v", r)
	}
	// redo lists the new proposal's files
	r, _ = e.answer("redo more", block("specs/decisions.md", "# Decisions\n\n- D-001 first\n- D-009 z\n"))
	if !r.Waiting || len(r.Changes) != 1 || !strings.Contains(r.Changes[0], "specs/decisions.md") {
		t.Fatalf("SDD-119 %+v", r)
	}
}

func TestSDD121_Answers(t *testing.T) {
	e := newEnv(t)
	e.project("draft")
	e.run("spec-validate AUTH", fixedAuth()+problems+"VERDICT: fail\n")
	if got := strings.Join(e.svc.Answers(), ","); got != "yes,no,redo,edit,show,open" {
		t.Fatal(got)
	}
	r, _ := e.answer("maybe")
	want(t, joined(r), "yes | no | redo [feedback] | edit | show | open", "changed specs/features/auth.md")
}

func TestSDD122_123_124_LastResult(t *testing.T) {
	e := newEnv(t)
	e.project("draft")
	r, err := e.run("last")
	if err != nil || len(r.Lines) != 1 || r.Lines[0] != "no result yet; run a /sdd subcommand first" || r.Next != "" {
		t.Fatalf("SDD-124 %v %+v", err, r)
	}
	e.git.diff = "diff --git a\n"
	e.run("review", "A full answer\n=== PROBLEMS ===\n1. bad\n=== END PROBLEMS ===\nVERDICT: fail\n")
	calls := e.adapter.calls()
	r, _ = e.run("last")
	if len(r.Lines) != 1 || r.Lines[0] != "no editor: set VISUAL or EDITOR to open the result" || e.editor.called != 0 {
		t.Fatalf("SDD-124 %+v", r)
	}
	e.vars["EDITOR"], e.vars["VISUAL"] = "ed", "vis -w"
	e.editor.result = "edited text is ignored"
	r, err = e.run("last")
	if err != nil || r.Lines != nil || r.Next != "" || e.editor.called != 1 || e.editor.command != "vis -w" {
		t.Fatalf("SDD-122 %v %+v %q", err, r, e.editor.command)
	}
	want(t, e.editor.got, "A full answer", "── review: FAIL", "  1. bad")
	if e.adapter.calls() != calls || strings.Count(string(e.hist.data), "\n") != 1 {
		t.Fatal("SDD-122 no model call, no HIST record")
	}
	// SDD-123: a cancelled run keeps the previous result; a completed run replaces it
	e.adapter.err = context.Canceled
	e.run("review")
	e.adapter.err = nil
	e.run("last")
	want(t, e.editor.got, "A full answer")
	e.run("review", "Second answer\nVERDICT: pass\n")
	e.run("last")
	want(t, e.editor.got, "Second answer")
	wantNot(t, e.editor.got, "A full answer")
}

func TestSDD124_OpenAtApprovalAndEditorFailure(t *testing.T) {
	e := newEnv(t)
	e.project("draft")
	e.run("spec-validate AUTH", "Hidden check text\n"+fixedAuth()+problems+"VERDICT: fail\n")
	r, _ := e.answer("open")
	if !r.Waiting || r.Next != "" || e.editor.called != 0 || len(r.Lines) != 1 || !strings.HasPrefix(r.Lines[0], "no editor:") {
		t.Fatalf("SDD-124 %+v", r)
	}
	e.vars["EDITOR"] = "ed"
	r, _ = e.answer("open")
	if !r.Waiting || r.Next != "" || e.editor.called != 1 || len(r.Changes) == 0 {
		t.Fatalf("SDD-124 %+v", r)
	}
	want(t, e.editor.got, "Hidden check text", "AUTH-2 corrected-line", "── spec-validate AUTH: FAIL")
	e.editor.err = os.ErrInvalid
	if r, _ = e.answer("open"); !r.Waiting || !strings.HasPrefix(r.Lines[0], "the editor failed") {
		t.Fatalf("%+v", r)
	}
	if r, _ = e.answer("yes"); r.Next == "" || !e.has("specs/features/auth.md") {
		t.Fatalf("SDD-126 the proposal is unchanged after open: %+v", r)
	}
}

func TestSDD122_LastRefusedDuringRun(t *testing.T) {
	e := newEnv(t)
	e.project("draft")
	e.run("spec-validate AUTH", "VERDICT: pass\n")
	if _, err := e.run("last"); err == nil {
		t.Fatal("SDD-122 /sdd last is refused while an approval waits (SDD-40)")
	}
	e.answer("no")
	e2 := newEnv(t)
	if r, err := e2.run("last"); err == nil || r.Next != "next: /sdd init" {
		t.Fatalf("SDD-32 %v %q", err, r.Next)
	}
}

func TestSDD125_LastWritesNothingToTheProject(t *testing.T) {
	e := newEnv(t)
	e.project("draft")
	e.git.diff = "d\n"
	e.run("review", "ans\nVERDICT: pass\n")
	snap := func() string {
		var b strings.Builder
		filepath.Walk(e.dir, func(p string, i os.FileInfo, _ error) error {
			if !i.IsDir() {
				c, _ := os.ReadFile(p)
				b.WriteString(p + string(c))
			}
			return nil
		})
		return b.String()
	}
	before := snap()
	e.vars["EDITOR"] = "ed"
	e.run("last")
	if snap() != before {
		t.Fatal("SDD-125 nothing is written to the project")
	}
}

func TestSDD126_ShowOpenKeepProposal(t *testing.T) {
	e := newEnv(t)
	e.project("draft")
	e.vars["EDITOR"] = "ed"
	e.run("spec-validate AUTH", fixedAuth()+problems+"VERDICT: fail\n")
	e.answer("show")
	e.answer("open")
	if r, err := e.answer("yes"); err != nil || !strings.Contains(r.Lines[0], "specs/features/auth.md") ||
		!strings.Contains(e.read("specs/features/auth.md"), "AUTH-2 corrected-line") {
		t.Fatalf("SDD-126 %v %+v", err, r)
	}
}

func TestSDD117_PassIgnoresDependencyFileBlock(t *testing.T) {
	e := newEnv(t)
	e.depProject()
	r, err := e.run("spec-validate AUTH", block("specs/features/core.md", "x\n")+"VERDICT: pass\n")
	if err != nil || !r.Waiting || e.read("specs/features/core.md") != featureText("CORE", "ready", "src/core") {
		t.Fatalf("SDD-117 a pass is not rejected for a dependency block: %v %+v", err, r)
	}
}

func TestSDD114_EmptyInputNext(t *testing.T) {
	e := newEnv(t)
	e.project("draft")
	for _, sub := range []string{"roadmap", "spec"} {
		r, err := e.run(sub + " ")
		if err == nil || r.Next != "next: /sdd "+sub+" <input>" {
			t.Fatalf("SDD-114 %s: %v %q", sub, err, r.Next)
		}
	}
}

// TestSDD_IDLabelsIssue26 gives every issue #26 rule a label to grep (TEST-1).
func TestSDD_IDLabelsIssue26(t *testing.T) {
	for id, fn := range map[string]func(*testing.T){
		"SDD-113 every outcome ends with a next line":       TestSDD113_114_NextLines,
		"SDD-114 the next command comes from tool state":    TestSDD113_114_NextLines,
		"SDD-115 hints use no model call and no disk":       TestSDD115_NoModelCallForHints,
		"SDD-116 a rejection explains itself":               TestSDD116_RejectionExplained,
		"SDD-117 dependency files are never returned":       TestSDD117_118_DependencyProblems,
		"SDD-118 dependency problems are listed apart":      TestSDD117_118_DependencyProblems,
		"SDD-119 approval shows a short list":               TestSDD119_120_ShortListAndShow,
		"SDD-120 show prints the full diff":                 TestSDD119_120_ShortListAndShow,
		"SDD-121 show and open are approval answers":        TestSDD121_Answers,
		"SDD-122 /sdd last opens the last result":           TestSDD122_123_124_LastResult,
		"SDD-123 the last result is kept in memory":         TestSDD122_123_124_LastResult,
		"SDD-124 open uses the editor and reports problems": TestSDD124_OpenAtApprovalAndEditorFailure,
		"SDD-125 last writes nothing to the project":        TestSDD125_LastWritesNothingToTheProject,
		"SDD-126 show and open keep the proposal unchanged": TestSDD126_ShowOpenKeepProposal,
	} {
		t.Run(id, fn)
	}
}
