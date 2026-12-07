package cli

import "strings"

// recall holds the submitted lines that Up and Down bring back. It lives in
// memory only and is never written to a file (TUI-40).
type recall struct {
	entries []string // oldest first, each exactly as typed (TUI-38)
	back    int      // entries from the newest end; 0 means not navigating
	draft   string   // input box content when navigating started
}

// add records a submitted line, skipping blank lines and a repeat of the newest
// entry (TUI-39).
func (r *recall) add(text string) {
	if strings.TrimSpace(text) == "" {
		return
	}
	if n := len(r.entries); n > 0 && r.entries[n-1] == text {
		return
	}
	r.entries = append(r.entries, text)
}

// stop ends navigation (TUI-48).
func (r *recall) stop() { r.back, r.draft = 0, "" }

// older returns the next older entry; current is the input box content, kept as
// the draft when navigation starts. ok is false when there is none (TUI-43).
func (r *recall) older(current string) (string, bool) {
	if r.back >= len(r.entries) {
		return "", false
	}
	if r.back == 0 {
		r.draft = current
	}
	r.back++
	return r.entries[len(r.entries)-r.back], true
}

// newer returns the next newer entry, or the draft past the newest one
// (TUI-44). ok is false when not navigating (TUI-45).
func (r *recall) newer() (string, bool) {
	if r.back == 0 {
		return "", false
	}
	r.back--
	if r.back == 0 {
		return r.draft, true
	}
	return r.entries[len(r.entries)-r.back], true
}
