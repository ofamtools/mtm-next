package subsystems_test

import (
	"strings"
	"testing"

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
