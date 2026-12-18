package sdd

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/ninoamine/agent-factory/internal/app/execution"
)

// Staged spec writing: `/sdd spec-staged <input>` (SDD-168..178, D-069).

const (
	stagedSub   = "spec-staged"
	stagedReset = "reset"
	groupSize   = 5  // rule ids per call (SDD-169)
	maxRules    = 30 // SDD-172
)

const (
	outlineInstr = `You outline one new feature spec. Do not write the full rule texts and do not return files. Answer with one block:
=== OUTLINE ===
id: <short upper-case id that is not in specs/index.md>
name: <file name without .md>
title: <feature name>
goal: <one sentence>
version: <version from specs/roadmap.md>
depends_on: [<ids from specs/index.md>]
modules: [<paths>]
rules:
- <ID>-1 <short title>
- <ID>-2 <short title>
out of scope:
- <one line each>
open questions:
- <one line each, or none>
=== END OUTLINE ===`

	rulesInstr = `You write the full text of some rules of a feature spec. Each rule is one testable statement with MUST or MUST NOT, on one line. Write only the rule ids listed under "rule ids", once each, and do not return files. Answer with one block:
=== RULES ===
- <ID>-<n> <rule text>
=== END RULES ===`

	criteriaInstr = `You write acceptance criteria for the rules given. Each criterion is one observable check with concrete input and expected output, on one line. Give every rule at least one, add no other rule id, and do not return files. Answer with one block:
=== CRITERIA ===
- <ID>-<n>: <observable check>
=== END CRITERIA ===`
)

type outline struct {
	id, name, title, goal, version string
	deps, modules                  []string
	rules                          []string // ids, in order
	outOfScope, questions          []string
	block                          string // as accepted, sent to later calls
}

// draft is the one kept staged draft, in memory only (SDD-174).
type draft struct {
	fp    string
	out   *outline
	rules map[string]string
	crit  map[string][]string
	done  int // accepted steps, the outline included
}

type draftStep struct {
	name, kind string
	ids        []string
}

func (o *outline) steps() []draftStep {
	var groups [][]string
	for i := 0; i < len(o.rules); i += groupSize {
		groups = append(groups, o.rules[i:min(i+groupSize, len(o.rules))])
	}
	out := []draftStep{{name: "outline", kind: "outline"}}
	for _, kind := range []string{"rules", "criteria"} {
		for i, g := range groups {
			out = append(out, draftStep{name: fmt.Sprintf("%s %d/%d", kind, i+1, len(groups)), kind: kind, ids: g})
		}
	}
	return out
}

func (s *Service) dropDraft() (had bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	had, s.draft = s.draft != nil, nil
	return had
}

// resetDraft is `/sdd spec-staged reset` (SDD-175).
func (s *Service) resetDraft() Reply {
	line := "there is no draft to drop"
	if s.dropDraft() {
		line = "the draft is dropped"
	}
	return Reply{Lines: []string{line}, Next: "next: /sdd spec-staged <input>"}
}

func (s *Service) prepStaged(j *job, rest string, rows []IndexRow) error {
	first, _ := splitFirst(strings.TrimSpace(rest))
	if _, ok := findRow(rows, first); ok { // SDD-168
		return withNext(fmt.Errorf("%s is an existing feature: change it with /sdd spec %s <change>", first, first), "/sdd spec "+first+" <change>")
	}
	in, err := s.input(rest)
	if err != nil {
		return withNext(err, "/sdd spec-staged <input>")
	}
	j.parts = s.parts("AGENTS.md", "specs/index.md", "specs/roadmap.md")
	j.parts = append(j.parts, s.common()...)
	j.parts = append(j.parts, s.parts("specs/templates/feature.md")...)
	j.parts = append(j.parts, in)
	j.rows = rows
	j.build = func(files []File, pass bool) ([]File, error) {
		out, err := s.buildNewSpec(files, pass)
		for _, f := range out {
			if feat, perr := parseFeature(f.Content); f.Path != indexPath && perr == nil {
				j.id = feat.ID
			}
		}
		return out, err
	}
	return nil
}

// stepJob builds the prompt of one call: only what the step needs (SDD-170, SDD-171).
func (s *Service) stepJob(j *job, d *draft, st draftStep) *job {
	c := &job{sub: stagedSub, decision: j.decision}
	in := j.parts[len(j.parts)-1]
	switch st.kind {
	case "outline":
		c.instr, c.parts = outlineInstr, j.parts
		return c
	case "rules":
		c.instr = rulesInstr
		c.parts = append(s.parts("AGENTS.md"), s.common()...)
		c.parts = append(c.parts, part{label: "accepted outline", text: d.out.block}, in,
			part{label: "rule ids", text: strings.Join(st.ids, "\n")})
	default:
		var texts []string
		for _, id := range st.ids {
			texts = append(texts, "- "+id+" "+d.rules[id])
		}
		c.instr = criteriaInstr
		c.parts = []part{{label: "accepted outline", text: d.out.block}, {label: "rules", text: strings.Join(texts, "\n")}, in}
	}
	return c
}

// specStaged runs the missing steps, one call each, then proposes the file.
func (s *Service) specStaged(ctx context.Context, j *job, out execution.Output) (Reply, error) {
	fp := fingerprint(j.parts)
	s.mu.Lock()
	d := s.draft
	s.mu.Unlock()
	switch {
	case d != nil && d.fp != fp:
		out.Notice("the input or the project files changed; starting over")
		d = nil
	case d != nil:
		out.Notice(fmt.Sprintf("resuming: %d of %d steps kept", d.done, len(d.out.steps())))
	}
	if d == nil {
		s.dropDraft()
		d = &draft{fp: fp, rules: map[string]string{}, crit: map[string][]string{}}
	}
	j.snap = map[string]string{}
	for _, p := range j.parts {
		if p.size == 0 {
			j.snap[p.label] = p.text
		}
	}
	for {
		st := draftStep{name: "outline", kind: "outline"}
		if d.out != nil {
			steps := d.out.steps()
			if d.done >= len(steps) {
				break
			}
			st = steps[d.done]
		}
		reply, err, ok := s.stagedCall(ctx, j, d, st, out)
		if !ok {
			reply.Next = j.next(outFailed)
			return reply, err
		}
		d.done++
		s.mu.Lock()
		s.draft = d
		s.mu.Unlock()
	}
	files, err := s.assemble(d)
	if err == nil {
		files, err = j.build(files, true)
	}
	if err != nil {
		s.dropDraft() // the same draft would be rejected again (SDD-174)
		return Reply{Next: j.next(outRejected)}, j.reject(err)
	}
	raw := formatProposalWith(files, nil)
	reply, err := s.present(j, files, raw)
	if !reply.Waiting {
		reply.Next = j.next(outDone)
	}
	s.remember(raw, reply) // SDD-123
	return reply, err
}

// stagedCall makes one call and keeps its answer when it is accepted.
func (s *Service) stagedCall(ctx context.Context, j *job, d *draft, st draftStep, out execution.Output) (Reply, error, bool) {
	stopped := "the staged spec stopped at step " + st.name + "; run the same command to continue"
	stop := func(lines ...string) Reply {
		return Reply{Lines: append(lines, "nothing was written", stopped)}
	}
	if ctx.Err() != nil { // SDD-173
		return stop("cancelled"), nil, false
	}
	c := s.stepJob(j, d, st)
	prompt, err := c.prompt()
	if err != nil {
		return stop(), err, false // SDD-43
	}
	cfg, release := s.Config()
	defer release()
	decision := j.decision
	decision.Prompt = prompt
	col := &collector{out: out}
	out.Notice(fmt.Sprintf("%s (/sdd %s, %s):", decision.Model, stagedSub, st.name)) // SDD-176
	rec := s.Runner.RunSDD(ctx, cfg, decision, stagedSub, col)
	hid, hidden := col.state()
	if rec.Status != execution.StatusSuccess {
		if hidden > 0 { // SDD-91
			return stop(fmt.Sprintf("%d lines of file content were hidden and not shown", hidden)), nil, false
		}
		return stop(), nil, false
	}
	text := col.text()
	s.remember(text, Reply{})                        // every completed call (SDD-123)
	if err := s.accept(j, d, st, text); err != nil { // SDD-171, SDD-172
		lines := []string{"rejected: " + err.Error()}
		if hid {
			lines = append(lines, rawHeader, strings.TrimRight(text, "\n"))
		}
		return stop(lines...), nil, false
	}
	return Reply{}, nil, true
}

// cutBullet removes a `-` or `*` list marker.
func cutBullet(l string) (string, bool) {
	for _, m := range []string{"- ", "* "} {
		if rest, ok := strings.CutPrefix(l, m); ok {
			return strings.TrimSpace(rest), true
		}
	}
	return l, false
}

// joinItems reads the list items of a block. An indented line that is not an
// item continues the one before it (SDD-171).
func joinItems(lines []string) ([]string, error) {
	var out []string
	for _, raw := range lines {
		l := strings.TrimSpace(raw)
		if l == "" {
			continue
		}
		if item, ok := cutBullet(l); ok {
			out = append(out, item)
			continue
		}
		if len(out) == 0 || (raw[0] != ' ' && raw[0] != '\t') {
			return nil, fmt.Errorf("unreadable line: %s", l)
		}
		out[len(out)-1] += " " + l
	}
	return out, nil
}

// ruleItem is `<id> <text>`, where the id may be bold or code and may be
// followed by a colon (SDD-171).
var ruleItem = regexp.MustCompile("^[*`]*([^\\s:*`]+)[*`]*:?[*`]*(?:\\s+(.*))?$")

func splitRuleItem(item string) (id, text string) {
	m := ruleItem.FindStringSubmatch(item)
	if m == nil {
		return "", ""
	}
	return m[1], strings.TrimSpace(m[2])
}

// lastBlock returns the lines of the last complete `=== <name> ===` block.
func lastBlock(text, name string) ([]string, error) {
	open, end := "=== "+name+" ===", "=== END "+name+" ==="
	var cur, last []string
	in, found := false, false
	for _, l := range strings.Split(text, "\n") {
		switch l = strings.TrimRight(l, " \t\r"); {
		case l == open:
			cur, in, found = nil, true, false
		case in && l == end:
			last, in, found = cur, false, true
		case in:
			cur = append(cur, l)
		}
	}
	if in || !found {
		return nil, errors.New("there is no complete " + open + " block")
	}
	return last, nil
}

var fileName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*$`)

func (s *Service) accept(j *job, d *draft, st draftStep, text string) error {
	if st.kind == "outline" {
		o, err := s.parseOutline(text, j.rows)
		if err == nil {
			d.out = o
		}
		return err
	}
	lines, err := lastBlock(text, strings.ToUpper(st.kind))
	if err != nil {
		return err
	}
	want := map[string]bool{}
	for _, id := range st.ids {
		want[id] = true
	}
	got := map[string][]string{}
	items, err := joinItems(lines)
	if err != nil {
		return err
	}
	for _, item := range items {
		id, value := splitRuleItem(item)
		if value == "" {
			return fmt.Errorf("unreadable line: %s", item)
		}
		if !want[id] {
			return fmt.Errorf("%s was not asked for", id)
		}
		got[id] = append(got[id], value)
	}
	for _, id := range st.ids {
		if len(got[id]) == 0 {
			return fmt.Errorf("%s is missing", id)
		}
		if st.kind == "rules" && len(got[id]) > 1 {
			return fmt.Errorf("%s is given twice", id)
		}
	}
	for id, v := range got { // kept only when the whole answer is good
		if st.kind == "rules" {
			d.rules[id] = v[0]
		} else {
			d.crit[id] = v
		}
	}
	return nil
}

func (s *Service) parseOutline(text string, rows []IndexRow) (*outline, error) {
	lines, err := lastBlock(text, "OUTLINE")
	if err != nil {
		return nil, err
	}
	o := &outline{block: strings.Join(lines, "\n")}
	kv := map[string]string{}
	var rules []string
	section := ""
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if item, ok := cutBullet(l); ok {
			switch section {
			case "rules":
				rules = append(rules, item)
			case "out of scope":
				o.outOfScope = append(o.outOfScope, item)
			case "open questions":
				if !strings.EqualFold(strings.TrimSuffix(item, "."), "none") {
					o.questions = append(o.questions, item)
				}
			}
			continue
		}
		if k, v, ok := strings.Cut(l, ":"); ok {
			section = strings.ToLower(strings.TrimSpace(k))
			kv[section] = strings.TrimSpace(v)
		}
	}
	o.id, o.name, o.title, o.goal, o.version = kv["id"], kv["name"], kv["title"], kv["goal"], kv["version"]
	o.deps, o.modules = list(kv["depends_on"]), list(kv["modules"])
	for _, k := range []string{"id", "name", "title", "goal", "version"} {
		if kv[k] == "" {
			return nil, fmt.Errorf("the outline has no %s", k)
		}
	}
	if strings.ContainsAny(o.id, " \t|") {
		return nil, fmt.Errorf("invalid feature id %q", o.id)
	}
	if _, ok := findRow(rows, o.id); ok {
		return nil, fmt.Errorf("feature id %s is already used", o.id)
	}
	if strings.Contains(o.version+strings.Join(o.modules, "")+strings.Join(o.deps, ""), "|") {
		return nil, errors.New("version, depends_on and modules must not contain |")
	}
	if !fileName.MatchString(o.name) {
		return nil, fmt.Errorf("invalid file name %q", o.name)
	}
	if s.exists(o.path()) {
		return nil, fmt.Errorf("%s already exists", o.path())
	}
	for _, d := range o.deps {
		if _, ok := findRow(rows, d); !ok {
			return nil, fmt.Errorf("depends_on %s is not in the index", d)
		}
	}
	if len(rules) == 0 {
		return nil, errors.New("the outline has no rules")
	}
	if len(rules) > maxRules { // SDD-172
		return nil, fmt.Errorf("the outline has %d rules, over %d: split the request with /sdd plan <input>", len(rules), maxRules)
	}
	for i, r := range rules {
		want := o.id + "-" + strconv.Itoa(i+1)
		if id, title := splitRuleItem(r); id != want || title == "" {
			return nil, fmt.Errorf("expected rule %s with a title, got: %s", want, r)
		}
		o.rules = append(o.rules, want)
	}
	return o, nil
}

func (o *outline) path() string { return "specs/features/" + o.name + ".md" }

func orNoneList(items []string) string {
	if len(items) == 0 {
		return "None.\n"
	}
	return "- " + strings.Join(items, "\n- ") + "\n"
}

// assemble builds the feature file and the index row, with no model call (SDD-177).
func (s *Service) assemble(d *draft) ([]File, error) {
	o := d.out
	var b strings.Builder
	fmt.Fprintf(&b, "---\nid: %s\nstatus: draft\nversion: %s\ndepends_on: [%s]\nmodules: [%s]\n---\n# %s\n\nGoal: %s\n\n## Rules\n\n",
		o.id, o.version, strings.Join(o.deps, ", "), strings.Join(o.modules, ", "), o.title, o.goal)
	for _, id := range o.rules {
		fmt.Fprintf(&b, "- %s %s\n", id, d.rules[id])
	}
	b.WriteString("\n## Out of scope\n\n" + orNoneList(o.outOfScope) + "\n## Acceptance criteria\n\n")
	n := 0
	for _, id := range o.rules {
		for _, c := range d.crit[id] {
			n++
			fmt.Fprintf(&b, "- AC%d (%s): %s\n", n, id, c)
		}
	}
	b.WriteString("\n## Open questions\n\n" + orNoneList(o.questions))

	index, ok := s.read(indexPath)
	if !ok {
		return nil, errors.New("specs/index.md cannot be read")
	}
	lines := strings.Split(index, "\n")
	last := featureTableEnd(lines)
	if last < 0 {
		return nil, errors.New("specs/index.md has no feature table (a row starting with | ID | File |)")
	}
	deps := "none"
	if len(o.deps) > 0 {
		deps = strings.Join(o.deps, ", ")
	}
	row := fmt.Sprintf("| %s | features/%s.md | draft | %s | %s | %s |", o.id, o.name, o.version, deps, strings.Join(o.modules, ", "))
	if strings.HasSuffix(lines[last], "\r") {
		row += "\r"
	}
	lines = append(lines[:last+1], append([]string{row}, lines[last+1:]...)...)
	return []File{{Path: o.path(), Content: b.String()}, {Path: indexPath, Content: strings.Join(lines, "\n")}}, nil
}

// featureTableEnd returns the last line of the table headed `| ID | File |`,
// or -1. Other tables of the index are left alone.
func featureTableEnd(lines []string) int {
	last := -1
	for i, l := range lines {
		c := cells(l)
		switch {
		case last < 0 && len(c) > 1 && c[0] == "ID" && c[1] == "File":
			last = i
		case last >= 0 && c != nil:
			last = i
		case last >= 0:
			return last
		}
	}
	return last
}
