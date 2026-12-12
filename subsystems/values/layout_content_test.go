package values

import (
	"testing"
)

func TestLayoutCanvasContentItemRoundTripAndOperations(t *testing.T) {
	t.Parallel()
	canvas := DefaultLayoutCanvas(Ref{Kind: "page", ID: "p1"}, Ref{Kind: "page", ID: "p1-draft"})

	// Append text, badge, row, and divider lines.
	canvas = canvas.AppendContentItem(ContentItem{Kind: ContentKindText, Text: "Header", Tone: "accent", Bold: true})
	canvas = canvas.AppendContentItem(ContentItem{Kind: ContentKindBadge, Text: "{{priority}}", Tone: "warning"})
	canvas = canvas.AppendContentItem(ContentItem{Kind: ContentKindRow, Children: []ContentItem{
		{Kind: ContentKindBadge, Text: "{{workStatus}}", Tone: "info"},
		{Kind: ContentKindText, Text: "{{title}}"},
	}})
	canvas = canvas.AppendContentItem(ContentItem{Kind: ContentKindDivider})

	leaf, ok := canvas.FocusedNode()
	if !ok || leaf.ViewKey != ViewKeyContentStack || len(leaf.Items) != 4 {
		t.Fatalf("after appends: ok=%v viewKey=%q items=%d", ok, leaf.ViewKey, len(leaf.Items))
	}

	// Round-trip through LayoutNode.ToMap / LayoutNodeFromMap.
	m := canvas.Root.ToMap()
	decoded, err := LayoutNodeFromMap(m)
	if err != nil {
		t.Fatalf("LayoutNodeFromMap: %v", err)
	}
	if decoded.ViewKey != ViewKeyContentStack || len(decoded.Items) != 4 || len(decoded.Items[2].Children) != 2 {
		t.Fatalf("decoded layout node mismatch: %+v", decoded)
	}

	// Round-trip through ToTemplateMap / LayoutNodeFromTemplateMap (for Cards/Chips/Templates).
	tplMap := canvas.Root.ToTemplateMap()
	fromTpl := LayoutNodeFromTemplateMap(tplMap)
	if fromTpl.ViewKey != ViewKeyContentStack || len(fromTpl.Items) != 4 || fromTpl.Items[0].Text != "Header" || !fromTpl.Items[0].Bold {
		t.Fatalf("template round-trip mismatch: %+v", fromTpl)
	}

	// Hydrate single primitive view keys ("text", "badge", "field", "divider") back into Items.
	for _, tc := range []struct {
		viewKey string
		params  Map
		wantTxt string
	}{
		{ContentKindText, Map{"text": "Hello"}, "Hello"},
		{ContentKindBadge, Map{"text": "P0", "tone": "error"}, "P0"},
		{ContentKindField, Map{"label": "Owner", "field": "owner"}, "Owner: owner"},
		{ContentKindDivider, Map{"label": "Meta"}, "Meta"},
	} {
		n, err := LayoutNodeFromMap(Map{"id": "r1", "viewKey": tc.viewKey, "viewParams": tc.params})
		if err != nil {
			t.Fatalf("LayoutNodeFromMap(%s): %v", tc.viewKey, err)
		}
		if len(n.Items) != 1 || n.Items[0].Kind != tc.viewKey || n.Items[0].EditableText() != tc.wantTxt {
			t.Fatalf("hydrate %s = %+v, want editable %q", tc.viewKey, n.Items, tc.wantTxt)
		}
	}

	// UpdateLastContentItem updates divider label; MoveContentItem reorders; RemoveContentItem removes last.
	canvas = canvas.UpdateLastContentItem("Footer", "accent")
	leaf, _ = canvas.FocusedNode()
	if leaf.Items[3].Label != "Footer" || leaf.Items[3].Tone != "accent" {
		t.Fatalf("UpdateLastContentItem = %+v", leaf.Items[3])
	}
	canvas = canvas.MoveContentItem(3, -2)
	leaf, _ = canvas.FocusedNode()
	if leaf.Items[1].Kind != ContentKindDivider || leaf.Items[1].Label != "Footer" {
		t.Fatalf("MoveContentItem(3, -2) order = %+v", leaf.Items)
	}
	canvas = canvas.RemoveContentItem(-1)
	leaf, _ = canvas.FocusedNode()
	if len(leaf.Items) != 3 {
		t.Fatalf("RemoveContentItem(-1) count = %d, want 3", len(leaf.Items))
	}
}
