package cli

import (
	"bytes"
	"os"
	"regexp"
	"unicode/utf8"
)

// Input is the terminal input of the app. Bubble Tea v1 reads in fixed-size
// chunks and types the rest of a mouse event split between two of them into the
// input box (TUI-52), so Input holds such a partial event back until the next
// read. It does the same for other split escape sequences and multi-byte
// characters, which Bubble Tea would mistype or drop.
//
// It embeds the file, so Bubble Tea still sees a terminal it can put in raw
// mode and cancel reads on.
type Input struct {
	*os.File
	held []byte
}

var (
	// Only a mouse event starts like this, so it is held after any read.
	partialMouse = regexp.MustCompile(`\x1b\[<[0-9;]*$`)
	// Any unfinished escape sequence, such as a paste marker. It may also be the
	// Esc or Alt+[ key, so it is held only when the read filled the buffer and
	// more input is likely waiting.
	partialSequence = regexp.MustCompile(`\x1b(\[[0-?]*[ -/]*)?$`)
)

// An event in the older X10 format, used by terminals without SGR, is this
// prefix and three bytes of any value.
var x10Prefix = []byte("\x1b[M")

const x10Len = 6

// partialEvent returns where a partial event at the end of b starts, or -1.
// full reports that the read filled the buffer.
func partialEvent(b []byte, full bool) int {
	if i := bytes.LastIndex(b, x10Prefix); i >= 0 {
		if len(b)-i < x10Len {
			return i
		}
		if len(b)-i == x10Len {
			return -1 // complete, even if its last byte looks like a split character
		}
	}
	loc := partialMouse.FindIndex(b)
	if loc == nil && full {
		loc = partialSequence.FindIndex(b)
	}
	if loc != nil {
		return loc[0]
	}
	if full {
		return partialRune(b)
	}
	return -1
}

// partialRune returns where an unfinished multi-byte character at the end of b
// starts, or -1.
func partialRune(b []byte) int {
	for i := len(b) - 1; i >= max(0, len(b)-utf8.UTFMax+1); i-- {
		if utf8.RuneStart(b[i]) {
			if !utf8.FullRune(b[i:]) {
				return i
			}
			break
		}
	}
	return -1
}

// Read returns the held bytes followed by new input, ending before any partial
// escape sequence or character.
func (in *Input) Read(p []byte) (int, error) {
	kept := copy(p, in.held)
	in.held = in.held[kept:]
	n, err := in.File.Read(p[kept:])
	n += kept
	if err != nil {
		return n, err
	}
	full := n == len(p)
	// A full buffer that is one partial event cannot be held: nothing would be left to return.
	if at := partialEvent(p[:n], full); at > 0 || at == 0 && !full {
		in.held = append([]byte(nil), p[at:n]...)
		n = at
	}
	return n, nil
}
