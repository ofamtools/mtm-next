package subsystems_test

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

// rawRef matches a kind:id address, which screens replace with a title.
var rawRef = regexp.MustCompile(`\b[a-z][a-z_.]*:[0-9a-f]{8,}\b`)

func searchFixture(t *testing.T) (*subsystems.Prototype, values.Screen) {
	t.Helper()
	store := openTestStore(t, "search-entrance")
	store.Registry().Register(data.Schema{Kind: "search.sample", Title: "Search Sample", Plural: "Search Samples"})
	p := subsystems.NewPrototype(store, nil)
	mustCreate(t, p.Records(), "task", values.Map{"title": "quartzneedle task"})
	mustCreate(t, p.Records(), "document", values.Map{"title": "Document", "body": "quartzneedle body"})
	mustCreate(t, p.Records(), "search.sample", values.Map{"title": "Custom record", "extra": []string{"quartzneedle extra"}})
	page, err := p.UI().Open(values.Route{View: "explorer_search"})
	if err != nil {
		t.Fatal(err)
	}
	return p, p.UI().Mount(page)
}

func searchInput(t *testing.T, s values.Screen) values.TextInput {
	t.Helper()
	r := explorerRegion(t, s, "search")
	input, ok := r.Input()
	if !ok {
		t.Fatal("search input absent")
	}
	return input
}

func searchType(t *testing.T, p *subsystems.Prototype, s values.Screen, text string) values.Screen {
	t.Helper()
	for _, r := range text {
		s = listKeys(t, p, s, string(r))
	}
	return s
}

func TestExplicitActivationKeystrokes(t *testing.T) {
	for _, activate := range []string{"space", "enter"} {
		t.Run(activate, func(t *testing.T) {
			p, s := searchFixture(t)
			if mode := searchInput(t, s).Mode(); mode != "explorer-search" {
				t.Fatalf("initial mode %q", mode)
			}
			for _, motion := range []string{"j", "l", "tab"} {
				s = listKeys(t, p, s, motion)
				if !strings.HasSuffix(s.Top().Page().FocusID(), "/controls") {
					t.Fatalf("%s focus = %s", motion, s.Top().Page().FocusID())
				}
				if in := searchInput(t, s); in.Mode() != "explorer-search" || in.Value() != "" {
					t.Fatalf("navigation typed or hijacked input: %+v", in)
				}
				s = listKeys(t, p, s, "k")
				if !strings.HasSuffix(s.Top().Page().FocusID(), "/search") {
					t.Fatalf("k did not restore input focus: %s", s.Top().Page().FocusID())
				}
			}
			s = listKeys(t, p, s, "tab", "shift+tab")
			if searchInput(t, s).Mode() != "explorer-search" {
				t.Fatal("reverse focus activated input")
			}
			evaluation := p.Actions().Evaluate(values.KeyEvent{Key: activate, Text: activate}, s)
			if command, ok := evaluation.Command(); !ok || command.Verb != "text.enterInsert" {
				t.Fatalf("activation dispatch: %+v", evaluation.Trace())
			}
			s = listKeys(t, p, s, activate)
			if searchInput(t, s).Mode() != "insert" {
				t.Fatal("explicit activation did not enter insert")
			}
			s = searchType(t, p, s, "quartzneedle")
			rows := explorerRegion(t, s, "results").Nav().Items().Items()
			kinds := []string{}
			for _, row := range rows {
				kinds = append(kinds, row.Kind())
			}
			if !slices.Contains(kinds, "task") || !slices.Contains(kinds, "document") || !slices.Contains(kinds, "search.sample") {
				t.Fatalf("live cross-noun results = %v", kinds)
			}
			s = listKeys(t, p, s, "esc")
			if in := searchInput(t, s); in.Mode() != "explorer-search" || in.Value() != "quartzneedle" {
				t.Fatalf("Esc did not preserve inactive query: mode=%s value=%s", in.Mode(), in.Value())
			}
			if activate == "space" {
				for _, tc := range []struct {
					keys []string
					view string
				}{{[]string{"?"}, "help"}, {[]string{";"}, "act_picker"}, {[]string{"g", "p"}, "page_picker"}} {
					opened := listKeys(t, p, s, tc.keys...)
					assertViewLayer(t, opened, tc.view, 1)
					if tc.view == "page_picker" {
						if !slices.ContainsFunc(collectionRegion(t, opened).Nav().Items().Items(), func(row values.Record) bool { return row.Title() == "DB Explorer Search" }) {
							t.Fatal("DB Explorer Search missing from open-page picker")
						}
					}
					s = listKeys(t, p, opened, "esc")
				}
			}
			s = listKeys(t, p, s, activate, "enter")
			if !strings.HasSuffix(s.Top().Page().FocusID(), "/results") {
				t.Fatal("Enter did not focus results")
			}
		})
	}
}

func TestExplorerSearchNounPickerKeystrokes(t *testing.T) {
	for _, activate := range []string{"space", "enter"} {
		t.Run(activate, func(t *testing.T) {
			p, s := searchFixture(t)
			s = listKeys(t, p, s, "j", activate)
			assertViewLayer(t, s, "multi_picker", 1)
			s = listKeys(t, p, s, "/")
			s = searchType(t, p, s, "task")
			s = listKeys(t, p, s, "enter")
			row, _ := collectionRegion(t, s).Selected()
			if row.Field("value").DisplayText() != "task" {
				t.Fatalf("noun picker focused %s", row.Field("value").DisplayText())
			}
			s = listKeys(t, p, s, "space", "enter")
			assertViewLayer(t, s, "explorer_search", 0)
			if !strings.HasSuffix(s.Top().Page().FocusID(), "/controls") {
				t.Fatal("picker lost originating control focus")
			}
			kinds := values.Args(s.ActiveRoute().Params).Strings("queryKinds")
			if !slices.Equal(kinds, []string{"task"}) {
				t.Fatalf("picked kinds %v", kinds)
			}
			rows := explorerRegion(t, s, "results").Nav().Items().Items()
			if len(rows) == 0 {
				t.Fatal("noun selection did not reveal records")
			}
			for _, row := range rows {
				if row.Kind() != "task" {
					t.Fatalf("other noun leaked: %s", row.Ref())
				}
			}
			s = listKeys(t, p, s, activate, "esc")
			assertViewLayer(t, s, "explorer_search", 0)
		})
	}
}

func TestConfigureHereOverlayKeystrokes(t *testing.T) {
	for _, kind := range []string{"task", "agent.profile"} {
		t.Run(kind, func(t *testing.T) {
			p := subsystems.NewPrototype(openTestStore(t, "configure-here"), nil)
			for i := 0; i < 60; i++ {
				mustCreate(t, p.Records(), kind, values.Map{"title": fmt.Sprintf("Row %02d", i), "name": fmt.Sprintf("Row %02d", i)})
			}
			route := values.Route{View: "index", Params: values.Map{"kind": kind}}
			if kind == "agent.profile" {
				route = values.Route{View: "agent_profiles"}
			}
			page, err := p.UI().Open(route)
			if err != nil {
				t.Fatal(err)
			}
			s := p.UI().Mount(page)
			for range 30 {
				s = searchSizedKeys(t, p, s, "j")
			}
			// Off the last row: the pending-key hints borrow a line from the list.
			s = searchSizedKeys(t, p, s, "k")
			origin := s
			before := collectionRegion(t, s)
			if before.Nav().Window().Offset == 0 {
				t.Fatal("fixture must scroll before opening overlay")
			}
			selected, _ := before.Selected()
			s = searchSizedKeys(t, p, s, "g", "^")
			assertViewLayer(t, s, "noun_explorer", 1)
			_, frame, _, err := p.Step(s, values.KeyEvent{}, values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 140, Height: 42}})
			if err != nil {
				t.Fatal(err)
			}
			if leak := rawRef.FindString(frame.String()); leak != "" {
				t.Fatalf("overlay shows raw ref %q\n%s", leak, frame.String())
			}
			subject, _ := explorerRegion(t, s, "subjects").Selected()
			if subject.Field("targetRef").DisplayText() != "noun:"+kind {
				t.Fatalf("overlay subject %s", subject.Field("targetRef").DisplayText())
			}
			s = searchSizedKeys(t, p, s, "esc")
			if s.ActiveRoute().Key() != origin.ActiveRoute().Key() || s.Top().Z() != 0 {
				t.Fatal("Esc lost originating page")
			}
			after := collectionRegion(t, s)
			restored, _ := after.Selected()
			if restored.Ref() != selected.Ref() || after.Nav().Window() != before.Nav().Window() || s.Top().Page().FocusID() != origin.Top().Page().FocusID() {
				t.Fatal("overlay changed selection/scroll/focus")
			}
		})
	}
}

func TestExplorerSearchSettings(t *testing.T) {
	for _, enabled := range []bool{true, false} {
		t.Run(fmt.Sprint(enabled), func(t *testing.T) {
			p, s := searchFixture(t)
			setSetting(t, p, "explorer.googleStyleEntrance", enabled)
			s = libraryEvent(t, p, s, "app.openExplorer", nil)
			want := "explorer"
			if enabled {
				want = "explorer_search"
			}
			assertViewLayer(t, s, want, 0)
			setSetting(t, p, "input.explicitActivation", enabled)
			page, err := p.UI().Open(values.Route{View: "explorer_search"})
			if err != nil {
				t.Fatal(err)
			}
			s = p.UI().Mount(page)
			mode := "insert"
			if enabled {
				mode = "explorer-search"
			}
			if searchInput(t, s).Mode() != mode {
				t.Fatalf("activation setting: want %s", mode)
			}
			setSetting(t, p, "ui.configureHereOverlay", enabled)
			page, err = p.UI().Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
			if err != nil {
				t.Fatal(err)
			}
			s = listKeys(t, p, p.UI().Mount(page), "g", "^")
			z := 0
			if enabled {
				z = 1
			}
			assertViewLayer(t, s, "noun_explorer", z)
		})
	}
}

func TestExplorerSearchPresentation(t *testing.T) {
	for _, width := range []int{120, 60} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			p, s := searchFixture(t)
			target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: width, Height: 40}}
			s, frame, _, err := p.Step(s, values.KeyEvent{}, target)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("EMPTY %d\n%s", width, frame.String())
			for _, unexpected := range []string{"Results", "No record", "Nothing selected"} {
				if strings.Contains(frame.String(), unexpected) {
					t.Fatalf("empty entrance rendered %q\n%s", unexpected, frame.String())
				}
			}
			for _, want := range []string{"Matomeru DB Explorer", "All Nouns", "active ▾", "updatedAt desc ▾", "kind ▾", "Schema & Fields", "Browse Nouns"} {
				if !strings.Contains(frame.String(), want) {
					t.Fatalf("entrance lost %q\n%s", want, frame.String())
				}
			}
			s = listKeys(t, p, s, "space")
			s = searchType(t, p, s, "quartzneedle")
			s, frame, _, err = p.Step(s, values.KeyEvent{Key: "esc"}, target)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("RESULTS %d\n%s", width, frame.String())
			if leak := rawRef.FindString(frame.String()); leak != "" {
				t.Fatalf("results show raw ref %q", leak)
			}
			cols := explorerRegion(t, s, "results").Columns()
			if !slices.Equal(cols, []string{"title", "recordKind", "updatedAt", "id"}) {
				t.Fatalf("result columns %v", cols)
			}
		})
	}
}

func TestExplorerSearchScopeControls(t *testing.T) {
	p, s := searchFixture(t)
	archived := mustCreate(t, p.Records(), "document", values.Map{"title": "quartzneedle archived"})
	if _, err := archived.Archive(); err != nil {
		t.Fatal(err)
	}
	s = listKeys(t, p, s, "enter")
	s = searchType(t, p, s, "quartzneedle")
	s = listKeys(t, p, s, "esc", "j", "l", "enter", "j", "enter")
	if values.Args(s.ActiveRoute().Params).String("archive", "") != "archived" {
		t.Fatal("status dropdown did not apply")
	}
	rows := explorerRegion(t, s, "results").Nav().Items().Items()
	if len(rows) != 1 || rows[0].Ref() != archived.Ref() {
		t.Fatalf("archived results: %v", rows)
	}
	// Restore all records, then choose title sort and no grouping using only keys.
	s = listKeys(t, p, s, "space", "j", "j", "enter", "l", "space", "j", "j", "enter", "l", "enter", "j", "enter")
	args := values.Args(s.ActiveRoute().Params)
	if args.String("archive", "") != "all" || args.String("sort", "") != "title asc" || args.String("group", "missing") != "" {
		t.Fatalf("scope controls: %v", s.ActiveRoute().Params)
	}
	result := explorerRegion(t, s, "results")
	if result.Nav().GroupField() != "" {
		t.Fatalf("group dropdown retained %q", result.Nav().GroupField())
	}
	rows = result.Nav().Items().Items()
	for i := 1; i < len(rows); i++ {
		if strings.ToLower(rows[i-1].Title()) > strings.ToLower(rows[i].Title()) {
			t.Fatalf("title sort not applied: %q before %q", rows[i-1].Title(), rows[i].Title())
		}
	}
	// Tab and Shift-Tab select adjacent authored controls without input activation.
	s = listKeys(t, p, s, "shift+tab", "tab")
	if searchInput(t, s).Mode() != "explorer-search" {
		t.Fatal("scope focus activated input")
	}
}

func searchSizedKeys(t *testing.T, p *subsystems.Prototype, s values.Screen, keys ...string) values.Screen {
	t.Helper()
	for _, key := range keys {
		next, _, _, err := p.Step(s, values.KeyEvent{Key: key, Text: key}, values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 120, Height: 12}})
		if err != nil {
			t.Fatal(err)
		}
		s = next
	}
	return s
}

func TestConfigureHereEmptyCollection(t *testing.T) {
	store := openTestStore(t, "configure-empty")
	store.Registry().Register(data.Schema{Kind: "search.empty", Title: "Empty", Plural: "Empty Records"})
	p := subsystems.NewPrototype(store, nil)
	page, err := p.UI().Open(values.Route{View: "index", Params: values.Map{"kind": "search.empty"}})
	if err != nil {
		t.Fatal(err)
	}
	s := listKeys(t, p, p.UI().Mount(page), "g", "^")
	assertViewLayer(t, s, "noun_explorer", 1)
	selected, _ := explorerRegion(t, s, "subjects").Selected()
	if selected.Field("targetRef").DisplayText() != "noun:search.empty" {
		t.Fatalf("empty collection subject %s", selected.Field("targetRef").DisplayText())
	}
}

// On an async host typing only edits text: one search runs after the pause, its
// rows replace the prior ones when they arrive, and an overtaken one is dropped.
func TestExplorerSearchTypesWithoutWaiting(t *testing.T) {
	p, _ := openAsyncPrototype(t)
	mustCreate(t, p.Records(), "task", values.Map{"title": "quartz one"})
	mustCreate(t, p.Records(), "task", values.Map{"title": "quartz two"})
	page, err := p.UI().Open(values.Route{View: "explorer_search"})
	if err != nil {
		t.Fatal(err)
	}
	s := p.UI().Mount(page)
	step := func(ev values.InputEvent) []values.Effect {
		t.Helper()
		next, _, effects, err := p.Step(s, ev, values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 100, Height: 30}})
		if err != nil {
			t.Fatal(err)
		}
		s = next
		return effects
	}
	titles := func() []string {
		var out []string
		for _, row := range explorerRegion(t, s, "results").Nav().Items().Items() {
			out = append(out, row.Title())
		}
		slices.Sort(out)
		return out
	}
	search := func(text string) values.Effect {
		t.Helper()
		var settles []values.Effect
		for _, r := range text {
			effects := step(values.KeyEvent{Key: string(r), Text: string(r)})
			if loads := findEffects(effects, values.EffectPageLoad); len(loads) > 0 {
				t.Fatalf("typing %q searched before the pause", r)
			}
			settles = append(settles, findEffects(effects, values.EffectFilterSettle)...)
		}
		var loads []values.Effect
		for _, settle := range settles {
			loads = append(loads, findEffects(step(settle.AsSettleEvent()), values.EffectPageLoad)...)
		}
		if len(loads) != 1 {
			t.Fatalf("typing %q ran %d searches, want 1", text, len(loads))
		}
		return loads[0]
	}

	step(values.KeyEvent{Key: "space", Text: " "})
	step(execPageLoad(t, p, search("quartz")))
	if got := titles(); !slices.Equal(got, []string{"quartz one", "quartz two"}) {
		t.Fatalf("results after load = %v", got)
	}
	overtaken := search(" one")
	if got := titles(); len(got) != 2 {
		t.Fatalf("prior rows left while the next search runs: %v", got)
	}
	for range " one" {
		step(values.KeyEvent{Key: "backspace"})
	}
	latest := search(" two")
	step(execPageLoad(t, p, latest))
	step(execPageLoad(t, p, overtaken))
	if got := titles(); !slices.Equal(got, []string{"quartz two"}) {
		t.Fatalf("overtaken search replaced the latest: %v", got)
	}
	if in := searchInput(t, s); in.Value() != "quartz two" || in.Cursor() != len("quartz two") || in.Mode() != "insert" {
		t.Fatalf("loads disturbed typing: %q cursor=%d mode=%s", in.Value(), in.Cursor(), in.Mode())
	}
	step(values.CommandEvent{Command: values.Command{Verb: "navigation.jumpBack"}})
	if in := searchInput(t, s); in.Value() != "quartz two" {
		t.Fatalf("refining a search added a jump: back went to %q", in.Value())
	}
}
