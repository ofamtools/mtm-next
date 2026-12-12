package ui

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func findShowNode(nodes []ochazukeui.ViewNode) (ochazukeui.ViewNode, bool) {
	var found ochazukeui.ViewNode
	var ok bool
	var walk func([]ochazukeui.ViewNode)
	walk = func(list []ochazukeui.ViewNode) {
		for _, n := range list {
			if ok {
				return
			}
			if _, has := n.Facts["layout"]; has && n.Props["fieldNames"] != nil {
				found = n
				ok = true
				return
			}
			walk(n.Children)
		}
	}
	walk(nodes)
	return found, ok
}

func findNodeByField(root ochazukeui.ViewNode, fieldName string) (ochazukeui.ViewNode, bool) {
	if root.Facts["field"] == fieldName {
		return root, true
	}
	for _, c := range root.Children {
		if n, ok := findNodeByField(c, fieldName); ok {
			return n, true
		}
	}
	return ochazukeui.ViewNode{}, false
}

func findNodeBySuffix(root ochazukeui.ViewNode, suffix string) (ochazukeui.ViewNode, bool) {
	if strings.HasSuffix(root.ID, suffix) {
		return root, true
	}
	for _, c := range root.Children {
		if n, ok := findNodeBySuffix(c, suffix); ok {
			return n, true
		}
	}
	return ochazukeui.ViewNode{}, false
}

func TestShowRendersContainerBadgesAndFacts(t *testing.T) {
	_, views, _, _ := setup(t)
	schema := values.Schema{
		Kind:  "verb",
		Title: "Verb",
		Fields: []values.Field{
			{Name: "id", Label: "ID", Kind: values.FieldText},
			{Name: "composedOf", Label: "Composed of", Kind: values.FieldList, ItemKind: values.FieldObject},
			{Name: "args", Label: "Args", Kind: values.FieldObject},
			{Name: "emptyList", Label: "Empty list", Kind: values.FieldList},
			{Name: "singleObj", Label: "Single obj", Kind: values.FieldObject},
		},
	}
	rec := values.NewRecord(values.Ref{Kind: "verb", ID: "work.dispatch"}, schema, values.Map{
		"id": "work.dispatch",
		"composedOf": []any{
			values.Map{"verb": "a"},
			values.Map{"verb": "b"},
			values.Map{"verb": "c"},
		},
		"args":      values.Map{"view": "ofam", "count": 2},
		"emptyList": []any{},
		"singleObj": values.Map{"only": true},
	}, nil, nil)

	for _, layout := range []string{"dossier", "details", "classic", "ledger", "stacked"} {
		t.Run(layout, func(t *testing.T) {
			// Active index 1 focuses composedOf (container list).
			n, err := views.Build("show", values.ViewInput{
				Record: &rec,
				Params: values.Map{"layout": layout, "active": 1},
			})
			if err != nil {
				t.Fatal(err)
			}
			if n.Facts["isContainer"] != true || n.Facts["inContainer"] != false || n.Facts["containerKind"] != "" || n.Facts["containerDepth"] != 0 {
				t.Fatalf("root facts = %#v", n.Facts)
			}

			compNode, ok := findNodeByField(n, "composedOf")
			if !ok {
				t.Fatal("composedOf node missing")
			}
			if compNode.Facts["isContainer"] != true || compNode.Facts["containerKind"] != "list" || compNode.Facts["containerCount"] != 3 {
				t.Fatalf("composedOf facts = %#v", compNode.Facts)
			}
			if got := compNode.Children[1].Props["text"]; got != "[3 items] ▸" {
				t.Fatalf("composedOf badge = %v, want [3 items] ▸", got)
			}

			argsNode, ok := findNodeByField(n, "args")
			if !ok {
				t.Fatal("args node missing")
			}
			if argsNode.Facts["isContainer"] != true || argsNode.Facts["containerKind"] != "object" || argsNode.Facts["containerCount"] != 2 {
				t.Fatalf("args facts = %#v", argsNode.Facts)
			}
			if got := argsNode.Children[1].Props["text"]; got != "{2 keys} ▸" {
				t.Fatalf("args badge = %v, want {2 keys} ▸", got)
			}

			emptyNode, ok := findNodeByField(n, "emptyList")
			if !ok || emptyNode.Children[1].Props["text"] != "[0 items] ▸" {
				t.Fatalf("emptyList badge = %+v", emptyNode)
			}

			singleNode, ok := findNodeByField(n, "singleObj")
			if !ok || singleNode.Children[1].Props["text"] != "{1 key} ▸" {
				t.Fatalf("singleObj badge = %+v", singleNode)
			}

			idNode, ok := findNodeByField(n, "id")
			if !ok || idNode.Facts["isContainer"] != false || idNode.Facts["containerKind"] != "" {
				t.Fatalf("scalar id facts = %#v", idNode.Facts)
			}
		})
	}
}

func TestShowProjectorContainerBreadcrumbAndDepthFacts(t *testing.T) {
	_, views, _, _ := setup(t)
	projector := NewProjector(views, nil)

	schema := values.Schema{
		Kind:  "verb",
		Title: "Verb",
		Fields: []values.Field{
			{Name: "id", Label: "ID", Kind: values.FieldText},
			{
				Name:     "composedOf",
				Label:    "Composed of",
				Kind:     values.FieldList,
				ItemKind: values.FieldObject,
				ItemFields: []values.Field{
					{Name: "verb", Label: "Verb", Kind: values.FieldText},
					{Name: "args", Label: "Args", Kind: values.FieldObject},
				},
			},
		},
	}
	rec := values.NewRecord(values.Ref{Kind: "verb", ID: "work.dispatch"}, schema, values.Map{
		"id": "work.dispatch",
		"composedOf": []any{
			values.Map{"verb": "pane.focus", "args": values.Map{"id": "p1"}},
			values.Map{"verb": "route.open", "args": values.Map{"view": "ofam", "extra": "visible"}},
		},
	}, nil, nil)

	reg := values.NewRegion(values.RegionSpec{
		ID:         "show",
		Title:      rec.HumanTitle(),
		Kind:       values.RegionDetail,
		ViewKey:    "show",
		ViewTraits: values.DefaultViewTraits("show"),
		Nav:        values.NewNav(rec.HumanTitle(), rec.AsSet()),
	})
	page := values.NewPage(values.PageSpec{
		ID:      "show-page",
		Route:   rec.Route("show"),
		FocusID: reg.ID(),
		Regions: []values.Region{reg},
	})
	screen := values.NewScreen(page, "default", values.Size{Width: 100, Height: 40})

	invoke := func(s values.Screen, capName string) values.Screen {
		t.Helper()
		r, _ := s.Top().Page().FocusedRegion()
		for _, c := range r.Capabilities() {
			if c.Name == capName {
				rs := c.Apply(values.NewRunState(s, nil), nil)
				if rs.Err() != nil {
					t.Fatalf("%s: %v", capName, rs.Err())
				}
				return rs.Screen()
			}
		}
		t.Fatalf("capability %q missing", capName)
		return s
	}

	// Root projection: focus composedOf -> isContainer=true, inContainer=false, depth=0
	screen = invoke(screen, "form.nextField") // move from id to composedOf
	showRoot, ok := findShowNode(projector.Project(screen).Nodes())
	if !ok {
		t.Fatal("show node missing at root")
	}
	if showRoot.Facts["isContainer"] != true || showRoot.Facts["inContainer"] != false || showRoot.Facts["containerKind"] != "" || showRoot.Facts["containerDepth"] != 0 {
		t.Fatalf("root show facts = %#v", showRoot.Facts)
	}

	// Drill 3 levels: composedOf -> [1] -> args
	screen = invoke(screen, "property.enter") // composedOf (list)
	showL1, ok := findShowNode(projector.Project(screen).Nodes())
	if !ok {
		t.Fatal("show node missing at depth 1")
	}
	if showL1.Facts["inContainer"] != true || showL1.Facts["containerKind"] != "list" || showL1.Facts["containerDepth"] != 1 {
		t.Fatalf("depth 1 facts = %#v", showL1.Facts)
	}
	if got := showL1.Props["fieldNames"].([]string); !slices.Equal(got, []string{"0", "1"}) {
		t.Fatalf("depth 1 fieldNames = %v", got)
	}

	screen = invoke(screen, "form.nextField") // focus [1]
	screen = invoke(screen, "property.enter") // [1] (object)
	screen = invoke(screen, "form.nextField") // focus args
	screen = invoke(screen, "property.enter") // args (object)

	showL3, ok := findShowNode(projector.Project(screen).Nodes())
	if !ok {
		t.Fatal("show node missing at depth 3")
	}
	if showL3.Facts["inContainer"] != true || showL3.Facts["containerKind"] != "object" || showL3.Facts["containerDepth"] != 3 || showL3.Facts["isContainer"] != false {
		t.Fatalf("depth 3 facts = %#v", showL3.Facts)
	}
	trailNode, ok := findNodeBySuffix(showL3, "/trail")
	if !ok {
		t.Fatal("breadcrumb trail node missing at depth 3")
	}
	if got := trailNode.Props["text"]; got != "verb:work.dispatch › composedOf › [1] › args" {
		t.Fatalf("breadcrumb = %q, want %q", got, "verb:work.dispatch › composedOf › [1] › args")
	}
	if got := showL3.Props["fieldNames"].([]string); !slices.Contains(got, "view") || !slices.Contains(got, "extra") {
		t.Fatalf("depth 3 fieldNames missing keys: %v", got)
	}

	// Pop back all the way and verify cache invalidated back to root
	screen = invoke(screen, "property.back")
	screen = invoke(screen, "property.back")
	screen = invoke(screen, "property.back")
	showBack, ok := findShowNode(projector.Project(screen).Nodes())
	if !ok {
		t.Fatal("show node missing after back")
	}
	if showBack.Facts["inContainer"] != false || showBack.Facts["containerDepth"] != 0 || showBack.Facts["containerKind"] != "" {
		t.Fatalf("post-back facts = %#v", showBack.Facts)
	}
}
