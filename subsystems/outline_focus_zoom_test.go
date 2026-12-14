package subsystems_test

import (
	"reflect"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
)

func TestOutlineFocusUpRouteScopeAndLeftSpill(t *testing.T) {
	_, proto := openPrototypeStore(t)
	f := seedWork(t, proto)
	for _, key := range []string{"h", "left"} {
		t.Run(key, func(t *testing.T) {
			ref := f.grand.Ref()
			screen := openWork(t, proto, &ref)
			for _, step := range []struct{ focus, selection values.Ref }{{f.child.Ref(), f.grand.Ref()}, {f.root.Ref(), f.child.Ref()}, {values.Ref{}, f.root.Ref()}} {
				screen = listKeys(t, proto, screen, key)
				r := collectionRegion(t, screen)
				outline, _ := r.Nav().Outline()
				selected, _ := r.Selected()
				if outline.FocusRef() != step.focus || selected.Ref() != step.selection {
					t.Fatalf("scope %v selected %v; want %v/%v", outline.FocusRef(), selected.Ref(), step.focus, step.selection)
				}
				if r.Facts()["outlineFocused"] != !step.focus.IsZero() {
					t.Fatalf("focus fact %v", r.Facts())
				}
			}
			screen = listKeys(t, proto, screen, key)
			if got := collectionRegion(t, screen).ID(); !strings.HasSuffix(got, "/nav") {
				t.Fatalf("left spill focused %s", got)
			}
		})
	}
}

func TestOutlineRichHeaderAllTaskSurfacesAndOptOut(t *testing.T) {
	_, proto := openPrototypeStore(t)
	f := seedWork(t, proto)
	// Use the actual panes task route, including its configured outline metadata.
	page, err := proto.UI().Open(values.Route{View: "panes"})
	if err != nil {
		t.Fatal(err)
	}
	var panesRoute values.Route
	for _, region := range page.Regions() {
		for _, group := range region.Nav().Groups() {
			for _, rec := range group.Items.Items() {
				route := rec.DefaultRoute()
				if route.View == "panes_collection" && values.Args(route.Params).String("kind", "") == "task" {
					panesRoute = route
				}
			}
		}
	}
	if panesRoute.View == "" {
		t.Fatal("panes Tasks route not found")
	}
	ref := f.child.Ref()
	routes := []values.Route{{View: "work", Ref: &ref}, {View: "outline"}, {View: "modal_outline", Ref: &ref}, panesRoute}
	var headerConfig *values.OutlineHeaderConfig
	for _, enabled := range []bool{true, false} {
		setWorkSetting(t, proto, "outline.richHeader", enabled)
		for _, route := range routes {
			screen := openInlineOutline(t, proto, route)
			found := false
			for _, node := range proto.UI().Project(screen).Nodes() {
				if strings.HasSuffix(node.ID, "/outline-header") {
					found = true
				}
			}
			if found != enabled {
				t.Errorf("%s header=%t enabled=%t", route.View, found, enabled)
			}
			region := collectionRegion(t, screen)
			outline, ok := region.Nav().Outline()
			if !ok || outline.HeaderConfig() == nil {
				t.Fatalf("%s actual region is missing rich outline configuration", route.View)
			}
			if headerConfig == nil {
				headerConfig = outline.HeaderConfig()
			} else if !reflect.DeepEqual(headerConfig, outline.HeaderConfig()) {
				t.Fatalf("%s header config differs from shared task outline config", route.View)
			}
			decorators := strings.Join(region.Decorators(), ",")
			if !strings.Contains(decorators, "flag_gutter") || !strings.Contains(decorators, "lane_bars") {
				t.Errorf("%s decorators %v", route.View, region.Decorators())
			}
		}
	}
}

func TestOutlineRichHeaderActionsTargetSummary(t *testing.T) {
	_, proto := openPrototypeStore(t)
	f := seedWork(t, proto)
	ref := f.root.Ref()
	context := mustCreate(t, proto.Records(), "context", values.Map{"title": "Root context", "value": "sample"})
	note := mustCreate(t, proto.Records(), "note", values.Map{"title": "Root reply", "body": "reply"})
	for _, related := range []values.Record{context, note} {
		if _, err := f.root.Relate("related", related.Ref()); err != nil {
			t.Fatal(err)
		}
	}
	screen := openWork(t, proto, &ref)
	screen = listKeys(t, proto, screen, "j")
	want := map[string]string{"Base Dir:": "", "Agent Profile:": "modal.picker", "Send to Agent": "modal.picker", "Manage Context": "workspace-collection", "Thread (": "classic_task_threads", "+ Context": ""}
	for _, node := range proto.UI().Project(screen).Nodes() {
		for _, action := range node.Actions {
			for prefix, view := range want {
				if !strings.HasPrefix(action.Label, prefix) {
					continue
				}
				next := commandCollection(t, proto, screen, action.Command, values.Args(action.Args))
				route := next.Top().Page().Route()
				if prefix == "+ Context" {
					if action.Args["from"] != ref || next.Top().Z() <= screen.Top().Z() {
						t.Fatalf("relate picker did not target summary: %+v", action)
					}
				} else if prefix == "Base Dir:" {
					if action.Args["task"] != ref {
						t.Fatalf("directory action targets %v, want %v", action.Args, ref)
					}
					input, ok := collectionRegion(t, next).Input()
					if !ok {
						t.Fatalf("directory action did not open input: %v", input)
					}
				} else if prefix == "Agent Profile:" || prefix == "Send to Agent" {
					if action.Args["task"] != ref || route.View != view || next.Top().Z() <= screen.Top().Z() {
						t.Fatalf("%s did not open picker for summary: %+v / %+v", action.Label, action, route)
					}
				} else if route.View != view || route.Ref == nil || *route.Ref != ref {
					t.Fatalf("%s route = %+v", action.Label, route)
				}
				if view == "workspace-collection" || view == "classic_task_threads" {
					rows := collectionRegion(t, next).Nav().VisibleItems()
					if rows.Len() != 1 {
						t.Fatalf("%s has %d linked rows, want 1", view, rows.Len())
					}
				}
				delete(want, prefix)
			}
		}
	}
	if len(want) > 0 {
		t.Fatalf("missing actions: %v", want)
	}
}
