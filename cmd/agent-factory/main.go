// Command agent-factory is the interactive terminal app (TUI).
package main

import (
	"fmt"
	"os"
	"path/filepath"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/term"

	"github.com/ninoamine/agent-factory/internal/app/configuration"
	"github.com/ninoamine/agent-factory/internal/app/execution"
	"github.com/ninoamine/agent-factory/internal/app/history"
	"github.com/ninoamine/agent-factory/internal/app/metadata"
	"github.com/ninoamine/agent-factory/internal/app/sdd"
	"github.com/ninoamine/agent-factory/internal/app/strategies"
	"github.com/ninoamine/agent-factory/internal/cli"
	"github.com/ninoamine/agent-factory/internal/infra/editor"
	"github.com/ninoamine/agent-factory/internal/infra/gitcli"
	"github.com/ninoamine/agent-factory/internal/infra/providers"
	"github.com/ninoamine/agent-factory/internal/infra/storage"
)

// version is set at build time with -ldflags "-X main.version=<tag>" (DOC-11).
var version = "dev"

func main() {
	if len(os.Args) > 1 && (os.Args[1] == "--version" || os.Args[1] == "-v") {
		fmt.Println("agent-factory", version)
		return
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run() error {
	dir, err := configuration.ResolveDir()
	if err != nil {
		return err
	}
	files, writer := storage.Files{}, storage.Writer{}
	registry := providers.NewRegistry() // adapters are built from the configuration (PROV-10)
	registry.Version = version
	hist := &history.Service{Store: storage.HistoryFile{Path: filepath.Join(dir, "history.jsonl"), Writer: writer}}

	b := &backend{
		dir:      dir,
		registry: registry,
		reader:   files,
		metadata: metadata.Service{Reader: files, Writer: writer, Fetcher: registry},
		exec:     execution.Service{Providers: registry, History: hist},
		history:  hist,
		suggest:  strategies.Service{Reader: files},
	}
	project, err := os.Getwd() // the project dir is the working directory at launch (SDD-30)
	if err != nil {
		return fmt.Errorf("locating the project directory: %w", err)
	}
	m := cli.New(b)
	mouse := cli.MouseCapture(os.Getenv) // TUI-54
	if !mouse {
		m.DisableMouse()
	}
	if cli.NoColor(os.Getenv) { // TUI-75
		m.DisableColor()
	}
	opts := programOptions(mouse)
	if tty := terminalInput(os.Stdin, "/dev/tty"); tty != nil {
		if tty != os.Stdin {
			defer tty.Close()
		}
		opts = append(opts, tea.WithInput(&cli.Input{File: tty})) // TUI-52
	}
	p := tea.NewProgram(m, opts...)
	b.sdd = &sdd.Service{
		Dir:    project,
		Files:  storage.ProjectFiles{},
		Git:    gitcli.Git{},
		Editor: editor.Editor{Suspend: p.ReleaseTerminal, Resume: resume(p, mouse)}, // TUI-26
		Runner: b.exec,
		Config: func() (configuration.Config, func()) { return b.manager.BeginRequest() },
		Getenv: os.Getenv,
	}
	m.SetSender(p.Send)
	_, err = p.Run()
	m.Wait() // let an interrupted request write its history record (EXEC-8)
	return err
}

// terminalInput returns stdin when it is a terminal, else the controlling
// terminal at ttyPath. It returns nil without one; Bubble Tea then reports the
// error.
func terminalInput(stdin *os.File, ttyPath string) *os.File {
	if term.IsTerminal(stdin.Fd()) {
		return stdin
	}
	tty, err := os.Open(ttyPath)
	if err != nil {
		return nil
	}
	return tty
}

// programOptions sets up the full-screen program, with mouse capture when on (TUI-54).
func programOptions(mouse bool) []tea.ProgramOption {
	opts := []tea.ProgramOption{tea.WithAltScreen()}
	if mouse {
		opts = append(opts, tea.WithMouseCellMotion())
	}
	return opts
}

// resume restores the screen after the editor. Bubble Tea turns mouse capture
// off on release but not back on, so ask for it again (TUI-50, TUI-54).
func resume(p *tea.Program, mouse bool) func() error {
	return func() error {
		if err := p.RestoreTerminal(); err != nil {
			return err
		}
		if mouse {
			p.Send(tea.EnableMouseCellMotion())
		}
		return nil
	}
}
