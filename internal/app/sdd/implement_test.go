package sdd

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ninoamine/agent-factory/internal/infra/storage"
)

func implEnv(t *testing.T) *env {
	e := newEnv(t)
	e.project("ready")
	e.write("src/auth/a.go", "package auth\n\nvar a = 1\n")
	return e
}

const newA = "package auth\n\nvar a = 2\n"

func dirty(paths ...string) (out []StatusEntry) {
	for _, p := range paths {
		out = append(out, StatusEntry{Path: p})
	}
	return out
}

func TestSDD101_105_106_107_110_112_WritesWithoutApproval(t *testing.T) {
	e := implEnv(t)
	r, err := e.run("implement AUTH", block("src/auth/new.go", "package auth\n\nvar n = 1\n")+block("src/auth/a.go", newA))
	if err != nil || r.Waiting || r.Prompt != "" || r.Diff != "" || r.Summary != nil || r.Report == nil {
		t.Fatalf("%+v %v", r, err)
	}
	p := r.Report
	want := "  created src/auth/new.go (+3 -0)\n  modified src/auth/a.go (+1 -1)"
	if strings.Join(p.Files, "\n") != want || p.Failed || p.Warning != "" ||
		!strings.HasPrefix(p.Header, "── implement AUTH: written ─") ||
		p.Next != "Next: run your tests, review with git diff, undo with git restore (delete created files), then /sdd spec-review AUTH" {
		t.Fatalf("%+v", p)
	}
	if e.read("src/auth/a.go") != newA || e.svc.Active() != "" || e.svc.Answers() != nil {
		t.Fatal("written, and nothing waits")
	}
	h := string(e.hist.data)
	if strings.Count(h, "\n") != 1 || !strings.Contains(h, `"implement"`) || strings.Contains(h, "a.go") {
		t.Fatalf("SDD-110: %q", h)
	}
}

func TestSDD101_OtherSubcommandsStillAsk(t *testing.T) {
	e := implEnv(t)
	e.project("draft")
	r, err := e.run("spec-validate AUTH", "VERDICT: pass")
	if err != nil || !r.Waiting || !strings.HasPrefix(r.Prompt, "Write these files?") || r.Report != nil {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestSDD102_DirtyModulesRefuseBeforeTheModel(t *testing.T) {
	e := implEnv(t)
	e.git.statuses = [][]StatusEntry{{{Path: "src/auth/a.go"}, {Path: "src/auth/new.go"}, {Path: "README.md"}, {Path: "src/auth/.env", Ignored: true}}}
	_, err := e.run("implement AUTH")
	msg := errText(err)
	if !strings.Contains(msg, "src/auth/a.go") || !strings.Contains(msg, "src/auth/new.go") || !strings.Contains(msg, "commit or stash") ||
		strings.Contains(msg, "README.md") || strings.Contains(msg, ".env") {
		t.Fatal(msg)
	}
	if e.adapter.calls() != 0 || len(e.hist.data) != 0 || e.svc.Active() != "" {
		t.Fatal("no model call, no history, lock released")
	}
}

func TestSDD103_RejectsWholeProposal(t *testing.T) {
	for name, c := range map[string]struct {
		after []StatusEntry
		reply string
		want  string
	}{
		"readme":  {reply: block("README.md", "x\n"), want: "README.md"},
		"escape":  {reply: block("../x", "x\n"), want: "../x"},
		"git":     {reply: block(".git/config", "x\n"), want: ".git/config"},
		"delete":  {reply: "=== DELETE: src/auth/a.go ===\n", want: "src/auth/a.go"},
		"changed": {after: dirty("src/auth/a.go"), reply: block("src/auth/a.go", newA), want: "commit or stash"},
		"ignored": {after: []StatusEntry{{Path: "src/auth/.env", Ignored: true}}, reply: block("src/auth/.env", "x\n"), want: "cannot restore"},
	} {
		e := implEnv(t)
		e.write("src/auth/.env", "secret\n")
		e.git.statuses = [][]StatusEntry{nil, c.after}
		r, err := e.run("implement AUTH", block("src/auth/ok.go", "package auth\n")+c.reply)
		if !strings.Contains(errText(err), c.want) || r.Report != nil || r.Waiting {
			t.Fatalf("%s: %+v %v", name, r, err)
		}
		if e.has("src/auth/ok.go") || e.read("src/auth/.env") != "secret\n" {
			t.Fatalf("%s: nothing may be written", name)
		}
	}
}

func TestSDD103_NewIgnoredFileIsCreated(t *testing.T) {
	e := implEnv(t)
	e.git.statuses = [][]StatusEntry{nil, {{Path: "src/auth/cache.txt", Ignored: true}}}
	if r, err := e.run("implement AUTH", block("src/auth/cache.txt", "c\n")); err != nil || r.Report == nil || !e.has("src/auth/cache.txt") {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestSDD104_107_NotARepoWarns(t *testing.T) {
	e := implEnv(t)
	e.git.statusErr = ErrNotRepo
	r, err := e.run("implement AUTH", block("src/auth/a.go", newA))
	if err != nil || r.Report == nil || r.Report.Warning != noGitWarning || r.Report.Next != "Next: run your tests, then /sdd spec-review AUTH" {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestSDD104_GitUnavailableRefuses(t *testing.T) {
	e := implEnv(t)
	e.git.statusErr = errors.New("exec: git: not found")
	if _, err := e.run("implement AUTH"); !strings.Contains(errText(err), "git: not found") || e.adapter.calls() != 0 {
		t.Fatal(err)
	}
	e = implEnv(t)
	e.adapter.during = func() { e.git.statusErr = errors.New("boom") }
	if _, err := e.run("implement AUTH", block("src/auth/a.go", newA)); !strings.Contains(errText(err), "boom") || e.read("src/auth/a.go") == newA {
		t.Fatal(err)
	}
}

type failingFiles struct {
	storage.ProjectFiles
	fail string
}

func (f failingFiles) WriteAtomic(ctx context.Context, path string, data []byte) error {
	if filepath.Base(path) == f.fail {
		return fs.ErrPermission
	}
	return f.ProjectFiles.WriteAtomic(ctx, path, data)
}

func TestSDD105_106_StopsAtFirstFailure(t *testing.T) {
	e := implEnv(t)
	e.svc.Files = failingFiles{fail: "two.go"}
	r, err := e.run("implement AUTH", block("src/auth/one.go", "1\n")+block("src/auth/two.go", "2\n")+block("src/auth/three.go", "3\n"))
	if err != nil || r.Report == nil || !r.Report.Failed || !strings.HasPrefix(r.Report.Header, "── implement AUTH: write failed ─") {
		t.Fatalf("%+v %v", r, err)
	}
	want := "  created src/auth/one.go (+1 -0)\n  not written src/auth/two.go: permission denied\n  not written src/auth/three.go"
	if got := strings.Join(r.Report.Files, "\n"); got != want || e.has("src/auth/three.go") {
		t.Fatal(got)
	}
}

func TestSDD105_UnchangedFileIsNotWritten(t *testing.T) {
	e := implEnv(t)
	p := filepath.Join(e.dir, "src/auth/a.go")
	before, _ := os.Stat(p)
	r, err := e.run("implement AUTH", block("src/auth/a.go", "package auth\n\nvar a = 1\n"))
	after, _ := os.Stat(p)
	if err != nil || r.Report.Files[0] != "  unchanged src/auth/a.go" || !os.SameFile(before, after) {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestSDD108_ChecksModulesThenProposedPaths(t *testing.T) {
	e := implEnv(t)
	if _, err := e.run("implement AUTH", block("src/auth/a.go", newA)); err != nil {
		t.Fatal(err)
	}
	got := e.git.statusPaths
	if len(got) != 2 || strings.Join(got[0], ",") != "src/auth" || strings.Join(got[1], ",") != "src/auth/a.go" {
		t.Fatal(got)
	}
}

func TestSDD87_109_HiddenContentIsNeverShown(t *testing.T) {
	e := implEnv(t)
	r, err := e.run("implement AUTH", block("src/auth/a.go", "SECRETLINE\n")+block("README.md", "x\n"))
	all := e.out.String() + joined(r) + errText(err)
	if !strings.Contains(all, "=== FILE: src/auth/a.go === (content hidden)\n") || strings.Contains(all, "SECRETLINE") {
		t.Fatal(all)
	}
}

func TestSDD111_CancelWritesNothing(t *testing.T) {
	e := implEnv(t)
	e.adapter.err = context.Canceled
	r, err := e.run("implement AUTH", block("src/auth/a.go", newA))
	if r.Report != nil || e.read("src/auth/a.go") == newA || e.svc.Active() != "" {
		t.Fatalf("%+v %v", r, err)
	}
}
