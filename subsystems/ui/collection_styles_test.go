package ui

import (
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func TestCollectionStyleGeometry(t *testing.T) {
	graph, views, _, _ := setup(t)
	ref := values.Ref{Kind: "task", ID: "t1"}
	graph.raw[ref]["description"] = "Review the deployment checklist."
	settings := mapSettings{}
	loader := NewLoader(graph, settings, views)
	projector := NewProjector(views, settings)
	route := values.Route{View: "index"}

	for _, view := range []string{"table", "cards", "tree"} {
		t.Run(view, func(t *testing.T) {
			settings["index.view"] = view
			var frames []string
			for _, style := range []string{"sheet", "compact", "editorial"} {
				settings["ui.viewStyle"] = style
				page, err := loader.Open(route)
				if err != nil {
					t.Fatal(err)
				}
				tree := projector.Project(loader.Mount(page))
				region, ok := page.FocusedRegion()
				if !ok {
					t.Fatal("collection did not get a focused region")
				}
				var content ochazukeui.ViewNode
				for _, node := range tree.Nodes() {
					if node.Facts["view"] == view && node.Facts["viewStyle"] == style {
						content = node
					}
				}
				if content.ID == "" || region.ViewStyle() != style {
					t.Fatalf("style %s did not reach %s projection", style, view)
				}
				frame := renderPlain(t, tree.Root(), tree.FocusID(), 100, 30)
				for _, prior := range frames {
					if frame == prior {
						t.Fatalf("%s style %s renders the same as an earlier style", view, style)
					}
				}
				frames = append(frames, frame)
				if style == "editorial" && !strings.Contains(frame, "Review the deployment checklist.") {
					t.Fatalf("editorial %s lacks preview content:\n%s", view, frame)
				}
				if view != "cards" {
					continue
				}
				card := content.Children[0]
				switch style {
				case "sheet":
					if card.Kind != ochazukeui.KindCard || content.Gap != 0 {
						t.Fatalf("sheet card does not use structured chrome: %+v", card)
					}
				case "compact":
					if card.Kind != ochazukeui.KindText || card.Box.FixedH != 1 || tree.FocusID() != card.ID {
						t.Fatalf("compact card is not a focusable one-line row: %+v", card)
					}
				case "editorial":
					if content.Gap == 0 || len(card.Badges) == 0 || card.Props["summary"] == "" {
						t.Fatalf("editorial card lacks spacing, metadata, or summary: %+v", card)
					}
				}
			}
		})
	}
}
