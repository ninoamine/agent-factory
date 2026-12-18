// Package sdd implements the /sdd workflow (SDD): scaffold a spec-driven
// project, build prompts with file context, run one model per subcommand, and
// write the model's proposal only after the user approves it, except
// implement, which writes its checked proposal directly (D-059). It resolves
// models through routing and runs them through execution (ARCH-13); it never
// imports provider code. All logic lives here, not in the cli (SDD-60, ARCH-3).
package sdd

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/ninoamine/agent-factory/internal/app/configuration"
	"github.com/ninoamine/agent-factory/internal/app/execution"
	"github.com/ninoamine/agent-factory/internal/app/history"
	"github.com/ninoamine/agent-factory/internal/app/routing"
	"github.com/ninoamine/agent-factory/internal/domain"
)

// SizeCap is the most text one prompt may hold (SDD-62): 400 KB.
const SizeCap = 400 * 1024

// ErrNotRepo is returned by Git when the project dir is not a git repository (SDD-56).
var ErrNotRepo = errors.New("not a git repository")

// ErrNoCommits is returned by Git when the repository has no commit yet, so `git diff HEAD` cannot run (SDD-56).
var ErrNoCommits = errors.New("git repository has no commits")

// Files is the project-dir access the service needs. Implemented in infra/storage.
// Paths are absolute.
type Files interface {
	Read(path string) ([]byte, error)
	Head(path string, n int) ([]byte, error)
	Stat(path string) (fs.FileInfo, error)
	Lstat(path string) (fs.FileInfo, error)
	ReadDir(path string) ([]fs.DirEntry, error)
	EvalSymlinks(path string) (string, error)
	MkdirAll(path string) error
	WriteAtomic(ctx context.Context, path string, data []byte) error
}

// Git is the only external command SDD may run (ARCH-12, SDD-56, SDD-108). Implemented in infra/gitcli.
type Git interface {
	Diff(ctx context.Context, dir string) (string, error)
	Untracked(ctx context.Context, dir string) ([]string, error)
	Status(ctx context.Context, dir string, paths []string) ([]StatusEntry, error)
}

// Editor opens text in the user's editor and returns the saved text (SDD-50).
type Editor interface {
	Edit(ctx context.Context, command, content string) (string, error)
}

// Runner runs one prompt on one model (EXEC). Implemented by execution.Service.
type Runner interface {
	RunSDD(ctx context.Context, cfg configuration.Config, d routing.Decision, sdd string, out execution.Output) execution.Record
}

// Service handles /sdd. Dir is the project dir: the working directory at launch (SDD-30).
type Service struct {
	Dir    string
	Files  Files
	Git    Git
	Editor Editor
	Runner Runner
	// Config returns the active configuration and a release func for the run (REFRESH-9).
	Config func() (configuration.Config, func())
	Getenv func(string) string
	// Now is the clock for decision dates (SDD-128); nil means time.Now.
	Now func() time.Time

	mu      sync.Mutex
	active  string
	pend    *pending
	last    string // last full result, in memory only (SDD-123)
	hasLast bool
	partial map[string]*partialResult // in memory only (SDD-71, D-045)
	draft   *draft                    // kept staged spec, in memory only (SDD-174)
}

// Reply is what the screen shows after /sdd or an approval answer.
type Reply struct {
	Lines   []string
	Confirm *history.Confirmation // /sdd init asks first (SDD-36, TUI-28)
	Waiting bool                  // a proposal waits for approval (SDD-49, TUI-25)
	// The screen shows Lines, Diff, any error, Summary, then Prompt (SDD-84, SDD-92).
	Diff    string   // proposed files with their diffs
	Summary []string // result summary; the first and last lines frame it
	Pass    bool     // verdict of the summary
	Prompt  string   // approval prompt line
	Report  *Report  // write report of implement (SDD-112)
	// Changes is the short list of proposed files with line counts (SDD-119).
	Changes []string
	// Next is the `next: <command>` line, the last part of the output (SDD-113).
	Next   string
	diff   string // full diff, shown by `show` (SDD-120) and kept in the last result
	noNext bool   // `status` replies get no next line (SDD-113)
}

// baseFile is a target file as it was when the proposal was built (SDD-143).
type baseFile struct {
	content string
	exists  bool
}

type pending struct {
	base    map[string]baseFile
	stale   bool // a target file changed: only no, show and open work (SDD-143)
	j       *job
	files   []File // changed files only
	raw     string
	entries []string // decision entries shown by edit (SDD-133)
	// openText is what `open` shows instead of the last result (SDD-155).
	openText string
	changes  []string // short list (SDD-119)
	diff     string   // full diff for `show` (SDD-120)
}

// job is one prepared model run.
type job struct {
	sub      string // subcommand name (history, mapping)
	instr    string
	parts    []part
	decision routing.Decision
	id       string
	// build turns the proposed files into the files to write, checking paths
	// and applying status edits (SDD-46, SDD-52). Called again after `edit`.
	build func(files []File, pass bool) ([]File, error)
	pass  bool
	// entries are the new decision entries of the proposal (SDD-127).
	entries []string
	res     *result // outcome of the last completed checking run (SDD-83)
	// redo state (SDD-49)
	prev, feedback string
	// partial run state (SDD-66..74): items is the part or rule ids of this
	// run (nil for a whole run), all every tracked item, fp the input fingerprint.
	items  []string
	all    []string
	fp     string
	status bool // `status`: list results, no model call (SDD-73)
	// auto marks the staged run (SDD-146); noCalls one that had nothing to run (SDD-155).
	auto, noCalls bool
	rec           execution.Record // outcome of the last call (SDD-150)
	// refp recomputes fp from the current files when the run completes (SDD-78).
	refp func() string
	// allPassed marks the SDD-72 status-only proposal, which takes no redo (SDD-77).
	allPassed bool
	snap      map[string]string // context files as read for the first prompt (SDD-143)
	file      string            // the feature file (SDD-139)
	cur       string            // the feature's front matter status: at run start, then when the run completes (SDD-138, SDD-139)
	stays     string            // set when every item passed but the status stays (SDD-139, SDD-140)
	args      string            // the full /sdd arguments, to repeat the run (SDD-114)
	isChange  bool              // `spec <id> <change>`
	input     string            // text of `<input>`, for SDD-163 and SDD-182
	rows      []IndexRow        // the index, to check a plan (SDD-166)
	into      int               // features asked for by `plan ... into <N>`, else 0 (SDD-180)
	// dependency features of the checked feature: id list and file to id (SDD-117, SDD-118)
	depIDs   []string
	depFiles map[string]string
	rejDep   string // dependency whose file a rejected proposal touched
}

type part struct {
	label string
	text  string
	size  int // set for files too big to read
}

var modelSubs = []string{"roadmap", "plan", "spec", "spec-staged", "spec-validate", "implement", "spec-review", "review"}

var defaultCommand = map[string]domain.RoutingCommand{"implement": domain.CmdCode}

// ModelSubcommand returns the subcommand name when args name one that runs a
// model, else "". The screen uses it to track the busy state (SDD-40).
func ModelSubcommand(args string) string {
	sub, rest := splitFirst(strings.TrimSpace(args))
	if sub == stagedSub && strings.TrimSpace(rest) == stagedReset { // no model (SDD-175)
		return ""
	}
	for _, m := range modelSubs {
		if m == sub {
			return sub
		}
	}
	return ""
}

// Active returns the subcommand that is running or waiting for approval (SDD-40).
func (s *Service) Active() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.active
}

func (s *Service) begin(sub string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active != "" {
		return fmt.Errorf("/sdd %s is already running or waiting for approval; finish it first", s.active)
	}
	s.active = sub
	return nil
}

func (s *Service) end() {
	s.mu.Lock()
	s.active, s.pend = "", nil
	s.mu.Unlock()
}

// settle ends the busy state unless a proposal now waits for approval.
func (s *Service) settle(r Reply, err error) (Reply, error) {
	if !r.Waiting {
		s.end()
	}
	return r, err
}

// Run handles `/sdd <args>` (SDD-31).
func (s *Service) Run(ctx context.Context, args string, out execution.Output) (Reply, error) {
	sub, rest := splitFirst(strings.TrimSpace(args))
	known := sub == "init" || sub == "last"
	for _, m := range modelSubs {
		known = known || m == sub
	}
	if sub != "" && !known {
		return Reply{}, fmt.Errorf("unknown /sdd subcommand %q. Subcommands:\n%s", sub, subcommandList())
	}
	if err := s.begin(sub); err != nil {
		return Reply{}, err
	}
	if (sub == "init" || sub == "review" || sub == "last") && strings.TrimSpace(rest) != "" { // SDD-159
		return s.settle(Reply{Next: "next: /sdd " + sub}, fmt.Errorf("/sdd %s takes no argument", sub))
	}
	switch sub {
	case "":
		return s.settle(s.list(), nil)
	case "init":
		return s.settle(s.init(ctx))
	}
	rows, err := s.loadRows()
	if err != nil {
		return s.settle(Reply{Next: nextOf(err)}, err)
	}
	if sub == stagedSub && strings.TrimSpace(rest) == stagedReset {
		return s.settle(s.resetDraft(), nil)
	}
	if sub == "last" { // SDD-122
		return s.settle(Reply{Lines: s.openLast(ctx)}, nil)
	}
	j, reply, err := s.prepare(ctx, sub, rest, rows)
	if err != nil || j == nil {
		if !reply.noNext && reply.Next == "" { // a refusal ends with a next line (SDD-113)
			reply.Next = nextOf(err)
		}
		return s.settle(reply, err)
	}
	j.args = strings.TrimSpace(args)
	if j.sub == stagedSub {
		return s.settle(s.specStaged(ctx, j, out))
	}
	if j.auto {
		return s.settle(s.staged(ctx, j, rows, out))
	}
	return s.settle(s.execute(ctx, j, out))
}

func (s *Service) list() Reply {
	state := "not initialized: run /sdd init"
	if s.exists(indexPath) {
		state = "initialized (specs/index.md found)"
	}
	return Reply{Lines: []string{"SDD subcommands:\n" + subcommandList(), "Project: " + state}}
}

func (s *Service) abs(rel string) string { return filepath.Join(s.Dir, filepath.FromSlash(rel)) }

func (s *Service) exists(rel string) bool {
	_, err := s.Files.Lstat(s.abs(rel))
	return err == nil
}

func (s *Service) read(rel string) (string, bool) {
	b, err := s.Files.Read(s.abs(rel))
	if err != nil {
		return "", false
	}
	return string(b), true
}

// loadRows requires an initialized project (SDD-32) and parses the index.
func (s *Service) loadRows() ([]IndexRow, error) {
	text, ok := s.read(indexPath)
	if !ok {
		return nil, withNext(errors.New("this project is not initialized: specs/index.md does not exist. Run /sdd init first"), "/sdd init")
	}
	return parseIndex(text), nil
}

// resolve maps the subcommand to a routing command and a model (SDD-37, SDD-38).
func (s *Service) resolve(sub string) (routing.Decision, error) {
	cfg, release := s.Config()
	release()
	cmd, ok := defaultCommand[sub]
	if !ok {
		cmd = domain.CmdReason
	}
	if cfg.Strategies != nil {
		if c, ok := cfg.Strategies.SDD[sub]; ok {
			cmd = domain.RoutingCommand(c)
		}
	}
	d := routing.Resolve(cfg, cmd)
	if d.Kind != routing.Routed {
		return d, fmt.Errorf("/sdd %s cannot run: it uses %s, which is not usable: %s", sub, cmd, d.Message)
	}
	return d, nil
}

// prepare validates the arguments and builds the prompt parts (SDD-33, SDD-34, SDD-41, SDD-55).
// A nil job with a nil error means there is nothing to run.
func (s *Service) prepare(ctx context.Context, sub, rest string, rows []IndexRow) (*job, Reply, error) {
	j := &job{sub: sub, instr: instructions[sub]}
	var err error
	switch sub {
	case "roadmap":
		err = s.prepRoadmap(j, rest)
	case "plan":
		err = s.prepPlan(j, rest, rows)
	case "spec":
		err = s.prepSpec(j, rest, rows)
	case stagedSub:
		err = s.prepStaged(j, rest, rows)
	case "spec-validate", "implement", "spec-review":
		err = s.prepFeature(ctx, j, rest, rows)
	case "review":
		var reply Reply
		reply, err = s.prepReview(ctx, j, rows)
		if err != nil || len(j.parts) == 0 {
			return nil, reply, err
		}
	}
	if err != nil {
		return nil, Reply{}, err
	}
	if j.status {
		return nil, s.statusReply(j), nil
	}
	if j.auto { // each part resolves its own model; with none left none is needed (SDD-155)
		return j, Reply{}, nil
	}
	d, err := s.resolve(sub)
	if err != nil {
		return nil, Reply{}, err
	}
	j.decision = d
	return j, Reply{}, nil
}

func (s *Service) prepRoadmap(j *job, rest string) error {
	in, err := s.input(rest)
	if err != nil {
		return withNext(err, "/sdd roadmap <input>") // SDD-114
	}
	j.parts = s.parts("AGENTS.md", "specs/common/project.md", "specs/roadmap.md", "specs/templates/roadmap.md", "specs/decisions.md")
	j.parts = append(j.parts, in)
	j.build = func(files []File, _ bool) ([]File, error) {
		files, err := s.applyDecisions(files, j.entries) // SDD-127..135
		if err != nil {
			return nil, err
		}
		return s.checkPaths(files, func(p string) bool { return p == "specs/roadmap.md" || p == decisionsPath })
	}
	return nil
}

func (s *Service) prepSpec(j *job, rest string, rows []IndexRow) error {
	first, tail := splitFirst(rest)
	if row, ok := findRow(rows, first); ok && strings.TrimSpace(tail) != "" { // SDD-64: case-sensitive
		return s.prepChange(j, row, tail, rows)
	}
	in, err := s.input(rest)
	if err != nil {
		return withNext(err, "/sdd spec <input>") // SDD-114
	}
	j.parts = s.parts("AGENTS.md", "specs/index.md", "specs/roadmap.md")
	j.parts = append(j.parts, s.common()...)
	j.parts = append(j.parts, s.parts("specs/templates/feature.md")...)
	j.parts = append(j.parts, in)
	j.input = in.text
	j.build = func(files []File, pass bool) ([]File, error) {
		out, err := s.buildNewSpec(files, pass)
		for _, f := range out { // the new feature's id, for the next line (SDD-114)
			if feat, perr := parseFeature(f.Content); f.Path != indexPath && perr == nil {
				j.id = feat.ID
			}
		}
		return out, err
	}
	return nil
}

func (s *Service) prepChange(j *job, row IndexRow, tail string, rows []IndexRow) error {
	in, err := s.input(tail)
	if err != nil {
		return withNext(err, "/sdd spec "+row.ID+" <change>") // SDD-114
	}
	_, fp, err := s.featureParts(row, rows)
	if err != nil {
		return err
	}
	j.id, j.instr, j.isChange = row.ID, instructions["spec-change"], true
	j.parts = append(fp, s.parts("specs/templates/change.md", "specs/index.md", "specs/decisions.md")...)
	j.parts = append(j.parts, s.common()...)
	j.parts = append(j.parts, in)
	j.build = func(files []File, _ bool) ([]File, error) {
		files, err := s.applyDecisions(files, j.entries) // SDD-127..135
		if err != nil {
			return nil, err
		}
		return s.buildChange(row, files)
	}
	return nil
}

func (s *Service) prepFeature(ctx context.Context, j *job, rest string, rows []IndexRow) error {
	id, extra := splitFirst(strings.TrimSpace(rest))
	tokens := strings.Fields(extra)
	if id == "" || (j.sub == "implement" && len(tokens) > 0) {
		return fmt.Errorf("/sdd %s takes exactly one feature id. Known ids: %s", j.sub, strings.Join(ids(rows), ", "))
	}
	row, ok := findRow(rows, id)
	if !ok { // SDD-34
		return fmt.Errorf("unknown feature id %q. Known ids: %s", id, strings.Join(ids(rows), ", "))
	}
	f, fp, err := s.featureParts(row, rows)
	if err != nil {
		return err
	}
	j.id = id
	j.cur, j.file = f.Status, row.File
	j.depFiles = map[string]string{}
	for _, dep := range f.DependsOn {
		if d, ok := findRow(rows, dep); ok {
			j.depIDs = append(j.depIDs, dep)
			j.depFiles[d.File] = dep
		}
	}
	if j.sub != "implement" { // SDD-66, SDD-67
		rules, withdrawn := splitRules(fp[0].text, f.ID)
		if j.sub == "spec-review" && len(tokens) > 0 && len(rules) == 0 { // SDD-75
			return fmt.Errorf("%s has no rule ids in its ## Rules section, so partial runs and status are not available. Run the whole /sdd spec-review %s", id, id)
		}
		if j.sub == "spec-validate" && len(tokens) == 1 && tokens[0] == "auto" { // SDD-146
			j.auto, tokens = true, nil
			j.fp = fingerprint([]part{noStatus(fp[0])})
		}
		j.items, j.status, err = parsePartialArgs(j.sub, id, tokens, rules, withdrawn)
		if err != nil {
			return err
		}
		if j.sub == "spec-review" && !j.status && f.Status != "ready" && f.Status != "implemented" { // SDD-76, after SDD-67
			return withNext(fmt.Errorf("%s has status %q: only a ready or implemented feature can be spec-reviewed. Run /sdd spec-validate %s", id, f.Status, id), "/sdd spec-validate "+id)
		}
		j.all = allItems(j.sub, rules)
		if j.items != nil {
			j.instr = partialInstruction(j.sub, j.items)
		}
	}
	j.instr = addNotes(j.instr, ruleNotes(j.sub, j.items, f, fp[0].text)) // SDD-97..99, SDD-145
	allowFeature := func(p string) bool { return p == row.File || p == indexPath }
	switch j.sub {
	case "spec-validate":
		j.parts = append(fp, s.parts("specs/index.md", "specs/roadmap.md", "specs/decisions.md")...)
		j.parts = append(j.parts, s.common()...)
		j.fp = fingerprint([]part{noStatus(fp[0])})                                // the feature file (SDD-71)
		j.refp = func() string { return s.inputFingerprint(row.File, false, nil) } // SDD-78
		j.build = func(files []File, pass bool) ([]File, error) {
			status := "ready"
			if pass && s.currentStatus(row.File) == "implemented" { // SDD-54
				status, j.stays = "implemented", "implemented"
			}
			return s.buildStatus(row, files, pass, status, allowFeature)
		}
		return nil
	case "implement":
		if err := checkReady(f, id); err != nil { // SDD-55
			return err
		}
		if _, err := s.resolve(j.sub); err != nil { // SDD-38 comes before the git check
			return err
		}
		if err := s.checkClean(ctx, f.Modules); err != nil { // SDD-102
			return err
		}
	}
	j.parts = append(s.parts("AGENTS.md"), fp...)
	j.parts = append(j.parts, s.common()...)
	src, err := s.sourceParts(f.Modules)
	if err != nil {
		return err
	}
	j.parts = append(j.parts, src...)
	if j.sub == "spec-review" {
		j.fp = fingerprint(append([]part{noStatus(fp[0])}, withoutFile(src, row.File)...)) // feature file and source files (SDD-71)
		mods := f.Modules
		j.refp = func() string { return s.inputFingerprint(row.File, true, mods) } // SDD-78
		j.build = func(files []File, pass bool) ([]File, error) {
			return s.buildStatus(row, files, true, "implemented", allowFeature)
		}
		return nil
	}
	mods := f.Modules
	j.build = func(files []File, _ bool) ([]File, error) { // SDD-46, SDD-65
		out, err := s.checkPaths(files, func(p string) bool { return underAny(p, mods) })
		if err == nil && len(out) == 0 {
			err = errors.New("the proposal has no files")
		}
		return out, err
	}
	return nil
}

// inputFingerprint fingerprints the current feature file and, when
// withSource is set (spec-review), the module source files, exactly as at
// run start (SDD-71, SDD-78). A read error returns "", which never matches
// and so counts as changed.
func (s *Service) inputFingerprint(file string, withSource bool, modules []string) string {
	text, ok := s.read(file)
	if !ok {
		return ""
	}
	in := []part{noStatus(part{label: file, text: text})}
	if withSource {
		src, err := s.sourceParts(modules)
		if err != nil {
			return ""
		}
		in = append(in, withoutFile(src, file)...)
	}
	return fingerprint(in)
}

func checkReady(f Feature, id string) error {
	switch f.Status {
	case "ready":
		return nil
	case "implemented":
		return withNext(fmt.Errorf("%s is already implemented. Change the spec first with /sdd spec %s <change>, then /sdd spec-validate %s", id, id, id), "/sdd spec "+id+" <change>")
	}
	return withNext(fmt.Errorf("%s has status %q: only a ready feature can be implemented. Run /sdd spec-validate %s", id, f.Status, id), "/sdd spec-validate "+id)
}

// featureParts reads a feature file and its depends_on feature files (SDD-41).
func (s *Service) featureParts(row IndexRow, rows []IndexRow) (Feature, []part, error) {
	text, ok := s.read(row.File)
	if !ok {
		return Feature{}, nil, fmt.Errorf("feature file %s (listed in specs/index.md) cannot be read", row.File)
	}
	f, err := parseFeature(text)
	if err != nil {
		return Feature{}, nil, fmt.Errorf("%s: %w", row.File, err)
	}
	parts := []part{{label: row.File, text: text}}
	for _, dep := range f.DependsOn {
		if d, ok := findRow(rows, dep); ok {
			if dt, ok := s.read(d.File); ok {
				parts = append(parts, part{label: d.File, text: dt})
			}
		}
	}
	return f, parts, nil
}

// parts reads existing files as labeled parts; missing files are left out.
func (s *Service) parts(rels ...string) []part {
	var out []part
	for _, r := range rels {
		if t, ok := s.read(r); ok {
			out = append(out, part{label: r, text: t})
		}
	}
	return out
}

// common returns specs/common/*.md in name order.
func (s *Service) common() []part {
	entries, err := s.Files.ReadDir(s.abs("specs/common"))
	if err != nil {
		return nil
	}
	var rels []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".md") {
			rels = append(rels, "specs/common/"+e.Name())
		}
	}
	sort.Strings(rels)
	return s.parts(rels...)
}

// input reads `<input>`: a file when it is one token naming an existing
// regular file, else free text. Empty input is refused (SDD-33).
func (s *Service) input(rest string) (part, error) {
	in := strings.TrimSpace(rest)
	if in == "" {
		return part{}, errors.New("the input is empty: give free text or a file path")
	}
	if !strings.ContainsFunc(in, unicode.IsSpace) {
		p := in
		if !filepath.IsAbs(p) {
			p = filepath.Join(s.Dir, p)
		}
		if st, err := s.Files.Stat(p); err == nil && st.Mode().IsRegular() {
			b, err := s.Files.Read(p)
			if err != nil {
				return part{}, fmt.Errorf("reading input file %s: %w", in, err)
			}
			return part{label: "input (file: " + in + ")", text: string(b)}, nil
		}
	}
	return part{label: "input", text: in}, nil
}

func splitFirst(s string) (string, string) {
	i := strings.IndexFunc(s, unicode.IsSpace)
	if i < 0 {
		return s, ""
	}
	return s[:i], strings.TrimLeftFunc(s[i:], unicode.IsSpace)
}
