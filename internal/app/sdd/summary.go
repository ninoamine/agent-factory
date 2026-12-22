package sdd

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

// summaryWidth is the width the summary frame lines are filled to.
const summaryWidth = 60

const rawHeader = "raw answer (the proposal could not be read):"

var problemRe = regexp.MustCompile(`^\s*\d+\. (.*\S)\s*$`)

// checking reports whether sub gives a verdict and a result summary.
func checking(sub string) bool {
	return sub == "spec-validate" || sub == "spec-review" || sub == "review"
}

// readProblems reads the last PROBLEMS block (SDD-82). It returns nil when the
// block is missing, unclosed or holds no problem line.
func readProblems(text string) []string {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	start := -1
	for i, l := range lines {
		if strings.TrimRight(l, " \t") == "=== PROBLEMS ===" {
			start = i
		}
	}
	if start < 0 {
		return nil
	}
	var out []string
	for _, l := range lines[start+1:] {
		if strings.TrimRight(l, " \t") == "=== END PROBLEMS ===" {
			return out
		}
		if m := problemRe.FindStringSubmatch(l); m != nil {
			out = append(out, m[1])
		}
	}
	return nil
}

// result is the outcome of one completed checking run (SDD-83).
type result struct {
	title       string // subcommand, id and partial items
	pass, found bool
	rejected    bool // the answer was not used (SDD-116)
	problems    []string
	deps        []depProblem // problems in dependency features (SDD-118)
}

// depProblem is a problem tagged `[<ID>] ` with a dependency feature id (SDD-118).
type depProblem struct{ id, text string }

// firstDep is the dependency of the first dependency problem, or "".
func (r *result) firstDep() string {
	if r == nil || len(r.deps) == 0 {
		return ""
	}
	return r.deps[0].id
}

// splitDeps separates own problems from those tagged with a depends_on id (SDD-118).
// Any other text, including `[X] ` with an unknown id, stays an own problem.
func splitDeps(all, depIDs []string) (own []string, deps []depProblem) {
	for _, p := range all {
		if strings.HasPrefix(p, "[") {
			if end := strings.Index(p, "] "); end > 1 {
				id, rest := p[1:end], strings.TrimSpace(p[end+2:])
				if rest != "" && contains(depIDs, id) {
					deps = append(deps, depProblem{id: id, text: rest})
					continue
				}
			}
		}
		own = append(own, p)
	}
	return own, deps
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func newResult(j *job, text string) *result {
	title := j.sub
	if j.id != "" && j.sub != "review" {
		title += " " + j.id
	}
	if len(j.items) > 0 {
		title += " " + strings.Join(j.items, " ")
	}
	pass, found := readVerdict(text)
	own, deps := splitDeps(readProblems(text), j.depIDs)
	return &result{title: title, pass: pass, found: found, problems: own, deps: deps}
}

// passed is false for subcommands without a verdict and for a rejected answer.
func (r *result) passed() bool { return r != nil && r.pass && !r.rejected }

// lines renders the summary block; changes are the proposed file paths.
func (r *result) lines(changes []string) []string {
	if r == nil {
		return nil
	}
	verdictWord := "FAIL"
	if r.pass {
		verdictWord = "PASS"
		if r.rejected { // a rejected answer is never shown as a pass (SDD-83)
			verdictWord = "REJECTED"
		}
	}
	head := fmt.Sprintf("── %s: %s ", r.title, verdictWord)
	out := []string{head + strings.Repeat("─", max(1, summaryWidth-utf8.RuneCountInString(head)))}
	if !r.found {
		out = append(out, "no VERDICT marker found; counted as fail")
	}
	switch {
	case r.pass:
	case len(r.problems) == 0 && len(r.deps) == 0:
		out = append(out, "Problems: could not be extracted; see the answer above")
	default:
		if len(r.problems) > 0 {
			out = append(out, "Problems:")
			for i, p := range r.problems {
				out = append(out, fmt.Sprintf("  %d. %s", i+1, p))
			}
		}
		if len(r.deps) > 0 { // SDD-118
			out = append(out, "Dependency problems:")
			for i, d := range r.deps {
				out = append(out, fmt.Sprintf("  %d. %s: %s", i+1, d.id, d.text))
			}
		}
	}
	if len(changes) > 0 {
		out = append(out, "Proposed changes:")
		for _, c := range changes {
			out = append(out, "  "+c)
		}
	}
	return append(out, strings.Repeat("─", summaryWidth))
}
