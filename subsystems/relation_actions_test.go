package subsystems_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/filesystem"
	"ofam.dev/mtm-next/subsystems/values"
)

func relationCommand(t *testing.T, p *subsystems.Prototype, screen values.Screen, verb string, args values.Args) values.Screen {
	t.Helper()
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 120, Height: 40}}
	next, _, _, err := p.Step(screen, values.CommandEvent{Command: values.Command{Verb: verb, Args: args}}, target)
	if err != nil {
		t.Fatalf("%s: %v", verb, err)
	}
	return next
}

func reload(t *testing.T, p *subsystems.Prototype, rec values.Record) values.Record {
	t.Helper()
	fresh, err := p.Records().Load(rec.Ref())
	if err != nil {
		t.Fatal(err)
	}
	return fresh
}

func wantToast(t *testing.T, screen values.Screen, want string) {
	t.Helper()
	for _, toast := range screen.Notifications() {
		if toast.Message == want {
			return
		}
	}
	t.Fatalf("toasts = %+v, want %q", screen.Notifications(), want)
}

func taskIndexScreen(t *testing.T, p *subsystems.Prototype) values.Screen {
	t.Helper()
	page, err := p.UI().Open(values.Route{View: "index", SetSpec: &values.QuerySpec{Kind: "task"}})
	if err != nil {
		t.Fatal(err)
	}
	return p.UI().Mount(page)
}

func TestRecordRelateUnrelateAndToggle(t *testing.T) {
	_, p := openPrototypeStore(t)
	task := mustCreate(t, p.Records(), "task", values.Map{"title": "Relate source"})
	note := mustCreate(t, p.Records(), "note", values.Map{"title": "Relate target"})
	screen := taskIndexScreen(t, p)

	screen = relationCommand(t, p, screen, "record.relate", values.Args{"from": task.Ref(), "to": note.Ref()})
	wantRelated(t, reload(t, p, task), "related", note)
	wantToast(t, screen, "Related "+task.Ref().String()+" —[related]→ "+note.Ref().String())
	if screen.StoreRev() != p.Records().Reader().Rev() {
		t.Fatalf("screen not refreshed: rev %d, store %d", screen.StoreRev(), p.Records().Reader().Rev())
	}

	screen = relationCommand(t, p, screen, "record.unrelate", values.Args{"from": task.Ref(), "to": note.Ref()})
	wantRelated(t, reload(t, p, task), "related")
	wantToast(t, screen, "Unrelated "+task.Ref().String()+" —[related]→ "+note.Ref().String())

	for _, step := range []struct {
		state string
		on    bool
	}{{"on", true}, {"on", true}, {"off", false}, {"toggle", true}, {"toggle", false}} {
		screen = relationCommand(t, p, screen, "record.relation.toggle", values.Args{
			"from": task.Ref(), "to": note.Ref(), "relation": "about", "state": step.state,
		})
		if step.on {
			wantRelated(t, reload(t, p, task), "about", note)
		} else {
			wantRelated(t, reload(t, p, task), "about")
		}
	}
}

// filterPicker filters the focused picker. Enter commits the filter text, so
// one more Enter chooses the selected match.
func filterPicker(t *testing.T, p *subsystems.Prototype, screen values.Screen, text string) values.Screen {
	t.Helper()
	screen = prototypeKey(t, p, listKeys(t, p, screen, "/"), "paste", text)
	return listKeys(t, p, screen, "enter")
}

// wantPicker checks the single modal layer, whichever level its list shows.
func wantPicker(t *testing.T, screen values.Screen, view, title string) {
	t.Helper()
	assertViewLayer(t, screen, view, 1)
	if got := screen.Top().Page().Title(); got != title {
		t.Fatalf("%s title = %q, want %q", view, got, title)
	}
}

func wantSelected(t *testing.T, screen values.Screen, want values.Ref) {
	t.Helper()
	if got, ok := collectionRegion(t, screen).Selected(); !ok || got.Ref() != want {
		t.Fatalf("selected %v, want %v", got.Ref(), want)
	}
}

func selectRelateRow(t *testing.T, screen values.Screen, want values.Ref) values.Screen {
	t.Helper()
	region := collectionRegion(t, screen)
	nav := region.Nav()
	index := slices.IndexFunc(nav.VisibleItems().Items(), func(rec values.Record) bool { return rec.Ref() == want })
	if index < 0 {
		t.Fatalf("no picker row for %s", want)
	}
	delta, dir := index-nav.Window().Cursor, values.DirDown
	if delta < 0 {
		delta, dir = -delta, values.DirUp
	}
	if delta > 0 {
		screen = screen.UpdateRegion(region.ID(), func(r values.Region) values.Region {
			return r.Move(values.Motion{Direction: dir, Unit: values.UnitItem, Count: delta})
		})
	}
	wantSelected(t, screen, want)
	return screen
}

func TestRelatePickerIsolatesWorkspaceKeys(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "matrix.txt"), []byte("picker fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	files := filesystem.New(root)
	previous, hadPrevious := filesystem.Get(filesystem.DefaultKey)
	filesystem.Register(filesystem.DefaultKey, files)
	t.Cleanup(func() {
		if hadPrevious {
			filesystem.Register(filesystem.DefaultKey, previous)
		} else {
			filesystem.Remove(filesystem.DefaultKey)
		}
	})
	fileSet, err := files.Reader().Query(values.QuerySpec{Kind: "file"})
	if err != nil {
		t.Fatal(err)
	}
	file, ok := fileSet.First()
	if !ok {
		t.Fatal("filesystem fixture has no file")
	}

	for _, hints := range []bool{false, true} {
		name := "search"
		if hints {
			name = "hints"
		}
		t.Run(name, func(t *testing.T) {
			_, p := openPrototypeStore(t)
			setSetting(t, p, "picker.hintKeys", hints)
			setSetting(t, p, "tabs.domainSubTabs", true)
			task := mustCreate(t, p.Records(), "task", values.Map{"title": "Matrix task"})
			pane := mustCreate(t, p.Records(), "pane", values.Map{"title": "Matrix pane", "runStatus": "running"})
			targets := []values.Ref{
				pane.Ref(), task.Ref(), file.Ref(),
				mustCreate(t, p.Records(), "document", values.Map{"title": "Matrix document"}).Ref(),
				mustCreate(t, p.Records(), "review_deck", values.Map{"title": "Matrix review deck"}).Ref(),
			}

			panes := mountPanes(t, p)
			panes.selectRow(pane.Title())
			if preview := panes.focusPage().Route(); preview.View != "pane-workspace" || preview.Ref == nil || *preview.Ref != pane.Ref() {
				t.Fatalf("expected Live Panes to preview pane-workspace for %s, got %s", pane.Ref(), preview.Key())
			}
			terminal, _ := collectionEvent(t, p, panes.screen, values.NewTerminalSpawnEvent(pane.Ref(), ""))
			if terminal.ActiveRoute().View != "panes" || terminal.TerminalInputPane() != pane.Ref().ID {
				t.Fatalf("expected a terminal taking input inside Live Panes, got %s / %s", terminal.ActiveRoute().Key(), terminal.TerminalInputPane())
			}
			for _, origin := range []struct {
				name   string
				screen values.Screen
				from   values.Ref
				open   func(values.Screen) values.Screen
			}{
				{"tasks", taskIndexScreen(t, p), task.Ref(), func(s values.Screen) values.Screen { return listKeys(t, p, s, "R") }},
				{"panes-preview", panes.screen, pane.Ref(), func(s values.Screen) values.Screen { return listKeys(t, p, s, "R") }},
				{"panes-terminal-input", terminal, pane.Ref(), func(s values.Screen) values.Screen {
					return relationCommand(t, p, s, "record.pickRelate", values.Args{"from": pane.Ref()})
				}},
			} {
				t.Run(origin.name, func(t *testing.T) {
					setSetting(t, p, "relate.pickerLayout", "nested")
					nouns := origin.open(origin.screen)
					assertViewLayer(t, nouns, "noun_picker", 1)
					assertPickerKeyIsolation(t, p, nouns)
					for _, ref := range targets {
						t.Run(ref.Kind, func(t *testing.T) {
							chosen := selectRelateRow(t, nouns, values.Ref{Kind: "noun", ID: ref.Kind})
							records := listKeys(t, p, chosen, "enter")
							wantSelected(t, records, ref)
							assertPickerKeyIsolation(t, p, records)
							kinds := listKeys(t, p, records, "enter")
							wantSelected(t, kinds, values.Ref{Kind: "relation-kind", ID: "related"})
							if ref == origin.from {
								assertPickerKeyIsolation(t, p, kinds)
							}
						})
					}

					setSetting(t, p, "relate.pickerLayout", "split")
					split := origin.open(origin.screen)
					assertViewLayer(t, split, "crossref_picker", 1)
					wantSelected(t, split, origin.from)
					assertPickerKeyIsolation(t, p, split)
					splitNouns := listKeys(t, p, split, "tab")
					region := collectionRegion(t, splitNouns)
					if path := splitNouns.Top().Page().FocusedPath(); !strings.HasSuffix(region.ID(), "/nouns") || path[0].Ref() != region.Ref() {
						t.Fatalf("split noun region did not own leaf focus: region %s, leaf %s", region.Ref(), path[0].Ref())
					}
					assertPickerKeyIsolation(t, p, splitNouns)
					kinds := listKeys(t, p, split, "enter")
					assertViewLayer(t, kinds, "modal.picker", 1)
					assertPickerKeyIsolation(t, p, kinds)
				})
			}
		})
	}
}

func TestNestedRelatePickerDrillsDownAndRelates(t *testing.T) {
	_, p := openPrototypeStore(t)
	task := mustCreate(t, p.Records(), "task", values.Map{"title": "Pick source"})
	note := mustCreate(t, p.Records(), "note", values.Map{"title": "Pick target"})
	mustCreate(t, p.Records(), "note", values.Map{"title": "Other note"})
	screen := taskIndexScreen(t, p)

	nouns := listKeys(t, p, screen, "R")
	wantPicker(t, nouns, "noun_picker", "Relate Pick source")
	wantSelected(t, nouns, values.Ref{Kind: "noun", ID: "task"})

	nouns = filterPicker(t, p, nouns, "note")
	wantSelected(t, nouns, values.Ref{Kind: "noun", ID: "note"})
	records := listKeys(t, p, nouns, "enter")
	wantPicker(t, records, "noun_picker", "Relate Pick source › Notes")

	records = filterPicker(t, p, records, "Pick target")
	wantSelected(t, records, note.Ref())
	kinds := listKeys(t, p, records, "enter")
	wantPicker(t, kinds, "noun_picker", "Relate Pick source › Notes › Pick target › Relation kind")
	wantSelected(t, kinds, values.Ref{Kind: "relation-kind", ID: "related"})

	kinds = filterPicker(t, p, kinds, "depends_on")
	done := listKeys(t, p, kinds, "enter")
	assertRouteLayer(t, done, screen.ActiveRoute().Key(), 0)
	wantRelated(t, reload(t, p, task), "depends_on", note)
	wantToast(t, done, "Related "+task.Ref().String()+" —[depends_on]→ "+note.Ref().String())
	if done.StoreRev() != p.Records().Reader().Rev() {
		t.Fatalf("screen not refreshed: rev %d, store %d", done.StoreRev(), p.Records().Reader().Rev())
	}
}

func TestNestedRelatePickerEscReturnsOneLevel(t *testing.T) {
	_, p := openPrototypeStore(t)
	task := mustCreate(t, p.Records(), "task", values.Map{"title": "Back source"})
	mustCreate(t, p.Records(), "note", values.Map{"title": "First note"})
	second := mustCreate(t, p.Records(), "note", values.Map{"title": "Second note"})
	screen := taskIndexScreen(t, p)

	nouns := filterPicker(t, p, listKeys(t, p, screen, "R"), "note")
	records := filterPicker(t, p, listKeys(t, p, nouns, "enter"), "Second note")
	kinds := listKeys(t, p, records, "enter")
	assertViewLayer(t, kinds, "noun_picker", 1)

	// The custom kind input closes first, then each level in turn.
	typing := listKeys(t, p, kinds, "G", "enter")
	if _, ok := collectionRegion(t, typing).Input(); !ok {
		t.Fatal("custom relation kind opened no input")
	}
	kinds = listKeys(t, p, typing, "esc", "esc")
	assertViewLayer(t, kinds, "noun_picker", 1)
	if _, ok := collectionRegion(t, kinds).Input(); ok {
		t.Fatal("custom relation kind input stayed open")
	}

	records = listKeys(t, p, kinds, "esc")
	wantPicker(t, records, "noun_picker", "Relate Back source › Notes")
	wantSelected(t, records, second.Ref())

	nouns = listKeys(t, p, records, "esc")
	wantPicker(t, nouns, "noun_picker", "Relate Back source")
	wantSelected(t, nouns, values.Ref{Kind: "noun", ID: "note"})

	closed := listKeys(t, p, nouns, "esc")
	assertRouteLayer(t, closed, screen.ActiveRoute().Key(), 0)
	if edges, err := reload(t, p, task).Relations(); err != nil || len(edges) != 0 {
		t.Fatalf("cancelled picker wrote %+v, %v", edges, err)
	}
}

func TestNestedPickerKeys(t *testing.T) {
	_, p := openPrototypeStore(t)
	task := mustCreate(t, p.Records(), "task", values.Map{"title": "Keys source"})
	mustCreate(t, p.Records(), "note", values.Map{"title": "Keys note"})
	nouns := listKeys(t, p, taskIndexScreen(t, p), "R")
	const root, records = "Relate Keys source", "Relate Keys source › Tasks"

	for _, key := range []string{"enter", "l", "right", "tab"} {
		wantPicker(t, listKeys(t, p, nouns, key), "noun_picker", records)
	}
	inside := listKeys(t, p, nouns, "enter")
	wantSelected(t, inside, task.Ref())
	for _, key := range []string{"esc", "h", "left", "backspace", "shift+tab"} {
		back := listKeys(t, p, inside, key)
		wantPicker(t, back, "noun_picker", root)
		wantSelected(t, back, values.Ref{Kind: "noun", ID: "task"})
	}

	// Right still drills into the match. Tab commits the pattern and opens
	// Switches over the same picker so closing it returns to the matches.
	typing := prototypeKey(t, p, listKeys(t, p, nouns, "/"), "paste", "note")
	switches := listKeys(t, p, typing, "tab")
	assertViewLayer(t, switches, "modal.picker", 2)
	if mode := collectionRegion(t, switches).LocalMode(); mode != "view-switches" {
		t.Fatalf("Tab opened %q, want Switches", mode)
	}
	filtered := listKeys(t, p, switches, "esc")
	wantPicker(t, filtered, "noun_picker", root)
	if got := collectionRegion(t, filtered).Nav().Filter().Query; got != "note" {
		t.Fatalf("returning from Switches left pattern %q, want note", got)
	}
	wantPicker(t, listKeys(t, p, typing, "right"), "noun_picker", "Relate Keys source › Notes")
	typing = listKeys(t, p, inside, "/", "x", "backspace")
	wantPicker(t, typing, "noun_picker", records)
	for _, key := range []string{"left", "backspace"} {
		wantPicker(t, listKeys(t, p, typing, key), "noun_picker", root)
	}

	setSetting(t, p, "filter.unifiedMode", false)
	legacy := prototypeKey(t, p, listKeys(t, p, nouns, "/"), "paste", "note")
	wantPicker(t, listKeys(t, p, legacy, "tab"), "noun_picker", "Relate Keys source › Notes")
}

func TestNestedPickerKeepsItsLevelAcrossRefresh(t *testing.T) {
	_, p := openPrototypeStore(t)
	mustCreate(t, p.Records(), "task", values.Map{"title": "Refresh source"})
	inside := listKeys(t, p, taskIndexScreen(t, p), "R", "enter")
	mustCreate(t, p.Records(), "task", values.Map{"title": "Added while open"})

	fresh, err := inside.ReloadTop()
	if err != nil {
		t.Fatal(err)
	}
	wantPicker(t, fresh, "noun_picker", "Relate Refresh source › Tasks")
	if got := collectionRegion(t, fresh).Nav().VisibleItems().Len(); got != 2 {
		t.Fatalf("refreshed level lists %d tasks, want 2", got)
	}
	wantPicker(t, listKeys(t, p, fresh, "esc"), "noun_picker", "Relate Refresh source")
}

func TestNestedRelatePickerStartsOnActiveRecords(t *testing.T) {
	_, p := openPrototypeStore(t)
	mustCreate(t, p.Records(), "task", values.Map{"title": "Active task"})
	archived := mustCreate(t, p.Records(), "task", values.Map{"title": "Archived task"})
	if _, err := archived.Archive(); err != nil {
		t.Fatal(err)
	}
	screen := taskIndexScreen(t, p)
	for _, step := range []struct {
		includeArchived bool
		want            int
	}{{false, 1}, {true, 2}} {
		nouns := relationCommand(t, p, screen, "record.pickRelate", values.Args{"includeArchived": step.includeArchived})
		noun, _ := collectionRegion(t, nouns).Selected()
		if got := noun.Field("count").DisplayText(); got != fmt.Sprint(step.want) {
			t.Fatalf("includeArchived=%v noun count = %s, want %d", step.includeArchived, got, step.want)
		}
		records := listKeys(t, p, nouns, "enter")
		if got := collectionRegion(t, records).Nav().VisibleItems().Len(); got != step.want {
			t.Fatalf("includeArchived=%v lists %d records, want %d", step.includeArchived, got, step.want)
		}
		if step.includeArchived {
			continue
		}
		for _, want := range []int{2, 1} {
			records = listKeys(t, p, records, "ctrl+t")
			if got := collectionRegion(t, records).Nav().VisibleItems().Len(); got != want {
				t.Fatalf("ctrl+t lists %d records, want %d", got, want)
			}
		}
	}
}

func TestNestedRelatePickerOnAsyncHost(t *testing.T) {
	p, _ := openAsyncPrototype(t)
	task := mustCreate(t, p.Records(), "task", values.Map{"title": "Async source"})
	note := mustCreate(t, p.Records(), "note", values.Map{"title": "Async target"})
	screen := taskIndexScreen(t, p)

	// press delivers every load a key starts, as the host does off-thread.
	press := func(keys ...string) {
		t.Helper()
		for _, key := range keys {
			events := []values.InputEvent{values.KeyEvent{Key: key, Text: key}}
			for len(events) > 0 {
				next, effects := collectionEvent(t, p, screen, events[0])
				screen, events = next, events[1:]
				for _, effect := range findEffects(effects, values.EffectPageLoad) {
					events = append(events, execPageLoad(t, p, effect))
				}
				for _, effect := range findEffects(effects, values.EffectRegionLoad) {
					events = append(events, execRegionLoad(t, p, effect))
				}
			}
		}
	}
	press("R")
	screen = filterPicker(t, p, screen, "note")
	press("enter")
	wantPicker(t, screen, "noun_picker", "Relate Async source › Notes")
	wantSelected(t, screen, note.Ref())
	press("enter", "esc")
	wantSelected(t, screen, note.Ref())
	press("enter", "enter")
	if screen.Top().Z() != 0 {
		t.Fatalf("picker left %d layers open", screen.Top().Z())
	}
	wantRelated(t, reload(t, p, task), "related", note)
}

func TestRelatePickerSplitLayout(t *testing.T) {
	_, p := openPrototypeStore(t)
	task := mustCreate(t, p.Records(), "task", values.Map{"title": "Split source"})
	other := mustCreate(t, p.Records(), "task", values.Map{"title": "Split target"})
	screen := taskIndexScreen(t, p)

	named := relationCommand(t, p, screen, "record.pickRelate", values.Args{"picker": "crossref_picker"})
	assertViewLayer(t, named, "crossref_picker", 1)

	setSetting(t, p, "relate.pickerLayout", "split")
	picker := listKeys(t, p, screen, "R")
	wantPicker(t, picker, "crossref_picker", "Relate Split source")
	kinds := listKeys(t, p, filterPicker(t, p, picker, "Split target"), "enter")
	wantPicker(t, kinds, "modal.picker", "Relate Split source › Split target › Relation kind")

	done := listKeys(t, p, kinds, "enter")
	assertRouteLayer(t, done, screen.ActiveRoute().Key(), 0)
	wantRelated(t, reload(t, p, task), "related", other)
}

func TestPressRCustomRelationKind(t *testing.T) {
	_, p := openPrototypeStore(t)
	task := mustCreate(t, p.Records(), "task", values.Map{"title": "Custom source"})
	other := mustCreate(t, p.Records(), "task", values.Map{"title": "Custom target"})
	screen := taskIndexScreen(t, p)

	picker := filterPicker(t, p, listKeys(t, p, screen, "R", "enter"), "Custom target")
	kinds := listKeys(t, p, picker, "enter", "G", "enter")
	typed := prototypeKey(t, p, kinds, "paste", "mentors")
	done := listKeys(t, p, typed, "enter")
	assertRouteLayer(t, done, screen.ActiveRoute().Key(), 0)
	wantRelated(t, reload(t, p, task), "mentors", other)
}

func TestRelateDefaultKindSkipsKindPicker(t *testing.T) {
	_, p := openPrototypeStore(t)
	task := mustCreate(t, p.Records(), "task", values.Map{"title": "Fast source"})
	other := mustCreate(t, p.Records(), "task", values.Map{"title": "Fast target"})
	setSetting(t, p, "relate.defaultKind", "related")
	screen := taskIndexScreen(t, p)

	picker := filterPicker(t, p, listKeys(t, p, screen, "R", "enter"), "Fast target")
	assertViewLayer(t, picker, "noun_picker", 1)
	done := listKeys(t, p, picker, "enter")
	assertRouteLayer(t, done, screen.ActiveRoute().Key(), 0)
	wantRelated(t, reload(t, p, task), "related", other)
}

func TestRelationGraphRRelatesFocusedNode(t *testing.T) {
	p, task, lane, _, _ := seedRelationGraphFixture(t)
	target := mustCreate(t, p.Records(), "note", values.Map{"title": "Graph relate target"})
	setSetting(t, p, "relate.defaultKind", "related")
	page, err := p.UI().Open(values.Route{View: "relation_graph", Ref: &[]values.Ref{task.Ref()}[0]})
	if err != nil {
		t.Fatal(err)
	}
	screen := listKeys(t, p, p.UI().Mount(page), "l")

	picker := listKeys(t, p, screen, "R")
	assertViewLayer(t, picker, "noun_picker", 1)
	picker = listKeys(t, p, filterPicker(t, p, picker, "note"), "enter")
	done := listKeys(t, p, filterPicker(t, p, picker, "Graph relate target"), "enter")
	assertRouteLayer(t, done, screen.ActiveRoute().Key(), 0)
	wantRelated(t, reload(t, p, lane), "related", target)
	wantRelated(t, reload(t, p, task), "related")
}
