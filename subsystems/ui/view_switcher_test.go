package ui

import (
	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
	"reflect"
	"testing"
)

func TestViewSwitcherDropdownContract(t *testing.T) {
	region := values.NewRegion(values.RegionSpec{Kind: values.RegionDetail, ViewKey: "show", ViewParams: values.Map{"viewLabels": map[string]any{"show": map[string]any{"title": "Overview"}}}})
	for _, enabled := range []bool{true, false} {
		node := withViewSwitcherDropdown(ochazukeui.ViewNode{}, region, enabled)
		if !enabled {
			if len(node.Badges) != 0 || len(node.Actions) != 0 || node.Props["viewSwitcherDropdown"] != nil {
				t.Fatalf("opt-out: %+v", node)
			}
			continue
		}
		if len(node.Badges) != 1 || node.Badges[0].Text != "▾ Overview · gV" || len(node.Actions) != 1 || node.Actions[0].Command != "view.pick" || node.Actions[0].Key != "g V" {
			t.Fatalf("dropdown: %+v", node)
		}
		if node.Props["viewSwitcherDropdown"] != true || node.Props["currentView"] != "show" || node.Props["currentViewLabel"] != "Overview" || !reflect.DeepEqual(node.Props["availableViews"], region.AvailableViews()) {
			t.Fatalf("contract: %v", node.Props)
		}
	}
	single := values.NewRegion(values.RegionSpec{ViewKey: "one", DisableUniversalViews: true})
	if node := withViewSwitcherDropdown(ochazukeui.ViewNode{}, single, true); len(node.Badges) != 0 {
		t.Fatal("single view decorated")
	}
}
