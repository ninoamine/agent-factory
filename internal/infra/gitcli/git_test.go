package gitcli

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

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
