package sdd

import (
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Decision entries (SDD-127..135, D-061): the model returns only the new
// entries; the tool assigns the id and the date and inserts the lines, so no
// existing byte of specs/decisions.md can change.

var (
	decisionsRe    = regexp.MustCompile(`^=== DECISIONS ===\s*$`)
	endDecisionsRe = regexp.MustCompile(`^=== END DECISIONS ===\s*$`)
	entryLineRe    = regexp.MustCompile(`^(?:- |\| )D-(\d+)`)
	bareIDRe       = regexp.MustCompile(`^D-\d+$`)
)

// parseDecisions reads the `=== DECISIONS ===` block (SDD-127). Marker-like
// lines inside a file block are file content. found tells that a block exists.
func parseDecisions(text string) (entries []string, found bool, err error) {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	inFile := false
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		switch {
		case inFile:
			inFile = !endRe.MatchString(l)
		case fileRe.MatchString(l):
			inFile = true
		case decisionsRe.MatchString(l):
			if found {
				return nil, true, errors.New("more than one === DECISIONS === block")
			}
			found = true
			closed := false
			for i++; i < len(lines); i++ {
				if endDecisionsRe.MatchString(lines[i]) {
					closed = true
					break
				}
				if e := strings.TrimSpace(lines[i]); e != "" {
					entries = append(entries, e)
				}
			}
			if !closed {
				return nil, true, errors.New("the === DECISIONS === block is not closed with === END DECISIONS ===")
			}
		}
	}
	return entries, found, nil
}

// decisionLines builds the lines to add for entries on the current file (SDD-128).
func decisionLines(old string, entries []string, now time.Time) ([]string, error) {
	for _, e := range entries {
		switch {
		case strings.Contains(e, "|"):
			return nil, fmt.Errorf("bad decision entry: it contains %q: %s", "|", e)
		case bareIDRe.MatchString(e):
			return nil, fmt.Errorf("bad decision entry: it has an id and no text: %s", e)
		}
	}
	next, table := 1, false
	for _, l := range strings.Split(old, "\n") {
		if m := entryLineRe.FindStringSubmatch(l); m != nil {
			if n, err := strconv.Atoi(m[1]); err == nil && n >= next {
				next = n + 1
			}
			table = strings.HasPrefix(l, "|")
		}
	}
	date := now.Format("2006-01-02")
	var out []string
	for _, e := range entries {
		id := fmt.Sprintf("D-%03d", next)
		next++
		if table {
			out = append(out, fmt.Sprintf("| %s | %s (%s) | decided |", id, e, date))
		} else {
			out = append(out, fmt.Sprintf("- %s %s %s", id, date, e))
		}
	}
	return out, nil
}

// insertLines puts lines directly after the last entry line, or at the end of
// the file, changing no existing byte (SDD-129).
func insertLines(old string, add []string) string {
	pos := len(old)
	for off := 0; off < len(old); {
		end := strings.Index(old[off:], "\n")
		next := len(old)
		if end >= 0 {
			next = off + end + 1
		}
		if entryLineRe.MatchString(old[off:next]) {
			pos = next
		}
		off = next
	}
	nl := "\n"
	if strings.Contains(old, "\r\n") { // keep the file's line ending
		nl = "\r\n"
	}
	head, tail := old[:pos], old[pos:]
	if head != "" && !strings.HasSuffix(head, "\n") {
		head += nl
	}
	return head + strings.Join(add, nl) + nl + tail
}

// rejectRewrite explains a file block for specs/decisions.md (SDD-132).
func rejectRewrite(old, proposed string) error {
	if strings.HasPrefix(proposed, old) {
		return errors.New("proposal rejected: send new decision entries in a === DECISIONS === block, not the whole specs/decisions.md")
	}
	ol, nl := strings.Split(old, "\n"), strings.Split(proposed, "\n")
	n := 0
	for n < len(ol) && n < len(nl) && ol[n] == nl[n] {
		n++
	}
	at := func(l []string) string {
		if n < len(l) {
			return l[n]
		}
		return "(none)"
	}
	return fmt.Errorf("proposal rejected: specs/decisions.md may not change existing text; send new decision entries in a === DECISIONS === block\nline %d on disk: %s\nline %d proposed: %s", n+1, at(ol), n+1, at(nl))
}

// applyDecisions turns the entries into a specs/decisions.md file added to
// files (SDD-127..134). A file block for it is rejected (SDD-132).
func (s *Service) applyDecisions(files []File, entries []string) ([]File, error) {
	old, _ := s.read(decisionsPath)
	for _, f := range files {
		if path.Clean(filepath.ToSlash(f.Path)) == decisionsPath {
			return nil, rejectRewrite(old, f.Content)
		}
	}
	if len(entries) == 0 { // SDD-130
		return files, nil
	}
	now := time.Now
	if s.Now != nil {
		now = s.Now
	}
	add, err := decisionLines(old, entries, now())
	if err != nil {
		return nil, err
	}
	out := append([]File(nil), files...)
	return append(out, File{Path: decisionsPath, Content: insertLines(old, add)}), nil
}

// formatProposalWith renders a proposal for `edit`: the decisions file is shown
// as its entries in a DECISIONS block (SDD-133).
func formatProposalWith(files []File, entries []string) string {
	var keep []File
	for _, f := range files {
		if f.Path != decisionsPath {
			keep = append(keep, f)
		}
	}
	out := formatProposal(keep)
	if len(entries) > 0 {
		out += "=== DECISIONS ===\n" + strings.Join(entries, "\n") + "\n=== END DECISIONS ===\n"
	}
	return out
}
