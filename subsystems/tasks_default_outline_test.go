package subsystems_test

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/rendering"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestTasksDefaultViewOutlineAndTableOptOut(t *testing.T) {
	t.Parallel()
	proto, _ := openConfiguredPrototype(t, t.TempDir())
	recs := proto.Records()
	parent := mustCreate(t, recs, "task", values.Map{"title": "Outline Parent", "order": 1, "workStatus": "active"})
	mustCreate(t, recs, "task", values.Map{"title": "Outline Child", "parent": parent.Ref(), "order": 1, "workStatus": "open"})

	// Default TasksRoute opens Outline (tree view, Tasks tab title).
	defaultRoute := proto.TasksRoute()
	if defaultRoute.View != "outline" || values.Args(defaultRoute.Params).String("kind", "") != "task" {
		t.Fatalf("default TasksRoute = %+v, want view=outline kind=task", defaultRoute)
	}
	startupPage, err := proto.UI().Open(defaultRoute)
	if err != nil {
		t.Fatal(err)
	}
	screen := proto.UI().Mount(startupPage)
	if screen.ActiveRoute().Key() != "outline:task" || screen.Top().Page().Title() != "Tasks" {
		t.Fatalf("startup opened %s (%q), want outline:task (Tasks)", screen.ActiveRoute().Key(), screen.Top().Page().Title())
	}
	region := collectionRegion(t, screen)
	if region.ViewKey() != "tree" {
		t.Fatalf("startup outline region ViewKey = %q, want tree", region.ViewKey())
	}

	// Invoking app.openTasks from another tab opens Outline with fold and hierarchy support.
	screen = commandCollection(t, proto, screen, "app.openPortal", nil)
	if screen.ActiveRoute().View != "portal" {
		t.Fatalf("app.openPortal did not switch to portal: %s", screen.FormatSummary())
	}
	screen = commandCollection(t, proto, screen, "app.openTasks", nil)
	if screen.ActiveRoute().Key() != "outline:task" || screen.Top().Page().Title() != "Tasks" {
		t.Fatalf("app.openTasks opened %s (%q), want outline:task (Tasks)", screen.ActiveRoute().Key(), screen.Top().Page().Title())
	}
	region = collectionRegion(t, screen)
	if region.ViewKey() != "tree" {
		t.Fatalf("outline region ViewKey = %q, want tree", region.ViewKey())
	}

	// Top tab bar shows "Tasks" cleanly while Page Picker still offers both Outline and Tasks.
	target := values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: 120, Height: 34}}
	frame, err := proto.Rendering().Paint(proto.UI().Project(screen), target)
	if err != nil {
		t.Fatal(err)
	}
	plain := rendering.StripEscapes(frame.String())
	if !strings.Contains(plain, "Tasks") {
		t.Fatalf("top tab bar missing Tasks:\n%s", plain)
	}

	// Fold controls (zc / zo / za) work on Outline opened via 1.
	for i, rec := range collectionRegion(t, screen).Nav().VisibleItems().Items() {
		if rec.Ref() == parent.Ref() {
			for range i {
				screen = listKeys(t, proto, screen, "j")
			}
			break
		}
	}
	assertSelection(t, collectionRegion(t, screen).Nav(), "Outline Parent")
	screen = listKeys(t, proto, screen, "z", "c")
	if slices.ContainsFunc(collectionRegion(t, screen).Nav().VisibleItems().Items(), func(r values.Record) bool {
		return r.Title() == "Outline Child"
	}) {
		t.Fatal("zc did not collapse Outline Child")
	}
	screen = listKeys(t, proto, screen, "z", "o")
	if !slices.ContainsFunc(collectionRegion(t, screen).Nav().VisibleItems().Items(), func(r values.Record) bool {
		return r.Title() == "Outline Child"
	}) {
		t.Fatal("zo did not expand Outline Child")
	}
	screen = listKeys(t, proto, screen, "z", "a")
	if slices.ContainsFunc(collectionRegion(t, screen).Nav().VisibleItems().Items(), func(r values.Record) bool {
		return r.Title() == "Outline Child"
	}) {
		t.Fatal("za did not toggle Outline Child closed")
	}
	screen = listKeys(t, proto, screen, "z", "a")

	// Browse controls (/, g f, g s, g b, g v, enter) work smoothly on Outline.
	screen = listKeys(t, proto, screen, "/")
	screen = prototypeKey(t, proto, screen, "paste", "#f:title")
	screen = listKeys(t, proto, screen, "ctrl+n", "space", "ctrl+n", "l", "l", "space")
	screen = prototypeKey(t, proto, screen, "paste", "Outline Child")
	screen = listKeys(t, proto, screen, "enter", "enter")
	assertTitles(t, collectionRegion(t, screen).Nav(), "Outline Child")
	screen = listKeys(t, proto, screen, "g", "F")

	screen = listKeys(t, proto, screen, "g", "f")
	screen = prototypeKey(t, proto, screen, "paste", "#f:title")
	screen = listKeys(t, proto, screen, "ctrl+n", "space", "ctrl+n", "l", "l", "space")
	screen = prototypeKey(t, proto, screen, "paste", "Outline")
	screen = listKeys(t, proto, screen, "enter", "enter")
	assertTitles(t, collectionRegion(t, screen).Nav(), "Outline Parent", "Outline Child")
	screen = listKeys(t, proto, screen, "g", "F")

	screen = listKeys(t, proto, screen, "g", "s")
	screen = prototypeKey(t, proto, screen, "paste", "#s:title")
	screen = listKeys(t, proto, screen, "ctrl+n", "space", "ctrl+n", "d", "enter")
	if !collectionRegion(t, screen).Nav().SortDesc() {
		t.Fatal("g s did not apply descending sort on outline")
	}

	screen = listKeys(t, proto, screen, "g", "b")
	screen = prototypeKey(t, proto, screen, "paste", "#g:workStatus")
	screen = listKeys(t, proto, screen, "ctrl+n", "space", "enter")
	if got := collectionRegion(t, screen).Nav().GroupField(); got != "workStatus" {
		t.Fatalf("g b GroupField = %q, want workStatus", got)
	}

	screen = listKeys(t, proto, screen, "g", "v")
	screen = prototypeKey(t, proto, screen, "paste", "#v:priority")
	screen = listKeys(t, proto, screen, "ctrl+n", "space", "enter")
	if got := collectionRegion(t, screen).Nav().HiddenColumns(); !slices.Equal(got, []string{"priority"}) {
		t.Fatalf("g v HiddenColumns = %v, want [priority]", got)
	}

	// Reset grouping/sorting and confirm enter opens the selected task's show page.
	screen = commandCollection(t, proto, screen, "app.openTasks", nil)
	screen = listKeys(t, proto, screen, "g", "g")
	selected, ok := collectionRegion(t, screen).Nav().Selected()
	if !ok {
		t.Fatal("expected selected task in outline")
	}
	showScreen := listKeys(t, proto, screen, "enter")
	if showScreen.ActiveRoute().View != "show" || showScreen.ActiveRoute().Ref == nil || *showScreen.ActiveRoute().Ref != selected.Ref() {
		t.Fatalf("enter on outline opened %s, want show:%s", showScreen.FormatSummary(), selected.Ref())
	}

	// Page Picker reaches both page:outline and page:index.
	indexScreen := pickPrototypePage(t, proto, screen, "index")
	if indexScreen.ActiveRoute().Key() != "index:task" {
		t.Fatalf("page picker index opened %s, want index:task", indexScreen.ActiveRoute().Key())
	}

	// Opt-out: setting tasks.defaultView to "table" switches TasksRoute and 1 to index:task.
	setting := mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "tasks.defaultView"})
	if got := values.Args(setting.Raw()).Strings("options"); !slices.Equal(got, []string{"outline", "table"}) {
		t.Fatalf("tasks.defaultView options = %v, want [outline table]", got)
	}
	mustSet(t, setting, "value", "table")

	tableRoute := proto.TasksRoute()
	if tableRoute.View != "index" || values.Args(tableRoute.Params).String("kind", "") != "task" {
		t.Fatalf("table TasksRoute = %+v, want view=index kind=task", tableRoute)
	}
	tableScreen := commandCollection(t, proto, indexScreen, "app.openPortal", nil)
	tableScreen = commandCollection(t, proto, tableScreen, "app.openTasks", nil)
	if tableScreen.ActiveRoute().Key() != "index:task" || tableScreen.Top().Page().Title() != "Tasks" {
		t.Fatalf("app.openTasks with tasks.defaultView=table opened %s (%q), want index:task (Tasks)",
			tableScreen.ActiveRoute().Key(), tableScreen.Top().Page().Title())
	}
	if got := collectionRegion(t, tableScreen).ViewKey(); got != "table" {
		t.Fatalf("table Tasks region ViewKey = %q, want table", got)
	}
}
