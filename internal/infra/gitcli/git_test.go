package gitcli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ninoamine/agent-factory/internal/app/sdd"
)

func TestSDD56_NotARepo(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(t.TempDir()))
	if _, err := (Git{}).Diff(context.Background(), t.TempDir()); !errors.Is(err, sdd.ErrNotRepo) {
		t.Fatalf("want ErrNotRepo, got %v", err)
	}
}

func TestSDD56_DiffAndUntracked(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	run := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	run("init", "-q")
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\n"), 0o644)
	run("add", "a.txt")
	run("commit", "-q", "-m", "init")
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("two\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "new.txt"), []byte("n\n"), 0o644)
	os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("ignored.txt\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "ignored.txt"), []byte("i\n"), 0o644)

	diff, err := (Git{}).Diff(context.Background(), dir)
	if err != nil || !strings.Contains(diff, "+two") {
		t.Fatalf("%q %v", diff, err)
	}
	un, err := (Git{}).Untracked(context.Background(), dir)
	if err != nil || strings.Join(un, ",") != ".gitignore,new.txt" {
		t.Fatalf("untracked must skip ignored files: %v %v", un, err)
	}
}

func TestSDD142_DiffPathsAreRelativeToTheProjectDir(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	root := t.TempDir()
	run := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	os.MkdirAll(filepath.Join(root, "sub", "src"), 0o755)
	os.WriteFile(filepath.Join(root, "sub", "src", "x.go"), []byte("a\n"), 0o644)
	os.WriteFile(filepath.Join(root, "outside.txt"), []byte("a\n"), 0o644)
	run("init", "-q")
	run("add", ".")
	run("commit", "-q", "-m", "init")
	os.WriteFile(filepath.Join(root, "sub", "src", "x.go"), []byte("b\n"), 0o644)
	os.WriteFile(filepath.Join(root, "outside.txt"), []byte("b\n"), 0o644)
	diff, err := (Git{}).Diff(context.Background(), filepath.Join(root, "sub"))
	if err != nil || !strings.Contains(diff, "diff --git a/src/x.go b/src/x.go") || strings.Contains(diff, "outside.txt") {
		t.Fatalf("%q %v", diff, err)
	}
}

func TestSDD56_NoCommits(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	cmd := exec.Command("git", "init", "-q")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if _, err := (Git{}).Diff(context.Background(), dir); !errors.Is(err, sdd.ErrNoCommits) {
		t.Fatalf("want ErrNoCommits, got %v", err)
	}
}

func TestSDD108_Status(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	root := t.TempDir()
	dir := filepath.Join(root, "proj") // the project dir is below the repo root
	run := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	write := func(rel, text string) {
		p := filepath.Join(dir, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(text), 0o644)
	}
	run("init", "-q")
	write(".gitignore", "*.env\n")
	write("src/clean.go", "c\n")
	write("src/mod.go", "one\n")
	run("add", ".")
	got, err := (Git{}).Status(context.Background(), dir, []string{"src"})
	if err != nil || len(got) != 2 { // staged files in a repo with no commit are dirty
		t.Fatalf("%v %v", got, err)
	}
	run("commit", "-q", "-m", "init")
	write("src/mod.go", "two\n")
	write("src/new [1].go", "n\n")
	write("src/x.env", "s\n")
	write("other.txt", "o\n")
	got, err = (Git{}).Status(context.Background(), dir, []string{"src", "src/absent.go"})
	want := []sdd.StatusEntry{{Path: "src/mod.go"}, {Path: "src/new [1].go"}, {Path: "src/x.env", Ignored: true}}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("%v %v", got, err)
	}
}

func TestSDD104_StatusNotARepo(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(t.TempDir()))
	if _, err := (Git{}).Status(context.Background(), t.TempDir(), []string{"src"}); !errors.Is(err, sdd.ErrNotRepo) {
		t.Fatalf("want ErrNotRepo, got %v", err)
	}
}

func TestSDD104_StatusRefusesRelocatedRepo(t *testing.T) {
	for _, name := range []string{"GIT_DIR", "GIT_WORK_TREE"} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(name, t.TempDir())
			_, err := (Git{}).Status(context.Background(), t.TempDir(), []string{"src"})
			if err == nil || errors.Is(err, sdd.ErrNotRepo) || !strings.Contains(err.Error(), name) {
				t.Fatalf("want a refusal naming %s, got %v", name, err)
			}
		})
	}
}

// initRepo makes a repository in a new dir and returns a git runner for it.
func initRepo(t *testing.T) (string, func(...string)) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	run := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	run("init", "-q")
	return dir, run
}

func TestSDD104_StatusRefusesEmptyGitDir(t *testing.T) {
	t.Setenv("GIT_DIR", "")
	_, err := (Git{}).Status(context.Background(), t.TempDir(), []string{"src"})
	if err == nil || errors.Is(err, sdd.ErrNotRepo) || !strings.Contains(err.Error(), "unset GIT_DIR") {
		t.Fatalf("want a refusal, got %v", err)
	}
}

// core.worktree moves the work tree away from the folder holding .git, so the
// reported paths no longer match the asked ones.
func TestSDD104_StatusRefusesMovedWorkTree(t *testing.T) {
	write := func(p string) {
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("a\n"), 0o644)
	}
	t.Run("below .git", func(t *testing.T) {
		root, run := initRepo(t)
		proj := filepath.Join(root, "proj")
		write(filepath.Join(proj, "sub", "a.go"))
		run("config", "core.worktree", proj)
		got, err := (Git{}).Status(context.Background(), proj, []string{"sub"})
		if err == nil || !strings.Contains(err.Error(), "cannot be trusted") {
			t.Fatalf("want a refusal, got %v %v", got, err)
		}
	})
	t.Run("above .git", func(t *testing.T) {
		root, run := initRepo(t) // the project dir holds .git
		parent := filepath.Dir(root)
		write(filepath.Join(root, "sub", "a.go"))
		run("config", "core.worktree", parent)
		got, err := (Git{}).Status(context.Background(), root, []string{"sub"})
		if err == nil || !strings.Contains(err.Error(), "cannot be trusted") {
			t.Fatalf("want a refusal, got %v %v", got, err)
		}
	})
}

func TestSDD58_StatusDoesNotRewriteTheIndex(t *testing.T) {
	dir, run := initRepo(t)
	file := filepath.Join(dir, "a.txt")
	os.WriteFile(file, []byte("a\n"), 0o644)
	run("add", "a.txt")
	run("commit", "-q", "-m", "init")
	// a stale timestamp makes a plain `git status` refresh the index
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(file, old, old); err != nil {
		t.Fatal(err)
	}
	index := filepath.Join(dir, ".git", "index")
	before, _ := os.ReadFile(index)
	if _, err := (Git{}).Status(context.Background(), dir, []string{"a.txt"}); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.ReadFile(index); !bytes.Equal(before, after) {
		t.Fatal("SDD-58: git status must not change git state")
	}
}

func TestSDD104_GitRunsWithCMessages(t *testing.T) {
	t.Setenv("LC_ALL", "fr_FR.UTF-8")
	if env := gitEnv(); env[len(env)-3] != "LC_ALL=C" {
		t.Fatalf("the not-a-repository message must be in English: %v", env[len(env)-3:])
	}
}

func TestSDD104_StatusRefusesBrokenWorkTree(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".git"), []byte("gitdir: /nonexistent/wt\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := Git{}.Status(context.Background(), dir, []string{"src"})
	if err == nil || errors.Is(err, ErrNotRepo) {
		t.Fatalf("SDD-104: a broken work tree must refuse, got %v", err)
	}
}

func TestSDD104_UnresolvableDirCountsAsARepo(t *testing.T) {
	if !hasDotGit(filepath.Join(t.TempDir(), "gone")) {
		t.Fatal("SDD-104: a dir that cannot be resolved must refuse")
	}
}
