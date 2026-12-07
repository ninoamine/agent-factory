package main

import (
	"bytes"
	"io"
	"strings"
	"sync"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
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

type idle struct{ started chan struct{} }

func (m idle) Init() tea.Cmd                       { close(m.started); return nil }
func (m idle) Update(tea.Msg) (tea.Model, tea.Cmd) { return m, nil }
func (m idle) View() string                        { return "" }

func TestTUI54_MouseCaptureAfterTheEditor(t *testing.T) {
	const enable = "\x1b[?1002h"
	for _, mouse := range []bool{true, false} {
		t.Run("TUI-54 TUI-50 resume keeps the capture setting", func(t *testing.T) {
			in, w := io.Pipe()
			defer w.Close()
			out := &syncBuffer{}
			m := idle{started: make(chan struct{})}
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
