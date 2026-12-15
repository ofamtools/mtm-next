package contextitems_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"ofam.dev/mtm-next/contextitems"
	"ofam.dev/mtm-next/data"
	"ofam.dev/ochazuke/core"
)

func TestAdapterPreviewSelectionRecursiveApply(t *testing.T) {
	store, task, pane := openExtractTestStore(t)
	actor := core.Actor{Kind: "user", ID: "owner"}
	project, _, err := store.Create(data.CreateInput{Kind: "project", Fields: map[string]any{"title": "Project"}}, actor)
	if err != nil {
		t.Fatal(err)
	}
	source, _, err := store.Create(data.CreateInput{Kind: "slack.thread", Fields: map[string]any{"threadKey": "C1/1", "channelId": "C1", "threadTs": "1"}}, actor)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	svc := contextitems.NewExtractService(store, contextitems.ExtractServiceOptions{CommandRunner: func(_ context.Context, argv []string) ([]byte, error) {
		calls++
		want := []string{"o-slack", "message", "read-thread", "--target", "C1/1", "--format", "json"}
		if !reflect.DeepEqual(argv, want) {
			t.Fatalf("argv = %v", argv)
		}
		return []byte(`[{"data":{"key":"C1/1","channel":"C1","ts":"1","text":"Read https://example.org/spec","user":"U1"}}]`), nil
	}})
	req := contextitems.AdapterRequest{Target: "slack.thread:" + source.ID, Pane: pane.ID, Task: task.ID, Project: project.ID, DryRun: true}
	preview, err := svc.ExtractRecord(context.Background(), actor, req)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 || !preview.Hydrated || len(preview.Relations) != 1 || preview.Relations[0].Output == nil || len(preview.Relations[0].Output.Relations) == 0 {
		t.Fatalf("preview %+v calls %d", preview, calls)
	}
	fresh, _ := store.Get(source.Ref())
	if fresh.Fields["messages"] != nil {
		t.Fatal("dry-run hydrated source in store")
	}
	messages, _ := store.Query(data.Query{Kind: "slack.message"})
	if messages.Total != 0 {
		t.Fatal("dry-run created child")
	}
	req.DryRun = false
	req.Preview = preview
	req.SelectedKeys = []string{}
	if _, err = svc.ExtractRecord(context.Background(), actor, req); err != nil {
		t.Fatal(err)
	}
	messages, _ = store.Query(data.Query{Kind: "slack.message"})
	if messages.Total != 0 || calls != 1 {
		t.Fatal("empty selection wrote or re-fetched")
	}
	req.SelectedKeys = []string{"prop:messages"}
	if _, err = svc.ExtractRecord(context.Background(), actor, req); err != nil {
		t.Fatal(err)
	}
	fresh, _ = store.Get(source.Ref())
	if fresh.Fields["messages"] == nil {
		t.Fatal("selected prop not applied")
	}
	messages, _ = store.Query(data.Query{Kind: "slack.message"})
	if messages.Total != 0 {
		t.Fatal("unselected relation applied")
	}
	req.SelectedKeys = nil
	req.TagContext = true
	for range 2 {
		if _, err = svc.ExtractRecord(context.Background(), actor, req); err != nil {
			t.Fatal(err)
		}
	}
	messages, _ = store.Query(data.Query{Kind: "slack.message"})
	links, _ := store.Query(data.Query{Kind: "link"})
	if messages.Total != 1 || links.Total != 1 || calls != 1 {
		t.Fatalf("dedupe/fetch messages %d links %d calls %d", messages.Total, links.Total, calls)
	}
	for _, record := range []data.Record{messages.Items[0], links.Items[0]} {
		tags, e := store.Related(record.Ref(), "tag", data.Outgoing)
		if e != nil || len(tags) != 1 {
			t.Fatalf("tag: %v %v", tags, e)
		}
		for _, from := range []core.Ref{source.Ref(), task.Ref(), project.Ref()} {
			rels, e := store.Related(from, "", data.Outgoing)
			if e != nil {
				t.Fatal(e)
			}
			found := false
			for _, r := range rels {
				if r.To == record.Ref() {
					found = true
				}
			}
			if !found {
				t.Fatalf("missing source/scope edge %+v -> %+v", from, record.Ref())
			}
		}
	}
	req.DryRun = true
	req.Preview = nil
	stored, err := svc.ExtractRecord(context.Background(), actor, req)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Hydrated || calls != 1 || stored.Relations[0].Key != preview.Relations[0].Key {
		t.Fatal("stored extraction should skip hydration and preserve key")
	}
	req.ForceHydrate = true
	if _, err = svc.ExtractRecord(context.Background(), actor, req); err != nil {
		t.Fatal(err)
	}
	if calls != 3 {
		t.Fatalf("forced calls %d", calls)
	}
	req.ForceHydrate = false
	req.Depth = 1
	shallow, err := svc.ExtractRecord(context.Background(), actor, req)
	if err != nil {
		t.Fatal(err)
	}
	if shallow.Relations[0].Output != nil {
		t.Fatal("depth 1 recursed")
	}
}

func TestAdapterMessageSelectionAndFailureNoWrites(t *testing.T) {
	store, _, _ := openExtractTestStore(t)
	actor := core.Actor{Kind: "user", ID: "test"}
	source, _, err := store.Create(data.CreateInput{Kind: "slack.message", Fields: map[string]any{"messageKey": "C1/2", "channelId": "C1", "ts": "2"}}, actor)
	if err != nil {
		t.Fatal(err)
	}
	svc := contextitems.NewExtractService(store, contextitems.ExtractServiceOptions{CommandRunner: func(context.Context, []string) ([]byte, error) {
		return []byte(`[{"data":{"ts":"1","text":"wrong"}},{"data":{"ts":"2","text":"right https://example.org/right"}}]`), nil
	}})
	req := contextitems.AdapterRequest{Target: "slack.message:" + source.ID, DryRun: true}
	out, err := svc.ExtractRecord(context.Background(), actor, req)
	if err != nil {
		t.Fatal(err)
	}
	if out.Props["body"] != "right https://example.org/right" {
		t.Fatalf("selection %+v", out)
	}
	for _, run := range []contextitems.CommandRunner{
		func(context.Context, []string) ([]byte, error) { return nil, errors.New("offline") },
		func(context.Context, []string) ([]byte, error) { return []byte("invalid"), nil },
		func(context.Context, []string) ([]byte, error) { return []byte(`[]`), nil },
	} {
		failed := contextitems.NewExtractService(store, contextitems.ExtractServiceOptions{CommandRunner: run})
		req.DryRun = false
		if _, err = failed.ExtractRecord(context.Background(), actor, req); err == nil {
			t.Fatal("expected adapter failure")
		}
		record, _ := store.Get(source.Ref())
		if record.Fields["body"] != nil {
			t.Fatal("failed fetch wrote source")
		}
	}
}

func TestAdapterCyclesAndSchemaRoundtrip(t *testing.T) {
	store, _, _ := openExtractTestStore(t)
	actor := core.Actor{Kind: "user", ID: "test"}
	schema := data.Schema{Kind: "cycle", Title: "Cycle", Fields: []data.FieldSpec{{Name: "key", Type: core.ParamString, ShareableAsContext: true}}, UniqueFields: []string{"key"}, ContentAdapter: &data.ContentAdapterSpec{WhenEmptyFields: []string{"body"}, Command: []string{"fetch", "{{key}}"}, Format: "json", Children: []data.ContentAdapterChild{{From: "children", Relation: "child", TargetKind: "cycle", PropsMap: map[string]string{"key": "key"}, Recurse: true}}}}
	raw, err := json.Marshal(schema)
	if err != nil {
		t.Fatal(err)
	}
	var decoded data.Schema
	if err = json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(schema.ContentAdapter, decoded.ContentAdapter) {
		t.Fatal("schema adapter did not roundtrip")
	}
	store.Registry().Register(schema)
	source, _, err := store.Create(data.CreateInput{Kind: "cycle", Fields: map[string]any{"key": "root"}}, actor)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	svc := contextitems.NewExtractService(store, contextitems.ExtractServiceOptions{CommandRunner: func(context.Context, []string) ([]byte, error) {
		calls++
		return []byte(`{"children":[{"key":"root"}]}`), nil
	}})
	out, err := svc.ExtractRecord(context.Background(), actor, contextitems.AdapterRequest{Target: "cycle:" + source.ID, DryRun: true, Depth: 3})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 || out.Relations[0].Output == nil || len(out.Relations[0].Output.Notes) == 0 {
		t.Fatalf("cycle guard %+v calls %d", out, calls)
	}
}

func TestAdapterCanonicalVariantDeduplication(t *testing.T) {
	store, task, _ := openExtractTestStore(t)
	actor := core.Actor{Kind: "user", ID: "test"}
	original, _, err := store.Create(data.CreateInput{Kind: "link", Fields: map[string]any{"url": "https://example.org/spec", "canonKey": "url:https://example.org/spec"}}, actor)
	if err != nil {
		t.Fatal(err)
	}
	preview := &contextitems.AdapterOutput{Relations: []contextitems.ExtractedRelation{{Key: "link", Relation: "context", TargetKind: "link", Props: map[string]any{"url": "https://EXAMPLE.org/spec", "canonKey": "url:https://example.org/spec"}}}}
	svc := contextitems.NewExtractService(store, contextitems.ExtractServiceOptions{})
	_, err = svc.ExtractRecord(context.Background(), actor, contextitems.AdapterRequest{Target: "task:" + task.ID, Preview: preview})
	if err != nil {
		t.Fatal(err)
	}
	result, err := store.Query(data.Query{Kind: "link"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Total != 1 || result.Items[0].ID != original.ID {
		t.Fatalf("canonical variant created duplicate: %+v", result.Items)
	}
	if result.Items[0].Fields["url"] != "https://EXAMPLE.org/spec" {
		t.Fatal("canonical target was not updated")
	}
}
