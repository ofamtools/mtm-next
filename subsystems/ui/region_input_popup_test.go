package ui

import (
	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
	"testing"
)

func TestRegionInputPopup(t *testing.T) {
	for _, enabled := range []bool{true, false} {
		_, _, loader, proj := setup(t)
		if !enabled {
			proj.settings = mapSettings{"ui.regionInputPopup": false}
		}
		page, _ := loader.Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
		id := page.Regions()[0].ID()
		screen := loader.Mount(page).UpdateRegion(id, func(r values.Region) values.Region {
			return r.WithInput(values.NewTextInput("draft", "New checklist", "", "insert", nil, nil))
		})
		tree := proj.Project(screen)
		inputID := "z0/" + id + "/input"
		if tree.FocusID() != inputID {
			t.Fatalf("focus=%s", tree.FocusID())
		}
		popup, ok := findNode(tree.Root(), "z0/"+id+"/input-popup")
		if ok != enabled {
			t.Fatalf("popup=%v enabled=%v", ok, enabled)
		}
		label, ok := findNode(tree.Root(), "z0/"+id+"/input-label")
		if !ok || label.Props["text"] != "New checklist" {
			t.Fatalf("label=%#v", label)
		}
		if enabled {
			if popup.Kind != ochazukeui.KindOverlay || popup.Title != "New checklist" || popup.Props["widthPct"] != 54 || popup.Facts["isolate"] != true {
				t.Fatalf("popup=%#v", popup)
			}
			direct := false
			for _, child := range tree.Root().Children {
				if child.ID == popup.ID {
					direct = true
				}
			}
			if !direct {
				t.Fatal("popup is not a root layer")
			}
			if _, ok := findNode(tree.Root().Children[0], inputID); ok {
				t.Fatal("input remains inside region")
			}
			hint, _ := findNode(popup, "z0/"+id+"/input-hint")
			if hint.Props["text"] != "enter submit · esc cancel" {
				t.Fatal(hint)
			}
		}
	}
}

func TestRegionInputPopupFallbackLabel(t *testing.T) {
	ti := values.NewTextInput("draft", "", "", "insert", nil, nil)
	node := regionInputPopup("region", ti, textInputNode("region/input", ti, "", 1, 1), 40)
	if node.Title != "Input" {
		t.Fatal(node.Title)
	}
}

func TestRegionInputPopupKeepsQueryAndRowInline(t *testing.T) {
	_, _, loader, proj := setup(t)
	page, _ := loader.Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	region := page.Regions()[0]
	screen := loader.Mount(page)
	rp := RegionProjector{projector: proj, page: page, screen: screen}
	for _, query := range []bool{true, false} {
		r := region.OpenFilter()
		content := ochazukeui.ViewNode{ID: "content", Kind: ochazukeui.KindVStack}
		if !query {
			r = region.WithInput(values.NewTextInput("draft", "New checklist", "", "insert", nil, nil))
			content.Facts = values.Map{"inlineInput": true}
		}
		kids, focus := rp.AttachInput(r, "region", content)
		root := ochazukeui.ViewNode{Children: kids}
		if _, ok := findNode(root, "region/input-popup"); ok {
			t.Fatal("inline editor acquired popup")
		}
		if query {
			if _, ok := findNode(root, "region/query"); !ok {
				t.Fatal("missing query bar")
			}
		} else if focus != "content" {
			t.Fatal(focus)
		}
	}
}
