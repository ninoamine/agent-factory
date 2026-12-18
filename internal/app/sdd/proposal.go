package sdd

import (
	"fmt"
	"regexp"
	"strings"
)

// File is one proposed file with its full content (SDD-61).
type File struct {
	Path    string
	Content string
}

var (
	fileRe   = regexp.MustCompile(`^=== FILE: (.+?) ===\s*$`)
	endRe    = regexp.MustCompile(`^=== END FILE ===\s*$`)
	deleteRe = regexp.MustCompile(`^=== DELETE: (.+?) ===\s*$`)
	verdict  = regexp.MustCompile(`(?i)^\s*VERDICT:\s*(pass|fail)\s*$`)
)

// parseProposal reads the fixed proposal format (SDD-45): one block per file,
//
//	=== FILE: path ===
//	<full content>
//	=== END FILE ===
//
// Text outside the blocks is ignored. A DELETE block is returned so the caller
// can reject the proposal (SDD-47). Output with no block, an unclosed block or
// a diff instead of full content is unparsable (SDD-61).
func parseProposal(text string) (files []File, deletes []string, err error) {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for i := 0; i < len(lines); i++ {
		if m := deleteRe.FindStringSubmatch(lines[i]); m != nil {
			deletes = append(deletes, strings.TrimSpace(m[1]))
			continue
		}
		m := fileRe.FindStringSubmatch(lines[i])
		if m == nil {
			continue
		}
		path := strings.TrimSpace(m[1])
		var body []string
		closed := false
		for i++; i < len(lines); i++ {
			if endRe.MatchString(lines[i]) {
				closed = true
				break
			}
			if fileRe.MatchString(lines[i]) {
				return nil, nil, fmt.Errorf("file block %q is not closed with %q", path, "=== END FILE ===")
			}
			body = append(body, lines[i])
		}
		if !closed {
			return nil, nil, fmt.Errorf("file block %q is not closed with %q", path, "=== END FILE ===")
		}
		content := ""
		if len(body) > 0 {
			content = strings.Join(body, "\n") + "\n"
		}
		if looksLikeDiff(body) {
			return nil, nil, fmt.Errorf("file block %q contains a diff; proposals must contain full file content", path)
		}
		files = append(files, File{Path: path, Content: content})
	}
	if len(files) == 0 && len(deletes) == 0 {
		return nil, nil, errNoFileBlock
	}
	return files, deletes, nil
}

// errNoFileBlock is the unparsable-output error of an answer with no file block.
var errNoFileBlock = fmt.Errorf("no %q block found", "=== FILE: <path> ===")

// patchStart is how a bare patch begins (SDD-61).
var patchStart = regexp.MustCompile(`^(@@ -\d+(,\d+)? \+\d+(,\d+)? @@|@@$|\*\*\* Begin Patch)`)

// startsLikePatch looks at the first non-blank line, and past a diff fence (SDD-61).
func startsLikePatch(body []string) bool {
	var lines []string
	for _, l := range body {
		if l = strings.TrimSpace(l); l != "" {
			lines = append(lines, l)
		}
	}
	fenced := len(lines) > 0 && (lines[0] == "```diff" || lines[0] == "```patch")
	if fenced {
		lines = lines[1:]
	}
	switch {
	case len(lines) == 0:
		return false
	case patchStart.MatchString(lines[0]), fenced && strings.HasPrefix(lines[0], "diff --git "):
		return true
	}
	return len(lines) > 1 && strings.HasPrefix(lines[0], "--- ") && strings.HasPrefix(lines[1], "+++ ")
}

func looksLikeDiff(body []string) bool {
	if startsLikePatch(body) {
		return true
	}
	hunk, header := false, false
	for i, l := range body {
		if strings.HasPrefix(l, "diff --git ") {
			return true
		}
		if strings.HasPrefix(l, "@@ ") && strings.Contains(l[3:], " @@") {
			hunk = true
		}
		if strings.HasPrefix(l, "--- ") && i+1 < len(body) && strings.HasPrefix(body[i+1], "+++ ") {
			header = true
		}
	}
	return hunk && header
}

// formatProposal renders files in the proposal format, for `edit` (SDD-49).
func formatProposal(files []File) string {
	var b strings.Builder
	for _, f := range files {
		fmt.Fprintf(&b, "=== FILE: %s ===\n%s", f.Path, f.Content)
		if f.Content != "" && !strings.HasSuffix(f.Content, "\n") {
			b.WriteString("\n")
		}
		b.WriteString("=== END FILE ===\n\n")
	}
	return b.String()
}

// readVerdict reads the marker on the last non-empty line; a missing or
// unreadable marker is a fail (SDD-54).
func readVerdict(text string) (pass bool, found bool) {
	lines := strings.Split(strings.TrimRight(text, " \t\r\n"), "\n")
	m := verdict.FindStringSubmatch(lines[len(lines)-1])
	if m == nil {
		return false, false
	}
	return strings.EqualFold(m[1], "pass"), true
}
