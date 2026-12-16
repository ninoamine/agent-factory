// Package gitcli runs the only external commands SDD may run (ARCH-12):
// `git diff HEAD`, the listing of untracked files and `git status`. No shell is used.
package gitcli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/ninoamine/agent-factory/internal/app/sdd"
)

// ErrNotRepo means the project dir is not inside a git repository (SDD-56).
var ErrNotRepo = sdd.ErrNotRepo

// ErrNoCommits means the repository has no commit, so HEAD does not exist (SDD-56).
var ErrNoCommits = sdd.ErrNoCommits

// Git implements the sdd.Git interface.
type Git struct{}

// Diff returns the output of `git diff HEAD --relative` run in dir, with the
// options of SDD-142 so the user's git config cannot change the paths.
func (Git) Diff(ctx context.Context, dir string) (string, error) {
	out, err := run(ctx, dir, "-c", "core.quotePath=false", "diff", "HEAD", "--relative", "--src-prefix=a/", "--dst-prefix=b/", "--no-ext-diff", "--no-color")
	return string(out), err
}

// Untracked lists untracked files that are not ignored, relative to dir.
func (Git) Untracked(ctx context.Context, dir string) ([]string, error) {
	out, err := run(ctx, dir, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return nil, err
	}
	var files []string
	for _, f := range strings.Split(string(out), "\x00") {
		if f != "" {
			files = append(files, f)
		}
	}
	return files, nil
}

// Status reports the dirty and ignored files among paths (SDD-108). Paths are
// relative to dir, and so are the results.
func (Git) Status(ctx context.Context, dir string, paths []string) ([]sdd.StatusEntry, error) {
	// These move the work tree away from where repoPrefix looks, which would
	// hide dirty files, so the check refuses instead (SDD-104).
	for _, name := range []string{"GIT_DIR", "GIT_WORK_TREE"} {
		if _, set := os.LookupEnv(name); set {
			return nil, fmt.Errorf("%s is set (an empty value counts too); run `unset %s` and retry", name, name)
		}
	}
	args := append([]string{"status", "--porcelain=v1", "-z", "--untracked-files=all", "--ignored", "--"}, paths...)
	out, err := run(ctx, dir, args...)
	if errors.Is(err, ErrNotRepo) && hasDotGit(dir) {
		// A broken work tree is not "no repository": refuse (SDD-104).
		return nil, fmt.Errorf("git says this is not a repository, but a .git exists here or above; repair or remove it")
	}
	if err != nil {
		return nil, err
	}
	prefix, err := repoPrefix(dir)
	if err != nil {
		return nil, err
	}
	var entries []sdd.StatusEntry
	fields := strings.Split(string(out), "\x00")
	for i := 0; i < len(fields); i++ {
		f := fields[i]
		if len(f) < 4 {
			continue
		}
		code, names := f[:2], []string{f[3:]}
		if strings.ContainsAny(code, "RC") && i+1 < len(fields) { // the old path follows
			i++
			names = append(names, fields[i])
		}
		// Only the asked paths are reported. Anything else means the root is
		// wrong (for example core.worktree) and the result cannot be trusted.
		if rel, ok := strings.CutPrefix(names[0], prefix); !ok || !matchesAny(rel, paths) {
			return nil, fmt.Errorf("git reports %s, which was not asked about; its paths cannot be trusted", names[0])
		}
		for _, n := range names {
			if rel, ok := strings.CutPrefix(n, prefix); ok && rel != "" {
				entries = append(entries, sdd.StatusEntry{Path: rel, Ignored: code == "!!"})
			}
		}
	}
	return entries, nil
}

// hasDotGit reports whether dir or a parent holds a .git that is not an empty directory.
func hasDotGit(dir string) bool {
	cur, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return true // cannot tell, so refuse (SDD-104)
	}
	for ; ; cur = filepath.Dir(cur) {
		p := filepath.Join(cur, ".git")
		if st, err := os.Lstat(p); err == nil {
			if entries, rerr := os.ReadDir(p); !st.IsDir() || rerr != nil || len(entries) > 0 {
				return true
			}
		}
		if filepath.Dir(cur) == cur {
			return false
		}
	}
}

// matchesAny reports whether the reported path is one of paths, inside one, or a
// folder or submodule holding one.
func matchesAny(rel string, paths []string) bool {
	rel = strings.TrimSuffix(rel, "/")
	for _, p := range paths {
		if rel == p || strings.HasPrefix(rel, p+"/") || strings.HasPrefix(p, rel+"/") {
			return true
		}
	}
	return false
}

// repoPrefix is dir relative to the work tree root, ending in "/", or "" at the
// root. Porcelain paths are relative to the root; finding it by looking for
// .git avoids running another command (ARCH-12).
func repoPrefix(dir string) (string, error) {
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", fmt.Errorf("resolving the project dir: %w", err)
	}
	for cur := real; ; cur = filepath.Dir(cur) {
		if _, err := os.Lstat(filepath.Join(cur, ".git")); err == nil {
			rel, err := filepath.Rel(cur, real)
			if err != nil || rel == "." {
				return "", err
			}
			return filepath.ToSlash(rel) + "/", nil
		}
		if filepath.Dir(cur) == cur {
			return "", fmt.Errorf("cannot find the root of the git work tree")
		}
	}
}

// gitEnv is the environment of every git call: C messages are matched in run;
// no optional locks, so git state is never touched (SDD-58); paths are names,
// not patterns.
func gitEnv() []string {
	return append(os.Environ(), "LC_ALL=C", "GIT_OPTIONAL_LOCKS=0", "GIT_LITERAL_PATHSPECS=1")
}

func run(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = gitEnv()
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if strings.Contains(msg, "not a git repository") || strings.Contains(msg, "Not a git repository") {
			return nil, ErrNotRepo
		}
		if strings.Contains(msg, "ambiguous argument 'HEAD'") || strings.Contains(msg, "bad revision 'HEAD'") || strings.Contains(msg, "unknown revision") {
			return nil, ErrNoCommits
		}
		return nil, fmt.Errorf("running git %s: %w: %s", args[0], err, msg)
	}
	return stdout.Bytes(), nil
}
