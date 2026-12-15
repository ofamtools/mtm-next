package subsystems_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/catalog"
	"ofam.dev/mtm-next/subsystems/values"
)

func focusedLocalID(screen values.Screen) string {
	id := screen.Top().Page().FocusID()
	return id[strings.LastIndex(id, "/")+1:]
}

// Enter on the rail that drives a picker's other pane keeps the picker open,
// brings the follower to the highlighted row and focuses it; Enter there picks.
func TestPickerEnterOnControllerFocusesFollower(t *testing.T) {
	_, p := openPrototypeStore(t)
	task := mustCreate(t, p.Records(), "task", values.Map{"title": "Pick source"})
	target := mustCreate(t, p.Records(), "note", values.Map{"title": "Follower target"})
	mustSet(t, mustLoad(t, p.Config(), values.Ref{Kind: "setting", ID: "relate.defaultKind"}), "value", "related")
	setSetting(t, p, "relate.pickerLayout", "split")
	screen := taskIndexScreen(t, p)

	// Browse: move to another noun with j, then Enter.
	picker := listKeys(t, p, screen, "R", "shift+tab", "j")
	noun, ok := collectionRegion(t, picker).Selected()
	if !ok || focusedLocalID(picker) != "nouns" {
		t.Fatalf("setup: focus %q, selected %v", focusedLocalID(picker), noun.Ref())
	}
	picker = listKeys(t, p, picker, "enter")
	assertViewLayer(t, picker, "crossref_picker", 1)
	if got := focusedLocalID(picker); got != "records" {
		t.Fatalf("Enter on nouns focused %q, want records", got)
	}
	for _, row := range collectionRegion(t, picker).Nav().VisibleItems().Items() {
		if row.Ref().Kind != noun.Ref().ID {
			t.Fatalf("records shows %v after picking %v", row.Ref(), noun.Ref())
		}
	}

	// Filter: Enter commits the filter, the next Enter lands in the follower.
	picker = listKeys(t, p, picker, "shift+tab", "/")
	picker = prototypeKey(t, p, picker, "paste", "noun:note")
	picker = listKeys(t, p, picker, "enter")
	assertViewLayer(t, picker, "crossref_picker", 1)
	if got := focusedLocalID(picker); got != "nouns" {
		t.Fatalf("committing the filter focused %q, want nouns", got)
	}
	picker = listKeys(t, p, picker, "enter")
	assertViewLayer(t, picker, "crossref_picker", 1)
	if selected, ok := collectionRegion(t, picker).Selected(); !ok || focusedLocalID(picker) != "records" || selected.Ref() != target.Ref() {
		t.Fatalf("after filter Enter: focus %q selected %v, want records on %v", focusedLocalID(picker), selected.Ref(), target.Ref())
	}

	// Enter on the follower's record selects and relates it.
	done := listKeys(t, p, picker, "enter")
	assertRouteLayer(t, done, screen.ActiveRoute().Key(), 0)
	wantRelated(t, reload(t, p, task), "related", target)
}

// The rule is data over facts: every overlay picker whose list drives a
// follower gets it, and a full page keeps opening its record.
func TestOverlayControllersFocusFollowerOnEnter(t *testing.T) {
	_, p := openPrototypeStore(t)
	mustCreate(t, p.Records(), "task", values.Map{"title": "Subject"})
	mustCreate(t, p.Records(), "context", values.Map{"title": "Ctx"})
	screen := taskIndexScreen(t, p)
	for _, tc := range []struct {
		view string
		keys []string
	}{{"details_modal", []string{"g", "i"}}, {"contextual_settings", []string{"g", ","}}} {
		modal := listKeys(t, p, screen, tc.keys...)
		assertViewLayer(t, modal, tc.view, 1)
		modal = listKeys(t, p, modal, "enter")
		assertViewLayer(t, modal, tc.view, 1)
		if got := focusedLocalID(modal); got != "details" {
			t.Errorf("%s: Enter focused %q, want details", tc.view, got)
		}
	}

	full := openQueryCollection(t, p, values.Route{View: "classic_context_index"}, "context")
	ev := p.Actions().Evaluate(values.KeyEvent{Key: "enter", Text: "enter"}, full)
	if cmd, _ := ev.Command(); cmd.Verb != "route.open" {
		t.Errorf("full-page picker list Enter ran %q, want route.open", cmd.Verb)
	}
}

// overlayOpeners opens each overlay master-detail page that declares no
// openWith verb. A new such page must be added here: the invariant test fails
// on any discovered page it cannot open.
func overlayOpeners(a, b values.Record) map[string]values.Command {
	return map[string]values.Command{
		"act_picker":      {Verb: "app.actPicker"},
		"crossref_picker": {Verb: "record.pickRelate", Args: values.Args{"from": a.Ref(), "picker": "crossref_picker"}},
		"crossref":        {Verb: "crossref.open", Args: values.Args{"a": a.Ref(), "b": b.Ref(), "view": "crossref"}},
	}
}

// overlayControllerPages discovers every registered overlay page in which one
// region follows another, with the ids of its controller regions.
func overlayControllerPages(t *testing.T) map[string]values.PageConfig {
	t.Helper()
	files, err := filepath.Glob(filepath.Join("ui", "pages", "*.json"))
	if err != nil || len(files) == 0 {
		t.Fatalf("glob pages: %v (%d files)", err, len(files))
	}
	out := map[string]values.PageConfig{}
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var cfg values.PageConfig
		if err := json.Unmarshal(raw, &cfg); err != nil || cfg.Presentation != "overlay" {
			continue
		}
		if slices.ContainsFunc(cfg.Regions, func(r values.RegionConfig) bool { return r.Follows != "" }) {
			out[cfg.ID] = cfg
		}
	}
	return out
}

func followerIDs(page values.Page, controller values.Region) []string {
	var ids []string
	for _, r := range page.Regions() {
		if r.Follows() == controller.ID() && r.Focusable() {
			ids = append(ids, r.ID())
		}
	}
	return ids
}

// TestOverlayControllerEnterInvariant is the behavioural half of the overlay
// Enter invariant, over every discovered overlay master-detail page: Enter on
// a controller region, while browsing and after submitting a filter, focuses the
// follower unless a declared selection action closes the overlay.
func TestOverlayControllerEnterInvariant(t *testing.T) {
	_, p := openPrototypeStore(t)
	bindings, err := catalog.DefaultBindings()
	if err != nil {
		t.Fatal(err)
	}
	a := mustCreate(t, p.Records(), "task", values.Map{"title": "Alpha subject"})
	b := mustCreate(t, p.Records(), "task", values.Map{"title": "Beta subject"})
	for _, task := range []values.Record{a, b} {
		for _, text := range []string{"one", "two"} {
			clipRun(t, p, clipShow(t, p, task), "attachment.create", values.Args{"text": text})
		}
	}
	mustCreate(t, p.Records(), "checklist", values.Map{"title": "Alpha checklist"})
	mustCreate(t, p.Records(), "checklist", values.Map{"title": "Beta checklist"})
	base := taskIndexScreen(t, p)
	openers := overlayOpeners(a, b)
	pages := overlayControllerPages(t)
	for _, want := range []string{"act_picker", "contextual_settings", "crossref_picker", "details_modal", "modal_checklist"} {
		if _, ok := pages[want]; !ok {
			t.Errorf("discovery missed overlay master-detail page %s", want)
		}
	}
	for id, cfg := range pages {
		t.Run(id, func(t *testing.T) {
			open := openers[id]
			if cfg.OpenWith != "" {
				open = values.Command{Verb: cfg.OpenWith}
			}
			if open.Verb == "" {
				t.Fatalf("overlay page %s has a follower but no openWith and no overlayOpeners entry", id)
			}
			opened, _ := collectionEvent(t, p, base, values.CommandEvent{Command: open})
			assertViewLayer(t, opened, id, 1)
			controllers := 0
			for _, region := range opened.Top().Page().Regions() {
				if !region.Focusable() || len(followerIDs(opened.Top().Page(), region)) == 0 {
					continue
				}
				controllers++
				onController := opened
				for range len(cfg.Regions) {
					if onController.Top().Page().FocusID() == region.ID() {
						break
					}
					onController = listKeys(t, p, onController, "shift+tab")
				}
				if got := onController.Top().Page().FocusID(); got != region.ID() {
					t.Fatalf("could not focus controller %s (focus %s)", region.ID(), got)
				}
				assertOnFollower := func(when string, screen values.Screen, picked values.Record, hasPick bool) {
					t.Helper()
					assertViewLayer(t, screen, id, 1)
					page := screen.Top().Page()
					controller, _ := page.RegionByID(region.ID())
					focused, _ := page.FocusedRegion()
					if !slices.Contains(followerIDs(page, controller), focused.ID()) {
						t.Fatalf("%s: Enter on %s focused %s, want a follower", when, region.ID(), focused.ID())
					}
					if followed, ok := page.FollowedRecord(focused); hasPick && (!ok || followed.Ref() != picked.Ref()) {
						t.Fatalf("%s: follower shows %v, want %v", when, followed.Ref(), picked.Ref())
					}
				}

				browse := listKeys(t, p, onController, "j")
				picked, hasPick := collectionRegion(t, browse).Selected()
				enter := values.KeyEvent{Key: "enter", Text: "enter"}
				command, _ := p.Actions().Evaluate(enter, browse).Command()
				after := listKeys(t, p, browse, "enter")
				leftOverlay := after.Top().Z() != browse.Top().Z() || after.Top().Page().Route().View != id
				activatedSelection := leftOverlay && hasPick && command.Verb != "" &&
					slices.ContainsFunc(bindings, func(rule values.BindingRule) bool {
						return rule.Capture && rule.Mode == region.LocalMode() && rule.NounKind == region.NounKind() &&
							rule.Verb == command.Verb && slices.Equal(rule.Keys, []string{"enter"}) &&
							strings.Contains(rule.When, "facts.hasSelection")
					})
				if !activatedSelection {
					assertOnFollower("browse", after, picked, hasPick)
				}

				title := ""
				if hasPick {
					title = picked.Title()
				}
				filtered := listKeys(t, p, browse, "/")
				filtered = prototypeKey(t, p, filtered, "paste", title)
				filtered = listKeys(t, p, filtered, "enter")
				assertViewLayer(t, filtered, id, 1)
				if filtered.Top().Page().FocusID() == region.ID() {
					if activatedSelection {
						continue
					}
					filtered = listKeys(t, p, filtered, "enter")
				}
				assertOnFollower("filter", filtered, values.Record{}, false)
			}
			if controllers == 0 {
				t.Fatalf("%s opened with no focusable controller region", id)
			}
		})
	}
}
