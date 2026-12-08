package subsystems_test

import (
	"io/fs"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/rendering"
	"ofam.dev/mtm-next/subsystems/ui"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestPaletteDescriptionsUseHumanScopeAndPreserveOwner(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	task, err := proto.Records().Create("task", values.Map{"title": "Ship clean palette"})
	if err != nil {
		t.Fatal(err)
	}
	region := values.NewRegion(values.RegionSpec{
		ID:      "index:task/noun.table",
		Kind:    values.RegionList,
		ViewKey: "table",
		Nav:     values.NewNav("Tasks", values.NewRecordSet([]values.Record{task}, proto.Records().Reader())),
	})
	origin := proto.UI().Mount(values.NewPage(values.PageSpec{
		ID:      "index:task",
		Title:   "Tasks",
		Regions: []values.Region{region},
	}))

	palette := prototypeKey(t, proto, origin, ":", "")
	rows := paletteRegion(t, palette).Nav().Items().Items()

	byVerb := map[string]values.Record{}
	for _, row := range rows {
		verb := row.Field("verb").DisplayText()
		if _, seen := byVerb[verb]; !seen {
			byVerb[verb] = row
		}
	}

	checks := []struct {
		verb       string
		wantPrefix string
		wantKind   string
	}{
		{"record.set", "Task · ", "task"},
		{"list.filter", "List · ", "list"},
		{"page.focusNext", "Page · ", "ui.page"},
		{"app.help", "App · ", "app"},
	}
	for _, tc := range checks {
		rec, ok := byVerb[tc.verb]
		if !ok {
			t.Fatalf("palette missing verb %q", tc.verb)
		}
		desc := rec.Field("description").DisplayText()
		if !strings.HasPrefix(desc, tc.wantPrefix) {
			t.Errorf("%s description = %q, want prefix %q", tc.verb, desc, tc.wantPrefix)
		}
		if strings.Contains(desc, task.Ref().ID) || strings.Contains(desc, "task:") || strings.Contains(desc, "list:") {
			t.Errorf("%s description leaked raw ref: %q", tc.verb, desc)
		}
		owner := rec.Field("owner").DisplayText()
		if !strings.HasPrefix(owner, tc.wantKind+":") {
			t.Errorf("%s owner property = %q, want %s:<id> for Details transparency", tc.verb, owner, tc.wantKind)
		}
	}

	// Ensure no live palette description contains raw record hash prefixes.
	for _, row := range rows {
		desc := row.Field("description").DisplayText()
		if strings.Contains(desc, task.Ref().String()) || strings.Contains(desc, "index:task/noun.table") {
			t.Errorf("row %q description leaked raw ref: %q", row.Title(), desc)
		}
	}
}

func TestHelpColumnsOrderAndCompact80x23Readability(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	origin := mixedScreen(t, proto, values.RegionList)

	help := prototypeKey(t, proto, origin, "?", "")
	region := collectionRegion(t, help)
	wantCols := []string{"key", "hint", "scope", "verb"}
	if got := region.Columns(); !slices.Equal(got, wantCols) {
		t.Fatalf("help columns = %v, want %v", got, wantCols)
	}
	// Full owner ref remains inspectable on every binding record.
	rows := region.Nav().Items().Items()
	if len(rows) == 0 {
		t.Fatal("help has no binding rows")
	}
	if owner := rows[0].Field("owner").DisplayText(); owner == "" || !strings.Contains(owner, ":") {
		t.Fatalf("help binding row missing owner ref for Details: %q", owner)
	}

	// Compact 80x23 render puts Key and Hint first and remains scannable without raw owner hashes.
	target := values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: 80, Height: 23}}
	frame, err := proto.Rendering().Paint(proto.UI().Project(help), target)
	if err != nil {
		t.Fatal(err)
	}
	plain := rendering.StripEscapes(frame.String())
	keyIdx := strings.Index(plain, "Key")
	hintIdx := strings.Index(plain, "Hint")
	scopeIdx := strings.Index(plain, "Scope")
	verbIdx := strings.Index(plain, "Verb")
	if keyIdx < 0 || hintIdx < 0 || scopeIdx < 0 || verbIdx < 0 || !(keyIdx < hintIdx && hintIdx < scopeIdx && scopeIdx < verbIdx) {
		t.Fatalf("help header columns not ordered Key -> Hint -> Scope -> Verb at 80x23:\n%s", plain)
	}
	if !strings.Contains(plain, "archive") || !strings.Contains(plain, "down") {
		t.Fatalf("help at 80x23 did not show readable binding hints:\n%s", plain)
	}
}

func TestAllBuiltInPickersHaveCleanColumnLabels(t *testing.T) {
	t.Parallel()
	entries, err := fs.ReadDir(ui.PageFiles(), ".")
	if err != nil {
		t.Fatal(err)
	}
	pages := ui.EmbeddedPages()
	checked := map[string]bool{}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".json") {
			continue
		}
		pageID := strings.TrimSuffix(name, ".json")
		cfg, found, err := pages.PageConfig(pageID)
		if err != nil || !found {
			t.Fatalf("load page %s: found=%t err=%v", pageID, found, err)
		}
		for _, rc := range cfg.Regions {
			if rc.ViewKey != "picker" {
				continue
			}
			checked[pageID+"/"+rc.ID] = true
			labels := values.Args(rc.ViewParams).Strings("columnLabels")
			if len(labels) == 0 {
				t.Errorf("%s/%s missing explicit columnLabels", pageID, rc.ID)
			}
			for _, raw := range []string{"label", "desc", "badge", "selected"} {
				if slices.Contains(labels, raw) {
					t.Errorf("%s/%s exposes raw header %q in %v", pageID, rc.ID, raw, labels)
				}
			}
		}
	}
	for _, key := range []string{"crossref_picker/nouns", "portal-nav-settings/list"} {
		if !checked[key] {
			t.Errorf("expected picker %s to be checked", key)
		}
	}

	// Verify rendered column headers on crossref_picker/nouns and portal-nav-settings/list.
	_, proto := openPrototypeStore(t)
	if _, err := proto.Records().Create("task", values.Map{"title": "Sample task"}); err != nil {
		t.Fatal(err)
	}
	crossrefPage, err := proto.UI().Open(values.Route{View: "crossref_picker", Params: values.Map{"kinds": []string{"task", "lane"}}})
	if err != nil {
		t.Fatal(err)
	}
	crossrefScreen := proto.UI().Mount(crossrefPage)
	nounsTable := tableNode(t, proto, crossrefScreen, "crossref_picker/nouns")
	if got, _ := nounsTable.props["columns"].([]string); !slices.Equal(got, []string{"Noun", "Description", "Count"}) {
		t.Errorf("crossref_picker/nouns columns = %v, want [Noun Description Count]", got)
	}

	navItems := []values.Map{
		{"id": "live", "title": "Live", "description": "Live terminal", "selected": true},
		{"id": "home", "title": "Home", "description": "Pane summary", "selected": false},
	}
	navPage, err := proto.UI().Open(values.Route{View: "portal-nav-settings", Params: values.Map{"items": navItems}})
	if err != nil {
		t.Fatal(err)
	}
	navScreen := proto.UI().Mount(navPage)
	var navCols []string
	for _, n := range proto.UI().Project(navScreen).Nodes() {
		if n.Kind == "table" && strings.Contains(n.ID, "portal-nav-settings/list/view") {
			navCols, _ = n.Props["columns"].([]string)
			break
		}
	}
	if !slices.Equal(navCols, []string{"", "Option", "Description"}) {
		t.Errorf("portal-nav-settings/list columns = %v, want [\"\" Option Description]", navCols)
	}
}

func TestPickerAutoFilterThresholdSettingAndEmptyState(t *testing.T) {
	t.Parallel()
	proto, _ := openConfiguredPrototype(t, t.TempDir())
	origin := mountPickerOrigin(t, proto)

	// Default setting exists and starts at 8 (instant picker-search on high-cardinality pickers).
	setting := mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "picker.autoFilterThreshold"})
	if got := proto.Config().Settings().Int("picker.autoFilterThreshold", -1); got != 8 {
		t.Fatalf("default picker.autoFilterThreshold = %d, want 8", got)
	}

	palette := prototypeKey(t, proto, origin, ":", "")
	pRegion := paletteRegion(t, palette)
	if pRegion.Nav().Items().Len() <= 8 {
		t.Fatalf("expected >8 palette items, got %d", pRegion.Nav().Items().Len())
	}
	if pRegion.LocalMode() != "picker-search" {
		t.Fatalf("palette mode = %q, want picker-search with threshold=8", pRegion.LocalMode())
	}
	if _, ok := pRegion.Input(); ok {
		t.Fatal("palette unexpectedly opened modal Vim filter input instead of instant picker-search")
	}
	// Typing immediately filters without pressing '/'.
	palette = prototypeKey(t, proto, palette, "paste", "app.quit")
	if got := paletteRegion(t, palette).Nav().VisibleItems().Len(); got != 1 {
		t.Fatalf("immediate typing in auto-filtered palette left %d rows, want 1", got)
	}

	// Filter matching 0 rows renders clean empty-state guidance.
	noMatch := prototypeKey(t, proto, palette, "paste", "_zzz_no_such_command")
	target := values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: 100, Height: 25}}
	frame, err := proto.Rendering().Paint(proto.UI().Project(noMatch), target)
	if err != nil {
		t.Fatal(err)
	}
	plain := rendering.StripEscapes(frame.String())
	if !strings.Contains(plain, "No matching options — press Backspace or Esc to clear") {
		t.Fatalf("empty filtered picker missing clear guidance:\n%s", plain)
	}

	// Page picker (>8 items) enables picker-search and filters immediately on typing.
	pagePicker := listKeys(t, proto, origin, "g", "p")
	ppRegion := collectionRegion(t, pagePicker)
	if ppRegion.Nav().Items().Len() <= 8 {
		t.Fatalf("expected >8 page_picker items, got %d", ppRegion.Nav().Items().Len())
	}
	if ppRegion.LocalMode() != "picker-search" {
		t.Fatalf("page_picker mode = %q, want picker-search with threshold=8", ppRegion.LocalMode())
	}
	pagePicker = prototypeKey(t, proto, pagePicker, "paste", "portal")
	if got := collectionRegion(t, pagePicker).Nav().VisibleItems().Len(); got == 0 || got >= ppRegion.Nav().Items().Len() {
		t.Fatalf("immediate typing in auto-filtered page_picker left %d of %d rows", got, ppRegion.Nav().Items().Len())
	}

	// Confirm Quit (2 items <= 8) stays on direct browse mode.
	confirm := listKeys(t, proto, origin, "ctrl+q")
	cRegion := collectionRegion(t, confirm)
	if cRegion.Nav().Items().Len() != 2 {
		t.Fatalf("expected 2 confirm_quit items, got %d", cRegion.Nav().Items().Len())
	}
	if cRegion.LocalMode() != "browse" {
		t.Fatalf("confirm_quit mode = %q, want browse", cRegion.LocalMode())
	}

	// Resetting picker.autoFilterThreshold to 0 disables picker-search and restores browse.
	mustSet(t, setting, "value", 0)
	if got := paletteRegion(t, prototypeKey(t, proto, origin, ":", "")).LocalMode(); got != "browse" {
		t.Fatalf("palette mode after picker.autoFilterThreshold=0 = %q, want browse", got)
	}
	if got := collectionRegion(t, listKeys(t, proto, origin, "g", "p")).LocalMode(); got != "browse" {
		t.Fatalf("page_picker mode after picker.autoFilterThreshold=0 = %q, want browse", got)
	}
}
