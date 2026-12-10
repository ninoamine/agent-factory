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
	problems    []string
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
	return &result{title: title, pass: pass, found: found, problems: readProblems(text)}
}

// passed is false for subcommands without a verdict.
func (r *result) passed() bool { return r != nil && r.pass }

// lines renders the summary block; changes are the proposed file paths.
func (r *result) lines(changes []string) []string {
	if r == nil {
		return nil
	}
	verdictWord := "FAIL"
	if r.pass {
		verdictWord = "PASS"
	}
	head := fmt.Sprintf("── %s: %s ", r.title, verdictWord)
	out := []string{head + strings.Repeat("─", max(1, summaryWidth-utf8.RuneCountInString(head)))}
	if !r.found {
		out = append(out, "no VERDICT marker found; counted as fail")
	}
	switch {
	case r.pass:
	case len(r.problems) == 0:
		out = append(out, "Problems: could not be extracted; see the answer above")
	default:
		out = append(out, "Problems:")
		for i, p := range r.problems {
			out = append(out, fmt.Sprintf("  %d. %s", i+1, p))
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
