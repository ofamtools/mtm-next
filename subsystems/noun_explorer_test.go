package subsystems_test

import (
	"slices"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestNounExplorerPageAndScopes(t *testing.T) {
	store := openTestStore(t, "noun-explorer")
	store.Registry().Register(data.Schema{
		Kind: "explorer.observer", Title: "Explorer Observer", Plural: "Explorer Observers",
		Fields: []data.FieldSpec{{Name: "link", Type: "ref", RefKinds: []string{"task"}}},
	})
	p := subsystems.NewPrototype(store, nil)
	left, err := p.Records().Create("task", values.Map{"title": "Explorer task alpha", "noteForExplorer": "a unique instance value"})
	if err != nil {
		t.Fatal(err)
	}
	observer, err := p.Records().Create("explorer.observer", values.Map{"title": "Explorer observer", "link": left.Ref()})
	if err != nil {
		t.Fatal(err)
	}

	origin := mountPickerOrigin(t, p)
	pages := libraryEvent(t, p, listKeys(t, p, origin, "g", "p"), "page.selectRecord",
		values.Args{"ref": values.Ref{Kind: "page", ID: "noun_explorer"}})
	screen := listKeys(t, p, pages, "enter")
	assertViewLayer(t, screen, "noun_explorer", 0)
	screen = libraryEvent(t, p, origin, "nounExplorer.openForSubject", values.Args{"subject": left.Ref(), "schema": true})
	assertViewLayer(t, screen, "noun_explorer", 0)

	subjects := explorerRegion(t, screen, "subjects")
	if !slices.Equal(subjects.Columns(), []string{"title", "liveCount", "degree", "orphanPercent", "overrideCount"}) {
		t.Fatalf("schema columns = %v", subjects.Columns())
	}
	if !slices.ContainsFunc(subjects.Nav().Items().Items(), func(row values.Record) bool {
		return row.Field("targetRef").DisplayText() == "noun:explorer.observer"
	}) {
		t.Fatal("registered observer noun missing from subject selector")
	}
	connections := explorerRegion(t, screen, "connections")
	if !slices.ContainsFunc(connections.Nav().Items().Items(), func(row values.Record) bool {
		return row.Field("targetRef").DisplayText() == observer.Ref().String()
	}) {
		t.Fatalf("schema X-Ray omitted %s", observer.Ref())
	}
	explorerDetailFollows(t, screen)
	screen = libraryEvent(t, p, screen, "page.selectRecord", values.Args{
		"region": "subjects", "ref": values.Ref{Kind: "nounExplorer.subject", ID: "noun:explorer.observer"},
	})
	connections = explorerRegion(t, screen, "connections")
	if !slices.ContainsFunc(connections.Nav().Items().Items(), func(row values.Record) bool {
		return row.Field("targetRef").DisplayText() == "noun:task" && row.Field("property").DisplayText() == "link"
	}) {
		t.Fatal("changing the subject did not refresh its declared graph connections")
	}
	if opened := listKeys(t, p, screen, "enter"); opened.ActiveRoute().Key() != "index:explorer.observer" {
		t.Fatalf("opening a registry-only noun reached %s", opened.ActiveRoute().Key())
	}
	screen = libraryEvent(t, p, screen, "page.selectRecord", values.Args{
		"region": "subjects", "ref": values.Ref{Kind: "nounExplorer.subject", ID: "noun:task"},
	})

	picker := listKeys(t, p, screen, "M")
	assertViewLayer(t, picker, "modal.picker", 1)
	screen = listKeys(t, p, libraryFilter(t, p, picker, "Explorer task alpha"), "enter")
	assertViewLayer(t, screen, "noun_explorer", 0)
	if title := explorerRegion(t, screen, "subjects").Title(); title != "Live Records" {
		t.Fatalf("instance title = %q", title)
	}
	connections = explorerRegion(t, screen, "connections")
	if !slices.ContainsFunc(connections.Nav().Items().Items(), func(row values.Record) bool {
		return row.Field("property").DisplayText() == "noteForExplorer" && row.Field("text").DisplayText() == "a unique instance value"
	}) {
		t.Fatal("instance X-Ray omitted a live property")
	}
	explorerDetailFollows(t, screen)

	picker = listKeys(t, p, screen, "T")
	assertViewLayer(t, picker, "modal.picker", 1)
	screen = listKeys(t, p, libraryFilter(t, p, picker, "Behaviors"), "enter")
	connections = explorerRegion(t, screen, "connections")
	if !slices.Equal(connections.Columns(), []string{"slot", "origin", "effective", "diffFromDefault"}) {
		t.Fatalf("behavior columns = %v", connections.Columns())
	}
	explorerDetailFollows(t, screen)

	picker = listKeys(t, p, screen.FocusRegion(connections.ID()), "P")
	assertViewLayer(t, picker, "modal.picker", 1)
	screen = listKeys(t, p, libraryFilter(t, p, picker, observer.HumanTitle()), "enter")
	paths := explorerRegion(t, screen, "connections")
	if paths.Title() != "Shortest Path" || !slices.Equal(paths.Columns(), []string{"title", "hops"}) || paths.Nav().Items().Len() == 0 {
		t.Fatalf("path view has title %q, columns %v, %d rows", paths.Title(), paths.Columns(), paths.Nav().Items().Len())
	}
	explorerDetailFollows(t, screen)
}

func TestNounExplorerOptOut(t *testing.T) {
	p := subsystems.NewPrototype(openTestStore(t, "noun-explorer-off"), nil)
	setSetting(t, p, "nounExplorer.enabled", false)
	origin := mountPickerOrigin(t, p)
	screen := libraryEvent(t, p, origin, "app.openNounExplorer", nil)
	if screen.ActiveRoute().View != origin.ActiveRoute().View {
		t.Fatal("opted-out Explorer opened")
	}
}

func explorerRegion(t *testing.T, screen values.Screen, name string) values.Region {
	t.Helper()
	page := screen.Top().Page()
	region, ok := page.RegionByID(page.Route().Key() + "/" + name)
	if !ok {
		t.Fatalf("missing %q region in %s", name, page.Route().Key())
	}
	return region
}

func explorerDetailFollows(t *testing.T, screen values.Screen) {
	t.Helper()
	connection, ok := explorerRegion(t, screen, "connections").Selected()
	if !ok {
		t.Fatal("nothing selected in connections")
	}
	detail := explorerRegion(t, screen, "details")
	selected, ok := detail.Selected()
	if detail.ViewKey() != "show" || !ok || selected.Ref() != connection.Ref() {
		t.Fatalf("Show follower selected %s; want %s", selected.Ref(), connection.Ref())
	}
}
