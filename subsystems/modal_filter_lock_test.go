package subsystems_test

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

func modalLockTasksFixture(t *testing.T) (*subsystems.Prototype, values.Screen, values.Record, values.Record) {
	t.Helper()
	_, proto := openPrototypeStore(t)
	mustSet(t, mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "tasks.defaultView"}), "value", "table")
	alpha := mustCreate(t, proto.Records(), "task", values.Map{
		"title": "Alpha Target", "workStatus": "open", "priority": "P1",
	})
	beta := mustCreate(t, proto.Records(), "task", values.Map{
		"title": "Beta Backup", "workStatus": "active", "priority": "P2",
	})
	page, err := proto.UI().Open(values.Route{View: "index", SetSpec: &values.QuerySpec{Kind: "task", SortBy: "title"}})
	if err != nil {
		t.Fatal(err)
	}
	return proto, proto.UI().Mount(page), alpha, beta
}

func assertFilterLockedInModal(t *testing.T, screen values.Screen, wantView, wantQuery string, beforeTotal int) values.Region {
	t.Helper()
	if screen.Top().Z() != 1 || screen.ActiveRoute().View != wantView {
		t.Fatalf("modal did not stay open at Z=1: got view=%q Z=%d", screen.ActiveRoute().View, screen.Top().Z())
	}
	region := collectionRegion(t, screen)
	if _, hasInput := region.Input(); hasInput {
		t.Fatalf("%s left inline filter input open instead of entering browse mode", wantView)
	}
	if got := region.Nav().Filter().Query; got != wantQuery {
		t.Fatalf("%s filter query = %q, want %q", wantView, got, wantQuery)
	}
	if region.Nav().VisibleItems().Len() == 0 || region.Nav().VisibleItems().Len() >= beforeTotal {
		t.Fatalf("%s did not preserve narrowed rows: visible=%d before=%d",
			wantView, region.Nav().VisibleItems().Len(), beforeTotal)
	}
	return region
}

func openEditField(t *testing.T, proto *subsystems.Prototype, rec values.Record, fieldName string) values.Screen {
	t.Helper()
	ref := rec.Ref()
	editPage, err := proto.UI().Open(values.Route{View: "edit", Ref: &ref})
	if err != nil {
		t.Fatal(err)
	}
	screen := proto.UI().Mount(editPage)
	fields := rec.Fields()
	idx := slices.IndexFunc(fields, func(f values.Field) bool { return f.Name == fieldName })
	if idx < 0 {
		t.Fatalf("missing field %q on %s", fieldName, rec.Ref())
	}
	for range idx {
		screen = listKeys(t, proto, screen, "j")
	}
	return listKeys(t, proto, screen, "enter")
}

func TestQueryModalTransientBadgeFilter(t *testing.T) {
	t.Parallel()
	proto, origin, _, _ := modalLockTasksFixture(t)
	open := listKeys(t, proto, origin, "g", "f")
	all := queryDraftAt(t, open).Badges()

	// The slash bar opens before any terms are typed, even from configuration.
	config := listKeys(t, proto, open, "tab")
	for _, from := range []values.Screen{open, config} {
		filtering := listKeys(t, proto, from, "/")
		assertQueryInputBar(t, proto, filtering, "/ ")
		if region := collectionRegion(t, filtering); region.LocalMode() != "query-input" {
			t.Fatalf("/ from %s reached %s", collectionRegion(t, from).LocalMode(), region.LocalMode())
		}
		// A mode key is ordinary input text while the slash bar has focus.
		filtering = listKeys(t, proto, filtering, "s")
		if d := queryDraftAt(t, filtering); d.Mode() != values.QueryFilter || d.Terms() != "s" || len(d.Badges()) >= len(all) {
			t.Fatalf("filter did not narrow live: mode=%s terms=%q badges=%+v", d.Mode(), d.Terms(), d.Badges())
		}
		cleared := listKeys(t, proto, filtering, "esc")
		if d := queryDraftAt(t, cleared); d.Zone() != values.QueryBadges || d.Filtering() || len(d.Badges()) != len(all) {
			t.Fatalf("Escape from input failed to clear filter: zone=%v terms=%q badges=%+v", d.Zone(), d.Terms(), d.Badges())
		}
		assertQueryInputBar(t, proto, cleared, "")
		assertRouteLayer(t, listKeys(t, proto, cleared, "esc"), origin.ActiveRoute().Key(), 0)
	}

	locked := listKeys(t, proto, typeQueryBadgeFilter(t, proto, open, "title"), "enter")
	if d := queryDraftAt(t, locked); d.Zone() != values.QueryBadges || d.Terms() != "title" ||
		len(d.Badges()) != 1 || d.Badges()[0].Value != "title" {
		t.Fatalf("Enter did not lock badge filter: zone=%v terms=%q badges=%+v", d.Zone(), d.Terms(), d.Badges())
	}
	assertQueryInputBar(t, proto, locked, "/ ")
	for _, filtered := range []values.Screen{locked, listKeys(t, proto, locked, "tab")} {
		cleared := listKeys(t, proto, filtered, "esc")
		if d := queryDraftAt(t, cleared); d.Zone() != queryDraftAt(t, filtered).Zone() || d.Filtering() || len(d.Badges()) != len(all) {
			t.Fatalf("Escape did not clear the locked badge filter: zone=%v terms=%q badges=%+v", d.Zone(), d.Terms(), d.Badges())
		}
		assertQueryInputBar(t, proto, cleared, "")
		closed := listKeys(t, proto, cleared, "esc")
		assertRouteLayer(t, closed, origin.ActiveRoute().Key(), 0)
		if !hasOnlyArchiveDefault(collectionRegion(t, closed).Nav(), "active") {
			t.Fatal("Escape committed unapplied query changes")
		}
	}
	applied := listKeys(t, proto, locked, "space", "enter")
	assertRouteLayer(t, applied, origin.ActiveRoute().Key(), 0)
	if rules := collectionRegion(t, applied).Nav().Filter().Rules(); len(rules) != 2 || rules[1].Field != "title" {
		t.Fatalf("could not toggle and apply a matching badge: %+v", rules)
	}

	withoutMatches := listKeys(t, proto, typeQueryBadgeFilter(t, proto, open, "zzzznonexistent"), "enter")
	if d := queryDraftAt(t, withoutMatches); d.Zone() != values.QueryBadges || len(d.Badges()) != 0 || !d.Filtering() {
		t.Fatalf("Enter with zero matches: zone=%v terms=%q badges=%+v", d.Zone(), d.Terms(), d.Badges())
	}
	cleared := listKeys(t, proto, withoutMatches, "esc")
	assertQueryInputBar(t, proto, cleared, "")
	assertRouteLayer(t, listKeys(t, proto, cleared, "esc"), origin.ActiveRoute().Key(), 0)
}

func TestModalFilterLockQueryModalPattern(t *testing.T) {
	t.Parallel()
	proto, origin, _, _ := modalLockTasksFixture(t)

	for _, lockKey := range []string{"enter", "esc"} {
		t.Run("query-pattern/"+lockKey, func(t *testing.T) {
			screen := listKeys(t, proto, origin, "g", "f")
			screen = selectQueryBadge(t, proto, screen, "f", "title")
			screen = listKeys(t, proto, screen, "space", "ctrl+n", "esc", "i")
			screen = prototypeKey(t, proto, screen, "paste", "Alpha")
			if region := collectionRegion(t, screen); region.LocalMode() != "query-pattern" {
				t.Fatalf("expected query-pattern, got %q", region.LocalMode())
			}

			// Phase 1: Enter or Esc exits pattern editing into query-config at Z=1, keeping the pattern.
			locked := listKeys(t, proto, screen, lockKey)
			if locked.Top().Z() != 1 || locked.ActiveRoute().View != "query_modal" {
				t.Fatalf("%s from query-pattern closed modal: Z=%d view=%q", lockKey, locked.Top().Z(), locked.ActiveRoute().View)
			}
			draft := queryDraftAt(t, locked)
			if region := collectionRegion(t, locked); region.LocalMode() != "query-config" || draft.EditingPattern() || draft.PatternText() != "Alpha" {
				t.Fatalf("%s from query-pattern got mode=%q editing=%v text=%q",
					lockKey, region.LocalMode(), draft.EditingPattern(), draft.PatternText())
			}

			// Phase 2a: Esc in query-config closes without applying.
			closed := listKeys(t, proto, locked, "esc")
			if closed.Top().Z() != 0 {
				t.Fatalf("Esc in query-config did not close modal: Z=%d", closed.Top().Z())
			}
			assertTitles(t, collectionRegion(t, closed).Nav(), "Alpha Target", "Beta Backup")

			// Phase 2b: Enter in query-config applies and closes.
			applied := listKeys(t, proto, locked, "enter")
			if applied.Top().Z() != 0 {
				t.Fatalf("Enter in query-config did not apply and close: Z=%d", applied.Top().Z())
			}
			assertTitles(t, collectionRegion(t, applied).Nav(), "Alpha Target")
		})
	}
}

func TestModalFilterLockActPicker(t *testing.T) {
	t.Parallel()
	proto, origin, alpha, _ := modalLockTasksFixture(t)
	setSetting(t, proto, "filter.unifiedMode", false)

	for _, lockKey := range []string{"enter", "esc"} {
		t.Run(lockKey, func(t *testing.T) {
			picker := listKeys(t, proto, origin, ";")
			before := collectionRegion(t, picker).Nav().VisibleItems().Len()
			screen := listKeys(t, proto, picker, "/")
			screen = prototypeKey(t, proto, screen, "paste", "record.star")

			// Phase 1: Enter or Esc locks filter at Z=1 without invoking the action.
			locked := listKeys(t, proto, screen, lockKey)
			assertFilterLockedInModal(t, locked, "act_picker", "record.star", before)
			if saved, err := proto.Records().Reader().Load(alpha.Ref()); err != nil || saved.Field("starStatus").DisplayText() == "starred" {
				t.Fatalf("%s in filter invoked action prematurely: err=%v star=%q", lockKey, err, saved.Field("starStatus").DisplayText())
			}

			// Phase 2a: Esc in browse closes without invoking.
			closed := listKeys(t, proto, locked, "esc")
			if closed.Top().Z() != 0 {
				t.Fatalf("Esc in act_picker browse did not close: Z=%d", closed.Top().Z())
			}

			// Phase 2b: Enter in browse invokes the filtered action and closes.
			ran := listKeys(t, proto, locked, "enter")
			if ran.Top().Z() != 0 {
				t.Fatalf("Enter in act_picker browse did not close: Z=%d", ran.Top().Z())
			}
			if saved, err := proto.Records().Reader().Load(alpha.Ref()); err != nil || saved.Field("starStatus").DisplayText() != "starred" {
				t.Fatalf("Enter in act_picker browse did not star task: err=%v star=%q", err, saved.Field("starStatus").DisplayText())
			}
			// Reset star for the next subtest.
			mustSet(t, alpha, "starStatus", "unstarred")
		})
	}
}

func TestModalFilterLockPalette(t *testing.T) {
	t.Parallel()
	proto, origin, _, _ := modalLockTasksFixture(t)
	setSetting(t, proto, "filter.unifiedMode", false)

	for _, lockKey := range []string{"enter", "esc"} {
		t.Run(lockKey, func(t *testing.T) {
			picker := listKeys(t, proto, origin, ":")
			before := collectionRegion(t, picker).Nav().VisibleItems().Len()
			screen := listKeys(t, proto, picker, "/")
			screen = prototypeKey(t, proto, screen, "paste", "app.openPortal")

			// Phase 1: Enter or Esc locks filter at Z=1 without running command.
			locked := listKeys(t, proto, screen, lockKey)
			assertFilterLockedInModal(t, locked, "palette", "app.openPortal", before)

			// Phase 2a: Esc closes back to origin.
			closed := listKeys(t, proto, locked, "esc")
			assertRouteLayer(t, closed, origin.ActiveRoute().Key(), 0)

			// Phase 2b: Enter runs app.openPortal and closes to Z=0.
			opened := listKeys(t, proto, locked, "enter")
			assertRouteLayer(t, opened, "portal", 0)
		})
	}
}

func TestModalFilterLockModalPicker(t *testing.T) {
	t.Parallel()
	proto, _, alpha, _ := modalLockTasksFixture(t)
	setSetting(t, proto, "filter.unifiedMode", false)

	for _, lockKey := range []string{"enter", "esc"} {
		t.Run(lockKey, func(t *testing.T) {
			mustSet(t, alpha, "workStatus", "open")
			reloaded := loadPrototypeRecord(t, proto, alpha.Ref())
			picker := openEditField(t, proto, reloaded, "workStatus")
			assertViewLayer(t, picker, "modal.picker", 1)
			before := collectionRegion(t, picker).Nav().VisibleItems().Len()

			screen := listKeys(t, proto, picker, "/")
			screen = prototypeKey(t, proto, screen, "paste", "done")

			// Phase 1: Enter or Esc locks filter at Z=1 without saving.
			locked := listKeys(t, proto, screen, lockKey)
			assertFilterLockedInModal(t, locked, "modal.picker", "done", before)
			if got := loadPrototypeRecord(t, proto, alpha.Ref()).Field("workStatus").DisplayText(); got != "open" {
				t.Fatalf("%s in filter saved %q prematurely", lockKey, got)
			}

			// Phase 2a: Esc closes without saving.
			closed := listKeys(t, proto, locked, "esc")
			if closed.Top().Z() != 0 {
				t.Fatalf("Esc in modal.picker browse did not close: Z=%d", closed.Top().Z())
			}
			if got := loadPrototypeRecord(t, proto, alpha.Ref()).Field("workStatus").DisplayText(); got != "open" {
				t.Fatalf("Esc in modal.picker saved %q", got)
			}

			// Phase 2b: Enter accepts filtered option and closes.
			accepted := listKeys(t, proto, locked, "enter")
			if accepted.Top().Z() != 0 {
				t.Fatalf("Enter in modal.picker browse did not close: Z=%d", accepted.Top().Z())
			}
			if got := loadPrototypeRecord(t, proto, alpha.Ref()).Field("workStatus").DisplayText(); got != "done" {
				t.Fatalf("Enter in modal.picker saved %q, want done", got)
			}
		})
	}
}

func TestModalFilterLockMultiPicker(t *testing.T) {
	t.Parallel()
	proto, _, _, _ := modalLockTasksFixture(t)
	setSetting(t, proto, "list.typeBuffer.mode", "instant-filter")
	bindingSet, err := proto.Config().Query(values.QuerySpec{Kind: "binding"})
	if err != nil || bindingSet.Empty() {
		t.Fatalf("query bindings: %v (len=%d)", err, bindingSet.Len())
	}
	bindingRec, _ := bindingSet.First()
	origModes := bindingRec.Field("exceptModes").DisplayText()

	for _, lockKey := range []string{"enter", "esc"} {
		t.Run(lockKey, func(t *testing.T) {
			mustSet(t, bindingRec, "exceptModes", []any{})
			reloaded := mustLoad(t, proto.Config(), bindingRec.Ref())
			picker := openEditField(t, proto, reloaded, "exceptModes")
			assertViewLayer(t, picker, "multi_picker", 1)
			if got := collectionRegion(t, picker).LocalMode(); got != "multi-select" {
				t.Fatalf("multi_picker opened in mode %q, want multi-select", got)
			}
			screen := prototypeKey(t, proto, picker, "paste", "terminal")

			// Enter confirms immediately; Esc keeps the filter and switches to browse.
			if lockKey == "enter" {
				committed := listKeys(t, proto, screen, "space", "enter")
				if committed.Top().Z() != 0 {
					t.Fatal("Enter did not confirm the filtered selection")
				}
				if got := mustLoad(t, proto.Config(), bindingRec.Ref()).Field("exceptModes").DisplayText(); !strings.Contains(got, "terminal") {
					t.Fatalf("Enter did not save terminal: %q", got)
				}
				return
			}
			locked := listKeys(t, proto, screen, lockKey)
			if locked.Top().Z() != 1 || locked.ActiveRoute().View != "multi_picker" {
				t.Fatalf("%s in multi-select closed modal: Z=%d view=%q", lockKey, locked.Top().Z(), locked.ActiveRoute().View)
			}
			region := collectionRegion(t, locked)
			if region.LocalMode() != "multi-select-browse" || region.Nav().Filter().Query != "terminal" {
				t.Fatalf("%s in multi-select got mode=%q query=%q", lockKey, region.LocalMode(), region.Nav().Filter().Query)
			}

			// Phase 2a: Esc in browse mode closes without committing.
			closed := listKeys(t, proto, locked, "esc")
			if closed.Top().Z() != 0 {
				t.Fatalf("Esc in multi-select-browse did not close: Z=%d", closed.Top().Z())
			}
			if got := mustLoad(t, proto.Config(), bindingRec.Ref()).Field("exceptModes").DisplayText(); got != "" {
				t.Fatalf("Esc in multi-select-browse committed exceptModes: %q", got)
			}

			// Phase 2b: Space toggles and Enter commits and closes.
			committed := listKeys(t, proto, locked, "space", "enter")
			if committed.Top().Z() != 0 {
				t.Fatalf("Enter in multi-select-browse did not commit and close: Z=%d", committed.Top().Z())
			}
			if got := mustLoad(t, proto.Config(), bindingRec.Ref()).Field("exceptModes").DisplayText(); !strings.Contains(got, "terminal") {
				t.Fatalf("Enter in multi-select-browse did not save terminal: %q (orig=%q)", got, origModes)
			}
		})
	}
}

func TestModalFilterLockRefPicker(t *testing.T) {
	t.Parallel()
	proto, _, alpha, beta := modalLockTasksFixture(t)
	setSetting(t, proto, "filter.unifiedMode", false)

	for _, lockKey := range []string{"enter", "esc"} {
		t.Run(lockKey, func(t *testing.T) {
			mustSet(t, alpha, "parent", nil)
			reloaded := loadPrototypeRecord(t, proto, alpha.Ref())
			picker := openEditField(t, proto, reloaded, "parent")
			assertRouteLayer(t, picker, "ref_picker:task", 1)
			before := collectionRegion(t, picker).Nav().VisibleItems().Len()

			screen := listKeys(t, proto, picker, "/")
			screen = prototypeKey(t, proto, screen, "paste", "Beta Backup")

			// Phase 1: Enter or Esc locks filter at Z=1 without selecting.
			locked := listKeys(t, proto, screen, lockKey)
			assertFilterLockedInModal(t, locked, "ref_picker", "Beta Backup", before)
			if ref, _ := loadPrototypeRecord(t, proto, alpha.Ref()).Field("parent").AsRef(); !ref.IsZero() {
				t.Fatalf("%s in ref_picker filter saved parent %s prematurely", lockKey, ref)
			}

			// Phase 2a: Esc closes without saving.
			closed := listKeys(t, proto, locked, "esc")
			if closed.Top().Z() != 0 {
				t.Fatalf("Esc in ref_picker browse did not close: Z=%d", closed.Top().Z())
			}

			// Phase 2b: Enter selects filtered record and closes.
			accepted := listKeys(t, proto, locked, "enter")
			if accepted.Top().Z() != 0 {
				t.Fatalf("Enter in ref_picker browse did not close: Z=%d", accepted.Top().Z())
			}
			if ref, _ := loadPrototypeRecord(t, proto, alpha.Ref()).Field("parent").AsRef(); ref != beta.Ref() {
				t.Fatalf("Enter in ref_picker browse saved parent %s, want %s", ref, beta.Ref())
			}
		})
	}
}

func TestModalFilterLockPagePicker(t *testing.T) {
	t.Parallel()
	proto, origin, _, _ := modalLockTasksFixture(t)
	setSetting(t, proto, "filter.unifiedMode", false)

	for _, lockKey := range []string{"enter", "esc"} {
		t.Run(lockKey, func(t *testing.T) {
			picker := listKeys(t, proto, origin, "g", "p")
			before := collectionRegion(t, picker).Nav().VisibleItems().Len()
			screen := listKeys(t, proto, picker, "/")
			screen = prototypeKey(t, proto, screen, "paste", "page:portal")

			// Phase 1: Enter or Esc locks filter at Z=1 without opening page.
			locked := listKeys(t, proto, screen, lockKey)
			assertFilterLockedInModal(t, locked, "page_picker", "page:portal", before)

			// Phase 2a: Esc closes back to origin.
			closed := listKeys(t, proto, locked, "esc")
			assertRouteLayer(t, closed, origin.ActiveRoute().Key(), 0)

			// Phase 2b: Enter opens portal and closes.
			opened := listKeys(t, proto, locked, "enter")
			assertRouteLayer(t, opened, "portal", 0)
		})
	}
}

func TestModalFilterLockThemePicker(t *testing.T) {
	t.Parallel()
	proto, origin, _, _ := modalLockTasksFixture(t)
	setSetting(t, proto, "filter.unifiedMode", false)

	for _, lockKey := range []string{"enter", "esc"} {
		t.Run(lockKey, func(t *testing.T) {
			picker := commandCollection(t, proto, origin, "route.push", values.Args{"view": "theme_picker"})
			assertRouteLayer(t, picker, "theme_picker", 1)
			items := collectionRegion(t, picker).Nav().Items().Items()
			if len(items) < 2 {
				t.Fatalf("expected at least 2 themes, got %d", len(items))
			}
			targetTheme := items[1].Field("name").DisplayText()
			initialTheme := mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "theme"}).Field("value").DisplayText()
			if targetTheme == initialTheme {
				targetTheme = items[0].Field("name").DisplayText()
			}

			screen := listKeys(t, proto, picker, "/")
			screen = prototypeKey(t, proto, screen, "paste", targetTheme)

			// Phase 1: Enter or Esc locks filter at Z=1 without applying theme.
			locked := listKeys(t, proto, screen, lockKey)
			assertFilterLockedInModal(t, locked, "theme_picker", targetTheme, len(items))
			if got := mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "theme"}).Field("value").DisplayText(); got != initialTheme {
				t.Fatalf("%s in theme_picker filter applied %q prematurely", lockKey, got)
			}

			// Phase 2a: Esc in browse closes overlay back to origin.
			closed := listKeys(t, proto, locked, "esc")
			assertRouteLayer(t, closed, origin.ActiveRoute().Key(), 0)

			// Phase 2b: Enter in browse applies the filtered theme.
			applied := listKeys(t, proto, locked, "enter")
			if got := mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "theme"}).Field("value").DisplayText(); got != targetTheme {
				t.Fatalf("Enter in theme_picker browse did not apply %q (got %q)", targetTheme, got)
			}
			// Restore initial theme and close overlay with Esc.
			if applied.Top().Z() == 1 {
				applied = listKeys(t, proto, applied, "esc")
			}
			assertRouteLayer(t, applied, origin.ActiveRoute().Key(), 0)
			mustSet(t, mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "theme"}), "value", initialTheme)
		})
	}
}

func TestModalFilterLockNormalModeAndOtherOverlays(t *testing.T) {
	t.Parallel()
	proto, origin, _, _ := modalLockTasksFixture(t)
	setSetting(t, proto, "filter.unifiedMode", false)

	// Text normal mode (via ctrl+g) inside an overlay filter also locks on Esc/Enter at Z=1.
	for _, lockKey := range []string{"enter", "esc"} {
		picker := listKeys(t, proto, origin, ":")
		before := collectionRegion(t, picker).Nav().VisibleItems().Len()
		screen := listKeys(t, proto, picker, "/")
		screen = prototypeKey(t, proto, screen, "paste", "app.openPortal")
		screen = listKeys(t, proto, screen, "ctrl+g")
		in, ok := collectionRegion(t, screen).Input()
		if !ok || in.Mode() != "normal" {
			t.Fatalf("ctrl+g did not enter text normal mode: ok=%v mode=%q", ok, in.Mode())
		}
		locked := listKeys(t, proto, screen, lockKey)
		assertFilterLockedInModal(t, locked, "palette", "app.openPortal", before)
		closed := listKeys(t, proto, locked, "esc")
		assertRouteLayer(t, closed, origin.ActiveRoute().Key(), 0)
	}

	// confirm_quit filter lock: neither Enter nor Esc in filter emits quit or closes modal.
	for _, lockKey := range []string{"enter", "esc"} {
		picker := listKeys(t, proto, origin, "ctrl+q")
		before := collectionRegion(t, picker).Nav().VisibleItems().Len()
		screen := listKeys(t, proto, picker, "/")
		screen = prototypeKey(t, proto, screen, "paste", "Exit")
		locked, effects := collectionEvent(t, proto, screen, values.KeyEvent{Key: lockKey})
		if hasQuit(effects) {
			t.Fatalf("%s in confirm_quit filter emitted quit", lockKey)
		}
		assertFilterLockedInModal(t, locked, "confirm_quit", "Exit", before)
		closed, effects := collectionEvent(t, proto, locked, values.KeyEvent{Key: "esc"})
		if closed.Top().Z() != 0 || hasQuit(effects) {
			t.Fatalf("Esc in confirm_quit browse: Z=%d effects=%v", closed.Top().Z(), effects)
		}
		_, effects = collectionEvent(t, proto, locked, values.KeyEvent{Key: "enter"})
		if !hasQuit(effects) {
			t.Fatalf("Enter in confirm_quit browse did not emit quit: %v", effects)
		}
	}

	// Nested noun and record levels share one filter lock.
	for _, lockKey := range []string{"enter", "esc"} {
		nouns := listKeys(t, proto, origin, "C")
		picker := listKeys(t, proto, nouns, "enter")
		before := collectionRegion(t, picker).Nav().VisibleItems().Len()
		screen := listKeys(t, proto, picker, "/")
		screen = prototypeKey(t, proto, screen, "paste", "Beta Backup")
		locked := listKeys(t, proto, screen, lockKey)
		assertFilterLockedInModal(t, locked, "noun_picker", "Beta Backup", before)
		closed := listKeys(t, proto, locked, "esc", "esc")
		assertRouteLayer(t, closed, origin.ActiveRoute().Key(), 0)
		compared := listKeys(t, proto, locked, "enter")
		assertViewLayer(t, compared, "crossref", 1)
	}

	// details_modal context list filter lock.
	for _, lockKey := range []string{"enter", "esc"} {
		picker := listKeys(t, proto, origin, "g", "i")
		before := collectionRegion(t, picker).Nav().VisibleItems().Len()
		screen := listKeys(t, proto, picker, "/")
		screen = prototypeKey(t, proto, screen, "paste", "Alpha")
		locked := listKeys(t, proto, screen, lockKey)
		assertFilterLockedInModal(t, locked, "details_modal", "Alpha", before)
		closed := listKeys(t, proto, locked, "esc")
		assertRouteLayer(t, closed, origin.ActiveRoute().Key(), 0)
	}
}

func TestNoHardcodedNumberedPageShortcuts(t *testing.T) {
	t.Parallel()
	proto, origin, _, _ := modalLockTasksFixture(t)

	for _, digit := range []string{"1", "2", "3", "4", "5", "6", "7", "8", "9"} {
		next := listKeys(t, proto, origin, digit)
		if next.ActiveRoute().Key() != origin.ActiveRoute().Key() || next.Top().Z() != 0 {
			t.Fatalf("digit %q navigated from %s to %s (Z=%d)", digit, origin.ActiveRoute().Key(), next.ActiveRoute().Key(), next.Top().Z())
		}
	}

	// Underlying app.open* verbs and terminal-leader 1-9 bindings remain intact.
	cat := proto.Catalog().Open()
	for _, verb := range []string{"app.openTasks", "app.openPortal", "app.openExplorer", "app.openSkillRunner", "app.openRich"} {
		if _, ok := cat.Verb(verb); !ok {
			t.Errorf("verb %q missing from catalog", verb)
		}
	}
	leaderBindings := cat.Noun("terminal").Bindings("terminal-leader")
	for _, digit := range []string{"1", "2", "3", "4", "5", "6", "7", "8", "9"} {
		if !slices.ContainsFunc(leaderBindings, func(r values.BindingRule) bool {
			return slices.Equal(r.Keys, []string{digit}) && r.Verb == "terminal.selectTab"
		}) {
			t.Errorf("terminal-leader %q -> terminal.selectTab binding missing", digit)
		}
	}
}
