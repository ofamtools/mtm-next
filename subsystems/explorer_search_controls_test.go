package subsystems_test

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

func openControlsScreen(t *testing.T, p *subsystems.Prototype, params values.Map) values.Screen {
	t.Helper()
	page, err := p.UI().Open(values.Route{View: "explorer_search", Params: params})
	if err != nil {
		t.Fatal(err)
	}
	return p.UI().Mount(page)
}

func TestQueryControlsLabelFieldDistinctFieldClearAndPageReset(t *testing.T) {
	store := openTestStore(t, "query-controls")
	p := subsystems.NewPrototype(store, nil)

	paneA := mustCreate(t, p.Records(), "pane", values.Map{"title": "Architect"})
	paneB := mustCreate(t, p.Records(), "pane", values.Map{"title": "Reviewer"})
	mustCreate(t, p.Records(), "turn", values.Map{"prompt": "one", "harness": "codex-sol"})
	mustCreate(t, p.Records(), "turn", values.Map{"prompt": "two", "harness": "claude-fable"})
	mustCreate(t, p.Records(), "turn", values.Map{"prompt": "three", "harness": "claude-fable"})
	mustCreate(t, p.Records(), "turn", values.Map{"prompt": "four", "harness": ""})

	controls := []values.Map{
		{
			"id":            "panes",
			"title":         "Pane",
			"selectedTitle": "Pane",
			"parameter":     "panes",
			"multiple":      true,
			"query":         values.Map{"kind": "pane"},
			"valueField":    "id",
			"labelField":    "title",
			"picker":        "multi_picker",
			"pickerMode":    "multi-select-browse",
			"suffix":        " ▾",
		},
		{
			"id":            "harnesses",
			"title":         "Harness",
			"selectedTitle": "Harness",
			"parameter":     "harnesses",
			"multiple":      true,
			"query":         values.Map{"kind": "turn"},
			"distinctField": "harness",
			"choices": []values.Map{
				{"id": "claude-opus", "title": "claude-opus", "value": "claude-opus"},
				{"id": "claude-fable", "title": "Claude Fable", "value": "claude-fable"},
			},
			"picker":     "multi_picker",
			"pickerMode": "multi-select-browse",
			"suffix":     " ▾",
		},
		{
			"id":            "since",
			"title":         "Since",
			"selectedTitle": "Since",
			"parameter":     "since",
			"inputType":     "date",
			"suffix":        " ▾",
		},
		{
			"id":              "clear",
			"title":           "Clear",
			"clearParameters": []string{"panes", "harnesses", "since"},
		},
	}

	s := openControlsScreen(t, p, values.Map{
		"controls":  controls,
		"panes":     []string{paneA.Ref().ID},
		"harnesses": []string{},
		"since":     "",
		"page":      3,
	})

	// 1. labelField resolves pane ID to human title in badge rendering.
	ctrlRows := explorerRegion(t, s, "controls").Nav().Items().Items()
	if got := ctrlRows[0].Title(); got != "Pane (1) · Architect ▾" {
		t.Fatalf("pane badge title = %q, want %q", got, "Pane (1) · Architect ▾")
	}
	if strings.Contains(ctrlRows[0].Title(), paneA.Ref().ID) {
		t.Fatalf("pane badge leaked raw ID %q", paneA.Ref().ID)
	}
	if got := ctrlRows[3].Title(); got != "Clear (1)" {
		t.Fatalf("clear badge title = %q, want %q", got, "Clear (1)")
	}

	// 2. Activating pane control opens picker with human titles while storing IDs.
	s = listKeys(t, p, s, "j", "enter")
	assertViewLayer(t, s, "multi_picker", 1)
	pickerRows := collectionRegion(t, s).Nav().Items().Items()
	var pickerTitles, pickerValues []string
	for _, row := range pickerRows {
		pickerTitles = append(pickerTitles, row.Title())
		pickerValues = append(pickerValues, row.Field("value").DisplayText())
	}
	if !slices.Contains(pickerTitles, "Architect") || !slices.Contains(pickerTitles, "Reviewer") {
		t.Fatalf("pane picker titles = %v, want Architect and Reviewer", pickerTitles)
	}
	if !slices.Contains(pickerValues, paneA.Ref().ID) || !slices.Contains(pickerValues, paneB.Ref().ID) {
		t.Fatalf("pane picker values = %v, want pane IDs", pickerValues)
	}
	s = listKeys(t, p, s, "esc")
	assertViewLayer(t, s, "explorer_search", 0)

	// 3. Activating distinctField control merges static choices with sorted unique non-empty values (no dupes).
	s = listKeys(t, p, s, "l", "enter")
	assertViewLayer(t, s, "multi_picker", 1)
	harnessRows := collectionRegion(t, s).Nav().Items().Items()
	var harnessVals, harnessTitles []string
	for _, row := range harnessRows {
		harnessVals = append(harnessVals, row.Field("value").DisplayText())
		harnessTitles = append(harnessTitles, row.Title())
	}
	wantVals := []string{"claude-opus", "claude-fable", "codex-sol"}
	if !slices.Equal(harnessVals, wantVals) {
		t.Fatalf("distinctField harness values = %v, want %v", harnessVals, wantVals)
	}
	if harnessTitles[1] != "Claude Fable" {
		t.Fatalf("static choice label overwritten: %v", harnessTitles)
	}
	s = listKeys(t, p, s, "esc")

	// 4. Activating inputType: "date" opens text prompt overlay with date hint, updates param, resets page to 1.
	s = listKeys(t, p, s, "l", "enter")
	assertViewLayer(t, s, "arguments", 1)
	if md := values.Args(s.ActiveRoute().Params).String("markdown", ""); !strings.Contains(md, "YYYY-MM-DD") {
		t.Fatalf("date prompt missing date hint markdown: %q", md)
	}
	s = searchType(t, p, s, "today")
	s = listKeys(t, p, s, "enter")
	assertViewLayer(t, s, "explorer_search", 0)
	if got := values.Args(s.ActiveRoute().Params).String("since", ""); got != "today" {
		t.Fatalf("since param = %q, want today", got)
	}
	if got := values.Args(s.ActiveRoute().Params).Int("page", 0); got != 1 {
		t.Fatalf("page param after filter change = %d, want 1", got)
	}
	ctrlRows = explorerRegion(t, s, "controls").Nav().Items().Items()
	if got := ctrlRows[2].Title(); got != "Since · today ▾" {
		t.Fatalf("since badge title = %q, want %q", got, "Since · today ▾")
	}

	// Re-opening date prompt pre-fills "today"; submitting empty clears it.
	s = listKeys(t, p, s, "enter")
	assertViewLayer(t, s, "arguments", 1)
	_, promptRegion := s.Top().Page().FocusedLeaf()
	promptIn, ok := promptRegion.Input()
	if !ok || promptIn.Value() != "today" {
		t.Fatalf("reopened prompt value = %q (ok=%v), want today", promptIn.Value(), ok)
	}
	s = listKeys(t, p, s, "ctrl+u", "enter")
	assertViewLayer(t, s, "explorer_search", 0)
	if got := values.Args(s.ActiveRoute().Params).String("since", "missing"); got != "" {
		t.Fatalf("empty submit did not clear since: %q", got)
	}

	// 5. Reset page behavior: setting page itself keeps new page; resetPage: false preserves page.
	s = libraryEvent(t, p, s, "query.setParameter", values.Args{"parameter": "page", "value": 4})
	if got := values.Args(s.ActiveRoute().Params).Int("page", 0); got != 4 {
		t.Fatalf("setting page directly = %d, want 4", got)
	}
	s = libraryEvent(t, p, s, "query.setParameter", values.Args{"parameter": "since", "value": "-7d", "resetPage": false})
	if got := values.Args(s.ActiveRoute().Params).Int("page", 0); got != 4 {
		t.Fatalf("resetPage=false should keep page 4, got %d", got)
	}

	// 6. Activating clearParameters clears all listed params in one atomic call and resets page to 1.
	s = listKeys(t, p, s, "l", "enter")
	params := values.Args(s.ActiveRoute().Params)
	if len(params.Strings("panes")) != 0 || len(params.Strings("harnesses")) != 0 || params.String("since", "") != "" {
		t.Fatalf("clearParameters left values: %v", s.ActiveRoute().Params)
	}
	if got := params.Int("page", 0); got != 1 {
		t.Fatalf("clearParameters page = %d, want 1", got)
	}
	ctrlRows = explorerRegion(t, s, "controls").Nav().Items().Items()
	if got := ctrlRows[3].Title(); got != "Clear" {
		t.Fatalf("inactive clear badge title = %q, want Clear", got)
	}
}

func TestQueryControlsClearBadgeOnlyWhenActive(t *testing.T) {
	store := openTestStore(t, "query-controls-clear-vis")
	p := subsystems.NewPrototype(store, nil)
	controls := []values.Map{
		{"id": "search", "title": "Search", "parameter": "search", "inputType": "text"},
		{"id": "clear", "title": "Clear", "clearParameters": []string{"search"}, "onlyWhenActive": true},
	}

	s := openControlsScreen(t, p, values.Map{"controls": controls, "search": ""})
	if rows := explorerRegion(t, s, "controls").Nav().Items().Items(); len(rows) != 1 {
		t.Fatalf("onlyWhenActive clear badge should be omitted when inactive; got %d rows", len(rows))
	}

	s = openControlsScreen(t, p, values.Map{"controls": controls, "search": "needle"})
	rows := explorerRegion(t, s, "controls").Nav().Items().Items()
	if len(rows) != 2 || rows[1].Title() != "Clear (1)" {
		t.Fatalf("onlyWhenActive clear badge should appear when active; got %v", rows)
	}
}

func TestTextPrimitiveActivationExplicitAndFixedMultilineHeight(t *testing.T) {
	store := openTestStore(t, "text-prim-explicit")
	p := subsystems.NewPrototype(store, nil)
	// Disable global explicit activation to prove viewParams.activationExplicit overrides it.
	setSetting(t, p, "input.explicitActivation", false)

	params := values.Map{
		"allowMultiline":     true,
		"activationExplicit": true,
		"inactiveMode":       "normal",
		"minHeight":          5,
		"initialHeight":      5,
		"maxHeight":          5,
		"border":             true,
	}
	page, err := p.UI().Preview(p.Records().Reader(), values.PageConfig{
		ID: "prompt-box-test",
		Regions: []values.RegionConfig{{
			ID:         "composer",
			Kind:       values.RegionDetail,
			ViewKey:    "primitive.input",
			ViewParams: params,
		}},
	}, values.Route{View: "prompt-box-test"})
	if err != nil {
		t.Fatal(err)
	}
	s := p.UI().Mount(page)
	_, reg := s.Top().Page().FocusedLeaf()
	in, ok := reg.Input()
	if !ok {
		t.Fatal("composer input not mounted")
	}
	if in.Mode() != "normal" {
		t.Fatalf("activationExplicit mode = %q, want normal even when global explicitActivation is false", in.Mode())
	}

	findInput := func(sc values.Screen) (boxFixedH, boxMinH, boxMaxH int, val, mode string, ok bool) {
		for _, n := range p.UI().Project(sc).Nodes() {
			if string(n.Kind) == "input" {
				v, _ := n.Props["value"].(string)
				m, _ := n.Facts["mode"].(string)
				return n.Box.FixedH, n.Box.MinH, n.Box.MaxH, v, m, true
			}
		}
		return 0, 0, 0, "", "", false
	}

	// Empty multiline input stays 5 lines tall.
	fh, minh, maxh, _, _, ok := findInput(s)
	if !ok || fh != 5 || minh != 5 || maxh != 5 {
		t.Fatalf("empty 5-line box = fixed=%d min=%d max=%d (ok=%v), want 5/5/5", fh, minh, maxh, ok)
	}

	// With 8 lines of text, height stays capped at 5 for internal scrolling.
	s = s.UpdateFocusedText(func(cur values.TextInput) values.TextInput {
		return cur.EnterInsert().Insert("1\n2\n3\n4\n5\n6\n7\n8").EnterNormal()
	})
	fh, minh, maxh, val, mode, ok := findInput(s)
	if !ok || fh != 5 || minh != 5 || maxh != 5 {
		t.Fatalf("overflow 5-line box = fixed=%d min=%d max=%d (ok=%v), want 5/5/5", fh, minh, maxh, ok)
	}
	if val != "1\n2\n3\n4\n5\n6\n7\n8" || mode != "normal" {
		t.Fatalf("after EnterNormal props/facts = %q / %q", val, mode)
	}
}
