package sdd

import "strings"

const (
	fileMarker = "=== FILE: "
	hiddenNote = " (content hidden; see the diff)"
	// hiddenNoDiffNote is for implement, which shows no diff (SDD-109).
	hiddenNoDiffNote = " (content hidden)"
)

// hider is the display filter that keeps the content of file blocks off the
// screen while a run streams (SDD-87, SDD-88). It works on whole lines and
// matches markers with the parser's expressions (SDD-89).
type hider struct {
	note    string // replaces hiddenNote when set
	buf     string // unfinished line: held outside a block, hidden inside one
	passing bool   // the current line is already known not to be a marker
	inBlock bool
	hid     bool // a file block was opened
	count   int  // hidden content lines of every block (SDD-91)
}

// feed takes a chunk and returns the text to show.
func (h *hider) feed(chunk string) string {
	var out strings.Builder
	for chunk != "" {
		seg, rest, complete := strings.Cut(chunk, "\n")
		chunk = rest
		if h.passing {
			out.WriteString(seg)
			if complete {
				out.WriteString("\n")
				h.passing = false
			}
			continue
		}
		h.buf += seg
		switch {
		case complete:
			out.WriteString(h.line("\n"))
		case !h.inBlock && !strings.HasPrefix(fileMarker, h.buf) && !strings.HasPrefix(h.buf, fileMarker):
			out.WriteString(h.buf)
			h.buf, h.passing = "", true
		}
	}
	return out.String()
}

// line decides the buffered line, ended by eol, and returns what to show.
func (h *hider) line(eol string) string {
	l := h.buf
	h.buf = ""
	body := strings.TrimSuffix(l, "\r")
	if h.inBlock {
		if endRe.MatchString(body) {
			h.inBlock = false
		} else {
			h.count++
		}
		return ""
	}
	if fileRe.MatchString(body) {
		h.inBlock, h.hid = true, true
		note := h.note
		if note == "" {
			note = hiddenNote
		}
		return strings.TrimRight(body, " \t\r") + note + eol
	}
	return l + eol
}

// flush releases text held outside a block. Inside a block nothing is shown.
func (h *hider) flush() string {
	if h.inBlock || h.buf == "" {
		return ""
	}
	return h.line("")
}

// hidden is the number of content lines kept off the screen, counting an
// unfinished last line (SDD-91).
func (h *hider) hidden() int {
	if h.inBlock && h.buf != "" && !endRe.MatchString(h.buf) {
		return h.count + 1
	}
	return h.count
}
