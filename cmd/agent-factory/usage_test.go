package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/ninoamine/agent-factory/internal/app/execution"
	"github.com/ninoamine/agent-factory/internal/app/history"
	"github.com/ninoamine/agent-factory/internal/app/metadata"
	"github.com/ninoamine/agent-factory/internal/app/usage"
	"github.com/ninoamine/agent-factory/internal/infra/storage"
)

// AC9, AC13. The fake registry has no adapter, so /usage cannot call a model.
func TestUSAGE1_USAGE13_Backend(t *testing.T) {
	dir := t.TempDir()
	put := func(content string) {
		if err := os.WriteFile(filepath.Join(dir, "models.json"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put(modelsWith("http://a:1"))
	files := storage.Files{}
	hist := &history.Service{Store: storage.HistoryFile{Path: filepath.Join(dir, "history.jsonl"), Writer: storage.Writer{}}}
	reg := &fakeRegistry{}
	b := &backend{dir: dir, reader: files, registry: reg, usage: &usage.Service{History: hist},
		metadata: metadata.Service{Reader: files, Writer: storage.Writer{}}}
	ctx := context.Background()
	if _, err := b.Load(ctx); err != nil {
		t.Fatal(err)
	}
	b.usage.Report(execution.Observation{Model: "p/x", Success: true})
	status := func() string {
		r, err := b.Usage(ctx, "")
		if err != nil {
			t.Fatal(err)
		}
		return r.Rows[1][4]
	}
	put(`{"providers":{"p":{}},"models":[]}`)
	if _, err := b.Refresh(ctx); err != nil || status() != "ok" {
		t.Fatalf("a failed refresh keeps the values: %v", err)
	}
	put(modelsWith("http://b:2"))
	if o, err := b.Refresh(ctx); err != nil || !o.Applied || status() != "unknown" {
		t.Fatalf("a successful refresh clears them: %+v %v", o, err)
	}
}
