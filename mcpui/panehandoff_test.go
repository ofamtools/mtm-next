package mcpui

import (
	"context"
	"encoding/json"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/panehost"
	"ofam.dev/ochazuke/core"
)

type stubHandoffRefresher struct {
	gotActor  core.Actor
	gotPaneID string
	gotMode   panehost.HandoffRefreshMode
	res       panehost.HandoffResult
	err       error
}

func (s *stubHandoffRefresher) Refresh(_ context.Context, actor core.Actor, paneID string, mode panehost.HandoffRefreshMode) (panehost.HandoffResult, error) {
	s.gotActor = actor
	s.gotPaneID = paneID
	s.gotMode = mode
	return s.res, s.err
}

func TestPaneHandoffRefreshDelegatesToRefresher(t *testing.T) {
	t.Parallel()
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	box := NewToolbox(store, nil)
	if _, err := box.Panes.HandoffRefresh(context.Background(), core.Actor{Kind: "agent", ID: "coord"}, PaneHandoffRefreshArgs{Pane: "p1"}); err == nil {
		t.Fatal("expected error when Handoffs is nil")
	}

	stub := &stubHandoffRefresher{
		res: panehost.HandoffResult{PaneID: "p1", Path: "/tmp/p1.md", Refreshed: true, Summarized: true},
	}
	box.Panes.Handoffs = stub

	raw, _ := json.Marshal(map[string]any{"pane": "p1", "by": "worker-1"})
	out, err := box.Call(context.Background(), core.Actor{Kind: "agent", ID: "coord"}, ToolPaneHandoffRefresh, raw)
	if err != nil {
		t.Fatalf("pane.handoff.refresh: %v", err)
	}
	got, ok := out.(HandoffResult)
	if !ok || got.PaneID != "p1" || got.Path != "/tmp/p1.md" || !got.Refreshed || !got.Summarized {
		t.Fatalf("result = %#v", out)
	}
	if stub.gotPaneID != "p1" || stub.gotMode != HandoffIfStale || stub.gotActor.ID != "worker-1" {
		t.Fatalf("delegated = pane:%q mode:%q actor:%+v", stub.gotPaneID, stub.gotMode, stub.gotActor)
	}
}
