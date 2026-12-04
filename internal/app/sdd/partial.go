package sdd

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
)

// Partial runs of spec-validate and spec-review (SDD-66..74, D-044, D-045).

// validateParts are the spec-validate parts, in display order (SDD-68).
var validateParts = []string{"rules", "acceptance", "consistency"}

var partChecks = map[string]string{
	"rules":       "each rule is clear, testable, has a unique id and covers one behavior",
	"acceptance":  "each rule has at least one concrete acceptance criterion",
	"consistency": "depends_on, specs/index.md, specs/roadmap.md and specs/decisions.md agree with the spec",
}

// partialResult is the in-memory result set of one feature and subcommand (SDD-71).
type partialResult struct {
	fp  string          // fingerprint of the inputs when the results were recorded
	res map[string]bool // part or rule id -> pass
}

func partialKey(sub, id string) string { return sub + " " + id }

// ruleIDs returns the feature's rule ids: `<ID>-<n>` tokens starting a list
// item in the `## Rules` section (SDD-67), in file order, without duplicates.
func ruleIDs(text, id string) []string {
	re := regexp.MustCompile(`^-\s+(` + regexp.QuoteMeta(id) + `-\d+)\b`)
	var out []string
	seen := map[string]bool{}
	in := false
	for _, line := range strings.Split(text, "\n") {
		t := strings.TrimRight(line, "\r")
		if strings.HasPrefix(t, "## ") {
			in = strings.TrimSpace(t[3:]) == "Rules"
			continue
		}
		if !in {
			continue
		}
		if m := re.FindStringSubmatch(t); m != nil && !seen[m[1]] {
			seen[m[1]] = true
			out = append(out, m[1])
		}
	}
	return out
}

// fingerprint hashes the inputs a partial result depends on (SDD-71).
func fingerprint(parts []part) string {
	h := sha256.New()
	for _, p := range parts {
		fmt.Fprintf(h, "%s\x00%d\x00%d\x00%s\x00", p.label, p.size, len(p.text), p.text)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// parsePartialArgs checks the tokens after `<id>` (SDD-66, SDD-67).
// It returns the selected items, or status=true for `status`.
func parsePartialArgs(sub, id string, tokens, rules []string) (items []string, status bool, err error) {
	if len(tokens) == 0 {
		return nil, false, nil
	}
	if sub == "spec-validate" {
		if len(tokens) > 1 {
			return nil, false, fmt.Errorf("/sdd spec-validate %s takes at most one part or status. Parts: %s", id, strings.Join(validateParts, ", "))
		}
		if tokens[0] == "status" {
			return nil, true, nil
		}
		for _, p := range validateParts {
			if p == tokens[0] {
				return []string{p}, false, nil
			}
		}
		return nil, false, fmt.Errorf("unknown part %q. Parts: %s, or status", tokens[0], strings.Join(validateParts, ", "))
	}
	known := map[string]bool{}
	for _, r := range rules {
		known[r] = true
	}
	seen := map[string]bool{}
	for _, t := range tokens {
		if t == "status" {
			if len(tokens) > 1 {
				return nil, false, fmt.Errorf("/sdd spec-review %s status takes no other argument", id)
			}
			return nil, true, nil
		}
		if !known[t] {
			return nil, false, fmt.Errorf("unknown rule id %q for %s. Rule ids: %s", t, id, orNone(rules))
		}
		if !seen[t] {
			seen[t] = true
			items = append(items, t)
		}
	}
	return items, false, nil
}

// allItems returns every part or rule id a subcommand tracks for a feature.
func allItems(sub string, rules []string) []string {
	if sub == "spec-validate" {
		return validateParts
	}
	return rules
}

// current returns the recorded results when their fingerprint still matches.
func (s *Service) current(key, fp string) map[string]bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r, ok := s.partial[key]; ok && r.fp == fp {
		return r.res
	}
	return nil
}

// record stores one partial verdict for the items; stale results are dropped
// first (SDD-71). It reports whether every item now passes (SDD-72).
func (s *Service) record(key, fp string, items []string, pass bool, all []string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.partial == nil {
		s.partial = map[string]*partialResult{}
	}
	r, ok := s.partial[key]
	if !ok || r.fp != fp {
		r = &partialResult{fp: fp, res: map[string]bool{}}
		s.partial[key] = r
	}
	for _, it := range items {
		r.res[it] = pass
	}
	if len(all) == 0 {
		return false
	}
	for _, it := range all {
		if !r.res[it] {
			return false
		}
	}
	return true
}

// statusReply lists each part or rule id as passed, failed or not run (SDD-73).
func (s *Service) statusReply(j *job) Reply {
	res := s.current(partialKey(j.sub, j.id), j.fp)
	lines := []string{fmt.Sprintf("/sdd %s %s partial results:", j.sub, j.id)}
	for _, it := range j.all {
		state := "not run"
		if pass, ok := res[it]; ok {
			state = map[bool]string{true: "passed", false: "failed"}[pass]
		}
		lines = append(lines, fmt.Sprintf("  %s: %s", it, state))
	}
	if len(j.all) == 0 {
		lines = append(lines, "  no rule ids found in the ## Rules section")
	}
	return Reply{Lines: []string{strings.Join(lines, "\n")}}
}

// partialInstruction limits the run to a part or rule ids and asks for
// problems and a verdict only, never a spec copy (SDD-69).
func partialInstruction(sub string, items []string) string {
	if sub == "spec-validate" {
		p := items[0]
		return "You validate one part of a feature spec: " + p + ". Check only this: " + partChecks[p] +
			". List the problems you find. Do not return file blocks, and do not copy or rewrite the spec.\n" + verdictFormat
	}
	return "You review the code under the feature's modules against these rules of its spec only: " + strings.Join(items, ", ") +
		". For each, say covered or not, and list gaps. Do not return file blocks, and do not copy the spec.\n" + verdictFormat
}

// afterPartial records the verdict and proposes the status change once all
// items pass (SDD-70, SDD-71, SDD-72).
func (s *Service) afterPartial(j *job, text string) (Reply, error) {
	pass, found := readVerdict(text)
	note := "verdict: " + map[bool]string{true: "pass", false: "fail"}[pass]
	if !found {
		note += " (no VERDICT marker found; counted as fail)"
	}
	note += " for " + strings.Join(j.items, ", ")
	if j.refp != nil && j.refp() != j.fp { // SDD-78
		return Reply{Lines: []string{note, "warning: the files changed during the run; the result was not kept and nothing was written. Run it again"}}, nil
	}
	if !s.record(partialKey(j.sub, j.id), j.fp, j.items, pass, j.all) {
		msg := "partial run: nothing was written. See /sdd " + j.sub + " " + j.id + " status"
		if !pass {
			msg = "the problems are shown above; " + msg
		}
		return Reply{Lines: []string{note, msg}}, nil
	}
	j.allPassed = true // no redo on this proposal (SDD-77)
	j.pass = true      // an `edit` re-check keeps the status-only proposal (SDD-72, SDD-49)
	final, err := j.build(nil, true)
	if err != nil {
		return Reply{}, err
	}
	r, err := s.present(j, final, text)
	r.Lines = append([]string{note, "all parts passed on the current files"}, r.Lines...)
	return r, err
}
