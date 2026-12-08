package subsystems_test

import (
	"reflect"
	"slices"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/values"
)

func focusFormField(t *testing.T, h *configEditorHarness, field string) {
	t.Helper()
	fields := h.record().Fields()
	for range fields {
		if fields[h.region().FormField()].Name == field {
			return
		}
		h.key("down")
	}
	t.Fatalf("no %s field on %s", field, h.record().Ref())
}

func assertNoErrorToast(t *testing.T, screen values.Screen, context string) {
	t.Helper()
	for _, toast := range screen.Notifications() {
		if toast.Tone == "error" {
			t.Fatalf("%s produced error toast: %s", context, toast.Message)
		}
	}
}

func TestOptionCyclingConfigsCatalogAndPersistence(t *testing.T) {
	t.Parallel()
	h := newConfigEditorHarness(t)

	// Confirm the newly populated settings options all surface as field choices.
	wantOptions := map[string][]string{
		"outline.view":       {"tree", "table", "cards"},
		"work.view":          {"tree", "table", "cards", "rich"},
		"work.layout":        {"", "columns", "rows"},
		"canvas.view":        {"cards", "table", "tree"},
		"canvas.layout":      {"", "columns", "rows"},
		"skillRunner.layout": {"columns", "rows"},
	}
	for key, want := range wantOptions {
		rec := mustLoad(t, h.proto.Config(), values.Ref{Kind: "setting", ID: key})
		var got []string
		for _, ch := range rec.Field("value").PossibleValues() {
			got = append(got, ch.Value)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("setting %s choices = %v, want %v", key, got, want)
		}
	}

	// Move to Settings in configs/types and enter configs/catalog.
	for h.record().NamedKind() != "setting" {
		h.key("j")
	}
	h.key("l")
	if h.region().ID() != "configs/catalog" {
		t.Fatalf("focused region = %s, want configs/catalog", h.region().ID())
	}

	selectCatalogSetting := func(key string) values.Ref {
		t.Helper()
		h.filter(key)
		ref := values.Ref{Kind: "setting", ID: key}
		if h.record().Ref() != ref {
			t.Fatalf("catalog selected %s, want %s", h.record().Ref(), ref)
		}
		return ref
	}

	// Bool setting: space, c, C toggle and persist to disk.
	boolRef := selectCatalogSetting("actPicker.enabled")
	h.key("space")
	h.assertView("configs", 0)
	h.assertSaved(boolRef, "value", false)
	h.key("c")
	h.assertSaved(boolRef, "value", true)
	h.key("C")
	h.assertSaved(boolRef, "value", false)

	// 2-option setting: turns <-> sections.
	twoOptRef := selectCatalogSetting("portal.navStyle")
	h.key("space")
	h.assertSaved(twoOptRef, "value", "sections")
	h.key("c")
	h.assertSaved(twoOptRef, "value", "turns")
	h.key("C")
	h.assertSaved(twoOptRef, "value", "sections")

	// 3+ option setting: column -> inline -> modal -> hidden -> column, and backward.
	multiOptRef := selectCatalogSetting("table.queryHeader")
	h.key("space")
	h.assertView("configs", 0)
	h.assertSaved(multiOptRef, "value", "inline")
	h.key("c")
	h.assertSaved(multiOptRef, "value", "modal")
	h.key("c")
	h.assertSaved(multiOptRef, "value", "hidden")
	h.key("c")
	h.assertSaved(multiOptRef, "value", "column")
	h.key("C")
	h.assertSaved(multiOptRef, "value", "hidden")
	h.key("C")
	h.assertSaved(multiOptRef, "value", "modal")

	// Empty-string option setting: "" -> columns -> rows -> "" and backward "" -> rows.
	emptyOptRef := selectCatalogSetting("work.layout")
	h.key("space")
	h.assertSaved(emptyOptRef, "value", "columns")
	h.key("c")
	h.assertSaved(emptyOptRef, "value", "rows")
	h.key("c")
	h.assertSaved(emptyOptRef, "value", "")
	h.key("C")
	h.assertSaved(emptyOptRef, "value", "rows")
	assertNoErrorToast(t, h.screen, "configs catalog cycling")
}

func TestOptionCyclingConfigsEditorAndOtherConfigKinds(t *testing.T) {
	t.Parallel()
	h := newConfigEditorHarness(t)

	// Bool setting in configs/editor.
	boolRef := values.Ref{Kind: "setting", ID: "portal.navSpacing"}
	h.selectRecord(boolRef)
	focusFormField(t, h, "value")
	h.key("space")
	h.assertView("configs", 0)
	h.assertSaved(boolRef, "value", false)
	h.key("c")
	h.assertSaved(boolRef, "value", true)
	h.key("C")
	h.assertSaved(boolRef, "value", false)

	// 2-option setting in configs/editor.
	twoOptRef := values.Ref{Kind: "setting", ID: "tasks.defaultView"}
	h.selectRecord(twoOptRef)
	focusFormField(t, h, "value")
	h.key("space")
	h.assertSaved(twoOptRef, "value", "table")
	h.key("c")
	h.assertSaved(twoOptRef, "value", "outline")
	h.key("C")
	h.assertSaved(twoOptRef, "value", "table")

	// 3+ option setting in configs/editor: space/c/C cycle in place, enter opens modal.picker.
	multiRef := values.Ref{Kind: "setting", ID: "show.layout"}
	h.selectRecord(multiRef)
	focusFormField(t, h, "value")
	h.key("space")
	h.assertView("configs", 0)
	h.assertSaved(multiRef, "value", "grid")
	h.key("c")
	h.assertSaved(multiRef, "value", "strip")
	h.key("C")
	h.assertSaved(multiRef, "value", "grid")
	h.key("enter")
	h.assertView("modal.picker", 1)
	h.key("esc")
	h.assertView("configs", 0)

	// Freeform description field: c/C are silent no-ops; space falls back to inline text input.
	focusFormField(t, h, "description")
	beforeDesc := h.record().Field("description").Value
	h.key("c")
	h.key("C")
	assertNoErrorToast(t, h.screen, "c/C on freeform description")
	if _, hasInput := h.region().Input(); hasInput {
		t.Fatal("c/C on freeform description unexpectedly opened text input")
	}
	if got := h.record().Field("description").Value; got != beforeDesc {
		t.Fatalf("c/C mutated description from %v to %v", beforeDesc, got)
	}
	h.key("space")
	if _, hasInput := h.region().Input(); !hasInput {
		t.Fatal("space on freeform description did not fall back to inline text input")
	}
	h.key("esc")
	h.key("esc")

	// Non-setting config records: theme.mode, page.presentation, page.live, binding.class, binding.exceptModes.
	themeRef := values.Ref{Kind: "theme", ID: "default"}
	h.selectRecord(themeRef)
	focusFormField(t, h, "mode")
	h.key("space")
	h.assertSaved(themeRef, "mode", "light")
	h.key("C")
	h.assertSaved(themeRef, "mode", "dark")
	h.key("c")
	h.assertSaved(themeRef, "mode", "light")

	pageRef := values.Ref{Kind: "page", ID: "show"}
	h.selectRecord(pageRef)
	focusFormField(t, h, "presentation")
	h.key("space")
	h.assertSaved(pageRef, "presentation", "overlay")
	h.key("C")
	h.assertSaved(pageRef, "presentation", "")
	focusFormField(t, h, "live")
	h.key("c")
	h.assertSaved(pageRef, "live", true)
	h.key("space")
	h.assertSaved(pageRef, "live", false)

	bindingRef := findBinding(t, h.proto.Config(), "app.help").Ref()
	h.selectRecord(bindingRef)
	focusFormField(t, h, "class")
	h.key("c")
	h.assertSaved(bindingRef, "class", "digit")
	h.key("space")
	h.assertSaved(bindingRef, "class", "alpha")
	h.key("C")
	h.assertSaved(bindingRef, "class", "digit")
	h.key("C")
	h.assertSaved(bindingRef, "class", "")

	// Multi-select field stays in multi_picker on space and is a silent no-op on c/C.
	focusFormField(t, h, "exceptModes")
	beforeExcept := h.record().Field("exceptModes").Value
	h.key("c")
	h.key("C")
	assertNoErrorToast(t, h.screen, "c/C on multi field")
	if !reflect.DeepEqual(h.record().Field("exceptModes").Value, beforeExcept) {
		t.Fatalf("c/C mutated multi field exceptModes")
	}
	h.key("space")
	h.assertView("multi_picker", 1)
	h.key("esc")
	h.key("esc")
	h.assertView("configs", 0)
}

func TestOptionCyclingContextSettingsModal(t *testing.T) {
	t.Parallel()
	proto, _ := openConfiguredPrototype(t, t.TempDir())
	page, err := proto.UI().Open(values.Route{View: "index"})
	if err != nil {
		t.Fatal(err)
	}
	screen := openContextSettings(t, proto, proto.UI().Mount(page))

	// Directly toggle bool setting on the left list with space, c, C (live background update).
	screen = selectContextSetting(t, proto, screen, "index.splitDetail")
	screen = prototypeKey(t, proto, screen, "space", "")
	if focused, _ := screen.Top().Page().FocusedRegion(); focused.Kind() != values.RegionList {
		t.Fatalf("space moved focus away from context settings list to %s", focused.ID())
	}
	if len(screen.Layers()[0].Page().Regions()) != 2 {
		t.Fatalf("space on left list did not live-update background Index split: %s", screen.FormatSummary())
	}
	splitRef := values.Ref{Kind: "setting", ID: "index.splitDetail"}
	if got := mustLoad(t, proto.Config(), splitRef).Field("value").Value; got != true {
		t.Fatalf("after space on left list, index.splitDetail = %v, want true", got)
	}
	screen = prototypeKey(t, proto, screen, "c", "")
	if len(screen.Layers()[0].Page().Regions()) != 1 {
		t.Fatalf("c on left list did not live-collapse background Index split")
	}
	if got := mustLoad(t, proto.Config(), splitRef).Field("value").Value; got != false {
		t.Fatalf("after c on left list, index.splitDetail = %v, want false", got)
	}
	screen = prototypeKey(t, proto, screen, "C", "")
	if got := mustLoad(t, proto.Config(), splitRef).Field("value").Value; got != true {
		t.Fatalf("after C on left list, index.splitDetail = %v, want true", got)
	}

	// Directly cycle 3+ option setting on the left list, then refine in right editor.
	screen = listKeys(t, proto, screen, "g", "g")
	screen = selectContextSetting(t, proto, screen, "table.queryHeader")
	headerRef := values.Ref{Kind: "setting", ID: "table.queryHeader"}
	screen = prototypeKey(t, proto, screen, "space", "")
	if got := mustLoad(t, proto.Config(), headerRef).Field("value").Value; got != "inline" {
		t.Fatalf("after space on left list, table.queryHeader = %v, want inline", got)
	}
	screen = prototypeKey(t, proto, screen, "c", "")
	if got := mustLoad(t, proto.Config(), headerRef).Field("value").Value; got != "modal" {
		t.Fatalf("after c on left list, table.queryHeader = %v, want modal", got)
	}
	screen = prototypeKey(t, proto, screen, "C", "")
	if got := mustLoad(t, proto.Config(), headerRef).Field("value").Value; got != "inline" {
		t.Fatalf("after C on left list, table.queryHeader = %v, want inline", got)
	}

	// Enter focuses the right editor on value, where space, c, C also cycle live.
	screen = prototypeKey(t, proto, screen, "enter", "")
	editor, _ := screen.Top().Page().FocusedRegion()
	if editor.Kind() != values.RegionForm {
		t.Fatalf("enter did not focus right editor: %s", editor.ID())
	}
	screen = prototypeKey(t, proto, screen, "space", "")
	if got := mustLoad(t, proto.Config(), headerRef).Field("value").Value; got != "modal" {
		t.Fatalf("after space in right editor, table.queryHeader = %v, want modal", got)
	}
	screen = prototypeKey(t, proto, screen, "c", "")
	if got := mustLoad(t, proto.Config(), headerRef).Field("value").Value; got != "hidden" {
		t.Fatalf("after c in right editor, table.queryHeader = %v, want hidden", got)
	}
	screen = prototypeKey(t, proto, screen, "C", "")
	if got := mustLoad(t, proto.Config(), headerRef).Field("value").Value; got != "modal" {
		t.Fatalf("after C in right editor, table.queryHeader = %v, want modal", got)
	}
	assertNoErrorToast(t, screen, "context settings cycling")
}

func TestOptionCyclingExplorerShowEditAndTableCell(t *testing.T) {
	t.Parallel()
	store, proto := openPrototypeStore(t)
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 120, Height: 34}}
	step := func(s values.Screen, key string) (values.Screen, []values.Effect) {
		t.Helper()
		next, _, fx, err := proto.Step(s, values.KeyEvent{Key: key}, target)
		if err != nil {
			t.Fatalf("step %q: %v", key, err)
		}
		assertNoErrorToast(t, next, "key "+key)
		return next, fx
	}

	// 1. Explorer > Settings (cell-mode table preview).
	origin := mixedScreen(t, proto, values.RegionList)
	screen, fx := step(origin, "3")
	settle := func(s values.Screen, effects []values.Effect) values.Screen {
		for _, eff := range effects {
			if eff.Kind == values.EffectPreviewSettle {
				var err error
				s, _, _, err = proto.Step(s, eff.AsSettleEvent(), target)
				if err != nil {
					t.Fatal(err)
				}
			}
		}
		return s
	}
	screen = settle(screen, fx)
	for {
		nouns, _ := screen.Top().Page().FocusedRegion()
		sel, ok := nouns.Selected()
		if ok && sel.NamedKind() == "setting" {
			break
		}
		screen, fx = step(screen, "j")
		screen = settle(screen, fx)
	}
	screen, _ = step(screen, "tab")
	if preview, _ := screen.Top().Page().FocusedRegion(); preview.ID() != "explorer/preview" {
		t.Fatalf("focused region = %s, want explorer/preview", preview.ID())
	}
	// Filter to show.layout in Explorer > Settings.
	screen = prototypeKey(t, proto, screen, "/", "/")
	screen = prototypeKey(t, proto, screen, "paste", "show.layout")
	screen, _ = step(screen, "enter")
	layoutRef := values.Ref{Kind: "setting", ID: "show.layout"}
	// Column 0 is "key" (non-choice): space/c/C fall through to setting -> record.cycle.
	stepSettle := func(s values.Screen, key string) values.Screen {
		t.Helper()
		next, effects := step(s, key)
		return settle(next, effects)
	}
	screen = stepSettle(screen, "space")
	if got := mustLoad(t, proto.Config(), layoutRef).Field("value").Value; got != "grid" {
		t.Fatalf("Explorer Settings key-col space -> %v, want grid", got)
	}
	screen = stepSettle(screen, "C")
	if got := mustLoad(t, proto.Config(), layoutRef).Field("value").Value; got != "dossier" {
		t.Fatalf("Explorer Settings key-col C -> %v, want dossier", got)
	}
	// Move right to column 1 ("value"): c cycles via table.cycleCell, C cycles back via setting, space opens picker.
	screen = stepSettle(screen, "l")
	screen = stepSettle(screen, "c")
	if screen.Top().Z() != 0 {
		t.Fatal("c on value cell opened a modal instead of cycling in place")
	}
	if got := mustLoad(t, proto.Config(), layoutRef).Field("value").Value; got != "grid" {
		t.Fatalf("Explorer Settings value-col c -> %v, want grid", got)
	}
	screen = stepSettle(screen, "C")
	if got := mustLoad(t, proto.Config(), layoutRef).Field("value").Value; got != "dossier" {
		t.Fatalf("Explorer Settings value-col C -> %v, want dossier", got)
	}
	screen = stepSettle(screen, "space")
	assertRouteLayer(t, screen, "modal.picker", 1)
	screen = stepSettle(screen, "esc")

	// 2. Show view on a setting record.
	showPage, err := proto.UI().Open(values.Route{View: "show", Ref: &layoutRef})
	if err != nil {
		t.Fatal(err)
	}
	showScreen := proto.UI().Mount(showPage)
	showScreen = detailsField(t, proto, showScreen, "value")
	showScreen, _ = step(showScreen, "space")
	if got := mustLoad(t, proto.Config(), layoutRef).Field("value").Value; got != "grid" {
		t.Fatalf("Show space -> %v, want grid", got)
	}
	showScreen, _ = step(showScreen, "c")
	if got := mustLoad(t, proto.Config(), layoutRef).Field("value").Value; got != "strip" {
		t.Fatalf("Show c -> %v, want strip", got)
	}
	showScreen, _ = step(showScreen, "C")
	if got := mustLoad(t, proto.Config(), layoutRef).Field("value").Value; got != "grid" {
		t.Fatalf("Show C -> %v, want grid", got)
	}
	showScreen = detailsField(t, proto, showScreen, "description")
	showScreen, _ = step(showScreen, "c")
	showScreen, _ = step(showScreen, "C")
	if r, _ := showScreen.Top().Page().FocusedRegion(); func() bool { _, ok := r.Input(); return ok }() {
		t.Fatal("c/C on Show freeform description opened text input")
	}
	showScreen, _ = step(showScreen, "space")
	if r, _ := showScreen.Top().Page().FocusedRegion(); func() bool { _, ok := r.Input(); return !ok }() {
		t.Fatal("space on Show freeform description did not fall back to text input")
	}

	// 3. Edit view on a setting record.
	editPage, err := proto.UI().Open(values.Route{View: "edit", Ref: &layoutRef})
	if err != nil {
		t.Fatal(err)
	}
	editScreen := proto.UI().Mount(editPage)
	for {
		r, _ := editScreen.Top().Page().FocusedRegion()
		sel, _ := r.Selected()
		if sel.Fields()[r.FormField()].Name == "value" {
			break
		}
		editScreen, _ = step(editScreen, "j")
	}
	editScreen, _ = step(editScreen, "space")
	if got := mustLoad(t, proto.Config(), layoutRef).Field("value").Value; got != "strip" {
		t.Fatalf("Edit space -> %v, want strip", got)
	}
	editScreen, _ = step(editScreen, "c")
	if got := mustLoad(t, proto.Config(), layoutRef).Field("value").Value; got != "details" {
		t.Fatalf("Edit c -> %v, want details", got)
	}
	editScreen, _ = step(editScreen, "C")
	if got := mustLoad(t, proto.Config(), layoutRef).Field("value").Value; got != "strip" {
		t.Fatalf("Edit C -> %v, want strip", got)
	}
	editScreen, _ = step(editScreen, "enter")
	assertRouteLayer(t, editScreen, "modal.picker", 1)

	// 4. Generic domain table in cell mode: c cycles enum and bool cells in place.
	store.Registry().Register(data.Schema{
		Kind: "cycle-sample", Title: "Cycle sample", Plural: "Cycle samples", SummaryField: "title",
		DefaultColumns: []string{"title", "status", "enabled"},
		Fields: []data.FieldSpec{
			{Name: "title", Type: "string"},
			{Name: "status", Type: "enum", Enum: []string{"pending", "running", "completed"}},
			{Name: "enabled", Type: "bool"},
		},
	})
	sample, err := proto.Records().Create("cycle-sample", values.Map{
		"title": "Job", "status": "pending", "enabled": false,
	})
	if err != nil {
		t.Fatal(err)
	}
	tablePage, err := proto.UI().Open(values.Route{View: "index", SetSpec: &values.QuerySpec{Kind: "cycle-sample"}})
	if err != nil {
		t.Fatal(err)
	}
	tableScreen := proto.UI().Mount(tablePage)
	tableScreen, _ = step(tableScreen, "l") // focus "status" cell
	tableScreen, _ = step(tableScreen, "c")
	if tableScreen.Top().Z() != 0 {
		t.Fatal("c on table enum cell opened a modal")
	}
	if loaded, err := proto.Records().Load(sample.Ref()); err != nil || loaded.Field("status").DisplayText() != "running" {
		t.Fatalf("after c on status cell = %q (%v), want running", loaded.Field("status").DisplayText(), err)
	}
	tableScreen, _ = step(tableScreen, "c")
	if loaded, err := proto.Records().Load(sample.Ref()); err != nil || loaded.Field("status").DisplayText() != "completed" {
		t.Fatalf("after second c on status cell = %q (%v), want completed", loaded.Field("status").DisplayText(), err)
	}
	tableScreen, _ = step(tableScreen, "c")
	if loaded, err := proto.Records().Load(sample.Ref()); err != nil || loaded.Field("status").DisplayText() != "pending" {
		t.Fatalf("after third c on status cell = %q (%v), want pending", loaded.Field("status").DisplayText(), err)
	}
	tableScreen, _ = step(tableScreen, "l") // focus "enabled" bool cell
	tableScreen, _ = step(tableScreen, "c")
	if loaded, err := proto.Records().Load(sample.Ref()); err != nil || loaded.Field("enabled").Value != true {
		t.Fatalf("after c on bool cell = %v (%v), want true", loaded.Field("enabled").Value, err)
	}
}

func TestBracketsStrictlyReservedForPageTabs(t *testing.T) {
	t.Parallel()
	h := newConfigEditorHarness(t)

	// Static check: no binding rule outside terminal-leader binds [ or ] to anything other than screen.prevTab/nextTab.
	set, err := h.proto.Config().Query(values.QuerySpec{Kind: "binding"})
	if err != nil {
		t.Fatal(err)
	}
	for _, rec := range set.Items() {
		keys := values.Args(rec.Raw()).Strings("keys")
		if len(keys) != 1 || (keys[0] != "[" && keys[0] != "]") {
			continue
		}
		mode := rec.Field("mode").DisplayText()
		verb := rec.Field("verb").DisplayText()
		if mode == "terminal-leader" {
			continue
		}
		if (keys[0] == "[" && verb != "screen.prevTab") || (keys[0] == "]" && verb != "screen.nextTab") {
			t.Fatalf("bracket key %v bound to %q (noun=%s mode=%s), must be strictly screen.prevTab/nextTab",
				keys, verb, rec.Field("nounKind").DisplayText(), mode)
		}
	}

	// Live check: with index and configs tabs open, [ and ] switch tabs from configs/editor without cycling value.
	ref := values.Ref{Kind: "setting", ID: "show.layout"}
	h.selectRecord(ref)
	focusFormField(t, h, "value")
	before := mustLoad(t, h.proto.Config(), ref).Field("value").Value

	h.key("[")
	if got := h.screen.ActiveRoute().View; got != "index" {
		t.Fatalf("[ from configs/editor switched to %q, want index", got)
	}
	h.key("]")
	if got := h.screen.ActiveRoute().View; got != "configs" {
		t.Fatalf("] from index switched to %q, want configs", got)
	}
	if after := mustLoad(t, h.proto.Config(), ref).Field("value").Value; after != before {
		t.Fatalf("[ / ] mutated show.layout from %v to %v", before, after)
	}
}
