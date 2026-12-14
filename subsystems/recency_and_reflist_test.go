package subsystems_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/config"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestRecencyTracksPageAccessAndExit(t *testing.T) {
	store := openTestStore(t, "page-usage")
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	proto := subsystems.NewPrototype(store, nil, subsystems.WithPageUsageClock(func() time.Time { return now }))
	before := must[int64](t)(store.LatestChangeSetNumber())
	screen := mountTasksIndex(t, proto)
	screen, _ = collectionEvent(t, proto, screen, values.LayoutEvent{})
	screen, _ = collectionEvent(t, proto, screen, values.LayoutEvent{})
	now = now.Add(time.Hour)
	screen = commandCollection(t, proto, screen, "route.open", values.Args{"view": "about"})
	screen = listKeys(t, proto, screen, "g", "p", "esc")
	about := now
	now = now.Add(time.Hour)
	screen = listKeys(t, proto, screen, "ctrl+o")
	assertViewLayer(t, screen, "index", 0)

	assertUsage := func(prototype *subsystems.Prototype, view, key string, visits int, accessed, exited time.Time) {
		t.Helper()
		rec := must[values.Record](t)(prototype.Records().Load((values.PageVisit{View: view, Key: key}).Ref()))
		got := values.ReadPageUsage(rec)
		if got.Visits != visits || !got.LastAccessed.Equal(accessed) || !got.LastExited.Equal(exited) {
			t.Fatalf("usage of %s = %+v, want %d visits at %v, exited at %v", key, got, visits, accessed, exited)
		}
	}
	reopened := subsystems.NewPrototype(store, nil)
	assertUsage(reopened, "index", "index:task", 2, now, about)
	assertUsage(reopened, "about", "about", 1, about, now)
	if after := must[int64](t)(store.LatestChangeSetNumber()); after != before {
		t.Fatalf("page usage advanced the content revision from %d to %d", before, after)
	}
}

func TestRecencyPagePickerSortModes(t *testing.T) {
	store := openTestStore(t, "page-picker-usage")
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	for _, name := range []string{"Able", "Middle", "Zulu"} {
		id := "f6_" + strings.ToLower(name)
		writePickerPage(t, dir, id, fmt.Sprintf(`{"id":%q,"title":%q,"regions":[{"kind":"markdown","viewKey":"markdown"}]}`, id, name))
	}
	cfg, err := config.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	proto := subsystems.NewConfiguredPrototype(store, nil, cfg, subsystems.WithPageUsageClock(func() time.Time { return now }))
	screen := mountTasksIndex(t, proto)
	open := func(view string) {
		t.Helper()
		screen = commandCollection(t, proto, screen, "route.open", values.Args{"view": "f6_" + view})
	}
	for range 3 {
		open("zulu")
		open("able")
	}
	now = now.Add(time.Hour)
	open("zulu")
	now = now.Add(time.Hour)
	open("middle")

	for _, tc := range []struct {
		mode string
		want []string
	}{
		{"frecency", []string{"Zulu", "Able", "Middle"}},
		{"recency", []string{"Middle", "Zulu", "Able"}},
		{"default", []string{"Able", "Middle", "Zulu"}},
	} {
		setSetting(t, proto, "pages.pickerSort", tc.mode)
		picker := listKeys(t, proto, screen, "g", "p")
		assertViewLayer(t, picker, "page_picker", 1)
		var titles []string
		for _, row := range collectionRegion(t, picker).Nav().Items().Items() {
			if strings.HasPrefix(row.Ref().ID, "f6_") {
				titles = append(titles, row.Title())
				if description := row.Field("description").DisplayText(); !strings.Contains(description, "last opened 2026-12-10") {
					t.Fatalf("%s has no access metadata: %q", row.Title(), description)
				}
			}
		}
		if !slices.Equal(titles, tc.want) {
			t.Fatalf("%s = %v, want %v", tc.mode, titles, tc.want)
		}
		screen = listKeys(t, proto, picker, "esc")
	}
}

func TestRefListRegisterSlotsAndPicker(t *testing.T) {
	_, proto := openPrototypeStore(t)
	setSetting(t, proto, "yank.systemClipboard", false)
	task := createPortalRecord(t, proto, "task", values.Map{"title": "Tracked task"})
	screen := mountTasksIndex(t, proto)
	command := func(verb string, args values.Args) {
		t.Helper()
		next, _ := collectionEvent(t, proto, screen, values.CommandEvent{Command: values.Command{Verb: verb, Args: args}})
		for _, toast := range next.Notifications() {
			if toast.Tone == "error" {
				t.Fatalf("%s failed: %s", verb, toast.Message)
			}
		}
		screen = next.ClearToasts()
	}
	command("yank.copy", values.Args{"reg": "a", "text": "keep the yank", "refs": []values.Ref{task.Ref()}})
	command("reflist.add", values.Args{"reg": "a", "ref": task.Ref()})
	command("reflist.add", values.Args{"reg": "a", "ref": task.Ref()})
	command("reflist.add", values.Args{"reg": "b", "ref": task.Ref()})
	command("reflist.use", values.Args{"reg": "b"})
	command("reflist.remove", values.Args{"ref": task.Ref()})
	read := func(id string) values.Record {
		return must[values.Record](t)(proto.Records().Load(values.Ref{Kind: "register", ID: id}))
	}
	if ring := values.NewRefListRing(read("b")); len(ring.Refs) != 0 {
		t.Fatalf("active b was not emptied: %+v", ring)
	}
	command("reflist.pick", nil)
	assertViewLayer(t, screen, "modal.picker", 1)
	screen = choosePropertyRow(t, proto, screen, "a").ClearToasts()
	ring := values.NewRefListRing(read("a"))
	if !slices.Equal(ring.Refs, []values.Ref{task.Ref()}) {
		t.Fatalf("register a = %+v", ring)
	}
	command("reflist.clear", nil)
	a := read("a")
	if lists := values.NewRefListRing(a).Refs; len(lists) != 0 || a.Field("value").DisplayText() != "keep the yank" || a.Field("refCount").DisplayText() != "1" {
		t.Fatalf("clear altered yank or retained ref list: %+v", a.Raw())
	}
}

func TestRefListCyclesMixedRecordsAndKeepsPaneInBrowse(t *testing.T) {
	_, proto := openPrototypeStore(t)
	f := seedPanes(t, proto)
	task := createPortalRecord(t, proto, "task", values.Map{"title": "Tracked task"})
	setSetting(t, proto, "tabs.domainSubTabs", false)
	screen := mountTasksIndex(t, proto)
	for _, ref := range []values.Ref{f.build.Ref(), task.Ref(), f.review.Ref()} {
		screen = commandCollection(t, proto, screen, "reflist.add", values.Args{"ref": ref})
	}
	for _, tc := range []struct {
		key string
		ref values.Ref
	}{
		{"alt+n", f.build.Ref()},
		{"alt+n", task.Ref()},
		{"alt+n", f.review.Ref()},
		{"alt+N", task.Ref()},
		{"alt+N", f.build.Ref()},
		{"alt+N", f.review.Ref()},
	} {
		screen = listKeys(t, proto, screen, tc.key)
		page, _ := screen.Top().Page().FocusedLeaf()
		if page.Route().Ref == nil || *page.Route().Ref != tc.ref || screen.TerminalInputPane() != "" {
			t.Fatalf("%s reached %s with live pane %q, want %v in browse",
				tc.key, page.Route().Key(), screen.TerminalInputPane(), tc.ref)
		}
	}
	setSetting(t, proto, "navigation.refListCycling", false)
	blocked := listKeys(t, proto, screen, "alt+n")
	if blocked.ActiveRoute().Key() != screen.ActiveRoute().Key() {
		t.Fatal("disabled cycle binding moved to a different route")
	}
	screen = commandCollection(t, proto, blocked, "reflist.next", nil)
	if screen.ActiveRoute().Key() == blocked.ActiveRoute().Key() {
		t.Fatal("direct ref-list verb should remain available")
	}
}

func TestPanesNeverAutoLiveOnNavigation(t *testing.T) {
	_, proto := openPrototypeStore(t)
	f := seedPanes(t, proto)
	setSetting(t, proto, "tabs.domainSubTabs", false)
	screen := mountTasksIndex(t, proto)
	open := func(ref values.Ref) {
		t.Helper()
		screen = commandCollection(t, proto, screen, "route.open", values.Args{
			"view": "terminal", "ref": ref, "params": values.Map{"mode": values.TerminalInputMode},
		})
	}
	wantBrowse := func(ref values.Ref) {
		t.Helper()
		page, region := screen.Top().Page().FocusedLeaf()
		if term, ok := page.TerminalRegion(region); !ok || term.PaneID() != ref.ID ||
			term.LocalMode() != values.TerminalBrowseMode || screen.TerminalInputPane() != "" {
			t.Fatalf("focused %s in %s on %s, want %s in browse", term.PaneID(), term.LocalMode(), page.Route().Key(), ref)
		}
	}

	open(f.build.Ref())
	wantBrowse(f.build.Ref())
	screen = listKeys(t, proto, screen, "i")
	if screen.TerminalInputPane() != f.build.Ref().ID {
		t.Fatal("i did not explicitly attach the terminal")
	}
	open(f.review.Ref())
	wantBrowse(f.review.Ref())
	for _, tc := range []struct {
		key string
		ref values.Ref
	}{{"[", f.build.Ref()}, {"]", f.review.Ref()}, {"ctrl+o", f.build.Ref()}, {"ctrl+i", f.review.Ref()}} {
		screen = listKeys(t, proto, screen, tc.key)
		wantBrowse(tc.ref)
	}
	rail := mountPanes(t, proto)
	for _, pane := range []values.Record{f.build, f.review} {
		rail.selectRow(pane.Title())
		if rail.screen.TerminalInputPane() != "" {
			t.Fatalf("rail selected %s in live input", pane.Ref())
		}
		rail.key("l")
		screen = rail.screen
		wantBrowse(pane.Ref())
		rail.key(")")
		if rail.screen.TerminalInputPane() != "" {
			t.Fatal("next workspace tab entered live input")
		}
		rail.key("(")
		screen = rail.screen
		wantBrowse(pane.Ref())
		rail.key("h")
	}
	setSetting(t, proto, "panes.neverAutoLiveOnCycle", false)
	screen = mountTasksIndex(t, proto)
	open(f.build.Ref())
	if screen.TerminalInputPane() != f.build.Ref().ID {
		t.Fatal("terminal-mode route should be live after opting out of the navigation guard")
	}
}
