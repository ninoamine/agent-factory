package main

import (
	"context"
	"strings"
	"testing"

	"github.com/ninoamine/agent-factory/internal/app/configuration"
	"github.com/ninoamine/agent-factory/internal/app/routing"
	"github.com/ninoamine/agent-factory/internal/infra/storage"
)

type errorsOnly struct {
	silent
	got []string
}

func (e *errorsOnly) Error(s string) { e.got = append(e.got, s) }

// The services have no adapter or sdd service: a run that got through would panic.
func TestREFRESH11_Backend(t *testing.T) {
	dir := t.TempDir()
	started, release := make(chan struct{}), make(chan struct{})
	b := &backend{dir: dir}
	b.manager = configuration.NewManager(storage.Files{}, func(context.Context, configuration.Config) ([]string, error) {
		close(started)
		<-release
		return nil, nil
	}, configuration.Config{Dir: dir})
	done := make(chan error)
	go func() { _, err := b.manager.Refresh(context.Background()); done <- err }()
	<-started
	out := &errorsOnly{}
	b.Execute(context.Background(), routing.Decision{}, out)
	_, err := b.SDD(context.Background(), "roadmap x", out)
	if len(out.got) != 1 || !strings.Contains(out.got[0], "/refresh is running") || err == nil || !strings.Contains(err.Error(), "/refresh is running") {
		t.Fatal(out.got, err)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
