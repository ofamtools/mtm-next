package panehost

import (
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/ochazuke/core"
)

func TestPaneOnDoneEmpty(t *testing.T) {
	t.Parallel()
	var nilOnDone *PaneOnDone
	if !nilOnDone.Empty() {
		t.Fatal("nil PaneOnDone should be empty")
	}
	if !(&PaneOnDone{}).Empty() {
		t.Fatal("zero PaneOnDone should be empty")
	}
	if (&PaneOnDone{NotifyPane: "orch"}).Empty() {
		t.Fatal("NotifyPane should not be empty")
	}
	if (&PaneOnDone{Webhook: "http://127.0.0.1/hook"}).Empty() {
		t.Fatal("Webhook should not be empty")
	}
	if (&PaneOnDone{Command: []string{"true"}}).Empty() {
		t.Fatal("Command should not be empty")
	}
}

func TestNoticeFromMessage(t *testing.T) {
	t.Parallel()
	rec := data.Record{
		ID:   "m1",
		Kind: data.KindMessage,
		Fields: map[string]any{
			"fromPane": core.Ref{Kind: data.KindPane, ID: "w1"},
			"toPane":   core.Ref{Kind: data.KindPane, ID: "orch"},
			"lane":     core.Ref{Kind: data.KindLane, ID: "l1"},
			"thread":   "th-1",
			"msgKind":  data.MsgKindReport,
			"subject":  "done",
		},
	}
	n := NoticeFromMessage(rec)
	if n.MessageID != "m1" || n.FromPane != "w1" || n.ToPane != "orch" || n.Lane != "l1" || n.Thread != "th-1" || n.MsgKind != data.MsgKindReport || n.Subject != "done" {
		t.Fatalf("NoticeFromMessage = %+v", n)
	}
}
