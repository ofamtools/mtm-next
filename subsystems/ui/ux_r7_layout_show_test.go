package ui

import (
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func TestR7ShowHangingIndentSideBySideAndStacked(t *testing.T) {
	t.Parallel()
	_, views, _, _ := setup(t)
	schema := values.Schema{
		Kind: "task", Title: "Task", Plural: "Tasks", SummaryField: "title",
		Fields: []values.Field{
			{Name: "title", Kind: values.FieldText},
			{Name: "description", Kind: values.FieldText},
			{Name: "defaultHarness", Kind: values.FieldText},
			{Name: "agentDispatchedPane", Kind: values.FieldText},
			{Name: "defaultContextMd", Kind: values.FieldText},
		},
	}
	rec := values.NewRecord(values.Ref{Kind: "task", ID: "t1"}, schema, values.Map{
		"title":               "Auth refresh",
		"description":         "Rotate OAuth tokens cleanly before expiry across all active sessions",
		"defaultHarness":      "claude-fable",
		"agentDispatchedPane": "pane-42",
		"defaultContextMd":    "",
	}, nil, nil)

	t.Run("side_by_side_wrapped_labels_indent_at_col_2", func(t *testing.T) {
		// Width 48 -> labelWidth = 16 (gutter 2 + label text 14), forcing "Default harness"
		// and "Agent dispatched pane" to wrap onto continuation lines.
		node, err := views.Build("show", values.ViewInput{
			Record: &rec,
			Params: values.Map{"id": "show", "layout": "details", "active": 0, "width": 48, "focused": true},
		})
		if err != nil {
			t.Fatal(err)
		}
		plain := renderPlain(t, node, node.Props["focusTarget"].(string), 48, 24)
		for _, word := range []string{"harness", "dispatched", "pane", "context"} {
			found := false
			for _, line := range strings.Split(plain, "\n") {
				if strings.Contains(line, word) {
					found = true
					if !strings.HasPrefix(line, "  ") && !strings.HasPrefix(line, "▸ ") && !strings.HasPrefix(line, "› ") {
						t.Fatalf("wrapped label continuation %q rendered flush-left at col 0:\n%s", word, plain)
					}
				}
			}
			if !found {
				t.Fatalf("expected wrapped label word %q in output:\n%s", word, plain)
			}
		}
		// Section headings remain flush-left at col 0.
		if !strings.Contains("\n"+plain, "\nUnset fields") {
			t.Fatalf("expected flush-left Unset fields heading:\n%s", plain)
		}
	})

	t.Run("stacked_wrapped_values_indent_at_col_2", func(t *testing.T) {
		// Width 34 (<40) triggers stacked mode; long description wraps across multiple lines.
		node, err := views.Build("show", values.ViewInput{
			Record: &rec,
			Params: values.Map{"id": "show", "layout": "details", "active": 1, "width": 34, "focused": true},
		})
		if err != nil {
			t.Fatal(err)
		}
		plain := renderPlain(t, node, node.Props["focusTarget"].(string), 34, 24)
		for _, fragment := range []string{"Rotate OAuth", "before expiry", "sessions"} {
			found := false
			for _, line := range strings.Split(plain, "\n") {
				if strings.Contains(line, fragment) {
					found = true
					if !strings.HasPrefix(line, "  ") {
						t.Fatalf("stacked value continuation %q rendered flush-left at col 0 (line=%q):\n%s", fragment, line, plain)
					}
				}
			}
			if !found {
				t.Fatalf("expected stacked value fragment %q in output:\n%s", fragment, plain)
			}
		}
	})
}

func TestR7ShowHumanizesByteSizesAndTwoChoiceChips(t *testing.T) {
	t.Parallel()
	_, views, _, _ := setup(t)
	fileSchema := values.Schema{
		Kind: "file", Title: "File", Plural: "Files", SummaryField: "name",
		Fields: []values.Field{
			{Name: "name", Label: "Name", Kind: values.FieldText},
			{Name: "type", Label: "Type", Kind: values.FieldChoice, Choices: []values.ChoiceOption{
				{Value: "dir", Label: "Directory"},
				{Value: "file", Label: "File"},
			}},
			{Name: "size", Label: "Size", Kind: values.FieldNumber},
			{Name: "count", Label: "Count", Kind: values.FieldNumber},
		},
	}

	cases := []struct {
		name      string
		fileType  string
		rawSize   any
		wantChip  string
		wantSize  string
		rawBefore string
	}{
		{"zero_bytes_dir", "dir", 0, "○ Type: Directory", "0 B", "0"},
		{"small_bytes_file", "file", 512, "● Type: File", "512 B", "512"},
		{"kb_file_9748", "file", 9748, "● Type: File", "9.5 KB", "9748"},
		{"kb_file_6712", "file", 6712, "● Type: File", "6.6 KB", "6712"},
		{"mb_file", "file", 1258291, "● Type: File", "1.2 MB", "1258291"},
		{"already_formatted", "file", "9.5 KB", "● Type: File", "9.5 KB", "9.5 KB"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := values.NewRecord(values.Ref{Kind: "file", ID: tc.name}, fileSchema, values.Map{
				"name":  "README.md",
				"type":  tc.fileType,
				"size":  tc.rawSize,
				"count": 9748,
			}, nil, nil)
			node, err := views.Build("show", values.ViewInput{
				Record: &rec,
				Params: values.Map{"id": "show", "layout": "details", "width": 76, "focused": true},
			})
			if err != nil {
				t.Fatal(err)
			}
			typeNode, ok := findNode(node, "show/type")
			if !ok {
				t.Fatal("missing show/type node")
			}
			if got, _ := typeNode.Props["text"].(string); !strings.Contains(got, tc.wantChip) {
				t.Fatalf("type chip = %q, want %q", got, tc.wantChip)
			}
			sizeNode, ok := findNode(node, "show/size/value")
			if !ok {
				t.Fatal("missing show/size/value node")
			}
			if got, _ := sizeNode.Props["text"].(string); got != tc.wantSize {
				t.Fatalf("size display = %q, want %q", got, tc.wantSize)
			}
			countNode, ok := findNode(node, "show/count/value")
			if !ok {
				t.Fatal("missing show/count/value node")
			}
			if got, _ := countNode.Props["text"].(string); got != "9748" {
				t.Fatalf("non-size number field altered: got %q, want 9748", got)
			}
			if got := rec.Field("size").DisplayText(); got != tc.rawBefore {
				t.Fatalf("underlying editable size mutated: got %q, want %q", got, tc.rawBefore)
			}
		})
	}
}

func TestR7UnfocusedInnerTabDetailPaneRendersUnfocusedCursor(t *testing.T) {
	t.Parallel()
	g, _, loader, proj := setup(t)
	g.schemas["file"] = values.Schema{
		Kind: "file", Title: "File", Plural: "Files", SummaryField: "name",
		DefaultColumns: []string{"name"},
		Fields: []values.Field{
			{Name: "name", Label: "Name", Kind: values.FieldText},
			{Name: "type", Label: "Type", Kind: values.FieldChoice, Choices: []values.ChoiceOption{
				{Value: "dir", Label: "Directory"},
				{Value: "file", Label: "File"},
			}},
			{Name: "size", Label: "Size", Kind: values.FieldNumber},
		},
	}
	g.add("file", "f1", values.Map{"name": "AGENTS.md", "type": "file", "size": 9748})
	g.add("file", "f2", values.Map{"name": "README.md", "type": "file", "size": 6712})

	filesPage, err := loader.Open(values.Route{View: "files"})
	if err != nil {
		t.Fatal(err)
	}
	fileRegion, ok := filesPage.RegionByID("files/file")
	if !ok || !fileRegion.HasInnerTabs() {
		t.Fatalf("files/file region missing innerTabs: ok=%t", ok)
	}
	if _, hasActive := fileRegion.InnerTabs().ActivePage(); !hasActive {
		t.Fatal("files/file inner tabs did not populate preview for selected file")
	}

	// Focus is on left region ("files/entries"); right inner-tab region ("files/file") is unfocused.
	screen := values.NewScreen(filesPage, "default", values.Size{Width: 100, Height: 24})
	tree := proj.Project(screen)
	leftNode, ok := findNode(tree.Root(), "z0/files/entries")
	if !ok {
		t.Fatal("missing left entries panel")
	}
	rightNode, ok := findNode(tree.Root(), "z0/files/file")
	if !ok {
		t.Fatal("missing right file inner-tabs panel")
	}

	leftPlain := renderPlain(t, leftNode, tree.FocusID(), 30, 20)
	if !strings.Contains(leftPlain, "▸") {
		t.Fatalf("focused left pane missing ▸ cursor:\n%s", leftPlain)
	}
	rightPlain := renderPlain(t, rightNode, tree.FocusID(), 68, 20)
	if strings.Contains(rightPlain, "▸") {
		t.Fatalf("unfocused right inner-tab detail pane rendered focused ▸ cursor:\n%s", rightPlain)
	}
	if !strings.Contains(rightPlain, "›") {
		t.Fatalf("unfocused right inner-tab detail pane missing › memory cursor:\n%s", rightPlain)
	}

	// Switch focus to the right inner-tab region: right pane now shows ▸, left pane shows ›.
	focusedRightPage := filesPage.FocusNextRegion()
	rightScreen := values.NewScreen(focusedRightPage, "default", values.Size{Width: 100, Height: 24})
	rightTree := proj.Project(rightScreen)
	leftUnfocused, _ := findNode(rightTree.Root(), "z0/files/entries")
	rightFocused, _ := findNode(rightTree.Root(), "z0/files/file")
	leftAfter := renderPlain(t, leftUnfocused, rightTree.FocusID(), 30, 20)
	rightAfter := renderPlain(t, rightFocused, rightTree.FocusID(), 68, 20)
	if strings.Contains(leftAfter, "▸") || !strings.Contains(leftAfter, "›") {
		t.Fatalf("unfocused left pane should render › without ▸:\n%s", leftAfter)
	}
	if !strings.Contains(rightAfter, "▸") {
		t.Fatalf("focused right inner-tab pane missing ▸ cursor:\n%s", rightAfter)
	}
}

func TestR7ConfigsThreePaneAdaptiveNarrowAndOptOut(t *testing.T) {
	t.Parallel()
	g, views, loader, _ := setup(t)
	g.schemas["noun"] = values.Schema{Kind: "noun", Title: "Noun", Plural: "Nouns", SummaryField: "title", DefaultColumns: []string{"title"}}
	g.schemas["page"] = values.Schema{Kind: "page", Title: "Page", Plural: "Pages", SummaryField: "title", DefaultColumns: []string{"title"}}
	g.schemas["verb"] = values.Schema{Kind: "verb", Title: "Verb", Plural: "Verbs", SummaryField: "title", DefaultColumns: []string{"title"}}
	g.add("noun", "n1", values.Map{"title": "task"})
	g.add("page", "p1", values.Map{"title": "Tasks"})
	g.add("verb", "v1", values.Map{"title": "record.open"})

	configsPage, err := loader.Open(values.Route{View: "configs"})
	if err != nil {
		t.Fatal(err)
	}
	if len(configsPage.Regions()) != 3 {
		t.Fatalf("configs regions = %d, want 3", len(configsPage.Regions()))
	}

	// Default settings (layout.adaptiveNarrow=true) at 80x23: focus on types -> [types, catalog] 2-pane split.
	projDefault := NewProjector(views, mapSettings{"configs.navWidth": 20})
	screen80 := values.NewScreen(configsPage, "default", values.Size{Width: 80, Height: 23})
	tree80 := projDefault.Project(screen80)
	regionsNode, ok := findNode(tree80.Root(), "z0/regions")
	if !ok {
		t.Fatal("missing z0/regions node")
	}
	if regionsNode.Kind != ochazukeui.KindSplit || len(regionsNode.Children) != 2 {
		t.Fatalf("80x23 configs regions = kind:%s len:%d, want split with 2 panes", regionsNode.Kind, len(regionsNode.Children))
	}
	if regionsNode.Children[0].ID != "z0/configs/types" || regionsNode.Children[1].ID != "z0/configs/catalog" {
		t.Fatalf("80x23 focus=types showed [%s, %s], want [types, catalog]", regionsNode.Children[0].ID, regionsNode.Children[1].ID)
	}
	plain80 := renderPlain(t, tree80.Root(), tree80.FocusID(), 80, 23)
	for _, want := range []string{"Nouns", "Pages", "Verbs"} {
		if !strings.Contains(plain80, want) {
			t.Fatalf("80x23 adaptive Configs truncated %q:\n%s", want, plain80)
		}
	}

	// Focus catalog (region 1): still shows [types, catalog].
	onCatalog := configsPage.FocusNextRegion()
	treeCat := projDefault.Project(values.NewScreen(onCatalog, "default", values.Size{Width: 80, Height: 23}))
	catRegions, _ := findNode(treeCat.Root(), "z0/regions")
	if len(catRegions.Children) != 2 || catRegions.Children[0].ID != "z0/configs/types" || catRegions.Children[1].ID != "z0/configs/catalog" {
		t.Fatalf("80x23 focus=catalog showed %d panes (%v), want [types, catalog]", len(catRegions.Children), catRegions.Children)
	}

	// Focus editor (region 2): seamlessly slides to [catalog, editor] while keeping all 3 regions in page state.
	onEditor := onCatalog.FocusNextRegion()
	if cur, ok := onEditor.FocusedRegion(); !ok || cur.ID() != "configs/editor" {
		t.Fatalf("FocusNext from catalog = %q (ok=%t), want configs/editor", cur.ID(), ok)
	}
	treeEd := projDefault.Project(values.NewScreen(onEditor, "default", values.Size{Width: 80, Height: 23}))
	edRegions, _ := findNode(treeEd.Root(), "z0/regions")
	if edRegions.Kind != ochazukeui.KindSplit || len(edRegions.Children) != 2 ||
		edRegions.Children[0].ID != "z0/configs/catalog" || edRegions.Children[1].ID != "z0/configs/editor" {
		t.Fatalf("80x23 focus=editor showed kind=%s children=%d, want split [catalog, editor]", edRegions.Kind, len(edRegions.Children))
	}

	// Opt-out (layout.adaptiveNarrow=false) at 80x23: preserves all 3 panes side by side.
	projOptOut := NewProjector(views, mapSettings{"configs.navWidth": 20, "layout.adaptiveNarrow": false})
	treeOptOut := projOptOut.Project(screen80)
	optOutRegions, _ := findNode(treeOptOut.Root(), "z0/regions")
	if optOutRegions.Kind != ochazukeui.KindHStack || len(optOutRegions.Children) != 3 {
		t.Fatalf("opt-out 80x23 configs = kind:%s len:%d, want hstack with 3 panes", optOutRegions.Kind, len(optOutRegions.Children))
	}

	// Wide viewport (120x38 >= 96 cols): preserves all 3 panes side by side even with adaptiveNarrow=true.
	treeWide := projDefault.Project(values.NewScreen(configsPage, "default", values.Size{Width: 120, Height: 38}))
	wideRegions, _ := findNode(treeWide.Root(), "z0/regions")
	if wideRegions.Kind != ochazukeui.KindHStack || len(wideRegions.Children) != 3 {
		t.Fatalf("120x38 configs = kind:%s len:%d, want hstack with 3 panes", wideRegions.Kind, len(wideRegions.Children))
	}
}

func TestR7PropagateScrollKeyRecursive(t *testing.T) {
	t.Parallel()
	deepTree := ochazukeui.ViewNode{
		ID: "root", Kind: ochazukeui.KindHStack,
		Children: []ochazukeui.ViewNode{
			{ID: "left", Kind: ochazukeui.KindText, Props: map[string]any{"text": "hi"}},
			{
				ID: "right", Kind: ochazukeui.KindVStack,
				Children: []ochazukeui.ViewNode{
					{
						ID: "panel", Kind: ochazukeui.KindPanel,
						Children: []ochazukeui.ViewNode{
							{ID: "deep-scroll", Kind: ochazukeui.KindScroll, Children: []ochazukeui.ViewNode{
								{ID: "inner-scroll", Kind: ochazukeui.KindScroll},
							}},
						},
					},
				},
			},
		},
	}

	updated := propagateScrollKey(deepTree, "region@route")
	for _, id := range []string{"deep-scroll", "inner-scroll"} {
		n, ok := findNode(updated, id)
		if !ok {
			t.Fatalf("missing node %s", id)
		}
		if got := n.Props["scrollKey"]; got != "region@route" {
			t.Fatalf("%s scrollKey = %v, want region@route", id, got)
		}
	}
	// Original input tree must remain unmutated.
	origDeep, _ := findNode(deepTree, "deep-scroll")
	if origDeep.Props != nil {
		t.Fatalf("propagateScrollKey mutated original input node: %+v", origDeep.Props)
	}

	// End-to-end via Projector on theme_picker whose preview samples scroll is 2 levels deep.
	_, _, loader, proj := setup(t)
	themePicker, err := loader.Open(values.Route{View: "theme_picker"})
	if err != nil {
		t.Fatal(err)
	}
	screen := values.NewScreen(themePicker, "default", values.Size{Width: 100, Height: 30})
	tree := proj.Project(screen)
	samplesScroll, ok := findNode(tree.Root(), "z0/theme_picker/themes/view/samples")
	if !ok {
		t.Fatal("missing nested theme_picker samples scroll node")
	}
	if key, _ := samplesScroll.Props["scrollKey"].(string); !strings.HasPrefix(key, "theme_picker/themes@") {
		t.Fatalf("nested samples KindScroll scrollKey = %q, want theme_picker/themes@...", key)
	}
}
