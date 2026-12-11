package records

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/core"
)

func TestUndoReturnsChangeMetadataAndKeepsOtherActorsWrites(t *testing.T) {
	e := testEngine(t)
	rec := create(t, e, "task", values.Map{"title": "Before"})
	saved, err := rec.Set("title", "After")
	if err != nil {
		t.Fatal(err)
	}
	other := e.As(core.Actor{Kind: "agent", ID: "another"})
	otherRec := create(t, other, "task", values.Map{"title": "Other actor"})
	result, err := (&Records{engine: e}).Undo()
	if err != nil {
		t.Fatal(err)
	}
	if result.Rev() <= saved.Rev() || result.Rev() != e.Rev() || !strings.Contains(result.Summary(), rec.Ref().String()) || !slices.Contains(result.Refs(), rec.Ref()) {
		t.Fatalf("undo result summary=%q refs=%v rev=%d", result.Summary(), result.Refs(), result.Rev())
	}
	raw, err := json.Marshal(result)
	var exported values.Map
	if err != nil || json.Unmarshal(raw, &exported) != nil || exported["summary"] != result.Summary() || exported["rev"] != float64(result.Rev()) || len(exported["refs"].([]any)) == 0 {
		t.Fatalf("undo result is not inspectable: %s err=%v", raw, err)
	}
	got, err := e.Load(rec.Ref())
	if err != nil || got.Title() != "Before" {
		t.Fatalf("undo title = %q err=%v", got.Title(), err)
	}
	gotOther, err := e.Load(otherRec.Ref())
	if err != nil || gotOther.Title() != otherRec.Title() {
		t.Fatalf("undo changed another actor's record: %q err=%v", gotOther.Title(), err)
	}
}
