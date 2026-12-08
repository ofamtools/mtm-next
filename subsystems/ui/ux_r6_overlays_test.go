package ui

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func TestR6OverlayWidthBracketsAndColumnQueryHeaderRealPaneWidth(t *testing.T) {
	t.Parallel()
	g, views, _, _ := setup(t)
	settings := mapSettings{"index.splitDetail": true, "index.listWidth": 55}
	loader, proj := NewLoader(g, settings, views), NewProjector(views, settings)
	base, err := loader.Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	if err != nil {
		t.Fatal(err)
	}
	rec := load(t, g, "task", "t1")
	details, err := loader.Open(values.Route{View: "details_modal", Params: values.Map{"items": []values.Record{rec}}})
	if err != nil {
		t.Fatal(err)
	}
	confirm, err := loader.Open(values.Route{View: "confirm_quit"})
	if err != nil {
		t.Fatal(err)
	}

	// Default modal.fixedSize=true keeps all modals fixed at 70% x 70% across terminal sizes.
	for _, tc := range []struct {
		name string
		w, h int
	}{
		{"80x23", 80, 23},
		{"120x38", 120, 38},
		{"160x48", 160, 48},
	} {
		t.Run("fixed_"+tc.name, func(t *testing.T) {
			for _, m := range []struct {
				label string
				page  values.Page
			}{{"details", details}, {"confirm", confirm}} {
				screen := values.NewScreen(base, "default", values.Size{Width: tc.w, Height: tc.h}).Push(m.page)
				tree := proj.Project(screen)
				overlay, ok := findNode(tree.Root(), "z1")
				if !ok {
					t.Fatalf("missing z1 overlay for %s at %s", m.label, tc.name)
				}
				if overlay.Props["widthPct"] != 70 || overlay.Props["heightPct"] != 70 {
					t.Fatalf("%s %s overlay = %vx%v, want 70x70", tc.name, m.label, overlay.Props["widthPct"], overlay.Props["heightPct"])
				}
				_, solved := ochazukeui.Render(tree.Root(), ochazukeui.DefaultDarkTheme(), tree.FocusID(), tc.w, tc.h)
				rect := solved.Rects["z1"]
				if wantW, wantH := tc.w*70/100, tc.h*70/100; rect.W != wantW || rect.H != wantH {
					t.Fatalf("%s %s rendered %dx%d, want %dx%d", tc.name, m.label, rect.W, rect.H, wantW, wantH)
				}
			}
		})
	}

	// Custom modal.widthPct / modal.heightPct settings apply uniformly.
	customProj := NewProjector(views, mapSettings{"modal.widthPct": 80, "modal.heightPct": 75})
	customTree := customProj.Project(values.NewScreen(base, "default", values.Size{Width: 120, Height: 40}).Push(confirm))
	if ov, ok := findNode(customTree.Root(), "z1"); !ok || ov.Props["widthPct"] != 80 || ov.Props["heightPct"] != 75 {
		t.Fatalf("custom modal size = %vx%v (ok=%t), want 80x75", ov.Props["widthPct"], ov.Props["heightPct"], ok)
	}

	// Opt-out modal.fixedSize=false restores 92/80/70 responsive brackets and 60% compact modals.
	respProj := NewProjector(views, mapSettings{"modal.fixedSize": false})
	for _, tc := range []struct {
		name    string
		w, h    int
		wantPct int
		minW    int
	}{
		{"80x23", 80, 23, 92, 70},
		{"120x38", 120, 38, 80, 94},
		{"160x48", 160, 48, 70, 110},
	} {
		t.Run("responsive_"+tc.name, func(t *testing.T) {
			screen := values.NewScreen(base, "default", values.Size{Width: tc.w, Height: tc.h}).Push(details)
			tree := respProj.Project(screen)
			overlay, ok := findNode(tree.Root(), "z1")
			if !ok || overlay.Props["widthPct"] != tc.wantPct {
				t.Fatalf("%s overlay widthPct = %v (ok=%t), want %d", tc.name, overlay.Props["widthPct"], ok, tc.wantPct)
			}
			_, solved := ochazukeui.Render(tree.Root(), ochazukeui.DefaultDarkTheme(), tree.FocusID(), tc.w, tc.h)
			if rect := solved.Rects["z1"]; rect.W < tc.minW {
				t.Fatalf("%s overlay rendered W=%d, want >=%d", tc.name, rect.W, tc.minW)
			}
		})
	}
	compact120 := respProj.Project(values.NewScreen(base, "default", values.Size{Width: 120, Height: 38}).Push(confirm))
	if overlay, ok := findNode(compact120.Root(), "z1"); !ok || overlay.Props["widthPct"] != 60 {
		t.Fatalf("opt-out 120x38 confirm_quit widthPct = %v (ok=%t), want 60", overlay.Props["widthPct"], ok)
	}

	// Wide 160x48 table passes real pane width to columnQueryHeader so full summary & controls show.
	wideTree := proj.Project(values.NewScreen(base, "default", values.Size{Width: 160, Height: 48}))
	summaryNode, ok := findNode(wideTree.Root(), "z0/index:task/noun.table/query-header")
	if !ok {
		t.Fatal("missing query-header on 160x48 task index")
	}
	summaryText, _ := summaryNode.Props["text"].(string)
	for _, want := range []string{"Filter none", "Sort none", "Group none", "Cols"} {
		if !strings.Contains(summaryText, want) {
			t.Fatalf("160x48 columnQueryHeader summary = %q, missing %q", summaryText, want)
		}
	}
	controlsNode, ok := findNode(wideTree.Root(), "z0/index:task/noun.table/query-column")
	if !ok {
		t.Fatal("missing query-column on 160x48 task index")
	}
	controlsText, _ := controlsNode.Props["text"].(string)
	for _, want := range []string{"B group", "V cols", "X clear"} {
		if !strings.Contains(controlsText, want) {
			t.Fatalf("160x48 columnQueryHeader controls = %q, missing %q", controlsText, want)
		}
	}

	// Narrow 80x23 table stays budgeted to its pane width without overflowing.
	narrowTree := proj.Project(values.NewScreen(base, "default", values.Size{Width: 80, Height: 23}))
	narrowControls, ok := findNode(narrowTree.Root(), "z0/index:task/noun.table/query-column")
	if !ok {
		t.Fatal("missing query-column on 80x23 task index")
	}
	if text, _ := narrowControls.Props["text"].(string); len([]rune(text)) > 40 {
		t.Fatalf("80x23 columnQueryHeader controls = %q (%d chars), exceeded narrow budget", text, len([]rune(text)))
	}
}

func TestR6ThemePickerFitsAllSwatchesAndFocusPresetsAt80x23(t *testing.T) {
	t.Parallel()
	g, views, loader, _ := setup(t)
	g.schemas["theme"] = values.Schema{
		Kind: "theme", Title: "Theme", Plural: "Themes", SummaryField: "name",
		DefaultColumns: []string{"name", "mode", "description"},
		Fields: []values.Field{
			{Name: "name", Kind: values.FieldText},
			{Name: "mode", Kind: values.FieldText},
			{Name: "description", Kind: values.FieldText},
		},
	}
	g.add("theme", "default", values.Map{"name": "default", "mode": "dark", "description": "Default preset palette"})
	g.add("theme", "paper-ink", values.Map{"name": "paper-ink", "mode": "light", "description": "Light paper palette"})

	base, err := loader.Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	if err != nil {
		t.Fatal(err)
	}
	themeModal, err := loader.Open(values.Route{View: "theme_picker"})
	if err != nil {
		t.Fatal(err)
	}

	// Test 120x38 under default fixed 70x70 modal size AND 80x23 under responsive opt-out.
	for _, tc := range []struct {
		name  string
		w, h  int
		fixed bool
	}{
		{"120x38_fixed", 120, 38, true},
		{"80x23_responsive", 80, 23, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := NewProjector(views, mapSettings{"modal.fixedSize": tc.fixed})
			screen := values.NewScreen(base, "default", values.Size{Width: tc.w, Height: tc.h}).Push(themeModal)
			tree := p.Project(screen)
			theme := ochazukeui.DefaultDarkTheme()
			_, solved := ochazukeui.Render(tree.Root(), theme, tree.FocusID(), tc.w, tc.h)
			paintedRoot := paintRawThemeSamples(tree.Root(), theme, solved.InnerRects)
			frame, finalSolved := ochazukeui.Render(paintedRoot, theme, tree.FocusID(), tc.w, tc.h)
			plain := stripANSI(frame.ANSI)

			if !strings.Contains(plain, "Slots · Signals · Focus") {
				t.Fatalf("%s theme_picker missing untruncated heading %q:\n%s", tc.name, "Slots · Signals · Focus", plain)
			}
			for _, slot := range []string{"primary", "secondary", "text", "dim", "surface", "surface.raised", "border", "focus", "success", "warning", "error", "info"} {
				if !strings.Contains(plain, slot) {
					t.Fatalf("%s theme_picker clipped palette/signal swatch %q:\n%s", tc.name, slot, plain)
				}
			}
			for _, preset := range []string{"● theme", "amber", "cyan", "magenta", "green", "coral", "violet"} {
				if !strings.Contains(plain, preset) {
					t.Fatalf("%s theme_picker clipped focus preset %q:\n%s", tc.name, preset, plain)
				}
			}
			scrollID := "z1/theme_picker/themes/view/samples"
			if info, ok := finalSolved.Scrolls[scrollID]; ok && info.MaxOff > 0 {
				t.Fatalf("%s theme_picker preview overflowed scroll viewport: contentH=%d viewH=%d maxOff=%d\n%s",
					tc.name, info.ContentH, info.ViewH, info.MaxOff, plain)
			}
		})
	}
}

func paintRawThemeSamples(node ochazukeui.ViewNode, base ochazukeui.Theme, rects map[string]layout.Rect) ochazukeui.ViewNode {
	if sample, ok := node.Props["themeSample"].(ochazukeui.ViewNode); node.Kind == ochazukeui.KindRaw && ok {
		rect := rects[node.ID]
		focus, _ := node.Props["sampleFocus"].(string)
		if rect.W > 0 && rect.H > 0 {
			frame, _ := ochazukeui.Render(sample, base, focus, rect.W, rect.H)
			node.Props = map[string]any{"ansi": frame.ANSI}
		}
		return node
	}
	node.Children = slices.Clone(node.Children)
	for i, child := range node.Children {
		node.Children[i] = paintRawThemeSamples(child, base, rects)
	}
	return node
}

func TestR6ShowStackedValuesAlignUnderLabels(t *testing.T) {
	t.Parallel()
	g, views, _, _ := setup(t)
	rec := load(t, g, "task", "t1")

	for _, tc := range []struct {
		name   string
		params values.Map
		w      int
	}{
		{"narrow_width_auto_stacked", values.Map{"id": "sh", "layout": "details", "active": 1, "width": 32, "focused": true}, 32},
	} {
		t.Run(tc.name, func(t *testing.T) {
			node, err := views.Build("show", values.ViewInput{Record: &rec, Params: tc.params})
			if err != nil {
				t.Fatal(err)
			}
			titleVal, ok := findNode(node, "sh/title/value")
			if !ok {
				t.Fatal("missing sh/title/value node")
			}
			if got, _ := titleVal.Props["text"].(string); got != "Write ui" {
				t.Fatalf("stacked value raw text = %q, want pure value %q", got, "Write ui")
			}
			if runs, _ := titleVal.Props["runs"].([]ochazukeui.InlineRun); len(runs) == 0 || runs[0].Text != "  " {
				t.Fatalf("stacked value runs = %+v, want leading 2-space indent run", runs)
			}
			plain := renderPlain(t, node, node.Props["focusTarget"].(string), tc.w, 16)
			if !strings.Contains(plain, "▸ Title") || !strings.Contains(plain, "\n  Write ui") {
				t.Fatalf("stacked show value did not align under label:\n%s", plain)
			}
		})
	}
}

func TestR6ActPickerContextChainAlignedAndWideAt120x38(t *testing.T) {
	t.Parallel()
	_, views, loader, _ := setup(t)
	proj := NewProjector(views, mapSettings{"actPicker.navWidth": 35})
	base, err := loader.Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	if err != nil {
		t.Fatal(err)
	}
	items := []values.Map{
		{"title": "Auth token refresh", "subject": "Task · Auth token refresh", "noun": "Task", "actions": []values.Map{
			{"title": "toggle star", "description": "Toggle the starred flag on the record", "badge": "s", "verb": "record.star"},
		}},
		{"title": "Tasks", "subject": "List · Tasks", "noun": "List", "actions": []values.Map{}},
		{"title": "Tasks", "subject": "Page · Tasks", "noun": "Page", "actions": []values.Map{}},
		{"title": "Tasks", "subject": "Screen · Tasks", "noun": "Screen", "actions": []values.Map{}},
		{"title": "Matomeru", "subject": "App · Matomeru", "noun": "App", "actions": []values.Map{}},
	}
	picker, err := loader.Open(values.Route{View: "act_picker", Params: values.Map{"items": items}})
	if err != nil {
		t.Fatal(err)
	}
	screen := values.NewScreen(base, "default", values.Size{Width: 120, Height: 38}).Push(picker)
	tree := proj.Project(screen)
	overlay, ok := findNode(tree.Root(), "z1")
	if !ok || overlay.Props["widthPct"] != 70 || overlay.Props["heightPct"] != 70 {
		t.Fatalf("120x38 act_picker overlay = %vx%v (ok=%t), want 70x70", overlay.Props["widthPct"], overlay.Props["heightPct"], ok)
	}
	plain := renderPlain(t, tree.Root(), tree.FocusID(), 120, 38)
	for _, want := range []string{"Task · Auth token", "List · Tasks", "Page · Tasks", "Screen · Tasks", "App · Matomeru", "Toggle the starred flag"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("120x38 act_picker missing %q:\n%s", want, plain)
		}
	}
	if strings.ContainsAny(plain, "≡▤") {
		t.Fatalf("act_picker context chain rendered jagged leading icons:\n%s", plain)
	}
}

func TestR6AttachInputResolvesNestedFeedFocusTarget(t *testing.T) {
	t.Parallel()
	card := ochazukeui.ViewNode{ID: "feed/view/0", Kind: ochazukeui.KindCard, Title: "Auth refactor lane", Focusable: true}
	scroll := ochazukeui.ViewNode{
		ID: "feed/view", Kind: ochazukeui.KindScroll, Traits: []string{"scroll"},
		Props: map[string]any{"focusTarget": card.ID}, Children: []ochazukeui.ViewNode{card},
	}
	wrapped := ochazukeui.ViewNode{
		ID: "feed/view/feed", Kind: ochazukeui.KindVStack,
		Children: []ochazukeui.ViewNode{
			{ID: "feed/view/types", Kind: ochazukeui.KindHStack, Box: layout.Constraints{FixedH: 1}},
			scroll,
		},
	}
	rp := RegionProjector{}
	_, focusID := rp.AttachInput(values.Region{}, "feed", wrapped)
	if focusID != card.ID {
		t.Fatalf("AttachInput focusID = %q, want nested card focusTarget %q", focusID, card.ID)
	}
}
