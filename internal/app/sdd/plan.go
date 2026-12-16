package sdd

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ninoamine/agent-factory/internal/app/execution"
)

// Requests too big for the model (SDD-160..167, D-069).

// Sizes above which a new spec request is warned about (SDD-163).
const (
	largeInputRunes = 1500
	largeInputItems = 4
)

var listItem = regexp.MustCompile(`(?m)^[ \t]*(?:[-*]|[0-9]+\.) `)

func tooLarge(input string) bool {
	return utf8.RuneCountInString(input) > largeInputRunes ||
		len(listItem.FindAllStringIndex(input, largeInputItems)) >= largeInputItems
}

// advice is what to try instead (SDD-161).
func (j *job) advice() []string {
	switch {
	case j.sub == "roadmap":
		return []string{"try: make the request shorter", "     or: /sdd plan <input> to get a list of smaller features"}
	case j.isChange:
		return []string{"try: split the change into smaller ones, one /sdd spec " + j.id + " <change> per part"}
	}
	return []string{"try: split the request into smaller features, one /sdd spec per feature", "     or: /sdd plan <input> to get a list of smaller features"}
}

// mayBeTooLarge is decided from typed values only (SDD-160).
func (j *job) mayBeTooLarge(rec execution.Record) bool {
	return (j.sub == "spec" || j.sub == "roadmap") &&
		rec.Status == execution.StatusError && (rec.Retryable || rec.OutputLimit)
}

func (j *job) tooLargeReply(hidden int) Reply {
	line := "the request may be too large for this model"
	if hidden > 0 {
		line += fmt.Sprintf(" (output so far: %d lines)", hidden)
	}
	next := j.next(outFailed)
	if j.sub == "spec" && !j.isChange { // SDD-162
		_, input := splitFirst(j.args)
		next = "next: /sdd plan " + input
	}
	return Reply{Lines: append([]string{line, "nothing was written"}, j.advice()...), Next: next}
}

func (s *Service) prepPlan(j *job, rest string, rows []IndexRow) error {
	in, err := s.input(rest)
	if err != nil {
		return withNext(err, "/sdd plan <input>")
	}
	j.parts = append(s.parts("specs/index.md", "specs/roadmap.md", "specs/common/project.md"), in)
	j.rows = rows
	return nil
}

type planned struct {
	id, desc string
	deps     []string
}

const (
	featuresOpen  = "=== FEATURES ==="
	featuresClose = "=== END FEATURES ==="
)

// parsePlan reads the last features block and checks it (SDD-165, SDD-166).
func parsePlan(text string, rows []IndexRow) ([]planned, error) {
	var block, last []string
	open, closed := false, false
	for _, l := range strings.Split(text, "\n") {
		switch l = strings.TrimRight(l, " \t\r"); {
		case l == featuresOpen:
			block, open, closed = nil, true, false
		case open && l == featuresClose:
			last, open, closed = block, false, true
		case open:
			block = append(block, l)
		}
	}
	if open || !closed {
		return nil, errors.New("there is no complete " + featuresOpen + " block")
	}
	known := map[string]bool{}
	for _, r := range rows {
		known[r.ID] = true
	}
	var out []planned
	for _, l := range last {
		if strings.TrimSpace(l) == "" {
			continue
		}
		f := strings.Split(l, "|")
		if len(f) != 3 {
			return nil, fmt.Errorf("this line does not have three fields: %s", l)
		}
		p := planned{id: strings.TrimSpace(f[0]), desc: strings.TrimSpace(f[1])}
		if p.id == "" || strings.ContainsFunc(p.id, unicode.IsSpace) {
			return nil, fmt.Errorf("invalid feature id %q", p.id)
		}
		if p.desc == "" {
			return nil, fmt.Errorf("%s has no description", p.id)
		}
		if known[p.id] {
			return nil, fmt.Errorf("feature id %s is already used", p.id)
		}
		if deps := strings.TrimSpace(f[2]); !strings.EqualFold(deps, "none") {
			for _, d := range strings.Split(deps, ",") {
				d = strings.TrimSpace(d)
				if !known[d] {
					return nil, fmt.Errorf("%s depends on %q, which is not in the index or earlier in the list", p.id, d)
				}
				p.deps = append(p.deps, d)
			}
		}
		known[p.id] = true
		out = append(out, p)
	}
	if len(out) == 0 {
		return nil, errors.New("the list is empty")
	}
	return out, nil
}

// command is the ready-to-copy line. The colon keeps the first word from
// matching a feature id (SDD-64, SDD-167).
func (p planned) command() string {
	c := "/sdd spec " + p.id + ": " + p.desc
	if len(p.deps) > 0 {
		c += " (depends on " + strings.Join(p.deps, ", ") + ")"
	}
	return c
}

func (j *job) afterPlan(text string, hid bool) Reply {
	list, err := parsePlan(text, j.rows)
	if err != nil {
		lines := []string{"rejected: " + err.Error(), "nothing was written"}
		if hid { // part of the answer is not on screen yet (SDD-166)
			lines = append(lines, rawHeader, strings.TrimRight(text, "\n"))
		}
		return Reply{Lines: lines, Next: "next: " + j.rerun()}
	}
	lines := []string{"features:"}
	for _, p := range list {
		deps := "none"
		if len(p.deps) > 0 {
			deps = strings.Join(p.deps, ", ")
		}
		lines = append(lines, fmt.Sprintf("  %s | %s | depends on: %s", p.id, p.desc, deps))
	}
	lines = append(lines, "commands:")
	for _, p := range list {
		lines = append(lines, "  "+p.command())
	}
	return Reply{Lines: lines, Next: "next: " + list[0].command()}
}
