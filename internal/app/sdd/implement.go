package sdd

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// Report is the write report of implement, in separate parts so the screen
// never finds them by matching text (SDD-106, SDD-112).
type Report struct {
	Header  string
	Failed  bool // a write failed
	Files   []string
	Warning string // set outside a git work tree (SDD-104)
	Next    string
	Footer  string
}

// StatusEntry is one path `git status` reports, relative to the project dir.
// A directory ends with "/". Every entry that is not ignored is dirty.
type StatusEntry struct {
	Path    string
	Ignored bool
}

const noGitWarning = "warning: not a git repository; files were written with no git safety net"

// covers reports whether the entry is rel or a directory or submodule holding it.
func (e StatusEntry) covers(rel string) bool {
	p := strings.TrimSuffix(e.Path, "/")
	return rel == p || strings.HasPrefix(rel, p+"/")
}

// gitStatus runs the SDD-108 check. notRepo is true outside a git work tree,
// where there is nothing to check; any other failure is an error (SDD-104).
func (s *Service) gitStatus(ctx context.Context, paths []string) (entries []StatusEntry, notRepo bool, err error) {
	entries, err = s.Git.Status(ctx, s.Dir, paths)
	switch {
	case errors.Is(err, ErrNotRepo):
		return nil, true, nil
	case ctx.Err() != nil:
		return nil, false, errors.New("cancelled; nothing was written")
	case err != nil:
		return nil, false, fmt.Errorf("git cannot check for uncommitted changes, so nothing was written: %w", err)
	}
	return entries, false, nil
}

// checkClean refuses implement before the model call when a file under the
// feature's modules is dirty (SDD-102).
func (s *Service) checkClean(ctx context.Context, modules []string) error {
	var paths []string
	for _, m := range modules {
		if rel, err := cleanRel(m); err == nil {
			paths = append(paths, rel)
		}
	}
	if len(paths) == 0 { // without paths git would check the whole repository
		return nil
	}
	entries, _, err := s.gitStatus(ctx, paths)
	if err != nil {
		return err
	}
	var dirty []string
	for _, e := range entries {
		if !e.Ignored && underAny(strings.TrimSuffix(e.Path, "/"), paths) {
			dirty = append(dirty, e.Path)
		}
	}
	if len(dirty) > 0 {
		return withNext(fmt.Errorf("uncommitted changes under the feature's modules; commit or stash them first:\n  %s", strings.Join(dirty, "\n  ")), "git status")
	}
	return nil
}

// apply writes a checked implement proposal without approval (SDD-101,
// SDD-103, SDD-105).
func (s *Service) apply(ctx context.Context, j *job, files []File) (Reply, error) {
	paths := make([]string, len(files))
	for i, f := range files {
		paths[i] = f.Path
	}
	entries, notRepo, err := s.gitStatus(ctx, paths)
	if err != nil {
		return Reply{}, err
	}
	var bad []string
	dirty := false
	for _, f := range files {
		for _, e := range entries {
			if !e.covers(f.Path) {
				continue
			}
			switch {
			case !e.Ignored:
				dirty = true
				bad = append(bad, f.Path+" (has uncommitted changes; commit or stash it first)")
			case s.exists(f.Path):
				bad = append(bad, f.Path+" (existing git-ignored file: git cannot restore it)")
			default:
				continue
			}
			break
		}
	}
	if len(bad) > 0 {
		re := &rejectErr{reason: "offending paths:\n  " + strings.Join(bad, "\n  "), advice: "fix the paths above, then run " + j.rerun() + " again"}
		if dirty {
			re.advice, re.next = "commit or stash the files above, then run "+j.rerun()+" again", "git status"
		}
		return Reply{}, re
	}
	if ctx.Err() != nil {
		return Reply{}, errors.New("cancelled; nothing was written")
	}
	return Reply{Report: s.writeReport(context.WithoutCancel(ctx), j.id, files, notRepo)}, nil
}

// writeReport writes the files one by one, stopping at the first failure, and
// describes what happened (SDD-105..107). Writing is never interrupted (SDD-111).
func (s *Service) writeReport(ctx context.Context, id string, files []File, notRepo bool) *Report {
	r := &Report{Footer: strings.Repeat("─", summaryWidth)}
	for _, f := range files {
		old, readable := s.read(f.Path)
		if readable && old == f.Content {
			r.Files = append(r.Files, "  unchanged "+f.Path)
			continue
		}
		if r.Failed {
			r.Files = append(r.Files, "  not written "+f.Path)
			continue
		}
		kind := "modified"
		if !s.exists(f.Path) {
			kind = "created"
		}
		err := s.resolvesInside(f.Path)
		if err == nil {
			err = s.Files.WriteAtomic(ctx, s.abs(f.Path), []byte(f.Content))
		}
		if err != nil {
			r.Failed = true
			r.Files = append(r.Files, fmt.Sprintf("  not written %s: %v", f.Path, err))
			continue
		}
		added, removed := countChanges(old, f.Content)
		r.Files = append(r.Files, fmt.Sprintf("  %s %s (+%d -%d)", kind, f.Path, added, removed))
	}
	outcome := "written"
	if r.Failed {
		outcome = "write failed"
	}
	head := fmt.Sprintf("── implement %s: %s ", id, outcome)
	r.Header = head + strings.Repeat("─", max(1, summaryWidth-utf8.RuneCountInString(head)))
	r.Next = "Next: run your tests, review with git diff, undo with git restore (delete created files), then /sdd spec-review " + id
	if notRepo {
		r.Warning, r.Next = noGitWarning, "Next: run your tests, then /sdd spec-review "+id
	}
	return r
}

func countChanges(oldText, newText string) (added, removed int) {
	for _, op := range diffOps(splitLines(oldText), splitLines(newText)) {
		switch op.kind {
		case '+':
			added++
		case '-':
			removed++
		}
	}
	return added, removed
}
