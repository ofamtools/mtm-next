package subsystems_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/rendering"
	"ofam.dev/mtm-next/subsystems/values"
)

func propertyFilterFixture(t *testing.T) (*subsystems.Prototype, values.Screen, values.Record) {
	t.Helper()
	_, proto := openPrototypeStore(t)
	root, err := proto.Records().Create("task", values.Map{"title": "Z Root", "workStatus": "open"})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 60; i++ {
		_, err := proto.Records().Create("task", values.Map{"title": fmt.Sprintf("A child %02d", i), "parent": root.Ref(), "workStatus": "active"})
		if err != nil {
			t.Fatal(err)
		}
	}
	daily, err := proto.Records().Create("task", values.Map{"title": "Daily", "workStatus": "active", "harness": "codex-sol", "extraLate": "yes"})
	if err != nil {
		t.Fatal(err)
	}
	saved, err := daily.Set("starStatus", "starred")
	if err != nil {
		t.Fatal(err)
	}
	daily = saved.Record()
	mustSet(t, mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "tasks.defaultView"}), "value", "table")
	page, err := proto.UI().Open(values.Route{View: "index", SetSpec: &values.QuerySpec{Kind: "task", SortBy: "title"}})
	if err != nil {
		t.Fatal(err)
	}
	screen := proto.UI().Mount(page)
	screen = commandCollection(t, proto, screen, "app.openTasks", nil)
	nav := collectionRegion(t, screen).Nav()
	if nav.Items().TotalItems() != 62 || nav.Items().Len() != 50 || slices.ContainsFunc(nav.Items().Items(), func(r values.Record) bool { return r.Ref() == daily.Ref() }) {
		t.Fatalf("fixture must put Daily past page 1: %d/%d", nav.Items().Len(), nav.Items().TotalItems())
	}
	return proto, screen, daily
}

func selectQueryBadge(t *testing.T, proto *subsystems.Prototype, screen values.Screen, mode, field string) values.Screen {
	t.Helper()
	screen = listKeys(t, proto, screen, "ctrl+k", mode)
	screen = typeQueryBadgeFilter(t, proto, screen, field)
	screen = listKeys(t, proto, screen, "enter")
	badges := queryDraftAt(t, screen).Badges()
	index := slices.IndexFunc(badges, func(b values.ChoiceOption) bool { return b.Value == field })
	if index < 0 {
		t.Fatalf("query mode %s missing badge %q among %+v", mode, field, badges)
	}
	for range index {
		screen = listKeys(t, proto, screen, "l")
	}
	return screen
}

func toggleQueryChoiceOption(t *testing.T, proto *subsystems.Prototype, screen values.Screen, field, optionPrefix string) values.Screen {
	t.Helper()
	draft := queryDraftAt(t, screen)
	configs := draft.Configuration()
	row := slices.IndexFunc(configs, func(c values.QueryConfigRow) bool { return c.Field == field })
	if row < 0 {
		t.Fatalf("query config missing rule %q among %+v", field, configs)
	}
	slot := slices.IndexFunc(configs[row].Options, func(o values.QueryOption) bool {
		return strings.EqualFold(o.Label, optionPrefix) || strings.HasPrefix(strings.ToLower(o.Label), strings.ToLower(optionPrefix)+" ")
	})
	if slot < 0 {
		t.Fatalf("query rule %q missing option %q among %+v", field, optionPrefix, configs[row].Options)
	}
	screen = listKeys(t, proto, screen, "ctrl+n")
	for curRow, curSlot := queryDraftAt(t, screen).ConfigIndex(); curRow != row || curSlot != slot; curRow, curSlot = queryDraftAt(t, screen).ConfigIndex() {
		switch {
		case curRow < row:
			screen = listKeys(t, proto, screen, "j")
		case curRow > row:
			screen = listKeys(t, proto, screen, "k")
		case curSlot < slot:
			screen = listKeys(t, proto, screen, "l")
		case curSlot > slot:
			screen = listKeys(t, proto, screen, "h")
		}
	}
	return listKeys(t, proto, screen, "space")
}

func applyTextFieldQuery(t *testing.T, proto *subsystems.Prototype, screen values.Screen, trigger []string, field, op, pattern string) values.Screen {
	t.Helper()
	screen = listKeys(t, proto, screen, trigger...)
	screen = listKeys(t, proto, screen, "ctrl+r")
	screen = selectQueryBadge(t, proto, screen, "f", field)
	screen = listKeys(t, proto, screen, "space", "ctrl+n")
	switch op {
	case "empty":
		screen = listKeys(t, proto, screen, "space")
	case "nonempty":
		screen = listKeys(t, proto, screen, "l", "space")
	case "pattern":
		screen = listKeys(t, proto, screen, "l", "l", "space")
		screen = prototypeKey(t, proto, screen, "paste", pattern)
		screen = listKeys(t, proto, screen, "enter")
	default:
		t.Fatalf("unsupported text op %q", op)
	}
	return listKeys(t, proto, screen, "enter")
}

func TestPropertyFilterIndexAcrossSQLitePages(t *testing.T) {
	t.Parallel()
	proto, screen, daily := propertyFilterFixture(t)
	// Alt+F opens the query editor from the inline filter.
	screen = applyTextFieldQuery(t, proto, screen, []string{"/", "alt+f"}, "parent", "empty", "")
	nav := collectionRegion(t, screen).Nav()
	if nav.Items().TotalItems() != 2 {
		t.Fatalf("top-level matches %d, want 2", nav.Items().TotalItems())
	}
	assertTitles(t, nav, "Z Root", "Daily")
	for _, rec := range nav.VisibleItems().Items() {
		if !rec.Field("parent").IsZero() {
			t.Fatalf("child survived: %s", rec.Title())
		}
	}

	// g f opens the same query editor directly.
	screen = applyTextFieldQuery(t, proto, screen, []string{"g", "f"}, "parent", "nonempty", "")
	if nav = collectionRegion(t, screen).Nav(); nav.Items().TotalItems() != 60 || !nav.HasNextPage() {
		t.Fatal("nonempty predicate lost pages")
	}
	screen = listKeys(t, proto, screen, ">")
	if nav = collectionRegion(t, screen).Nav(); nav.Items().Len() != 10 || nav.Items().TotalItems() != 60 {
		t.Fatal("predicate lost on next page")
	}

	// Canceling an edit in query_modal preserves the active rule and page 2.
	screen = listKeys(t, proto, screen, "g", "f", "ctrl+r", "esc")
	if nav = collectionRegion(t, screen).Nav(); !nav.Filter().Active() || nav.Items().TotalItems() != 60 || nav.Items().PageNumber() != 2 {
		t.Fatalf("cancel lost predicate or page: filter=%+v total=%d page=%d", nav.Filter(), nav.Items().TotalItems(), nav.Items().PageNumber())
	}

	// Conjunction across a default column (workStatus) and a hidden universal property (starStatus).
	screen = listKeys(t, proto, screen, "g", "f", "ctrl+r")
	screen = selectQueryBadge(t, proto, screen, "f", "workStatus")
	screen = listKeys(t, proto, screen, "space")
	screen = toggleQueryChoiceOption(t, proto, screen, "workStatus", "active")
	screen = selectQueryBadge(t, proto, screen, "f", "starStatus")
	screen = listKeys(t, proto, screen, "space")
	screen = toggleQueryChoiceOption(t, proto, screen, "starStatus", "starred")
	screen = listKeys(t, proto, screen, "enter")
	nav = collectionRegion(t, screen).Nav()
	if rec, ok := nav.VisibleItems().First(); !ok || nav.Items().TotalItems() != 1 || rec.Ref() != daily.Ref() {
		t.Fatalf("conjunction mismatch: %v", nav.VisibleItems().Items())
	}

	// Pattern on a reference property matches only related records.
	screen = applyTextFieldQuery(t, proto, screen, []string{"g", "f"}, "parent", "pattern", daily.Ref().String())
	if collectionRegion(t, screen).Nav().Items().TotalItems() != 0 {
		t.Fatal("reference pattern matched unrelated rows")
	}
	screen = listKeys(t, proto, screen, "g", "F")
	if nav = collectionRegion(t, screen).Nav(); !hasOnlyArchiveDefault(nav, "active") || nav.Items().TotalItems() != 62 {
		t.Fatalf("clear failed: filter=%v count=%d", nav.Filter(), nav.Items().TotalItems())
	}
}

func TestPropertyFilterQueryModalFieldsCountsChipsAndClear(t *testing.T) {
	t.Parallel()
	proto, origin, _ := propertyFilterFixture(t)
	screen := listKeys(t, proto, origin, "g", "f")
	if screen.Top().Z() != 1 || screen.ActiveRoute().View != "query_modal" {
		t.Fatalf("g f did not open query_modal overlay: %s", screen.FormatSummary())
	}
	badges := queryDraftAt(t, screen).Badges()
	for _, name := range []string{"id", "recordKind", "createdAt", "updatedAt", "starStatus", "pinStatus", "markStatus", "archiveStatus", "snoozedUntil", "parent", "extraLate"} {
		if !slices.ContainsFunc(badges, func(b values.ChoiceOption) bool { return b.Value == name }) {
			t.Errorf("property omitted from g f: %s", name)
		}
	}
	cancelled := listKeys(t, proto, screen, "esc")
	if cancelled.Top().Z() != 0 || !hasOnlyArchiveDefault(collectionRegion(t, cancelled).Nav(), "active") {
		t.Fatal("cancel changed origin")
	}

	// Choice counts span all SQLite pages (61 active, 1 open).
	screen = selectQueryBadge(t, proto, screen, "f", "workStatus")
	screen = listKeys(t, proto, screen, "space")
	opts := queryDraftAt(t, screen).Configuration()[1].Options
	if !slices.ContainsFunc(opts, func(o values.QueryOption) bool { return strings.EqualFold(o.Label, "active 61") }) ||
		!slices.ContainsFunc(opts, func(o values.QueryOption) bool { return strings.EqualFold(o.Label, "open 1") }) {
		t.Fatalf("workStatus counts must span pages: %+v", opts)
	}
	screen = listKeys(t, proto, screen, "ctrl+r")

	// Apply parent=(empty) and confirm filter chip + inline header render.
	screen = selectQueryBadge(t, proto, screen, "f", "parent")
	screen = listKeys(t, proto, screen, "space", "ctrl+n", "space", "enter")
	nav := collectionRegion(t, screen).Nav()
	if screen.Top().Z() != 0 || nav.Items().TotalItems() != 2 || len(nav.Filter().Rules()) != 2 {
		t.Fatalf("query modal did not apply empty predicate: total=%d rules=%+v", nav.Items().TotalItems(), nav.Filter().Rules())
	}
	target := values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: 140, Height: 40}}
	frame, err := proto.Rendering().Paint(proto.UI().Project(screen), target)
	if err != nil {
		t.Fatal(err)
	}
	plain := rendering.StripEscapes(frame.String())
	if !strings.Contains(plain, "[parent=empty]") || !strings.Contains(plain, "#f: Filter (archiveStatus, parent)") {
		t.Fatalf("missing filter chip or inline header:\n%s", plain)
	}

	// Re-open g f and toggle parent rule off.
	screen = listKeys(t, proto, screen, "g", "f")
	screen = selectQueryBadge(t, proto, screen, "f", "parent")
	screen = listKeys(t, proto, screen, "space", "enter")
	if !hasOnlyArchiveDefault(collectionRegion(t, screen).Nav(), "active") {
		t.Fatal("toggling parent off should leave the archive default")
	}

	// Combine workStatus=active with hidden extra property extraLate=yes.
	screen = listKeys(t, proto, screen, "g", "f")
	screen = selectQueryBadge(t, proto, screen, "f", "workStatus")
	screen = listKeys(t, proto, screen, "space")
	screen = toggleQueryChoiceOption(t, proto, screen, "workStatus", "active")
	screen = selectQueryBadge(t, proto, screen, "f", "extraLate")
	screen = listKeys(t, proto, screen, "space", "ctrl+n", "l", "l", "space")
	screen = prototypeKey(t, proto, screen, "paste", "yes")
	screen = listKeys(t, proto, screen, "enter", "enter")
	if nav = collectionRegion(t, screen).Nav(); nav.Items().TotalItems() != 1 || len(nav.Filter().Rules()) != 3 {
		t.Fatalf("combined rules did not match Daily: total=%d rules=%+v", nav.Items().TotalItems(), nav.Filter().Rules())
	}
	assertTitles(t, nav, "Daily")

	screen = listKeys(t, proto, screen, "g", "F")
	if nav = collectionRegion(t, screen).Nav(); !hasOnlyArchiveDefault(nav, "active") || nav.Items().TotalItems() != 62 {
		t.Fatal("g F did not clear combined query rules")
	}
}

func TestPropertyFilterQueryPreservesBaseAndArchivePredicates(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	for _, row := range []values.Map{{"title": "base active", "workStatus": "active"}, {"title": "base open", "workStatus": "open"}, {"title": "other active", "workStatus": "active"}} {
		if _, err := proto.Records().Create("task", row); err != nil {
			t.Fatal(err)
		}
	}
	base := values.FilterSpec{Query: "base"}
	set, err := proto.Records().Query(values.QuerySpec{Kind: "task", Filter: &base, Page: values.NewPagination(1, 1)})
	if err != nil {
		t.Fatal(err)
	}
	nav := values.NewNav("Tasks", set).WithFilter(values.FilterSpec{Query: "workStatus:active"})
	if nav.Items().TotalItems() != 1 {
		t.Fatalf("base filter lost: %d", nav.Items().TotalItems())
	}
	nav = nav.ClearFilter()
	if nav.Items().TotalItems() != 2 {
		t.Fatal("clear removed base filter")
	}
	archived, err := proto.Records().Create("task", values.Map{"title": "Archived"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := archived.Set("archiveStatus", "archived"); err != nil {
		t.Fatal(err)
	}
	archiveFilter := values.FilterSpec{Query: "archiveStatus:archived"}
	archivedRows, err := proto.Records().Query(values.QuerySpec{Kind: "task", Filter: &archiveFilter, Page: values.NewPagination(1, 1)})
	if err != nil {
		t.Fatal(err)
	}
	if archivedRows.TotalItems() != 1 {
		t.Fatalf("archive predicate was pruned before matching: %d", archivedRows.TotalItems())
	}
}

func TestPropertyFilterQueryModalArchivedAndEmptyVocabulary(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	active, err := proto.Records().Create("task", values.Map{"title": "Active", "workStatus": "active"})
	if err != nil {
		t.Fatal(err)
	}
	archived, err := proto.Records().Create("task", values.Map{"title": "Archived", "archiveOnly": "present"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := archived.Set("archiveStatus", "archived"); err != nil {
		t.Fatal(err)
	}
	page, err := proto.UI().Open(values.Route{View: "index"})
	if err != nil {
		t.Fatal(err)
	}
	screen := proto.UI().Mount(page)

	// Filter to archiveStatus=archived via g f.
	screen = listKeys(t, proto, screen, "g", "f")
	screen = selectQueryBadge(t, proto, screen, "f", "archiveStatus")
	screen = toggleQueryChoiceOption(t, proto, screen, "archiveStatus", "archived")
	screen = listKeys(t, proto, screen, "enter")
	if row, ok := collectionRegion(t, screen).Selected(); !ok || row.Ref() != archived.Ref() {
		t.Fatalf("g f could not select archived record: %v (%t)", row.Ref(), ok)
	}

	// Extra field present only on the archived record is exposed and filterable in g f.
	screen = listKeys(t, proto, screen, "g", "f")
	screen = selectQueryBadge(t, proto, screen, "f", "archiveOnly")
	screen = listKeys(t, proto, screen, "space", "ctrl+n", "l", "l", "space")
	screen = prototypeKey(t, proto, screen, "paste", "present")
	screen = listKeys(t, proto, screen, "enter", "enter")
	if collectionRegion(t, screen).Nav().Items().TotalItems() != 1 {
		t.Fatal("archived-only extra property candidate lost")
	}

	screen = listKeys(t, proto, screen, "g", "F")
	if row, ok := collectionRegion(t, screen).Selected(); !ok || row.Ref() != active.Ref() {
		t.Fatal("clear did not restore normal candidate scope")
	}

	// Empty filtered result still preserves the full schema property vocabulary in g f.
	screen = applyTextFieldQuery(t, proto, screen, []string{"g", "f"}, "title", "pattern", "missing")
	if collectionRegion(t, screen).Nav().Items().TotalItems() != 0 {
		t.Fatal("expected 0 rows for missing title")
	}
	screen = listKeys(t, proto, screen, "g", "f")
	badges := queryDraftAt(t, screen).Badges()
	if !slices.ContainsFunc(badges, func(b values.ChoiceOption) bool { return b.Value == "parent" }) {
		t.Fatalf("empty result lost schema property vocabulary: %+v", badges)
	}
}

func TestPropertyFilterGroupedSQLiteSourcesShareVocabulary(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	if _, err := proto.Records().Create("task", values.Map{"title": "With extra", "extraFacet": "present"}); err != nil {
		t.Fatal(err)
	}
	note, err := proto.Records().Create("note", values.Map{"title": "Without extra"})
	if err != nil {
		t.Fatal(err)
	}
	var groups []values.Group
	for _, kind := range []string{"task", "note"} {
		set, err := proto.Records().Query(values.QuerySpec{Kind: kind, Page: values.NewPagination(1, 1)})
		if err != nil {
			t.Fatal(err)
		}
		groups = append(groups, values.NewGroup(kind, set))
	}
	nav := values.NewGroupedNav("Both", groups...).WithFilter(values.FilterSpec{Query: "extraFacet:"})
	if selected, ok := nav.Selected(); !ok || selected.Ref() != note.Ref() || nav.VisibleItems().Len() != 1 {
		t.Fatal("group-local parser lost empty extra-property match")
	}
	options, err := nav.FilterValues("parent")
	if err != nil {
		t.Fatal(err)
	}
	if options.Len() != 1 {
		t.Fatalf("facet context diverged across groups: %d", options.Len())
	}
}

func choosePropertyRow(t *testing.T, proto *subsystems.Prototype, screen values.Screen, title string) values.Screen {
	t.Helper()
	screen = listKeys(t, proto, screen, "g", "g")
	rows := collectionRegion(t, screen).Nav().VisibleItems().Items()
	for i, rec := range rows {
		if rec.Title() != title && rec.Field("value").DisplayText() != title {
			continue
		}
		for range i {
			screen = listKeys(t, proto, screen, "j")
		}
		return listKeys(t, proto, screen, "enter")
	}
	t.Fatalf("picker missing %q among %d options", title, len(rows))
	return screen
}
