package ui

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/core"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func TestR5ThemePickerActiveIndicatorsAndResponsiveWidth(t *testing.T) {
	t.Parallel()
	cfg, found, err := EmbeddedPages().PageConfig("theme_picker")
	if err != nil || !found {
		t.Fatalf("load theme_picker config: found=%t err=%v", found, err)
	}
	if cfg.Presentation != "overlay" {
		t.Fatalf("theme_picker.presentation = %q, want overlay", cfg.Presentation)
	}

	_, views, _, _ := setup(t)
	schema := values.Schema{
		Kind: "theme", Title: "Theme", Plural: "Themes", SummaryField: "name",
		DefaultColumns: []string{"name", "mode", "description"},
		Fields: []values.Field{
			{Name: "name", Kind: values.FieldText},
			{Name: "mode", Kind: values.FieldText},
			{Name: "description", Kind: values.FieldText},
		},
	}
	themes := values.NewRecordSet([]values.Record{
		values.NewRecord(values.Ref{Kind: "theme", ID: "default"}, schema, values.Map{"name": "default", "mode": "dark", "description": "Default preset palette"}, nil, nil),
		values.NewRecord(values.Ref{Kind: "theme", ID: "obsidian-indigo"}, schema, values.Map{"name": "obsidian-indigo", "mode": "dark", "description": "Deep ink with vivid indigo accents"}, nil, nil),
		values.NewRecord(values.Ref{Kind: "theme", ID: "paper-ink"}, schema, values.Map{"name": "paper-ink", "mode": "light", "description": "White paper with ink contrast"}, nil, nil),
	}, nil)
	nav := values.NewNav("Themes", themes)

	baseParams := values.Map{}
	for k, v := range cfg.Regions[0].ViewParams {
		baseParams[k] = v
	}
	baseParams["id"] = "themes"
	baseParams["activeTheme"] = "default"
	baseParams["activeFocusColor"] = "amber"
	baseParams["width"] = 69              // 80x23 92% overlay inner width
	baseParams["tableNavigation"] = false // the theme-samples region owns selector navigation

	narrowNode, err := views.Build("theme-samples", values.ViewInput{Nav: &nav, Params: baseParams})
	if err != nil {
		t.Fatal(err)
	}
	selector := narrowNode.Children[0]
	if selector.Box.FixedW >= 55 || selector.Box.FixedW < 24 {
		t.Fatalf("80x23 theme_picker selector FixedW = %d, want responsive width in [24, 54]", selector.Box.FixedW)
	}
	cols, _ := selector.Props["columns"].([]string)
	if slices.Contains(cols, "Description") {
		t.Fatalf("narrow theme_picker kept Description column that crushes theme names: %v", cols)
	}
	rows, _ := selector.Props["rows"].([]ochazukeui.TableRowSpec)
	if len(rows) != 3 || rows[0].Cells[0] != "● default" || rows[1].Cells[0] != "obsidian-indigo" {
		t.Fatalf("active theme row marker wrong: %+v", rows)
	}

	// Verify active focus preset sample value carries the ● marker.
	previewScroll := narrowNode.Children[1].Children[1]
	sampleRow := previewScroll.Children[0]
	foundActiveAmber := false
	foundInactiveTheme := false
	var walkSamples func(n ochazukeui.ViewNode)
	walkSamples = func(n ochazukeui.ViewNode) {
		if sample, ok := n.Props["themeSample"].(ochazukeui.ViewNode); ok {
			if val, _ := sample.Props["value"].(string); val == "● amber" {
				foundActiveAmber = true
			}
			if val, _ := sample.Props["value"].(string); val == "  theme" {
				foundInactiveTheme = true
			}
		}
		for _, child := range n.Children {
			walkSamples(child)
		}
	}
	walkSamples(sampleRow)
	if !foundActiveAmber || !foundInactiveTheme {
		t.Fatalf("theme_picker focus preset active indicators missing: activeAmber=%t inactiveTheme=%t", foundActiveAmber, foundInactiveTheme)
	}

	// Rendered selector at 69x18 keeps full "● default" and "obsidian-indigo" untruncated with ▸ cursor.
	plain := renderPlain(t, narrowNode, "themes/selector", 69, 18)
	for _, want := range []string{"▸ ● default", "  obsidian-indigo", "  paper-ink"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("80x23 theme_picker selector missing %q:\n%s", want, plain)
		}
	}

	// Wide viewport (110 cols) preserves full configured width (55) and Description column.
	wideParams := values.Map{}
	for k, v := range baseParams {
		wideParams[k] = v
	}
	wideParams["width"] = 110
	wideNode, err := views.Build("theme-samples", values.ViewInput{Nav: &nav, Params: wideParams})
	if err != nil {
		t.Fatal(err)
	}
	wideSelector := wideNode.Children[0]
	if wideSelector.Box.FixedW != 55 {
		t.Fatalf("wide theme_picker selector FixedW = %d, want 55", wideSelector.Box.FixedW)
	}
	if wideCols, _ := wideSelector.Props["columns"].([]string); !slices.Contains(wideCols, "Description") {
		t.Fatalf("wide theme_picker dropped Description column: %v", wideCols)
	}
}

func TestR5UniversalNonColorFocusCursor(t *testing.T) {
	t.Parallel()
	g, views, _, _ := setup(t)
	set, err := g.Query(values.QuerySpec{Kind: "task"})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Table: focused selected row renders "▸ ", unselected row renders "  ", unfocused pane renders "› ".
	tableNav := values.NewNav("Tasks", set)
	tableNode, err := views.Build("table", values.ViewInput{Nav: &tableNav, Params: values.Map{"id": "tbl", "focused": true}})
	if err != nil {
		t.Fatal(err)
	}
	tablePlain := renderPlain(t, tableNode, "tbl", 80, 10)
	if !strings.Contains(tablePlain, "▸ Write ui") || !strings.Contains(tablePlain, "  Test ui") {
		t.Fatalf("table missing non-color ▸ / alignment prefix:\n%s", tablePlain)
	}
	unfocusedTable, err := views.Build("table", values.ViewInput{Nav: &tableNav, Params: values.Map{"id": "tbl", "focused": false}})
	if err != nil {
		t.Fatal(err)
	}
	if got := renderPlain(t, unfocusedTable, "", 80, 10); !strings.Contains(got, "› Write ui") {
		t.Fatalf("unfocused table missing › selection memory:\n%s", got)
	}

	// 2. Picker (standard + leading badge chips): selected row renders "▸ ", unselected row renders "  ".
	pickerNode, err := views.Build("picker", values.ViewInput{Nav: &tableNav, Params: values.Map{"id": "pk", "focused": true}})
	if err != nil {
		t.Fatal(err)
	}
	pickerPlain := renderPlain(t, pickerNode, "pk", 80, 10)
	if !strings.Contains(pickerPlain, "▸ Write ui") || !strings.Contains(pickerPlain, "  Test ui") {
		t.Fatalf("picker missing non-color ▸ / alignment prefix:\n%s", pickerPlain)
	}
	badgeSet := values.NewRecordSet([]values.Record{
		values.NewRecord(values.Ref{Kind: "verb", ID: "v1"}, values.Schema{Kind: "verb"}, values.Map{"title": "Open", "badge": "a", "description": "Open item"}, nil, nil),
		values.NewRecord(values.Ref{Kind: "verb", ID: "v2"}, values.Schema{Kind: "verb"}, values.Map{"title": "Star", "badge": "s", "description": "Star item"}, nil, nil),
	}, nil)
	badgeNav := values.NewNav("Actions", badgeSet)
	badgePicker, err := views.Build("picker", values.ViewInput{
		Nav:    &badgeNav,
		Params: values.Map{"id": "act", "badgeField": "badge", "badgePlacement": "leading", "focused": true},
	})
	if err != nil {
		t.Fatal(err)
	}
	badgePlain := renderPlain(t, badgePicker, "act", 80, 10)
	if !strings.Contains(badgePlain, "▸") || !strings.Contains(badgePlain, "Open") || !strings.Contains(badgePlain, "Star") {
		t.Fatalf("leading-badge picker missing ▸ cursor:\n%s", badgePlain)
	}

	// 3. Tree / Outline: selected row renders "▸ " in column-0 gutter while TreeNode.Label stays pure.
	treeNav := values.NewNav("Tasks", set)
	treeNode, err := views.Build("tree", values.ViewInput{Nav: &treeNav, Params: values.Map{"id": "tr", "focused": true}})
	if err != nil {
		t.Fatal(err)
	}
	treePlain := renderPlain(t, treeNode, "tr", 80, 10)
	if !strings.Contains(treePlain, "▸ · Write ui") || !strings.Contains(treePlain, "  · Test ui") {
		t.Fatalf("tree missing non-color ▸ column-0 gutter:\n%s", treePlain)
	}
	treeNodes := treeNode.Props["nodes"].([]ochazukeui.TreeNode)
	if treeNodes[0].Label != "Write ui" || treeNodes[0].Gutter != "▸" || treeNodes[1].Gutter != "" {
		t.Fatalf("tree node label/gutter wrong: %+v", treeNodes)
	}

	// 4. Show: active property row renders "▸ " while unselected rows align with "  ", in details and stacked layouts.
	rec := load(t, g, "task", "t1")
	showNode, err := views.Build("show", values.ViewInput{
		Record: &rec,
		Params: values.Map{"id": "sh", "layout": "details", "active": 1, "width": 76, "focused": true},
	})
	if err != nil {
		t.Fatal(err)
	}
	showPlain := renderPlain(t, showNode, showNode.Props["focusTarget"].(string), 76, 20)
	if !strings.Contains(showPlain, "▸ Title") {
		t.Fatalf("show missing ▸ prefix on focused property row:\n%s", showPlain)
	}
	if !strings.Contains(showPlain, "  Star") {
		t.Fatalf("show missing 2-space alignment on unfocused property row:\n%s", showPlain)
	}
	// Active toggle chip also renders ▸ when focused.
	chipShow, err := views.Build("show", values.ViewInput{
		Record: &rec,
		Params: values.Map{"id": "sh", "layout": "details", "active": 0, "width": 76, "focused": true},
	})
	if err != nil {
		t.Fatal(err)
	}
	chipPlain := renderPlain(t, chipShow, chipShow.Props["focusTarget"].(string), 76, 20)
	if !strings.Contains(chipPlain, "▸ ") {
		t.Fatalf("show missing ▸ prefix on focused toggle chip:\n%s", chipPlain)
	}
}

func TestR5OverlayPreservesTabBarAndBottomMarginAt80x23And120x38(t *testing.T) {
	t.Parallel()
	g, views, loader, _ := setup(t)
	proj := NewProjector(views, mapSettings{"details.listWidth": 35})
	base, err := loader.Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	if err != nil {
		t.Fatal(err)
	}
	rec := load(t, g, "task", "t1")

	detailsModal, err := loader.Open(values.Route{View: "details_modal", Params: values.Map{"items": []values.Record{rec}}})
	if err != nil {
		t.Fatal(err)
	}
	confirmModal, err := loader.Open(values.Route{View: "confirm_quit"})
	if err != nil {
		t.Fatal(err)
	}
	themeModal, err := loader.Open(values.Route{View: "theme_picker"})
	if err != nil {
		t.Fatal(err)
	}

	for _, sz := range []struct {
		name string
		w, h int
	}{
		{"80x23", 80, 23},
		{"120x38", 120, 38},
	} {
		for _, tc := range []struct {
			name    string
			modal   values.Page
			compact bool
		}{
			{"details_modal", detailsModal, false},
			{"theme_picker", themeModal, false},
			{"confirm_quit", confirmModal, true},
		} {
			t.Run(sz.name+"/"+tc.name, func(t *testing.T) {
				screen := values.NewScreen(base, "default", values.Size{Width: sz.w, Height: sz.h}).Push(tc.modal)
				tree := proj.Project(screen)
				frame, solved := ochazukeui.Render(tree.Root(), ochazukeui.DefaultDarkTheme(), tree.FocusID(), sz.w, sz.h)
				rect, ok := solved.Rects["z1"]
				if !ok {
					t.Fatalf("missing z1 layout rect")
				}
				if rect.Y < 2 {
					t.Fatalf("%s/%s overlay top Y=%d overlaps tab bar / top border:\n%s", sz.name, tc.name, rect.Y, stripANSI(frame.ANSI))
				}
				if rect.Y+rect.H > sz.h-2 {
					t.Fatalf("%s/%s overlay bottom=%d overlaps bottom border (h=%d):\n%s", sz.name, tc.name, rect.Y+rect.H, sz.h, stripANSI(frame.ANSI))
				}
				if wantW, wantH := sz.w*70/100, sz.h*70/100; rect.W != wantW || rect.H != wantH {
					t.Fatalf("%s/%s fixed modal rect = %dx%d, want %dx%d (70%%x70%%)", sz.name, tc.name, rect.W, rect.H, wantW, wantH)
				}
				lines := strings.Split(stripANSI(frame.ANSI), "\n")
				if !strings.Contains(lines[0], "[Tasks]") || strings.Contains(lines[0], "┏") {
					t.Fatalf("%s/%s row 0 tab bar collided with overlay: %q", sz.name, tc.name, lines[0])
				}
				if last := lines[len(lines)-1]; strings.Contains(last, "┗") {
					t.Fatalf("%s/%s bottom border collided with overlay: %q", sz.name, tc.name, last)
				}
			})
		}
	}

	// Opt-out modal.fixedSize=false restores compact confirm_quit height <= 8.
	respProj := NewProjector(views, mapSettings{"modal.fixedSize": false})
	respTree := respProj.Project(values.NewScreen(base, "default", values.Size{Width: 120, Height: 38}).Push(confirmModal))
	_, respSolved := ochazukeui.Render(respTree.Root(), ochazukeui.DefaultDarkTheme(), respTree.FocusID(), 120, 38)
	if rect := respSolved.Rects["z1"]; rect.H > 8 {
		t.Fatalf("opt-out confirm_quit stretched to H=%d, want <=8", rect.H)
	}
}

func TestR5TableOmitsEmptyFlagsColumnAndKeepsFlagged(t *testing.T) {
	t.Parallel()
	g, views, _, _ := setup(t)
	// Unflag all seeded tasks so zero rows have flags.
	for _, id := range []string{"t1", "t2"} {
		g.raw[values.Ref{Kind: "task", ID: id}]["starStatus"] = "unstarred"
		g.raw[values.Ref{Kind: "task", ID: id}]["pinStatus"] = "unpinned"
		g.raw[values.Ref{Kind: "task", ID: id}]["markStatus"] = "unmarked"
		g.raw[values.Ref{Kind: "task", ID: id}]["snoozedUntil"] = ""
	}
	set, err := g.Query(values.QuerySpec{Kind: "task"})
	if err != nil {
		t.Fatal(err)
	}

	unflagged, err := views.Build("table", values.ViewInput{
		Set:        &set,
		Decorators: []string{"flag_gutter"},
		Params:     values.Map{"id": "tbl-unflagged"},
	})
	if err != nil {
		t.Fatal(err)
	}
	cols, _ := unflagged.Props["columns"].([]string)
	if slices.Contains(cols, "flags") {
		t.Fatalf("unflagged table kept empty flags column: %v", cols)
	}

	// Re-star one task: flags column appears with ★.
	g.raw[values.Ref{Kind: "task", ID: "t1"}]["starStatus"] = "starred"
	flaggedSet, err := g.Query(values.QuerySpec{Kind: "task"})
	if err != nil {
		t.Fatal(err)
	}
	flagged, err := views.Build("table", values.ViewInput{
		Set:        &flaggedSet,
		Decorators: []string{"flag_gutter"},
		Params:     values.Map{"id": "tbl-flagged"},
	})
	if err != nil {
		t.Fatal(err)
	}
	flaggedCols, _ := flagged.Props["columns"].([]string)
	if len(flaggedCols) == 0 || flaggedCols[0] != "flags" {
		t.Fatalf("flagged table missing leading flags column: %v", flaggedCols)
	}
	flaggedRows, _ := flagged.Props["rows"].([]ochazukeui.TableRowSpec)
	if flaggedRows[0].Cells[0] != "★" {
		t.Fatalf("flagged table row 0 badge = %v, want ★", flaggedRows[0].Cells[0])
	}
}

func TestR5EditFormPlaceholdersUniformEnumsAndNoRadioClipAt80x23(t *testing.T) {
	t.Parallel()
	_, views, _, _ := setup(t)
	schema := values.Schema{
		Kind: "task", Title: "Task", Plural: "Tasks",
		Fields: []values.Field{
			{Name: "title", Kind: values.FieldText},
			{Name: "description", Kind: values.FieldText},
			{Name: "starStatus", Kind: values.FieldChoice, Choices: []values.ChoiceOption{
				{Value: "unstarred"}, {Value: "starred"},
			}},
			{Name: "agentStatus", Kind: values.FieldChoice, Choices: []values.ChoiceOption{
				{Value: "none"}, {Value: "queued"}, {Value: "working"}, {Value: "needs_you"}, {Value: "done"},
			}},
			{Name: "agentDispatchedPane", Kind: values.FieldText},
			{Name: "dueAt", Kind: values.FieldTime},
			{Name: "parent", Kind: values.FieldRef, RefKind: "task"},
			{Name: "notes", Kind: values.FieldText},
			{Name: "tags", Kind: values.FieldList},
			{Name: "branch", Kind: values.FieldText},
		},
	}
	rec := values.NewRecord(values.Ref{Kind: "task", ID: "t1"}, schema, values.Map{
		"title":       "Polish edit form",
		"description": "",
		"starStatus":  "unstarred",
		"agentStatus": "working",
	}, nil, nil)

	formNode, err := views.Build("edit", values.ViewInput{
		Record: &rec,
		Params: values.Map{"id": "edit", "width": 76, "active": 0},
	})
	if err != nil {
		t.Fatal(err)
	}
	specs := formNode.Props["fields"].([]core.ParamSpec)
	vals := formNode.Props["values"].(map[string]any)

	// 1. Blank text/time/ref fields get a "—" placeholder via Description without mutating raw values.
	if specs[1].Description != "—" || vals["description"] != "" {
		t.Fatalf("blank description placeholder = %q, val = %#v", specs[1].Description, vals["description"])
	}
	if specs[0].Description != "" {
		t.Fatalf("populated title should not get blank placeholder: %q", specs[0].Description)
	}

	// 2. Small enum (starStatus) capitalizes ALL options uniformly.
	if want := []string{"Unstarred", "Starred"}; !slices.Equal(specs[2].Enum, want) {
		t.Fatalf("starStatus enum = %v, want %v", specs[2].Enum, want)
	}
	if vals["starStatus"] != "Unstarred" {
		t.Fatalf("starStatus value = %q, want Unstarred", vals["starStatus"])
	}

	// 3. 5-option agentStatus switches to compact picker trigger so zero radio options clip at 80x23.
	if len(specs[3].Enum) != 0 || specs[3].Type != core.ParamString {
		t.Fatalf("5-option agentStatus should collapse to compact picker trigger, got %+v", specs[3])
	}
	wantTrigger := "Working ▾  (Enter to pick from 5)"
	if vals["agentStatus"] != wantTrigger {
		t.Fatalf("agentStatus trigger = %q, want %q", vals["agentStatus"], wantTrigger)
	}

	// Render at 80x23 (inside a bordered panel of 76 inner width) and verify placeholders, Title Case radios, and zero radio clipping.
	panel := ochazukeui.ViewNode{
		ID: "panel", Kind: ochazukeui.KindPanel, Title: "Edit Task", Border: true,
		Children: []ochazukeui.ViewNode{formNode},
	}
	plain := renderPlain(t, panel, "edit", 80, 20)
	for _, want := range []string{"(•) Unstarred", "( ) Starred", wantTrigger, "Description", "—"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("80x23 edit form missing %q:\n%s", want, plain)
		}
	}
	if strings.Contains(plain, "( ┃") || strings.Contains(plain, "( │") {
		t.Fatalf("80x23 edit form clipped a radio button against the panel border:\n%s", plain)
	}
}
