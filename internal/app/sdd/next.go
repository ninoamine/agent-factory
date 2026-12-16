package sdd

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// outcome is how a /sdd run ended, which decides its next line (SDD-114).
type outcome int

const (
	outWritten   outcome = iota // approved files were written
	outDiscarded                // the user answered no
	outRejected                 // the proposal was rejected whole (SDD-116)
	outDone                     // completed with nothing to approve
	outFailed                   // cancelled or EXEC error
)

const (
	noResultMsg = "no result yet; run a /sdd subcommand first"
	noEditorMsg = "no editor: set VISUAL or EDITOR to open the result"
)

// nextError is a refusal that knows its next command (SDD-113).
type nextError struct {
	err  error
	next string
}

func (e *nextError) Error() string { return e.err.Error() }
func (e *nextError) Unwrap() error { return e.err }

func withNext(err error, next string) error { return &nextError{err: err, next: next} }

// rejectErr is a whole rejection of a proposal (SDD-116). Its text says what
// happened, that nothing was written, and what to do.
type rejectErr struct {
	reason, advice string
	next           string // overrides the SDD-114 command when set
}

func (e *rejectErr) Error() string {
	return "rejected: " + e.reason + "\nnothing was written\nwhat to do: " + e.advice
}

var rejectPrefixes = []string{"proposal rejected, nothing written; ", "proposal rejected, nothing written: ", "proposal rejected: "}

// reject turns a proposal check failure into a rejectErr (SDD-116).
func (j *job) reject(err error) error {
	var re *rejectErr
	if errors.As(err, &re) {
		return err
	}
	reason := err.Error()
	for _, p := range rejectPrefixes {
		reason = strings.TrimPrefix(reason, p)
	}
	return &rejectErr{reason: reason, advice: "the proposal was not used; run " + j.rerun() + " again, or change the request"}
}

// rerun is the command that repeats this run.
func (j *job) rerun() string { return strings.TrimSpace("/sdd " + j.args) }

// next returns the SDD-113 line for a run outcome, chosen from job state only (SDD-114, SDD-115).
func (j *job) next(o outcome) string { return "next: " + j.nextCmd(o) }

func (j *job) nextCmd(o outcome) string {
	if o == outFailed {
		return j.rerun()
	}
	fail := j.res != nil && !j.res.pass
	change := "/sdd spec " + j.id + " <change>"
	if fail || (o == outRejected && j.rejDep != "") {
		if j.rejDep != "" {
			return "/sdd spec " + j.rejDep + " <change>"
		}
		if dep := j.res.firstDep(); dep != "" {
			return "/sdd spec " + dep + " <change>"
		}
	}
	switch j.sub {
	case "roadmap":
		if o == outWritten {
			return "/sdd spec <input>"
		}
		return "/sdd roadmap <input>"
	case "spec":
		switch {
		case o == outWritten:
			return "/sdd spec-validate " + j.id
		case j.isChange:
			return change
		}
		return "/sdd spec <input>"
	case "spec-validate":
		switch {
		case fail:
			return change
		case o == outRejected:
			return j.rerun()
		case o == outDiscarded:
			return "/sdd spec-validate " + j.id
		case j.stays == "ready" && o == outDone: // SDD-140
			return "/sdd implement " + j.id
		case j.stays == "implemented" && (o == outDone || o == outWritten):
			return "/sdd spec-review " + j.id
		case j.items != nil && o == outDone:
			return "/sdd spec-validate " + j.id + " status"
		}
		return "/sdd implement " + j.id
	case stagedSub:
		if o == outWritten {
			return "/sdd spec-validate " + j.id + " auto"
		}
		return j.rerun()
	case "implement":
		if o == outRejected {
			return "/sdd implement " + j.id
		}
	case "spec-review":
		switch {
		case fail:
			return change
		case o == outRejected:
			return j.rerun()
		case o == outDiscarded:
			return "/sdd spec-review " + j.id
		case j.stays == "implemented" && o == outDone: // SDD-140
			return "/sdd review"
		case j.items != nil && o == outDone:
			return "/sdd spec-review " + j.id + " status"
		}
		return "/sdd review"
	case "review":
		return "/sdd review"
	}
	return "/sdd"
}

// nextOf is the next line of a refusal: the command its error names, else `/sdd`.
func nextOf(err error) string {
	var ne *nextError
	if errors.As(err, &ne) {
		return "next: " + ne.next
	}
	return "next: /sdd"
}

// outcomeOf classifies the result of a completed run's follow-up (SDD-114).
func outcomeOf(err error) outcome {
	var re *rejectErr
	switch {
	case err == nil:
		return outDone
	case errors.As(err, &re):
		return outRejected
	}
	return outFailed
}

// rejectNext returns the command a rejection overrides, if any (SDD-114 git case).
func rejectNext(err error) string {
	var re *rejectErr
	if errors.As(err, &re) && re.next != "" {
		return "next: " + re.next
	}
	return ""
}

// openLast opens the last result in the user's editor and returns the lines to
// show (SDD-122, SDD-124). It calls no model and keeps no file.
func (s *Service) openLast(ctx context.Context) []string {
	s.mu.Lock()
	text, ok := s.last, s.hasLast
	s.mu.Unlock()
	if !ok {
		return []string{noResultMsg}
	}
	return s.openInEditor(ctx, text)
}

// openInEditor shows text in the user's editor; edits are ignored (SDD-124).
func (s *Service) openInEditor(ctx context.Context, text string) []string {
	command := s.Getenv("VISUAL")
	if strings.TrimSpace(command) == "" {
		command = s.Getenv("EDITOR")
	}
	if strings.TrimSpace(command) == "" {
		return []string{noEditorMsg}
	}
	if _, err := s.Editor.Edit(ctx, command, text); err != nil { // edits are ignored (SDD-124)
		return []string{"the editor failed: " + err.Error()}
	}
	return nil
}

// remember keeps the text of a completed run as the last result, in memory only (SDD-123).
func (s *Service) remember(answer string, r Reply) {
	var b strings.Builder
	b.WriteString(strings.TrimRight(answer, "\n"))
	if r.diff != "" {
		b.WriteString("\n\n" + r.diff)
	}
	if len(r.Summary) > 0 {
		b.WriteString("\n\n" + strings.Join(r.Summary, "\n"))
	}
	if rp := r.Report; rp != nil {
		parts := append([]string{rp.Header}, rp.Files...)
		if rp.Warning != "" {
			parts = append(parts, rp.Warning)
		}
		parts = append(parts, rp.Next, rp.Footer)
		b.WriteString("\n\n" + strings.Join(parts, "\n"))
	}
	b.WriteString("\n")
	s.mu.Lock()
	s.last, s.hasLast = b.String(), true
	s.mu.Unlock()
}

// changeLine is one SDD-119 short-list line.
func changeLine(kind, path string, added, removed int) string {
	return fmt.Sprintf("  %s %s (+%d -%d)", kind, path, added, removed)
}
