package mcpui

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/ochazuke/core"
)

// fakeHandoffRefresher implements HandoffRefresher for pane.rotate tests.
type fakeHandoffRefresher struct {
	store *data.Store
	dir   string

	mu    sync.Mutex
	calls []handoffRefreshCall
}

type handoffRefreshCall struct {
	paneID string
	mode   HandoffRefreshMode
}

func (f *fakeHandoffRefresher) Refresh(_ context.Context, actor core.Actor, paneID string, mode HandoffRefreshMode) (HandoffResult, error) {
	f.mu.Lock()
	f.calls = append(f.calls, handoffRefreshCall{paneID: paneID, mode: mode})
	n := len(f.calls)
	f.mu.Unlock()

	if err := os.MkdirAll(f.dir, 0o700); err != nil {
		return HandoffResult{}, err
	}
	path := filepath.Join(f.dir, paneID+".md")
	if err := os.WriteFile(path, []byte("# Handoff v"+string(rune('0'+n))+"\n\nNext steps: ship it.\n"), 0o600); err != nil {
		return HandoffResult{}, err
	}
	ref := core.Ref{Kind: data.KindPane, ID: paneID}
	doc, hasDoc := f.store.PaneHandoffDocument(ref)
	if !hasDoc {
		var err error
		doc, _, err = f.store.Create(data.CreateInput{
			Kind:   data.KindDocument,
			Fields: map[string]any{"title": "Handoff: " + paneID, "filePath": path},
		}, actor)
		if err != nil {
			return HandoffResult{}, err
		}
		if _, _, err := f.store.Relate(data.RelateInput{From: ref, Kind: data.RelHandoff, To: doc.Ref()}, actor); err != nil {
			return HandoffResult{}, err
		}
	}
	return HandoffResult{
		PaneID:     paneID,
		Document:   doc,
		Path:       path,
		Refreshed:  true,
		Summarized: mode != HandoffEnsure,
	}, nil
}

func (f *fakeHandoffRefresher) recorded() []handoffRefreshCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]handoffRefreshCall(nil), f.calls...)
}

type handoffFixture struct {
	store     *data.Store
	box       *Toolbox
	rt        *fakePaneRuntime
	refresher *fakeHandoffRefresher
	pane      *data.Record
}

func newHandoffFixture(t *testing.T) *handoffFixture {
	t.Helper()
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	dir := t.TempDir()
	f := &handoffFixture{
		store:     store,
		rt:        &fakePaneRuntime{lines: map[string][]string{}},
		refresher: &fakeHandoffRefresher{store: store, dir: filepath.Join(dir, "handoffs")},
	}
	f.pane, _, err = store.Create(data.CreateInput{Kind: data.KindPane, Fields: map[string]any{
		"title": "Rotate work", "harness": "claude", "cwd": "/tmp/rotate-repo",
	}}, core.Actor{Kind: "agent", ID: "coord"})
	if err != nil {
		t.Fatal(err)
	}
	f.box = NewToolbox(store, nil)
	f.box.Panes.Runtime = f.rt
	f.box.Panes.Handoffs = f.refresher
	return f
}

func (f *handoffFixture) call(t *testing.T, tool string, args map[string]any, into any) {
	t.Helper()
	raw, _ := json.Marshal(args)
	out, err := f.box.Call(context.Background(), core.Actor{Kind: "agent", ID: "coord"}, tool, raw)
	if err != nil {
		t.Fatalf("%s: %v", tool, err)
	}
	b, _ := json.Marshal(out)
	if err := json.Unmarshal(b, into); err != nil {
		t.Fatalf("%s result: %v", tool, err)
	}
}

func TestPaneDeprecateAndUndeprecate(t *testing.T) {
	t.Parallel()
	f := newHandoffFixture(t)

	var res PaneStateResult
	f.call(t, ToolPaneDeprecate, map[string]any{"pane": f.pane.ID}, &res)
	if !data.IsPaneDeprecated(res.Pane) || res.Pane.IsArchived() {
		t.Fatalf("deprecated pane = state %q archived %v", res.Pane.Text(data.FieldPaneState), res.Pane.IsArchived())
	}
	// Deprecated is not archived: the pane stays in the default listing.
	listed, err := f.store.Query(data.Query{Kind: data.KindPane})
	if err != nil || len(listed.Items) != 1 {
		t.Fatalf("deprecated pane is not listed: %v %v", listed.Items, err)
	}
	// Sending to it is never refused; the result only carries a notice.
	var sent PaneSendResult
	f.call(t, ToolPaneSend, map[string]any{"pane": f.pane.ID, "text": "hi"}, &sent)
	if string(f.rt.written[f.pane.ID]) != "hi\r" || !strings.Contains(sent.Notice, "deprecated") {
		t.Fatalf("send to deprecated pane: wrote %q, notice %q", f.rt.written[f.pane.ID], sent.Notice)
	}

	f.call(t, ToolPaneUndeprecate, map[string]any{"pane": f.pane.ID}, &res)
	if data.IsPaneDeprecated(res.Pane) {
		t.Fatalf("undeprecate left state %q", res.Pane.Text(data.FieldPaneState))
	}
}

func TestPaneRotateHandsOffToAFreshPane(t *testing.T) {
	t.Parallel()
	f := newHandoffFixture(t)
	actor := core.Actor{Kind: "agent", ID: "coord"}
	project, _, err := f.store.Create(data.CreateInput{Kind: data.KindTask, Fields: map[string]any{"title": "Matomeru"}}, actor)
	if err != nil {
		t.Fatal(err)
	}
	task, _, err := f.store.Create(data.CreateInput{Kind: data.KindTask, Fields: map[string]any{"title": "Wave 0", "parent": project.Ref()}}, actor)
	if err != nil {
		t.Fatal(err)
	}
	lane, _, err := f.store.Create(data.CreateInput{Kind: data.KindLane, Fields: map[string]any{"title": "D7e", "laneStatus": "running"}}, actor)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.store.Patch(data.PatchInput{Ref: f.pane.Ref(), Fields: map[string]any{"task": task.Ref()}}, actor); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.store.Relate(data.RelateInput{From: lane.Ref(), Kind: data.RelClaim, To: f.pane.Ref()}, actor); err != nil {
		t.Fatal(err)
	}
	// A finished lane stays with the old pane.
	doneLane, _, err := f.store.Create(data.CreateInput{Kind: data.KindLane, Fields: map[string]any{"title": "Shipped", "laneStatus": "done"}}, actor)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.store.Relate(data.RelateInput{From: doneLane.Ref(), Kind: data.RelClaim, To: f.pane.Ref()}, actor); err != nil {
		t.Fatal(err)
	}

	var res PaneRotateResult
	f.call(t, ToolPaneRotate, map[string]any{"pane": f.pane.ID, "harness": "codex"}, &res)

	// The handoff refresher was called once in if-stale mode.
	calls := f.refresher.recorded()
	if len(calls) != 1 || calls[0].paneID != f.pane.ID || calls[0].mode != HandoffIfStale {
		t.Fatalf("refresh calls = %+v", calls)
	}
	wantPath := filepath.Join(f.refresher.dir, f.pane.ID+".md")
	body, err := os.ReadFile(wantPath)
	if err != nil || !strings.Contains(string(body), "Handoff v1") {
		t.Fatalf("handoff file %s = %q, %v", wantPath, body, err)
	}
	if res.Handoff.Path != wantPath || res.Handoff.Document == nil || res.Handoff.Document.Text("filePath") != wantPath {
		t.Fatalf("handoff result = %+v", res.Handoff)
	}

	// The old pane is deprecated; the new one inherits task, lane and cwd.
	if !data.IsPaneDeprecated(res.OldPane) {
		t.Fatalf("old pane state = %q", res.OldPane.Text(data.FieldPaneState))
	}
	fresh := res.NewPane
	if fresh.ID == "" || fresh.ID == f.pane.ID || fresh.Text("harness") != "codex" || fresh.Text("cwd") != "/tmp/rotate-repo" {
		t.Fatalf("new pane = %+v", fresh)
	}
	// A pane's project is the root of its task: inheriting the task inherits
	// the project.
	ref, ok := fresh.RefField("task")
	if !ok || ref.ID != task.ID {
		t.Fatalf("new pane task = %v", ref)
	}
	if got := f.store.RootProjectID(ref.ID); got != project.ID {
		t.Fatalf("new pane project = %q, want %q", got, project.ID)
	}
	related := func(from core.Ref, kind string) []string {
		rels, err := f.store.Related(from, kind, data.Outgoing)
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, rel := range rels {
			ids = append(ids, rel.To.ID)
		}
		return ids
	}
	docID := res.Handoff.Document.ID
	if got := related(fresh.Ref(), data.RelContinues); len(got) != 1 || got[0] != f.pane.ID {
		t.Fatalf("newPane --continues--> = %v, want %s", got, f.pane.ID)
	}
	if got := related(fresh.Ref(), data.RelHandoff); len(got) != 1 || got[0] != docID {
		t.Fatalf("newPane --handoff--> = %v, want %s", got, docID)
	}
	if got := related(f.pane.Ref(), data.RelHandoff); len(got) != 1 || got[0] != docID {
		t.Fatalf("oldPane --handoff--> = %v, want %s", got, docID)
	}
	if got := related(lane.Ref(), data.RelClaim); len(got) != 2 {
		t.Fatalf("lane claims = %v, want old and new pane", got)
	}
	if got := related(doneLane.Ref(), data.RelClaim); len(got) != 1 || got[0] != f.pane.ID {
		t.Fatalf("done lane claims = %v, want only the old pane %s", got, f.pane.ID)
	}

	// The new session was opened and given the handoff document path.
	if len(f.rt.opened) != 1 || f.rt.opened[0].ID != fresh.ID || f.rt.opened[0].Cwd != "/tmp/rotate-repo" {
		t.Fatalf("opened = %+v", f.rt.opened)
	}
	prompt := string(f.rt.written[fresh.ID])
	if !strings.Contains(prompt, wantPath) || !strings.Contains(prompt, f.pane.ID) || prompt != res.Prompt+"\r" {
		t.Fatalf("continuation prompt = %q", prompt)
	}
}
