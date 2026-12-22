package sdd

import (
	"context"
	"fmt"
	"strings"

	"github.com/ninoamine/agent-factory/internal/app/execution"
)

// The staged spec-validate run (SDD-146..158, D-065).

const maxAttempts = 2 // one retry per part (SDD-150)

const changedMsg = "warning: the files changed during the run; nothing was written. Run it again" // SDD-153

// SummaryOutput is an output that renders a result summary itself, so a
// part's summary looks like any other (SDD-156, TUI-74).
type SummaryOutput interface {
	Summary(lines []string, pass bool)
}

// staged runs the parts not yet passed, one partial run at a time.
func (s *Service) staged(ctx context.Context, start *job, rows []IndexRow, out execution.Output) (Reply, error) {
	passed := s.current(partialKey(start.sub, start.id), start.fp)
	var todo []string
	for _, p := range validateParts { // SDD-147
		if !passed[p] {
			todo = append(todo, p)
		}
	}
	if len(todo) == 0 { // SDD-155
		start.items, start.noCalls, start.allPassed, start.pass = []string{}, true, true, true
		r, err := s.proposeStatus(start, "")
		if !r.Waiting {
			r.Next = start.next(outcomeOf(err))
		}
		return r, err
	}
	cfg, release := s.Config()
	release()
	if n := cfg.Strategies.MaxParallel(); n > 1 { // SDD-188
		return s.parallel(ctx, start, rows, todo, n, out)
	}
	changed := func() bool { return s.inputFingerprint(start.file, false, nil) != start.fp }
	stop := func(j *job, line string) (Reply, error) {
		return Reply{Lines: []string{line}, Next: j.next(outFailed)}, nil
	}
	for i, p := range todo {
		if changed() {
			return stop(start, changedMsg)
		}
		j, _, err := s.prepare(ctx, start.sub, start.id+" "+p, rows)
		if err != nil {
			return Reply{Next: nextOf(err)}, err
		}
		j.args = start.args
		var reply Reply
		attempts := maxAttempts
		if j.decision.Failover { // SDD-185: failover replaces the retry
			attempts = 1
		}
		for attempt := 1; ; attempt++ {
			if ctx.Err() != nil { // SDD-152
				return stop(j, "cancelled; nothing was written")
			}
			if changed() {
				return stop(j, changedMsg)
			}
			if _, perr := j.prompt(); perr == nil { // a refusal makes no call, so no label
				label := fmt.Sprintf("%s, attempt %d/%d", p, attempt, maxAttempts) // SDD-157
				if j.decision.Failover {
					label = p // SDD-186
				}
				out.Notice(label)
			}
			j.rec = execution.Record{}
			reply, err = s.execute(ctx, j, out)
			if j.rec.Status == execution.StatusSuccess {
				break
			}
			if j.rec.Status == "" { // refused before the call, such as the size cap
				return reply, err
			}
			if attempt < attempts && j.rec.Retryable && ctx.Err() == nil {
				for _, l := range reply.Lines[:len(reply.Lines)-1] { // hidden line count (SDD-91)
					out.Notice(l)
				}
				continue
			}
			if ctx.Err() != nil || j.rec.Status == execution.StatusInterrupted { // the user cancelled (SDD-152)
				return reply, err
			}
			reply.Lines = append(reply.Lines, "the staged run stopped: part "+p+" failed") // SDD-151
			return reply, err
		}
		if err == nil && !reply.Waiting && changed() { // a waiting proposal has no next line (SDD-113)
			reply.Next = "next: " + j.rerun()
			return reply, nil
		}
		if err != nil || !j.res.passed() || i == len(todo)-1 { // SDD-149
			return reply, err
		}
		if len(reply.Lines) > 0 && reply.Lines[0] == rawHeader { // SDD-90
			out.Notice(strings.Join(reply.Lines[:2], "\n"))
		}
		if so, ok := out.(SummaryOutput); ok { // SDD-156
			so.Summary(reply.Summary, reply.Pass)
		} else {
			out.Notice(strings.Join(reply.Summary, "\n"))
		}
	}
	return Reply{}, nil // unreachable: the last part returns above
}
