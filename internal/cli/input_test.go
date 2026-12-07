package cli

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

const wheelUpEvent = "\x1b[<64;45;12M"

// pipeInput returns an Input fed by writes to the returned file.
func pipeInput(t *testing.T) (*Input, *os.File) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close(); w.Close() })
	return &Input{File: r}, w
}

func TestTUI52_WheelBurstNeverTypesIntoTheInput(t *testing.T) {
	for format, event := range map[string]string{"SGR": wheelUpEvent, "X10": "\x1b[M`!!"} {
		for _, prefix := range []string{"", "a", "ab", "abc", "abcd", "abcde"} {
			burst(t, format+" after "+prefix, event, prefix)
		}
	}
}

func burst(t *testing.T, name, event, prefix string) {
	t.Run("TUI-52 burst through the terminal reader, "+name, func(t *testing.T) {
		m := New(newBackend(newAdapter()))
		in, w := pipeInput(t)
		p := tea.NewProgram(m, tea.WithInput(in), tea.WithOutput(io.Discard), tea.WithoutSignals())
		m.SetSender(p.Send)
		done := make(chan error, 1)
		go func() { _, err := p.Run(); done <- err }()

		// "z" marks the end of the burst; Ctrl+C then quits the idle app.
		if _, err := w.WriteString(prefix + strings.Repeat(event, 200) + "z\x03"); err != nil {
			t.Fatal(err)
		}
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(5 * time.Second):
			p.Kill()
			t.Fatal("the program did not exit")
		}
		if got := m.input.Value(); got != prefix+"z" {
			t.Fatalf("input %q, want %q", got, prefix+"z")
		}
	})
}

func TestTUI52_InputHoldsOnlyPartialMouseEvents(t *testing.T) {
	read := func(t *testing.T, in *Input, size int) string {
		t.Helper()
		p := make([]byte, size)
		n, err := in.Read(p)
		if err != nil {
			t.Fatal(err)
		}
		return string(p[:n])
	}
	write := func(w *os.File, s string) { _, _ = w.Write([]byte(s)) }

	t.Run("TUI-52 event split across reads", func(t *testing.T) {
		in, w := pipeInput(t)
		write(w, "ab\x1b[<64;4")
		if got := read(t, in, 256); got != "ab" {
			t.Fatalf("first read %q", got)
		}
		write(w, "5;12M")
		if got := read(t, in, 256); got != wheelUpEvent {
			t.Fatalf("second read %q", got)
		}
	})
	t.Run("TUI-52 Esc and Alt+[ are not delayed", func(t *testing.T) {
		in, w := pipeInput(t)
		for _, key := range []string{"\x1b", "\x1b["} {
			write(w, key)
			if got := read(t, in, 256); got != key {
				t.Fatalf("read %q, want %q", got, key)
			}
		}
	})
	t.Run("TUI-52 nothing is lost", func(t *testing.T) {
		in, w := pipeInput(t)
		want := strings.Repeat("x"+wheelUpEvent, 40)
		write(w, want)
		var got bytes.Buffer
		for got.Len() < len(want) {
			got.WriteString(read(t, in, 16))
		}
		if got.String() != want {
			t.Fatalf("got %q", got.String())
		}
	})
}

func TestTUI13_LargeBurstKeepsEveryCharacter(t *testing.T) {
	// Two, three and four byte characters, shifted across the read boundary.
	text := strings.Repeat("é€🙂", 100)
	for _, prefix := range []string{"", "a", "ab", "abc", "abcd", "abcde", "abcdef", "abcdefg", "abcdefgh"} {
		for name, data := range map[string]string{"typed": prefix + text, "pasted": "\x1b[200~" + prefix + text + "\x1b[201~"} {
			t.Run("TUI-13 input box keeps "+name+" text after "+prefix, func(t *testing.T) {
				m := New(newBackend(newAdapter()))
				in, w := pipeInput(t)
				p := tea.NewProgram(m, tea.WithInput(in), tea.WithOutput(io.Discard), tea.WithoutSignals())
				m.SetSender(p.Send)
				done := make(chan error, 1)
				go func() { _, err := p.Run(); done <- err }()
				if _, err := w.WriteString(data + "\x03"); err != nil {
					t.Fatal(err)
				}
				select {
				case err := <-done:
					if err != nil {
						t.Fatal(err)
					}
				case <-time.After(5 * time.Second):
					p.Kill()
					t.Fatal("the program did not exit")
				}
				if got := m.input.Value(); got != prefix+text {
					t.Fatalf("got %d bytes, want %d", len(got), len(prefix+text))
				}
			})
		}
	}
}

func TestTUI52_PartialEventBounds(t *testing.T) {
	for _, tc := range []struct {
		name, in string
		full     bool
		want     int
	}{
		{"complete X10 event ending in a high byte", "a\x1b[M !\xc3", true, -1},
		{"split character in a full read", "ab\xe2\x82", true, 2},
		{"short read is not held for a character", "ab\xe2\x82", false, -1},
		{"complete character", "abé", true, -1},
		{"split paste marker in a full read", "ab\x1b[20", true, 2},
		{"short read is not held for a paste marker", "ab\x1b[20", false, -1},
		{"complete paste marker", "ab\x1b[200~", true, -1},
	} {
		t.Run("TUI-52 "+tc.name, func(t *testing.T) {
			if got := partialEvent([]byte(tc.in), tc.full); got != tc.want {
				t.Fatalf("got %d, want %d", got, tc.want)
			}
		})
	}
}

func TestTUI13_PasteBehindABurstHasNoMarkerText(t *testing.T) {
	// The filler moves the paste start marker across the 256-byte read boundary.
	for size := 248; size <= 258; size++ {
		t.Run("TUI-13 paste marker split at the read boundary", func(t *testing.T) {
			filler := strings.Repeat("k", size)
			m := New(newBackend(newAdapter()))
			in, w := pipeInput(t)
			p := tea.NewProgram(m, tea.WithInput(in), tea.WithOutput(io.Discard), tea.WithoutSignals())
			m.SetSender(p.Send)
			done := make(chan error, 1)
			go func() { _, err := p.Run(); done <- err }()
			if _, err := w.WriteString(filler + "\x1b[200~pasted\x1b[201~\x03"); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(5 * time.Second):
				p.Kill()
				t.Fatal("the program did not exit")
			}
			if got := m.input.Value(); got != filler+"pasted" {
				t.Fatalf("size %d: input ends %q", size, got[max(0, len(got)-20):])
			}
		})
	}
}
