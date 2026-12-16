// Package test holds integration tests that use the real git (architecture: source tree).
package test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ninoamine/agent-factory/internal/app/configuration"
	"github.com/ninoamine/agent-factory/internal/app/execution"
	"github.com/ninoamine/agent-factory/internal/app/routing"
	"github.com/ninoamine/agent-factory/internal/app/sdd"
	"github.com/ninoamine/agent-factory/internal/infra/gitcli"
	"github.com/ninoamine/agent-factory/internal/infra/storage"
)

type promptRunner struct{ prompt string }

func (r *promptRunner) RunSDD(_ context.Context, _ configuration.Config, d routing.Decision, _ string, o execution.Output) execution.Record {
	r.prompt = d.Prompt
	o.Final("VERDICT: pass\n")
	return execution.Record{Status: execution.StatusSuccess}
}

type discard struct{}

func (discard) Chunk(string)  {}
func (discard) Final(string)  {}
func (discard) Notice(string) {}
func (discard) Error(string)  {}

// TestSDD142ReviewFromASubfolder runs /sdd review with the real git, from a
// project dir inside a larger repository (AC113).
func TestSDD142ReviewFromASubfolder(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	for _, name := range []string{"GIT_DIR", "GIT_WORK_TREE"} {
		t.Setenv(name, "")
		os.Unsetenv(name)
	}
	for _, c := range []struct{ name, file, key, val string }{
		{"plain", "x.go", "", ""},
		{"non-ASCII name", "é.go", "", ""},
		{"diff.noprefix", "x.go", "diff.noprefix", "true"},
		{"diff.mnemonicPrefix", "x.go", "diff.mnemonicPrefix", "true"},
	} {
		t.Run("SDD-142 "+c.name, func(t *testing.T) {
			root := t.TempDir()
			git := func(args ...string) {
				cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
				cmd.Dir = root
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("git %v: %v %s", args, err, out)
				}
			}
			put := func(rel, s string) {
				p := filepath.Join(root, rel)
				os.MkdirAll(filepath.Dir(p), 0o755)
				os.WriteFile(p, []byte(s), 0o644)
			}
			put("sub/specs/index.md", "| ID | File | Status |\n|---|---|---|\n| AUTH | features/auth.md | ready |\n")
			put("sub/specs/features/auth.md", "---\nid: AUTH\nstatus: ready\nmodules: [src]\n---\n# A\n")
			put("sub/src/"+c.file, "a\n")
			put("outside.txt", "a\n")
			git("init", "-q")
			if c.key != "" {
				git("config", c.key, c.val)
			}
			git("add", ".")
			git("commit", "-qm", "init")
			put("sub/src/"+c.file, "b\n")
			put("outside.txt", "OUTSIDE\n")

			r := &promptRunner{}
			cfg := configuration.Config{
				Models:     &configuration.ModelsFile{Providers: map[string]configuration.ProviderEntry{"p": {APIKey: "x"}}, Models: []configuration.ModelEntry{{ID: "m", Provider: "p"}}},
				Strategies: &configuration.StrategiesFile{Strategy: "cost", Commands: map[string]configuration.CommandAssignment{"/reason": {Enabled: true, Models: []string{"m"}}}},
				Unusable:   map[string]string{},
			}
			s := &sdd.Service{Dir: filepath.Join(root, "sub"), Files: storage.ProjectFiles{}, Git: gitcli.Git{}, Runner: r, Getenv: os.Getenv,
				Config: func() (configuration.Config, func()) { return cfg, func() {} }}
			if _, err := s.Run(context.Background(), "review", discard{}); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(r.prompt, "a/src/"+c.file) || strings.Contains(r.prompt, "outside.txt") || strings.Contains(r.prompt, "OUTSIDE") {
				t.Fatalf("wrong diff:\n%s", r.prompt)
			}
			if !strings.Contains(r.prompt, "=== specs/features/auth.md ===") {
				t.Fatal("the feature whose modules hold the change was not sent")
			}
		})
	}
}

// TestSDD41ReviewMovedFile moves a file out of a feature's modules with the
// real git (AC138).
func TestSDD41ReviewMovedFile(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	for _, name := range []string{"GIT_DIR", "GIT_WORK_TREE"} {
		t.Setenv(name, "")
		os.Unsetenv(name)
	}
	t.Run("SDD-41 the old path of a rename counts", func(t *testing.T) {
		root := t.TempDir()
		git := func(args ...string) {
			cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
			cmd.Dir = root
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v %s", args, err, out)
			}
		}
		put := func(rel, s string) {
			p := filepath.Join(root, rel)
			os.MkdirAll(filepath.Dir(p), 0o755)
			os.WriteFile(p, []byte(s), 0o644)
		}
		put("specs/index.md", "| ID | File | Status |\n|---|---|---|\n| AUTH | features/auth.md | ready |\n")
		put("specs/features/auth.md", "---\nid: AUTH\nstatus: ready\nmodules: [src]\n---\n# A\n")
		put("src/x.go", "a\nb\nc\n")
		put("other/keep", "k\n")
		git("init", "-q")
		git("add", ".")
		git("commit", "-qm", "init")
		git("mv", "src/x.go", "other/x.go")

		r := &promptRunner{}
		cfg := configuration.Config{
			Models:     &configuration.ModelsFile{Providers: map[string]configuration.ProviderEntry{"p": {APIKey: "x"}}, Models: []configuration.ModelEntry{{ID: "m", Provider: "p"}}},
			Strategies: &configuration.StrategiesFile{Strategy: "cost", Commands: map[string]configuration.CommandAssignment{"/reason": {Enabled: true, Models: []string{"m"}}}},
		}
		svc := &sdd.Service{Dir: root, Files: storage.ProjectFiles{}, Git: gitcli.Git{}, Runner: r,
			Config: func() (configuration.Config, func()) { return cfg, func() {} }, Getenv: func(string) string { return "" }}
		if _, err := svc.Run(context.Background(), "review", discard{}); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(r.prompt, "=== specs/features/auth.md ===") {
			t.Fatal(r.prompt)
		}
	})
}
