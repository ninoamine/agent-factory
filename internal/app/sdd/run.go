package sdd

import (
	"context"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/ninoamine/agent-factory/internal/app/execution"
	"github.com/ninoamine/agent-factory/internal/app/history"
)

const initNext = "next: /sdd roadmap <input>"

const validAnswers = "valid answers: yes | no | redo [feedback] | edit | show | open"

// staleAnswers are the answers left once a target file changed (SDD-143).
const staleAnswers = "valid answers: no | show | open"

// statusOnlyAnswers are the answers for the SDD-72 proposal (SDD-77).
const statusOnlyAnswers = "valid answers: yes | no | edit | show | open"

func (p *pending) answerLine() string {
	if p.stale {
		return staleAnswers
	}
	return p.j.answers()
}

// noRedo: the status-only proposal (SDD-77) and the staged spec (SDD-177).
func (j *job) noRedo() bool { return j.allPassed || j.sub == stagedSub }

func (j *job) answers() string {
	if j.noRedo() {
		return statusOnlyAnswers
	}
	return validAnswers
}

// collector keeps the model text and forwards it to the screen through the
// display filter (SDD-88).
type collector struct {
	out  execution.Output
	mu   sync.Mutex
	buf  strings.Builder
	hide hider
}

func (c *collector) Chunk(t string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.buf.WriteString(t)
	if v := c.hide.feed(t); v != "" {
		c.out.Chunk(v)
	}
}

func (c *collector) Final(t string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.buf.WriteString(t)
	v := c.hide.feed(t)
	c.out.Final(v + c.hide.flush())
}

func (c *collector) Notice(t string) { c.flush(); c.out.Notice(t) }
func (c *collector) Error(t string)  { c.flush(); c.out.Error(t) }

// Progress and Warning pass a progress line on without releasing held text
// when the screen tells them apart (SDD-192); else they are a notice or error.
func (c *collector) Progress(t string) {
	if p, ok := c.out.(execution.ProgressOutput); ok {
		p.Progress(t)
		return
	}
	c.Notice(t)
}

func (c *collector) Warning(t string) {
	if p, ok := c.out.(execution.ProgressOutput); ok {
		p.Warning(t)
		return
	}
	c.Error(t)
}

// flush shows text held outside a file block before whatever follows the
// stream: the usage line, or the cancel notice and error (SDD-89).
func (c *collector) flush() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if v := c.hide.flush(); v != "" {
		c.out.Chunk(v)
	}
}

func (c *collector) text() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.buf.String()
}

func (c *collector) state() (hid bool, lines int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.hide.hid, c.hide.hidden()
}

// prompt assembles instruction and labeled context, and enforces the size cap
// before any model call (SDD-43, SDD-62).
func (j *job) prompt() (string, error) {
	parts := append([]part(nil), j.parts...)
	if j.prev != "" {
		parts = append(parts, part{label: "previous proposal", text: j.prev}, part{label: "feedback", text: j.feedback})
	}
	total := len(j.instr)
	for _, p := range parts {
		total += len(p.label) + 12 + max(p.size, len(p.text))
	}
	if total > SizeCap {
		sort.SliceStable(parts, func(a, b int) bool {
			return max(parts[a].size, len(parts[a].text)) > max(parts[b].size, len(parts[b].text))
		})
		var names []string
		for i, p := range parts {
			if i == 3 {
				break
			}
			names = append(names, fmt.Sprintf("%s (%d KB)", p.label, (max(p.size, len(p.text))+1023)/1024))
		}
		return "", fmt.Errorf("the context is %d KB, over the %d KB limit; nothing was sent. Largest files: %s",
			(total+1023)/1024, SizeCap/1024, strings.Join(names, ", "))
	}
	var b strings.Builder
	b.WriteString(j.instr)
	for _, p := range parts {
		fmt.Fprintf(&b, "\n\n=== %s ===\n%s", p.label, p.text)
	}
	return b.String(), nil
}

// call sends the prompt of one model run and keeps its outcome in j.rec. An
// error means nothing was sent (SDD-43).
func (s *Service) call(ctx context.Context, j *job, out execution.Output) (*collector, error) {
	prompt, err := j.prompt()
	if err != nil {
		return nil, err
	}
	cfg, release := s.Config()
	defer release()
	d := j.decision
	d.Prompt = prompt
	col := &collector{out: out}
	if j.sub == "implement" { // no diff to point to (SDD-109)
		col.hide.note = hiddenNoDiffNote
	}
	if j.sub == "spec" && !j.isChange && tooLarge(j.input) { // SDD-163
		out.Notice("warning: this request may be too large for a small model\n" + strings.Join(j.advice(), "\n"))
	}
	out.Notice(fmt.Sprintf("%s (/sdd %s):", d.Model, j.sub))
	j.rec = s.Runner.RunSDD(ctx, cfg, d, j.sub, col)
	return col, nil
}

// snapshot keeps the context files as the model is sent them (SDD-143).
func (j *job) snapshot() {
	if j.snap != nil {
		return
	}
	j.snap = map[string]string{}
	for _, p := range j.parts {
		if p.size == 0 {
			j.snap[p.label] = p.text
		}
	}
}

// execute makes one model run (SDD-39, SDD-184) and turns its answer into a verdict
// and/or a proposal waiting for approval.
func (s *Service) execute(ctx context.Context, j *job, out execution.Output) (Reply, error) {
	j.snapshot()
	col, err := s.call(ctx, j, out)
	if err != nil {
		return Reply{Next: nextOf(err)}, err // a refusal (SDD-43, SDD-113)
	}
	rec := j.rec
	hid, hidden := col.state()
	if rec.Status != execution.StatusSuccess { // a partial run records nothing (SDD-71); no summary (SDD-86)
		if j.mayBeTooLarge(rec) { // SDD-160..162
			return j.tooLargeReply(hidden), nil
		}
		var lines []string
		if hidden > 0 { // SDD-91
			lines = append(lines, hiddenLines(hidden))
		}
		return Reply{Lines: append(lines, "nothing was written"), Next: j.next(outFailed)}, nil
	}
	text := col.text()
	j.res = nil
	if j.sub == "plan" { // SDD-164..167: nothing to approve or write
		reply := j.afterPlan(text, hid)
		s.remember(text, reply)
		return reply, nil
	}
	if checking(j.sub) {
		j.res = newResult(j, text)
	}
	var reply Reply
	if j.items != nil {
		reply, err = s.afterPartial(j, text)
	} else {
		reply, err = s.afterRun(ctx, j, text)
	}
	if !reply.Waiting { // nothing to approve: the summary comes last (SDD-84)
		if outcomeOf(err) == outRejected && j.res != nil {
			j.res.rejected = true
		}
		reply.Summary, reply.Pass = j.res.lines(nil), j.res.passed()
		if reply.Report == nil { // implement's write report has its own next line (SDD-113)
			reply.Next = cond(rejectNext(err), j.next(outcomeOf(err)))
		}
	}
	if _, _, perr := parseProposal(text); perr != nil && hid { // SDD-90
		reply.Lines = append([]string{rawHeader, strings.TrimRight(text, "\n")}, reply.Lines...)
	}
	s.remember(text, reply) // SDD-123
	return reply, err
}

// hiddenLines says how much file content was not shown (SDD-91).
func hiddenLines(n int) string {
	return fmt.Sprintf("%d lines of file content were hidden and not shown", n)
}

// cond returns a if it is set, else b.
func cond(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func (s *Service) afterRun(ctx context.Context, j *job, text string) (Reply, error) {
	pass, _ := readVerdict(text)
	if _, err := j.readEntries(text); err != nil { // SDD-131, every subcommand
		return Reply{}, j.reject(err)
	}
	if j.sub == "review" {
		return Reply{Lines: []string{"review writes nothing"}}, nil
	}
	if j.sub == "spec-review" && !pass {
		return Reply{Lines: []string{"the gaps are shown above; nothing was written"}}, nil
	}
	j.pass = pass

	files, deletes, perr := parseProposal(text)
	if len(deletes) > 0 { // SDD-47
		return Reply{}, j.reject(fmt.Errorf("it asks to delete files: %s", strings.Join(deletes, ", ")))
	}
	if errors.Is(perr, errNoFileBlock) && j.sub == "roadmap" && len(j.entries) > 0 {
		perr = nil // decision entries alone are a proposal
	}
	statusOnly := j.sub == "spec-review" || (j.sub == "spec-validate" && pass)
	if perr != nil && !statusOnly {
		if j.sub == "spec-validate" { // fail without a corrected spec
			return Reply{Lines: []string{"no corrected spec was proposed; the problems are shown above; nothing was written"}}, nil
		}
		return Reply{}, j.reject(fmt.Errorf("could not read the proposal: %v. The raw output is shown above", perr)) // SDD-45
	}
	j.rejDep = ""
	if err := j.checkDeps(files, pass); err != nil { // SDD-117
		return Reply{}, err
	}
	final, err := j.build(files, pass)
	if err != nil {
		return Reply{}, j.reject(err)
	}
	if j.sub == "implement" { // SDD-101
		return s.apply(ctx, j, final)
	}
	return s.present(j, final, text)
}

// readEntries reads the decision entries of the answer into j.entries; only
// roadmap and spec <id> may have a DECISIONS block (SDD-127, SDD-131).
func (j *job) readEntries(text string) ([]string, error) {
	j.entries = nil
	entries, found, err := parseDecisions(text)
	if err != nil {
		return nil, err
	}
	if found && j.sub != "roadmap" && !j.isChange {
		return nil, errors.New("a === DECISIONS === block is not allowed in /sdd " + j.sub)
	}
	j.entries = entries
	return entries, nil
}

// checkDeps rejects a spec-validate proposal that holds a dependency feature's file (SDD-117).
func (j *job) checkDeps(files []File, pass bool) error {
	if j.sub != "spec-validate" || pass { // a pass ignores the model's file blocks (SDD-54)
		return nil
	}
	for _, f := range files {
		if id, ok := j.depFiles[path.Clean(filepath.ToSlash(f.Path))]; ok {
			j.rejDep = id
			return &rejectErr{
				reason: f.Path + " belongs to dependency " + id,
				advice: "run /sdd spec " + id + " <change> to fix the dependency, then run the check again",
			}
		}
	}
	return nil
}

// present lists the changed files with line counts and waits for approval; the
// full diff comes with `show` (SDD-119, SDD-120).
func (s *Service) present(j *job, files []File, raw string) (Reply, error) {
	var changed []File
	var lines, paths, short []string
	base := map[string]baseFile{} // the same read as the diff (SDD-143)
	for _, f := range files {
		old, exists := s.read(f.Path)
		if exists && old == f.Content {
			short = append(short, "  unchanged "+f.Path)
			continue
		}
		changed = append(changed, f)
		base[f.Path] = baseFile{old, exists}
		if was, ok := j.snap[f.Path]; ok { // read when the context was built (SDD-143)
			base[f.Path] = baseFile{was, true}
		}
		paths = append(paths, f.Path)
		kind := "changed"
		if !exists {
			kind = "new"
		}
		a, r := countChanges(old, f.Content)
		short = append(short, changeLine(kind, f.Path, a, r))
		lines = append(lines, fmt.Sprintf("%s file: %s", kind, f.Path))
		lines = append(lines, unifiedDiff(old, f.Content)...)
	}
	if len(changed) == 0 {
		return Reply{Lines: []string{"the proposal changes nothing; nothing was written"}}, nil
	}
	diff := strings.Join(lines, "\n")
	s.mu.Lock()
	p := &pending{j: j, base: base, files: changed, raw: raw, changes: short, diff: diff, entries: j.entries}
	var warn []string
	if stale := s.changedFiles(p); len(stale) > 0 { // edited while the model ran (SDD-143)
		p.stale = true
		warn = []string{(&staleError{paths: stale}).Error()}
	}
	if j.noCalls { // no run to open: the diff itself (SDD-155)
		p.openText = diff
	}
	s.pend = p
	s.mu.Unlock()
	return Reply{Lines: warn, Changes: short, diff: diff, Summary: j.res.lines(paths), Pass: j.res.passed(),
		Prompt: "Write these files? " + p.answerLine(), Waiting: true}, nil
}

// AnswerRunsModel reports whether answering the waiting proposal with line
// calls a model: only `redo`, and not on the SDD-77 status-only proposal (SDD-79).
func (s *Service) AnswerRunsModel(line string) bool {
	s.mu.Lock()
	p := s.pend
	s.mu.Unlock()
	word, _ := splitFirst(strings.TrimSpace(line))
	return p != nil && !p.stale && strings.ToLower(word) == "redo" && !p.j.noRedo()
}

// Answers lists the approval answers the waiting proposal accepts (SDD-80).
// It is nil when no proposal waits.
func (s *Service) Answers() []string {
	s.mu.Lock()
	p := s.pend
	s.mu.Unlock()
	switch {
	case p == nil:
		return nil
	case p.stale: // SDD-143
		return []string{"no", "show", "open"}
	case p.j.noRedo(): // SDD-77, SDD-177
		return []string{"yes", "no", "edit", "show", "open"}
	}
	return []string{"yes", "no", "redo", "edit", "show", "open"}
}

// Answer handles the approval prompt (SDD-49). Ctrl+C at the prompt is "no".
func (s *Service) Answer(ctx context.Context, line string, out execution.Output) (Reply, error) {
	s.mu.Lock()
	p := s.pend
	s.mu.Unlock()
	if p == nil {
		return Reply{}, errors.New("no SDD proposal is waiting for approval")
	}
	word, rest := splitFirst(strings.TrimSpace(line))
	if rest != "" && strings.ToLower(word) != "redo" { // SDD-49: only redo takes text
		word = ""
	}
	if w := strings.ToLower(word); w == "yes" || w == "y" || w == "redo" || w == "edit" { // SDD-143
		s.mu.Lock()
		stale := p.stale
		if !stale {
			if changed := s.changedFiles(p); len(changed) > 0 {
				p.stale = true
				s.mu.Unlock()
				return s.rewait(p, (&staleError{paths: changed}).Error(), staleAnswers), nil
			}
		}
		s.mu.Unlock()
		if stale {
			return s.rewait(p, "the proposal is out of date: answer no, then run /sdd "+p.j.args+" again", staleAnswers), nil
		}
	}
	switch strings.ToLower(word) {
	case "yes", "y":
		r, err := s.write(ctx, p)
		o := outWritten
		if err != nil {
			o = outFailed
		}
		r.Next = p.j.next(o)
		if err == nil && p.j.sub == stagedSub {
			s.dropDraft() // SDD-177
		}
		return s.settle(r, err)
	case "no", "n":
		if p.j.sub == stagedSub {
			s.dropDraft()
		}
		return s.settle(Reply{Lines: []string{"discarded; nothing was written"}, Next: p.j.next(outDiscarded)}, nil)
	case "show": // SDD-120
		return Reply{Changes: p.changes, Diff: p.diff, Prompt: "Write these files? " + p.answerLine(), Waiting: true}, nil
	case "open": // SDD-124
		if p.openText != "" { // SDD-155
			return s.rewait(p, s.openInEditor(ctx, p.openText)...), nil
		}
		return s.rewait(p, s.openLast(ctx)...), nil
	case "redo":
		if p.j.allPassed { // SDD-77
			return s.rewait(p, "redo is not available for this status change. "+p.j.answers()), nil
		}
		if p.j.sub == stagedSub {
			return s.rewait(p, "redo is not available for a staged spec. "+p.j.answers()), nil
		}
		s.mu.Lock()
		s.pend = nil
		s.mu.Unlock()
		p.j.prev, p.j.feedback = p.raw, rest
		return s.settle(s.execute(ctx, p.j, out))
	case "edit":
		return s.edit(ctx, p)
	}
	return s.rewait(p, p.answerLine()), nil
}

// changedFiles lists the target files that no longer match the base the proposal was built on (SDD-143).
func (s *Service) changedFiles(p *pending) []string {
	var changed []string
	for _, f := range p.files {
		if now, exists := s.read(f.Path); now != p.base[f.Path].content || exists != p.base[f.Path].exists {
			changed = append(changed, f.Path)
		}
	}
	return changed
}

// staleError is the SDD-143 refusal: a target file changed since the proposal was built.
type staleError struct{ paths []string }

func (e *staleError) Error() string {
	return "the files changed since the proposal was built: " + strings.Join(e.paths, ", ") + "; nothing was written"
}

// rewait keeps the proposal waiting and shows the short list again (SDD-119).
func (s *Service) rewait(p *pending, lines ...string) Reply {
	return Reply{Lines: lines, Changes: p.changes, Waiting: true}
}

func (s *Service) edit(ctx context.Context, p *pending) (Reply, error) {
	command := s.Getenv("VISUAL")
	if strings.TrimSpace(command) == "" {
		command = s.Getenv("EDITOR")
	}
	wait := func(lines ...string) Reply { return s.rewait(p, lines...) }
	if strings.TrimSpace(command) == "" {
		return wait("no editor is set: set $VISUAL or $EDITOR to use edit. " + p.j.answers()), nil // SDD-50
	}
	text, err := s.Editor.Edit(ctx, command, formatProposalWith(p.files, p.entries))
	if err != nil {
		return wait("the editor failed: "+err.Error(), "the proposal is unchanged. "+p.j.answers()), nil
	}
	if strings.TrimSpace(text) == "" {
		return wait("the edited file is empty; the proposal is unchanged. " + p.j.answers()), nil
	}
	files, deletes, perr := parseProposal(text)
	if perr == nil && len(deletes) > 0 {
		perr = fmt.Errorf("it asks to delete files: %s", strings.Join(deletes, ", "))
	}
	var final []File
	prev := p.j.entries
	if perr == nil || errors.Is(perr, errNoFileBlock) && p.j.sub == "roadmap" {
		entries, eerr := p.j.readEntries(text)
		switch {
		case eerr != nil:
			perr = eerr
		case perr != nil && len(entries) == 0:
			// no file block and no entry: the original error stands
		default:
			final, perr = p.j.build(files, p.j.pass) // SDD-46 re-check
		}
	}
	if perr != nil {
		p.j.entries = prev
		return s.rewait(p, "the edited proposal was rejected and the previous one is kept. "+p.j.answers()),
			fmt.Errorf("edited proposal rejected: %w", perr)
	}
	r, err := s.present(p.j, final, formatProposalWith(final, p.j.entries))
	if !r.Waiting {
		r.Next = p.j.next(outDone)
	}
	return s.settle(r, err) // an edit that removes every change ends the run
}

// write saves the approved files atomically and reports what was and was not written (SDD-51).
func (s *Service) write(ctx context.Context, p *pending) (Reply, error) {
	var written, failed []string
	var firstErr error
	if changed := s.changedFiles(p); len(changed) > 0 { // SDD-143, checked again just before writing
		return Reply{}, &staleError{paths: changed}
	}
	for _, f := range p.files {
		err := s.resolvesInside(f.Path)
		if err == nil {
			err = s.Files.WriteAtomic(ctx, s.abs(f.Path), []byte(f.Content))
		}
		if err != nil {
			failed = append(failed, f.Path)
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		written = append(written, f.Path)
	}
	if firstErr != nil {
		return Reply{Lines: []string{"written: " + strings.Join(written, ", ")}},
			fmt.Errorf("writing failed: %v. Written: %s. Not written: %s", firstErr, orNone(written), strings.Join(failed, ", "))
	}
	return Reply{Lines: []string{"written: " + strings.Join(written, ", ")}}, nil
}

func orNone(s []string) string {
	if len(s) == 0 {
		return "none"
	}
	return strings.Join(s, ", ")
}

// init lists what /sdd init would create and skip, then asks (SDD-35, SDD-36).
func (s *Service) init(ctx context.Context) (Reply, error) {
	var create, skip []initFile
	for _, f := range initFiles {
		if s.exists(f.Path) {
			skip = append(skip, f)
		} else {
			create = append(create, f)
		}
	}
	var dirs []string
	for _, d := range initDirs {
		if !s.exists(d) {
			dirs = append(dirs, d)
		}
	}
	var b strings.Builder
	b.WriteString("/sdd init will create:\n")
	for _, f := range create {
		b.WriteString("  " + f.Path + "\n")
	}
	for _, d := range dirs {
		b.WriteString("  " + d + "/ (empty directory)\n")
	}
	if len(skip) > 0 {
		b.WriteString("and will skip these existing files (never overwritten):\n")
		for _, f := range skip {
			b.WriteString("  " + f.Path + "\n")
		}
	}
	if len(create) == 0 && len(dirs) == 0 {
		return Reply{Lines: []string{"nothing to create: the SDD files already exist"}, Next: initNext}, nil
	}
	b.WriteString("Create them? (yes/no)")
	return Reply{Confirm: &history.Confirmation{
		Prompt:  b.String(),
		Decline: "next: /sdd init",
		Run: func(ctx context.Context) ([]string, error) {
			done, err := s.createInit(ctx, create, dirs)
			return append(done, initNext), err // SDD-113
		},
	}}, nil
}

func (s *Service) createInit(ctx context.Context, create []initFile, dirs []string) ([]string, error) {
	var done []string
	for _, d := range dirs {
		if err := s.resolvesInside(d); err != nil {
			return done, fmt.Errorf("creating %s: %w", d, err)
		}
		if err := s.Files.MkdirAll(s.abs(d)); err != nil {
			return done, fmt.Errorf("creating %s: %w", d, err)
		}
		done = append(done, "created "+d+"/")
	}
	for _, f := range create {
		if s.exists(f.Path) { // never overwrite (SDD-36)
			done = append(done, "skipped "+f.Path+" (it appeared meanwhile)")
			continue
		}
		if err := s.resolvesInside(f.Path); err != nil {
			return done, fmt.Errorf("creating %s: %w", f.Path, err)
		}
		if err := s.Files.WriteAtomic(ctx, s.abs(filepath.FromSlash(f.Path)), []byte(f.Content)); err != nil {
			return done, fmt.Errorf("creating %s: %w", f.Path, err)
		}
		done = append(done, "created "+f.Path)
	}
	return done, nil
}
