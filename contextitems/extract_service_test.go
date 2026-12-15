package contextitems_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/contextitems"
	"ofam.dev/mtm-next/data"
	"ofam.dev/ochazuke/core"
)

func openExtractTestStore(t *testing.T) (*data.Store, *data.Record, *data.Record) {
	t.Helper()
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	actor := core.Actor{Kind: "user", ID: "owner"}
	task, _, err := store.Create(data.CreateInput{
		Kind:   data.KindTask,
		Fields: map[string]any{"title": "Extract Service Test"},
	}, actor)
	if err != nil {
		t.Fatal(err)
	}
	pane, _, err := store.Create(data.CreateInput{
		Kind:   data.KindPane,
		ID:     "p1",
		Fields: map[string]any{"title": "worker", "task": task.Ref()},
	}, actor)
	if err != nil {
		t.Fatal(err)
	}
	return store, task, pane
}

func TestExtractServiceDirectoryDryRunAndPaneTask(t *testing.T) {
	t.Parallel()
	store, task, pane := openExtractTestStore(t)
	actor := core.Actor{Kind: "user", ID: "owner"}

	dir := t.TempDir()
	textFile := filepath.Join(dir, "info.txt")
	if err := os.WriteFile(textFile, []byte("see https://example.org/spec and commit deadbeef\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	binFile := filepath.Join(dir, "blob.bin")
	if err := os.WriteFile(binFile, []byte{0x00, 0x01, 0x02, 'h', 'i'}, 0o644); err != nil {
		t.Fatal(err)
	}

	svc := contextitems.NewExtractService(store, contextitems.ExtractServiceOptions{
		ConfigDir: t.TempDir(),
	})

	// DryRun reports found items and binary-file note without creating records.
	dry, err := svc.Extract(context.Background(), actor, contextitems.ExtractRequest{
		Target: dir,
		Pane:   pane.ID,
		DryRun: true,
	})
	if err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if dry.TargetKind != contextitems.FromDir || dry.Task != task.ID || !dry.DryRun {
		t.Fatalf("dry run header = %+v, want kind=dir task=%s dryRun=true", dry, task.ID)
	}
	if dry.Created != 0 || dry.Related != 0 || dry.Found == 0 {
		t.Fatalf("dry run counts = found:%d created:%d related:%d", dry.Found, dry.Created, dry.Related)
	}
	if !slices.ContainsFunc(dry.Notes, func(n string) bool { return strings.Contains(n, "binary, not read") }) {
		t.Errorf("expected binary file note, got %v", dry.Notes)
	}
	if recs, err := store.Query(data.Query{Kind: "file.ref"}); err != nil || len(recs.Items) != 0 {
		t.Fatalf("dry run should not persist file references: %+v, err=%v", recs.Items, err)
	}

	// Real run persists dir self-record, items, and relations to source, pane, and resolved task.
	res, err := svc.Extract(context.Background(), actor, contextitems.ExtractRequest{
		Target: dir,
		Pane:   pane.ID,
	})
	if err != nil {
		t.Fatalf("extract dir: %v", err)
	}
	if res.Source == nil || res.Source.Kind != "file.ref" || res.Created == 0 || res.Related == 0 {
		t.Fatalf("dir extract result = %+v", res)
	}
	if !slices.ContainsFunc(res.Items, func(it contextitems.ExtractedItem) bool {
		return it.Value == "https://example.org/spec" && it.Kind == "url" && it.Context != nil && it.Context.Kind == "link" && it.Context.Text("url") == it.Value
	}) {
		t.Errorf("expected url item from directory file, got %+v", res.Items)
	}
	source, err := store.Get(*res.Source)
	if err != nil {
		t.Fatal(err)
	}
	if source.Text("path") != dir || !source.Bool("isDir") {
		t.Errorf("source directory fields = %+v", source.Fields)
	}
	if !slices.ContainsFunc(res.Items, func(it contextitems.ExtractedItem) bool {
		return it.Context != nil && it.Context.Kind == "commit" && it.Context.Text("sha") == "deadbeef"
	}) {
		t.Errorf("expected commit record, got %+v", res.Items)
	}
	taskRels, err := store.Related(task.Ref(), data.RelContext, data.Outgoing)
	if err != nil {
		t.Fatal(err)
	}
	if len(taskRels) == 0 {
		t.Errorf("expected context relations on pane-resolved task %s", task.ID)
	}

	// Second run is idempotent.
	again, err := svc.Extract(context.Background(), actor, contextitems.ExtractRequest{
		Target: dir,
		Pane:   pane.ID,
	})
	if err != nil {
		t.Fatalf("second run: %v", err)
	}
	if again.Created != 0 || again.Related != 0 || again.Found != res.Found {
		t.Errorf("second run = found:%d created:%d related:%d (first found:%d)", again.Found, again.Created, again.Related, res.Found)
	}
}

func TestExtractServiceMasksSecretsBeforePersist(t *testing.T) {
	t.Parallel()
	store, task, _ := openExtractTestStore(t)
	actor := core.Actor{Kind: "user", ID: "owner"}

	svc := contextitems.NewExtractService(store, contextitems.ExtractServiceOptions{
		ConfigDir: t.TempDir(),
	})
	const secretCmd = "$ curl -H 'Authorization: Bearer supersecretvalue12345' https://api.example.com"
	res, err := svc.Extract(context.Background(), actor, contextitems.ExtractRequest{
		Target: secretCmd,
		Task:   task.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range res.Items {
		if strings.Contains(it.Value, "supersecretvalue12345") {
			t.Fatalf("secret leaked into extracted value: %q", it.Value)
		}
		if it.Context != nil && strings.Contains(it.Context.Text("command"), "supersecretvalue12345") {
			t.Fatalf("secret leaked into stored record: %+v", it.Context)
		}
	}
}

func TestExtractServiceLoadRulesAndErrors(t *testing.T) {
	t.Parallel()
	store, _, _ := openExtractTestStore(t)
	actor := core.Actor{Kind: "user", ID: "owner"}

	cfgDir := t.TempDir()
	userRules := `{"rules": [{"id": "case.id", "kind": "case", "matcher": "regex", "pattern": "\\bCASE-[0-9]+\\b"}]}`
	if err := os.WriteFile(filepath.Join(cfgDir, contextitems.RulesFile), []byte(userRules), 0o644); err != nil {
		t.Fatal(err)
	}
	rs, err := contextitems.LoadRules(cfgDir, store.Registry())
	if err != nil {
		t.Fatalf("LoadRules: %v", err)
	}
	if !slices.Contains(rs.Kinds(), "case") {
		t.Fatalf("loaded rules missing custom kind 'case': %v", rs.Kinds())
	}

	// Error paths: nil store, empty target, clipboard error.
	var nilSvc *contextitems.ExtractService
	if _, err := nilSvc.Extract(context.Background(), actor, contextitems.ExtractRequest{Target: "hi"}); err == nil {
		t.Error("expected error from nil ExtractService")
	}
	clipErr := errors.New("clipboard unavailable")
	svc := contextitems.NewExtractService(store, contextitems.ExtractServiceOptions{
		Rules:     rs,
		Clipboard: func() (string, error) { return "", clipErr },
	})
	if _, err := svc.Extract(context.Background(), actor, contextitems.ExtractRequest{Target: "   "}); err == nil {
		t.Error("expected error on empty target")
	}
	if _, err := svc.Extract(context.Background(), actor, contextitems.ExtractRequest{Target: contextitems.TargetClipboard}); !errors.Is(err, clipErr) {
		t.Errorf("clipboard error = %v, want %v", err, clipErr)
	}
}
