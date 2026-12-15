package subsystems_test

import (
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"

	"ofam.dev/mtm-next/subsystems/values"
)

func TestAppAboutPageShowsVersionSHAOfamDepsAndChangelog(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	orig := values.BuildVersion()
	values.SetBuildVersion("v0.3.2-test")
	t.Cleanup(func() { values.SetBuildVersion(orig) })

	origin := mountPickerOrigin(t, proto)
	screen := commandCollection(t, proto, origin, "app.about", nil)
	if screen.ActiveRoute().View != "about" {
		t.Fatalf("app.about opened %q, want about", screen.ActiveRoute().Key())
	}
	region, ok := screen.Top().Page().FocusedRegion()
	if !ok {
		t.Fatal("about page has no focused region")
	}
	md := region.Markdown()
	for _, want := range []string{"v0.3.2-test", "Commit SHA:", "ofam Dependencies", "ofam.dev/ochazuke", "# Changelog"} {
		if !strings.Contains(md, want) {
			t.Errorf("about markdown missing %q:\n%s", want, md)
		}
	}

	// Standalone open via g p Page Picker also invokes app.about via openWith.
	picker := listKeys(t, proto, origin, "g", "p")
	filtered := listKeys(t, proto, picker, "/")
	filtered = prototypeKey(t, proto, filtered, "paste", "about")
	opened := listKeys(t, proto, filtered, "enter", "enter")
	if opened.ActiveRoute().View != "about" {
		t.Fatalf("g p about opened %q, want about", opened.ActiveRoute().Key())
	}
}

// TestAboutDiffOptOut exercises the real command on an async-capable host.
func TestAboutDiffOptOut(t *testing.T) {
	t.Parallel()
	store, _ := openPrototypeStore(t)
	proto := subsystems.NewPrototype(store, nil, subsystems.WithAsyncHost())
	setSetting(t, proto, "about.showDiff", false)
	origin := mountPickerOrigin(t, proto)
	screen, effects := collectionEvent(t, proto, origin, values.CommandEvent{Command: values.Command{Verb: "app.about"}})
	if len(findEffects(effects, values.EffectPageLoad)) != 0 {
		t.Fatalf("opt-out scheduled probe: %+v", effects)
	}
	region, _ := screen.Top().Page().FocusedRegion()
	if !strings.Contains(region.Markdown(), "# Changelog") || strings.Contains(region.Markdown(), "## Version Status") {
		t.Fatalf("opt-out markdown = %s", region.Markdown())
	}
}

func TestAboutDiffHydratesOffThreadAndReusesTab(t *testing.T) {
	t.Parallel()
	store, _ := openPrototypeStore(t)
	proto := subsystems.NewPrototype(store, nil, subsystems.WithAsyncHost())
	setSetting(t, proto, "ui.asyncLoad", false)
	origin := mountPickerOrigin(t, proto)
	event := values.CommandEvent{Command: values.Command{Verb: "app.about"}}
	screen, effects := collectionEvent(t, proto, origin, event)
	loads := findEffects(effects, values.EffectPageLoad)
	if len(loads) != 1 || !screen.Top().Page().IsLoading() {
		t.Fatalf("about did not schedule an independent background load: %+v", loads)
	}
	fx := loads[0]
	page, err := proto.LoadPage(t.Context(), *fx.Route, false)
	if err != nil {
		t.Fatal(err)
	}
	screen, _ = collectionEvent(t, proto, screen, values.PageLoadedEvent{
		RouteKey: fx.Route.Key(), Token: fx.Token, Page: page,
	})
	region, _ := screen.Top().Page().FocusedRegion()
	if screen.Top().Page().IsLoading() || !strings.Contains(region.Markdown(), "## Version Status") {
		t.Fatalf("about load did not hydrate: %s", region.Markdown())
	}
	tabs := len(screen.Tabs().Pages())
	screen, effects = collectionEvent(t, proto, screen, event)
	if len(screen.Tabs().Pages()) != tabs || len(findEffects(effects, values.EffectPageLoad)) != 1 {
		t.Fatalf("reopening About did not refresh the existing tab: %+v", effects)
	}
}

func TestAboutChangesAreGroupedFilterableRows(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	page, err := proto.UI().Open(values.Route{View: "about", Params: values.Map{
		"items": []values.Map{
			{"change": "added", "category": "Nouns", "item": "lane", "detail": "One detail", "text": "added Nouns lane One detail"},
			{"change": "removed", "category": "Pages", "item": "old", "detail": "Other detail", "text": "removed Pages old Other detail"},
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	screen := proto.UI().Mount(page).FocusRegion(page.Route().Key() + "/changes")
	region, _ := screen.Top().Page().FocusedRegion()
	if len(region.Nav().Groups()) != 2 || region.ViewKey() != "table" {
		t.Fatalf("changes groups = %+v, view = %q", region.Nav().Groups(), region.ViewKey())
	}
	screen = listKeys(t, proto, screen, "/")
	screen = prototypeKey(t, proto, screen, "paste", "One detail")
	screen = listKeys(t, proto, screen, "enter")
	region, _ = screen.Top().Page().FocusedRegion()
	row, ok := region.Selected()
	if !ok || region.Nav().VisibleItems().Len() != 1 || row.Field("item").DisplayText() != "lane" {
		t.Fatalf("filter did not find the change by detail: %+v", region.Nav().VisibleItems().Items())
	}
	screen = commandCollection(t, proto, screen, "page.focusFollower", nil)
	detail, _ := screen.Top().Page().FocusedRegion()
	record, ok := detail.Selected()
	if screen.ActiveRoute().View != "about" || !strings.HasSuffix(detail.ID(), "/details") || !ok || record.Field("detail").DisplayText() != "One detail" {
		t.Fatalf("inspection route = %q, focus = %q, view = %q, detail = %q", screen.ActiveRoute().View, detail.ID(), detail.ViewKey(), record.Field("detail").DisplayText())
	}
}
