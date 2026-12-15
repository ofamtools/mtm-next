package viewtree

import (
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/ui"
)

func TestActionsAtIncludesSiblingOutlineHeaderActions(t *testing.T) {
	t.Parallel()
	root := ui.ViewNode{
		ID: "screen",
		Children: []ui.ViewNode{
			{
				ID:    "catalog",
				Facts: map[string]any{"focusRegion": true},
				Children: []ui.ViewNode{
					{
						ID: "catalog/outline-header",
						Children: []ui.ViewNode{
							{
								ID: "catalog/outline-header/actions",
								Actions: []ui.ActionHint{
									{Label: "Seed Defaults", Command: "pipeline.presets.seed"},
									{Label: "Start Pipeline", Command: "pipeline.start"},
								},
							},
						},
					},
					{
						ID: "catalog/view",
						Actions: []ui.ActionHint{
							{Label: "Open Row", Command: "route.open"},
						},
					},
				},
			},
		},
	}

	tree := New(root, "catalog/view", nil, nil, values.Screen{})
	actions := tree.ActionsAt("catalog/view")
	if len(actions) != 3 {
		t.Fatalf("ActionsAt(catalog/view) = %+v, want 3 actions", actions)
	}
	if actions[0].Label != "Open Row" || actions[1].Label != "Seed Defaults" || actions[2].Label != "Start Pipeline" {
		t.Fatalf("unexpected action order/labels: %+v", actions)
	}

	// Querying the header directly should not duplicate header actions.
	headerActions := tree.ActionsAt("catalog/outline-header/actions")
	if len(headerActions) != 2 {
		t.Fatalf("ActionsAt(outline-header/actions) = %+v, want 2 actions", headerActions)
	}
}
