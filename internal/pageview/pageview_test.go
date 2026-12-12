package pageview

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
)

func TestApplyUpdateModes(t *testing.T) {
	t.Parallel()

	root := ui.ViewNode{
		Kind: ui.KindVStack,
		ID:   "body",
		Children: []ui.ViewNode{
			{Kind: ui.KindCard, ID: "c1", Title: "One"},
			{Kind: ui.KindGrid, ID: "g1", Children: []ui.ViewNode{
				{Kind: ui.KindCard, ID: "g1-a", Title: "A"},
			}},
		},
	}

	if err := ApplyUpdate(&root, ui.ViewNode{Kind: ui.KindCard, ID: "c0", Title: "Zero"}, ModePrepend, ""); err != nil {
		t.Fatalf("prepend: %v", err)
	}
	if !root.Find("c0").Unread {
		t.Fatal("prepended card should be marked unread")
	}
	if err := ApplyUpdate(&root, ui.ViewNode{Kind: ui.KindText, ID: "t1"}, ModeAppend, ""); err != nil {
		t.Fatalf("append: %v", err)
	}
	if root.Find("t1").Unread {
		t.Fatal("appended non-card should not be marked unread")
	}

	// Patch nested child by node ID.
	if err := ApplyUpdate(&root, ui.ViewNode{Kind: ui.KindCard, ID: "g1-a", Title: "A-patched"}, ModePatch, ""); err != nil {
		t.Fatalf("patch: %v", err)
	}
	if got := root.Find("g1-a").Title; got != "A-patched" {
		t.Fatalf("patched title = %q, want A-patched", got)
	}

	// Patch missing node returns ErrNotFound.
	if err := ApplyUpdate(&root, ui.ViewNode{Kind: ui.KindText, ID: "missing"}, ModePatch, ""); !errors.Is(err, data.ErrNotFound) {
		t.Fatalf("missing patch err = %v, want ErrNotFound", err)
	}

	// Replace with leaf node, then append wraps in vstack.
	if err := ApplyUpdate(&root, ui.ViewNode{Kind: ui.KindText, ID: "leaf"}, ModeReplace, ""); err != nil {
		t.Fatalf("replace: %v", err)
	}
	if err := ApplyUpdate(&root, ui.ViewNode{Kind: ui.KindText, ID: "leaf2"}, ModeAppend, ""); err != nil {
		t.Fatalf("append leaf: %v", err)
	}
	if root.Kind != ui.KindVStack || len(root.Children) != 2 || root.Children[0].ID != "leaf" || root.Children[1].ID != "leaf2" {
		t.Fatalf("wrapped leaf root = %+v", root)
	}
}

func TestBuildQuestionBatchAndPrepend(t *testing.T) {
	t.Parallel()

	items, batchID, err := BuildQuestionBatch(
		AskQuestion{ID: "b1", Title: "Decisions", Details: "Batch context"},
		[]AskQuestion{
			{Title: "DB?", Choices: []Choice{{ID: "sqlite", Label: "SQLite"}, {ID: "pg", Label: "Postgres"}}},
			{ID: "q-port", Title: "Port?", Form: &AskForm{Fields: []core.ParamSpec{{Name: "port", Type: core.ParamInt, Required: true}}}},
		},
	)
	if err != nil {
		t.Fatalf("BuildQuestionBatch: %v", err)
	}
	if batchID != "b1" || len(items) != 2 {
		t.Fatalf("batchID=%q len=%d", batchID, len(items))
	}
	if items[0].Card.ID != "b1-q1" || items[1].Card.ID != "q-port" {
		t.Fatalf("ids = %q, %q", items[0].Card.ID, items[1].Card.ID)
	}

	root := ui.ViewNode{Kind: ui.KindVStack, Gap: 1}
	cards := []ui.ViewNode{items[0].Card, items[1].Card}
	if err := PrependCards(&root, cards); err != nil {
		t.Fatalf("PrependCards: %v", err)
	}
	gotIDs := []string{root.Children[0].ID, root.Children[1].ID}
	if !slices.Equal(gotIDs, []string{"b1-q1", "q-port"}) {
		t.Fatalf("child order = %v, want [b1-q1 q-port]", gotIDs)
	}
	if err := PrependCards(&root, []ui.ViewNode{items[0].Card}); err == nil {
		t.Fatal("expected duplicate card ID error")
	}

	encoded, err := Encode(root)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	states := ExtractQuestions(data.Record{Fields: map[string]any{"root": encoded}})
	if len(states) != 2 || states[0].CardID != "b1-q1" || states[1].CardID != "q-port" || states[0].Answered {
		t.Fatalf("ExtractQuestions = %+v", states)
	}
	if !reflect.DeepEqual(items[0].Choices, []Choice{{ID: "sqlite", Label: "SQLite"}, {ID: "pg", Label: "Postgres"}}) {
		t.Fatalf("choices lost: %+v", items[0].Choices)
	}
}
