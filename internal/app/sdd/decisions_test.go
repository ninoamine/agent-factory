package sdd

import (
	"strings"
	"testing"
	"time"
)

var day = time.Date(2026, 12, 13, 23, 59, 0, 0, time.Local)

func decEnv(t *testing.T, content string) *env {
	e := newEnv(t)
	e.project("ready")
	e.svc.Now = func() time.Time { return day }
	e.write("specs/decisions.md", content)
	e.write("specs/templates/change.md", "# CHANGE\n")
	return e
}

func change(extra string) string {
	return block("specs/features/auth.md", featureText("AUTH", "ready", "src/auth")+"- AUTH-2 x\n") + extra
}

const two = "# Decisions\n\n- D-001 2026-01-01 a\n- D-002 2026-01-02 b\n"

func TestSDD127_128_129_133_AppendsNextIDWithDate(t *testing.T) { // AC88
	e := decEnv(t, two)
	if p := instructions["roadmap"] + instructions["spec-change"]; strings.Count(p, "=== DECISIONS ===") < 2 || !strings.Contains(p, "Give no id, date") {
		t.Fatal("SDD-127 instructions must describe the block")
	}
	r, err := e.run("spec AUTH add x", change(decisionBlock("Use JWT (stateless)")+"D-009 2030-01-01 ignored text\n"))
	if err != nil || !r.Waiting {
		t.Fatalf("%v", err)
	}
	if got := strings.Join(r.Changes, "\n"); !strings.Contains(got, "changed specs/decisions.md (+1 -0)") {
		t.Fatalf("SDD-133 %q", got)
	}
	if e.read("specs/decisions.md") != two {
		t.Fatal("nothing is written before approval")
	}
	e.answer("yes")
	want := two + "- D-003 2026-12-13 Use JWT (stateless)\n"
	if got := e.read("specs/decisions.md"); got != want {
		t.Fatalf("got %q", got)
	}
}

func TestSDD128_ModelIDAndDateAreText(t *testing.T) { // AC89
	e := decEnv(t, two)
	e.run("spec AUTH add x", change(decisionBlock("D-009 2030-01-01 Use JWT")))
	e.answer("yes")
	if !strings.HasSuffix(e.read("specs/decisions.md"), "- D-003 2026-12-13 D-009 2030-01-01 Use JWT\n") {
		t.Fatal(e.read("specs/decisions.md"))
	}
	e = decEnv(t, "| ID | Decision | Status |\n|---|---|---|\n| D-060 | a | decided |\n")
	e.run("roadmap x", block("specs/roadmap.md", "# R\n")+decisionBlock("x"))
	e.answer("yes")
	if !strings.HasSuffix(e.read("specs/decisions.md"), "| D-061 | x (2026-12-13) | decided |\n") {
		t.Fatal(e.read("specs/decisions.md"))
	}
	e = decEnv(t, "# Decisions\n")
	e.run("roadmap x", block("specs/roadmap.md", "# R\n")+decisionBlock("x"))
	e.answer("yes")
	if !strings.Contains(e.read("specs/decisions.md"), "- D-001 2026-12-13 x\n") {
		t.Fatal(e.read("specs/decisions.md"))
	}
}

func TestSDD129_NoFinalNewlineAndOrder(t *testing.T) { // AC90
	e := decEnv(t, "# Decisions\n- D-001 a")
	e.run("roadmap x", block("specs/roadmap.md", "# R\n")+decisionBlock("one", "  two  ", ""))
	e.answer("yes")
	want := "# Decisions\n- D-001 a\n- D-002 2026-12-13 one\n- D-003 2026-12-13 two\n"
	if got := e.read("specs/decisions.md"); got != want {
		t.Fatalf("got %q", got)
	}
}

func TestSDD129_InsertsAfterLastEntryLine(t *testing.T) { // AC91a
	tpl := "# D\n\n| ID | Decision | Status |\n|---|---|---|\n| D-001 | a | decided |\n| D-060 | b | decided |\n \n## Template for new entries\n \n`| D-0NN | <one-line decision> | decided/proposed |`\n"
	e := decEnv(t, tpl)
	e.run("roadmap x", block("specs/roadmap.md", "# R\n")+decisionBlock("x"))
	e.answer("yes")
	want := strings.Replace(tpl, "| D-060 | b | decided |\n", "| D-060 | b | decided |\n| D-061 | x (2026-12-13) | decided |\n", 1)
	if got := e.read("specs/decisions.md"); got != want {
		t.Fatalf("got %q", got)
	}
}

func TestSDD130_NoEntryLeavesFileUntouched(t *testing.T) { // AC91
	for _, extra := range []string{"", "=== DECISIONS ===\n\n=== END DECISIONS ===\n"} {
		e := decEnv(t, two)
		r, err := e.run("spec AUTH add x", change(extra))
		if err != nil || strings.Contains(joined(r), "decisions.md") {
			t.Fatalf("%v %q", err, joined(r))
		}
		e.answer("yes")
		if e.read("specs/decisions.md") != two {
			t.Fatal("the file must be byte-identical")
		}
	}
}

func TestSDD131_BadEntryRejectsWhole(t *testing.T) { // AC92, AC93a
	for name, extra := range map[string]string{
		"pipe":      decisionBlock("a | b"),
		"bare id":   decisionBlock("D-007"),
		"padded id": decisionBlock("  D-7  "),
		"two":       decisionBlock("a") + decisionBlock("b"),
		"unclosed":  "=== DECISIONS ===\na\n",
	} {
		e := decEnv(t, two)
		r, err := e.run("spec AUTH add x", change(extra))
		if err == nil || r.Waiting {
			t.Fatalf("%s: %v", name, err)
		}
		if strings.Contains(e.read("specs/features/auth.md"), "AUTH-2") || e.read("specs/decisions.md") != two {
			t.Fatalf("%s: nothing may be written", name)
		}
	}
	e := decEnv(t, two)
	if _, err := e.run("spec-validate AUTH", "=== DECISIONS ===\na\n=== END DECISIONS ===\nVERDICT: pass\n"); err == nil {
		t.Fatal("a DECISIONS block is only allowed in roadmap and spec <id>")
	}
	e = decEnv(t, two)
	e.run("spec AUTH add x", change(decisionBlock("D-007 reuse the cache")))
	e.answer("yes")
	if !strings.HasSuffix(e.read("specs/decisions.md"), "- D-003 2026-12-13 D-007 reuse the cache\n") {
		t.Fatal(e.read("specs/decisions.md"))
	}
}

func TestSDD132_RewriteRejectedWithFirstDifferingLine(t *testing.T) { // AC93
	e := decEnv(t, two)
	_, err := e.run("spec AUTH add x", change(block("specs/decisions.md", strings.Replace(two, "b\n", "CHANGED\n", 1))))
	if err == nil || !strings.Contains(err.Error(), "line 4 on disk: - D-002 2026-01-02 b") || !strings.Contains(err.Error(), "line 4 proposed: - D-002 2026-01-02 CHANGED") {
		t.Fatalf("%v", err)
	}
	for _, content := range []string{two + "- D-003 x\n", two} {
		e = decEnv(t, two)
		_, err = e.run("spec AUTH add x", change(block("specs/decisions.md", content)))
		if err == nil || !strings.Contains(err.Error(), "send new decision entries") || e.read("specs/decisions.md") != two {
			t.Fatalf("%v", err)
		}
	}
	e = decEnv(t, two)
	_, err = e.run("spec AUTH add x", change(block("specs/decisions.md", "# Decisions\n")))
	if err == nil || !strings.Contains(err.Error(), "line 3 on disk: - D-001 2026-01-01 a") || !strings.Contains(err.Error(), "line 3 proposed: ") {
		t.Fatalf("%v", err)
	}
}

func TestSDD133_134_EditShowsEntriesAndRecomputes(t *testing.T) { // AC94
	e := decEnv(t, two)
	e.vars["EDITOR"] = "ed"
	e.run("spec AUTH add x", change(decisionBlock("one")))
	e.editor.result = change(decisionBlock("one", "two"))
	r, err := e.answer("edit")
	if err != nil || !r.Waiting || !strings.Contains(strings.Join(r.Changes, "\n"), "specs/decisions.md (+2 -0)") {
		t.Fatalf("%v %+v", err, r)
	}
	if shown := e.editor.got; !strings.Contains(shown, "=== DECISIONS ===\none\n=== END DECISIONS ===") || strings.Contains(shown, "specs/decisions.md") {
		t.Fatalf("SDD-133 edit shows the entries, not the file: %q", shown)
	}
	e.answer("yes")
	if !strings.HasSuffix(e.read("specs/decisions.md"), "- D-003 2026-12-13 one\n- D-004 2026-12-13 two\n") {
		t.Fatal(e.read("specs/decisions.md"))
	}
}

func TestSDD134_DateIsTheBuildDate(t *testing.T) { // AC93b
	e := decEnv(t, two)
	e.run("spec AUTH add x", change(decisionBlock("one")))
	e.svc.Now = func() time.Time { return day.Add(2 * time.Hour) }
	e.answer("yes")
	if !strings.HasSuffix(e.read("specs/decisions.md"), "- D-003 2026-12-13 one\n") {
		t.Fatal(e.read("specs/decisions.md"))
	}
}

func TestSDD135_RoadmapSameFormat(t *testing.T) { // AC95
	e := decEnv(t, two)
	e.run("roadmap x", decisionBlock("r1"))
	e.answer("yes")
	if !strings.HasSuffix(e.read("specs/decisions.md"), "- D-003 2026-12-13 r1\n") {
		t.Fatal(e.read("specs/decisions.md"))
	}
}

func TestSDD45_46_64_DecisionsNeverAFileBlock(t *testing.T) {
	e := decEnv(t, two)
	if _, err := e.run("roadmap x", block("specs/decisions.md", two+"- D-003 z\n")); err == nil {
		t.Fatal("SDD-45 a file block for decisions.md must be rejected")
	}
	if e.read("specs/decisions.md") != two {
		t.Fatal("nothing may be written")
	}
}

func TestSDD45_61_DiffBlockNotLostBesideDecisions(t *testing.T) {
	diff := "=== FILE: specs/roadmap.md ===\ndiff --git a/x b/x\n--- a/x\n+++ b/x\n@@ -1 +1 @@\n-a\n+b\n=== END FILE ===\n"
	e := decEnv(t, two)
	if r, err := e.run("roadmap x", diff+decisionBlock("d")); err == nil || r.Waiting {
		t.Fatalf("a diff block must reject the whole proposal: %v", err)
	}
	e = decEnv(t, two)
	if r, err := e.run("roadmap x", decisionBlock("d")+"=== FILE: specs/roadmap.md ===\nx\n"); err == nil || r.Waiting {
		t.Fatalf("an unclosed block must reject the whole proposal: %v", err)
	}
	if e.read("specs/decisions.md") != two {
		t.Fatal("nothing may be written")
	}
}

func TestSDD131_BlockRefusedInNonWritingSubcommands(t *testing.T) {
	e := decEnv(t, two)
	for _, cmd := range []string{"spec-validate AUTH rules", "spec-review AUTH"} {
		if _, err := e.run(cmd, "=== DECISIONS ===\nx\n=== END DECISIONS ===\nVERDICT: fail\n"); err == nil || !strings.Contains(err.Error(), "DECISIONS") {
			t.Fatalf("%s: %v", cmd, err)
		}
	}
}

func TestSDD129_KeepsCRLF(t *testing.T) {
	e := decEnv(t, "# D\r\n- D-001 a")
	e.run("roadmap x", decisionBlock("n"))
	e.answer("yes")
	if got := e.read("specs/decisions.md"); got != "# D\r\n- D-001 a\r\n- D-002 2026-12-13 n\r\n" {
		t.Fatalf("got %q", got)
	}
}
