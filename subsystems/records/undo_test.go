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

func TestPreviewUndoAndScopedUndoFormatsAllOpsAndRespectsScope(t *testing.T) {
	e := testEngine(t)
	recs := &Records{engine: e}
	alpha := create(t, e, "task", values.Map{"title": "Old Title", "priority": "P2"})
	beta := create(t, e, "note", values.Map{"title": "Beta Note"})

	// Relate alpha -> beta and verify relate diff preview.
	if _, err := e.Relate("related", alpha.Ref(), beta.Ref()); err != nil {
		t.Fatal(err)
	}
	relPreview, err := recs.PreviewUndo(values.UndoScope{
		Refs: map[values.Ref]bool{alpha.Ref(): true, beta.Ref(): true},
	})
	if err != nil || relPreview.ChangeSet == 0 || len(relPreview.Changes) != 1 {
		t.Fatalf("relate preview = %+v err=%v", relPreview, err)
	}
	if relPreview.Changes[0].Op != "relate" || !strings.Contains(relPreview.Changes[0].ResetToValue, "unlink") {
		t.Fatalf("relate diff = %+v", relPreview.Changes[0])
	}

	// Patch alpha with two fields in one changeset.
	if err := recs.PatchMany([]values.PropertyPatch{
		values.NewPropertyPatch(alpha.Ref(), values.Map{"title": "New Title", "priority": "P0"}),
	}); err != nil {
		t.Fatal(err)
	}

	// Unrelated screen scope (index:binding) must refuse and report SkippedSummary.
	unrelated, err := recs.PreviewUndo(values.UndoScope{
		Kinds: map[string]bool{"binding": true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if unrelated.ChangeSet != 0 || unrelated.SkippedSummary == "" {
		t.Fatalf("unrelated scope preview = %+v, want ChangeSet=0 and non-empty SkippedSummary", unrelated)
	}

	// Matching show scope for alpha previews both live field diffs.
	preview, err := recs.PreviewUndo(values.UndoScope{
		Refs: map[values.Ref]bool{alpha.Ref(): true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if preview.ChangeSet == 0 || preview.RecordCount != 1 || len(preview.Changes) != 2 {
		t.Fatalf("alpha preview = %+v", preview)
	}
	byField := map[string]values.UndoFieldDiff{}
	for _, ch := range preview.Changes {
		byField[ch.Field] = ch
	}
	if byField["title"].CurrentValue != "New Title" || byField["title"].ResetToValue != "Old Title" {
		t.Fatalf("title diff = %+v", byField["title"])
	}
	if byField["priority"].CurrentValue != "P0" || byField["priority"].ResetToValue != "P2" {
		t.Fatalf("priority diff = %+v", byField["priority"])
	}

	// Execute pinned undo and confirm restoration.
	res, err := recs.UndoScoped(values.UndoScope{ChangeSet: preview.ChangeSet})
	if err != nil || res.Rev() == 0 {
		t.Fatalf("pinned UndoScoped = %+v err=%v", res, err)
	}
	got, err := recs.Load(alpha.Ref())
	if err != nil || got.Title() != "Old Title" || got.Field("priority").DisplayText() != "P2" {
		t.Fatalf("after pinned undo: title=%q priority=%q err=%v", got.Title(), got.Field("priority").DisplayText(), err)
	}
}
