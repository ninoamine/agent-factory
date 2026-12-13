package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"
)

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

type idle struct {
	started chan struct{}
	mouse   bool
}

func (m idle) Init() tea.Cmd                       { close(m.started); return nil }
func (m idle) Update(tea.Msg) (tea.Model, tea.Cmd) { return m, nil }
func (m idle) View() tea.View {
	v := tea.NewView("")
	v.AltScreen = true
	if m.mouse {
		v.MouseMode = tea.MouseModeCellMotion
	}
	return v
}

func TestTUI54_MouseCaptureAfterTheEditor(t *testing.T) {
	const enable = "\x1b[?1002h"
	for _, mouse := range []bool{true, false} {
		t.Run("TUI-54 TUI-50 resume keeps the capture setting", func(t *testing.T) {
			in, w := io.Pipe()
			defer w.Close()
			out := &syncBuffer{}
			m := idle{started: make(chan struct{}), mouse: mouse}
			p := tea.NewProgram(m, tea.WithInput(in), tea.WithOutput(out), tea.WithoutSignals())
			done := make(chan error, 1)
			go func() { _, err := p.Run(); done <- err }()
			<-m.started

			p.Send(struct{}{}) // the event loop is running
			if err := p.ReleaseTerminal(); err != nil {
				t.Fatal(err)
			}
			before := len(out.String())
			if err := resume(p, mouse)(); err != nil {
				t.Fatal(err)
			}
			p.Quit()
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			if got := strings.Contains(out.String()[before:], enable); got != mouse {
				t.Fatalf("mouse=%v: capture re-enabled=%v", mouse, got)
			}
		})
	}
}

func TestTUI54_CaptureAtStartup(t *testing.T) {
	for _, mouse := range []bool{true, false} {
		t.Run("TUI-54 startup options follow the setting", func(t *testing.T) {
			in, w := io.Pipe()
			defer w.Close()
			out := &syncBuffer{}
			m := idle{started: make(chan struct{}), mouse: mouse}
			p := tea.NewProgram(m, tea.WithInput(in), tea.WithOutput(out), tea.WithoutSignals())
			done := make(chan error, 1)
			go func() { _, err := p.Run(); done <- err }()
			<-m.started
			p.Quit()
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			if got := strings.Contains(out.String(), "\x1b[?1002h"); got != mouse {
				t.Fatalf("mouse=%v: capture enabled=%v", mouse, got)
			}
		})
	}
}

func TestTUI52_TerminalInput(t *testing.T) {
	dir := t.TempDir()
	redirected, tty := filepath.Join(dir, "stdin"), filepath.Join(dir, "tty")
	for _, p := range []string{redirected, tty} {
		if err := os.WriteFile(p, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	stdin, err := os.Open(redirected)
	if err != nil {
		t.Fatal(err)
	}
	defer stdin.Close()

	t.Run("TUI-52 redirected stdin reads the controlling terminal", func(t *testing.T) {
		got := terminalInput(stdin, tty)
		if got == nil || got.Name() != tty {
			t.Fatalf("got %v", got)
		}
		got.Close()
	})
	t.Run("TUI-52 no controlling terminal", func(t *testing.T) {
		if got := terminalInput(stdin, filepath.Join(dir, "none")); got != nil {
			t.Fatalf("got %s", got.Name())
		}
	})
	t.Run("TUI-52 terminal stdin is used as is", func(t *testing.T) {
		pty, err := os.OpenFile("/dev/ptmx", os.O_RDWR, 0)
		if err != nil {
			t.Skip("no pseudo-terminal:", err)
		}
		defer pty.Close()
		if got := terminalInput(pty, tty); got != pty {
			t.Fatalf("got %v", got)
		}
	})
}
