package sdd

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/ninoamine/agent-factory/internal/app/execution"
)

// The parallel parts of the staged spec-validate run (SDD-188..198, D-075).

// sharedScreen lets several parts write to one output: a progress line never lands
// inside the block of a part (SDD-192, SDD-193).
type sharedScreen struct {
	mu  sync.Mutex
	out execution.Output
}

func (s *sharedScreen) notice(t string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.out.Notice(t)
}

type eventKind int

const (
	chunkEvent eventKind = iota
	finalEvent
	noticeEvent
	errorEvent
)

type event struct {
	kind eventKind
	text string
}

// heldOutput keeps what a part answers until its block can be shown, and
// passes its progress lines on at once, named (SDD-192, SDD-193). Events are
// written by the part's goroutine and read after it has ended.
type heldOutput struct {
	part   string
	live   *sharedScreen
	events []event
}

func (h *heldOutput) add(k eventKind, t string) { h.events = append(h.events, event{k, t}) }
func (h *heldOutput) Chunk(t string)            { h.add(chunkEvent, t) }
func (h *heldOutput) Final(t string)            { h.add(finalEvent, t) }
func (h *heldOutput) Notice(t string)           { h.add(noticeEvent, t) }
func (h *heldOutput) Error(t string)            { h.add(errorEvent, t) }

func (h *heldOutput) Progress(t string) { h.live.notice(h.part + ": " + t) }

func (h *heldOutput) Warning(t string) {
	h.live.mu.Lock()
	defer h.live.mu.Unlock()
	h.live.out.Error(h.part + ": " + t)
}

var (
	_ execution.ProgressOutput = (*heldOutput)(nil)
	_ execution.ProgressOutput = (*collector)(nil)
)

// partRun is one part of a parallel run.
type partRun struct {
	name string
	j    *job
	out  *heldOutput
	// set when the part has ended
	done   bool
	text   string
	hid    bool
	hidden int
	err    error // the answer was rejected (SDD-116), or nothing was sent
	cut    bool  // Ctrl+C stopped the retry, so the part did not fail by itself
}

// changeWatch compares the feature file with its content at the start of the
// run, and warns once, from the first difference on (SDD-197).
type changeWatch struct {
	mu      sync.Mutex
	seen    bool
	differs func() bool
	live    *sharedScreen
}

func (w *changeWatch) changed() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.seen && w.differs() {
		w.seen = true
		w.live.notice(changedMsg)
	}
	return w.seen
}

// parallel runs the parts in todo, at most limit of them at once, and shows
// each part's result whole, in part order.
func (s *Service) parallel(ctx context.Context, start *job, rows []IndexRow, todo []string, limit int, out execution.Output) (Reply, error) {
	live := &sharedScreen{out: out}
	runs := make([]*partRun, len(todo))
	for i, p := range todo { // every part is checked before the first call (SDD-190)
		j, _, err := s.prepare(ctx, start.sub, start.id+" "+p, rows)
		if err == nil {
			_, err = j.prompt()
		}
		if err != nil {
			return Reply{Next: nextOf(err)}, err
		}
		j.args = start.args
		j.snapshot()
		if j.decision.Failover { // SDD-191: the part's fixed number picks its first model
			if m := j.decision.Models; len(m) > 1 {
				n := slices.Index(validateParts, p) % len(m)
				j.decision.Models = append(slices.Clone(m[n:]), m[:n]...)
				j.decision.Model = j.decision.Models[0]
			}
		}
		runs[i] = &partRun{name: p, j: j, out: &heldOutput{part: p, live: live}}
	}
	watch := &changeWatch{live: live, differs: func() bool { return s.inputFingerprint(start.file, false, nil) != start.fp }}
	key := partialKey(start.sub, start.id)
	allPassed := func() bool {
		passed := s.current(key, start.fp)
		return !slices.ContainsFunc(validateParts, func(p string) bool { return !passed[p] })
	}

	ended := make(chan *partRun)
	started, running, shown := 0, 0, 0
	stopped := false  // a part ended without a pass: no new part (SDD-194)
	proposes := false // every part passed: decided once, with the last block
	for {
		for !stopped && running < limit && started < len(runs) && ctx.Err() == nil && !watch.changed() {
			r := runs[started]
			started++
			running++
			attempts := maxAttempts
			label := fmt.Sprintf("%s, attempt 1/%d", r.name, maxAttempts) // SDD-157
			if r.j.decision.Failover {
				attempts, label = 1, r.name // SDD-185, SDD-186
			}
			live.notice(label)
			go func() {
				s.runPart(ctx, r, attempts, watch)
				ended <- r
			}()
		}
		if running == 0 {
			break
		}
		r := <-ended
		running--
		r.done = true
		if !s.settlePart(r, key, watch) {
			stopped = true
		}
		for shown < started && runs[shown].done { // SDD-193
			proposes = shown == len(runs)-1 && !watch.changed() && allPassed()
			s.showPart(runs[shown], live, proposes)
			shown++
		}
	}
	return s.endParallel(ctx, start, runs[:started], proposes, watch.changed())
}

// runPart makes the calls of one part: one model run, or without failover two
// when the first fails in a retryable way (SDD-150).
func (s *Service) runPart(ctx context.Context, r *partRun, attempts int, watch *changeWatch) {
	j := r.j
	ctx = execution.WithGate(ctx, func() bool { return !watch.changed() }) // SDD-197
	for attempt := 1; ; attempt++ {
		j.rec = execution.Record{}
		col, err := s.call(ctx, j, r.out)
		if err != nil {
			r.err = err
			return
		}
		r.text = col.text()
		r.hid, r.hidden = col.state()
		if j.rec.Status == execution.StatusSuccess || attempt >= attempts || !j.rec.Retryable {
			return
		}
		if ctx.Err() != nil { // SDD-196
			r.cut = true
			return
		}
		if watch.changed() {
			return
		}
		if r.hidden > 0 { // SDD-91
			r.out.Notice(hiddenLines(r.hidden))
		}
		r.out.live.notice(fmt.Sprintf("%s, attempt %d/%d", r.name, attempt+1, maxAttempts)) // SDD-157
	}
}

func hiddenLines(n int) string {
	return fmt.Sprintf("%d lines of file content were hidden and not shown", n)
}

// settlePart records the result of an ended part (SDD-71, SDD-78) and reports
// whether it passed.
func (s *Service) settlePart(r *partRun, key string, watch *changeWatch) bool {
	j := r.j
	differs := watch.changed()
	if r.err != nil || j.rec.Status != execution.StatusSuccess {
		return false
	}
	j.res = newResult(j, r.text)
	if _, err := j.readEntries(r.text); err != nil { // SDD-131
		r.err = j.reject(err)
		return false
	}
	if j.refp() != j.fp { // a part that ends with the file different records nothing (SDD-197)
		return false
	}
	pass, _ := readVerdict(r.text)
	s.record(key, j.fp, j.items, pass, nil)
	return pass && !differs
}

// showPart writes the block of one ended part, as a sequential run would show
// it. The summary of the last block of a run that passed is left to the
// reply (SDD-195).
func (s *Service) showPart(r *partRun, live *sharedScreen, last bool) {
	live.mu.Lock()
	defer live.mu.Unlock()
	out, j := live.out, r.j
	out.Notice(r.name + " result:")
	for _, e := range r.out.events {
		switch e.kind {
		case chunkEvent:
			out.Chunk(e.text)
		case finalEvent:
			out.Final(e.text)
		case noticeEvent:
			out.Notice(e.text)
		case errorEvent:
			out.Error(e.text)
		}
	}
	if j.rec.Status != execution.StatusSuccess {
		if r.hidden > 0 {
			out.Notice(hiddenLines(r.hidden))
		}
		out.Notice("nothing was written")
		if r.err != nil {
			out.Error(r.err.Error())
		} else if !r.cut && j.rec.Status != execution.StatusInterrupted {
			out.Notice("the staged run stopped: part " + r.name + " failed") // SDD-151, SDD-194
		}
		return
	}
	if _, _, err := parseProposal(r.text); err != nil && r.hid { // SDD-90
		out.Notice(rawHeader + "\n" + strings.TrimRight(r.text, "\n"))
	}
	switch {
	case r.err != nil:
		out.Error(r.err.Error())
	case !j.res.pass:
		out.Notice("the problems are shown above; partial run: nothing was written. See /sdd " + j.sub + " " + j.id + " status")
	}
	if last { // remembered with the proposal
		return
	}
	lines := j.res.lines(nil)
	if so, ok := out.(SummaryOutput); ok { // SDD-156
		so.Summary(lines, j.res.pass)
	} else {
		out.Notice(strings.Join(lines, "\n"))
	}
	s.remember(r.text, Reply{Summary: lines}) // part order (SDD-198)
}

// endParallel gives the one outcome of the run (SDD-195). ran holds the
// started parts, in part order.
func (s *Service) endParallel(ctx context.Context, start *job, ran []*partRun, proposes, changed bool) (Reply, error) {
	auto := "next: " + start.rerun()
	if proposes {
		r := ran[len(ran)-1]
		reply, err := s.proposeStatus(r.j, r.text)
		if !reply.Waiting {
			reply.Summary, reply.Pass = r.j.res.lines(nil), r.j.res.passed()
			reply.Next = cond(rejectNext(err), r.j.next(outcomeOf(err)))
		}
		s.remember(r.text, reply)
		return reply, err
	}
	if ctx.Err() != nil { // SDD-196
		reply := Reply{Next: auto}
		if len(ran) == 0 {
			reply.Lines = []string{"cancelled; nothing was written"}
		}
		return reply, nil
	}
	if changed {
		return Reply{Next: auto}, nil
	}
	// A fail verdict wins over a failed call; the first dependency problem in
	// part order picks the command.
	var failed *job
	for _, r := range ran {
		if j := r.j; j.res != nil && !j.res.pass {
			if j.res.firstDep() != "" {
				return Reply{Next: j.next(outDone)}, nil
			}
			if failed == nil {
				failed = j
			}
		}
	}
	if failed != nil {
		return Reply{Next: failed.next(outDone)}, nil
	}
	return Reply{Next: auto}, nil
}
