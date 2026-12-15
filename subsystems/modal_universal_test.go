package subsystems_test

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
)

func TestModalUniversalMotions(t *testing.T) {
	t.Parallel()
	p, origin, alpha, beta := modalLockTasksFixture(t)
	for _, tc := range []struct {
		name string
		view string
		open func(*testing.T) values.Screen
	}{
		{"picker", "modal.picker", func(t *testing.T) values.Screen { return openEditField(t, p, alpha, "workStatus") }},
		{"open-page", "page_picker", func(t *testing.T) values.Screen { return listKeys(t, p, origin, "g", "p") }},
		{"theme-picker", "theme_picker", func(t *testing.T) values.Screen {
			return commandCollection(t, p, origin, "route.push", values.Args{"view": "theme_picker"})
		}},
		{"help", "help", func(t *testing.T) values.Screen { return listKeys(t, p, origin, "?") }},
		{"act-actions", "act_picker", func(t *testing.T) values.Screen { return listKeys(t, p, origin, ";") }},
		{"choose-command", "palette", func(t *testing.T) values.Screen { return listKeys(t, p, origin, ":") }},
		{"crossref", "crossref", func(t *testing.T) values.Screen {
			return commandCollection(t, p, origin, "crossref.open", values.Args{
				"a": alpha.Ref(), "b": beta.Ref(), "view": "crossref",
			})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			screen := tc.open(t)
			assertViewLayer(t, screen, tc.view, 1)
			last := collectionRegion(t, screen).Nav().VisibleItems().Len() - 1
			if last < 1 {
				t.Fatalf("need multiple selectable rows, got %d", last+1)
			}
			for _, motion := range []struct {
				keys string
				want int
			}{
				{"G", last}, {"g g", 0}, {"j", 1}, {"k", 0},
				{"down", 1}, {"up", 0}, {"ctrl+d", -1}, {"ctrl+u", 0},
				{"pgdn", -1}, {"pgup", 0},
			} {
				screen = listKeys(t, p, screen, strings.Fields(motion.keys)...)
				assertViewLayer(t, screen, tc.view, 1)
				got := collectionRegion(t, screen).Nav().Window().Cursor
				if (motion.want < 0 && got <= 0) || (motion.want >= 0 && got != motion.want) {
					t.Fatalf("%s moved to row %d, want row %d (negative means any forward move)", motion.keys, got, motion.want)
				}
			}
		})
	}
}

func TestModalUniversalIntrospection(t *testing.T) {
	t.Parallel()
	p, origin, alpha, beta := modalLockTasksFixture(t)
	picker := openEditField(t, p, alpha, "workStatus")
	help := listKeys(t, p, picker, "?")
	assertViewLayer(t, help, "help", 2)
	closed := listKeys(t, p, help, "?")
	assertRouteLayer(t, closed, picker.ActiveRoute().Key(), 1)

	help = listKeys(t, p, closed, "?")
	baseTabs := topViews(help)
	activeTab := help.Tabs().Active()
	baseFocus := help.Layers()[0].Page().FocusID()
	for _, seq := range []string{"g p", "g G", "g f", "g B", "tab", "ctrl+q"} {
		if seq == "tab" {
			eval := p.Actions().Evaluate(values.KeyEvent{Key: seq}, help)
			if cmd, ok := eval.Command(); ok && cmd.Verb != "ui.commands.choose" {
				t.Fatalf("Help Tab resolved outside the command row: %+v", cmd)
			}
		}
		next := listKeys(t, p, help, strings.Fields(seq)...)
		if seq != "tab" && (next.ActiveRoute().Key() != help.ActiveRoute().Key() || next.Top().Z() != help.Top().Z()) {
			t.Fatalf("%s left Help for %s at layer %d", seq, next.ActiveRoute().Key(), next.Top().Z())
		}
		if next.Tabs().Active() != activeTab || !slices.Equal(topViews(next), baseTabs) ||
			next.Layers()[0].Page().FocusID() != baseFocus {
			t.Fatalf("%s changed background tabs or focus while Help was open", seq)
		}
	}
	selected, ok := collectionRegion(t, help).Selected()
	if !ok || selected.Field("verb").DisplayText() == "" {
		t.Fatal("Help did not select a verb")
	}
	act := listKeys(t, p, help, ";")
	assertViewLayer(t, act, "act_picker", 3)
	context := actPickerRegion(t, act, "context")
	if !slices.ContainsFunc(context.Nav().VisibleItems().Items(), func(row values.Record) bool {
		ref, _ := row.Field("ref").AsRef()
		return ref == selected.Ref()
	}) {
		t.Fatalf("Act Picker context does not include focused Help row %s", selected.Ref())
	}

	crossref := commandCollection(t, p, origin, "crossref.open", values.Args{
		"a": alpha.Ref(), "b": beta.Ref(), "view": "crossref",
	})
	for _, source := range []values.Screen{picker, help, act, crossref} {
		row, ok := collectionRegion(t, source).Selected()
		if !ok {
			t.Fatalf("%s lacks a focused row", source.ActiveRoute().View)
		}
		details := listKeys(t, p, source, "g", "i")
		assertViewLayer(t, details, "details_modal", source.Top().Z()+1)
		show, _ := details.Top().Page().RegionByID(details.ActiveRoute().Key() + "/details")
		inspected, _ := show.Selected()
		if show.ViewKey() != "show" || inspected.Ref() != row.Ref() {
			t.Fatalf("g i from %s opened %s in %s, want %s in show",
				source.ActiveRoute().View, inspected.Ref(), show.ViewKey(), row.Ref())
		}
	}
}

func TestModalUniversalTyping(t *testing.T) {
	t.Parallel()
	p, origin, _, _ := modalLockTasksFixture(t)
	pattern := listKeys(t, p, origin, "g", "f")
	pattern = selectQueryBadge(t, p, pattern, "f", "title")
	pattern = listKeys(t, p, pattern, "space", "ctrl+n", "esc", "i")
	for _, tc := range []struct {
		mode   string
		screen values.Screen
		text   func(*testing.T, values.Screen) string
	}{
		{"insert", listKeys(t, p, origin, "g", "p", "/"), func(t *testing.T, screen values.Screen) string {
			input, _ := collectionRegion(t, screen).Input()
			return input.Value()
		}},
		{"query-input", listKeys(t, p, origin, "g", "f", "/"), func(t *testing.T, screen values.Screen) string {
			return queryDraftAt(t, screen).Terms()
		}},
		{"query-pattern", pattern, func(t *testing.T, screen values.Screen) string {
			return queryDraftAt(t, screen).PatternText()
		}},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			const want = "?;gijk"
			screen := tc.screen
			for _, r := range want {
				screen = listKeys(t, p, screen, string(r))
				assertRouteLayer(t, screen, tc.screen.ActiveRoute().Key(), tc.screen.Top().Z())
				if !screen.Chord().Idle() {
					t.Fatalf("typing %q started chord %v", r, screen.Chord().Keys())
				}
			}
			if got := tc.text(t, screen); got != want {
				t.Fatalf("typed text = %q, want %q", got, want)
			}
		})
	}
}

func TestModalUniversalIntrospectionOptOut(t *testing.T) {
	t.Parallel()
	p, origin, _, _ := modalLockTasksFixture(t)
	setSetting(t, p, "modal.universalIntrospection", false)
	act := listKeys(t, p, origin, ";")
	assertViewLayer(t, act, "act_picker", 1)
	for _, seq := range []string{"?", ";", "g i", "G"} {
		screen := listKeys(t, p, act, strings.Fields(seq)...)
		assertRouteLayer(t, screen, act.ActiveRoute().Key(), 1)
		if got, want := collectionRegion(t, screen).Nav().Window().Cursor, collectionRegion(t, act).Nav().Window().Cursor; got != want {
			t.Fatalf("disabled %q changed the cursor from %d to %d", seq, want, got)
		}
	}
	moved := listKeys(t, p, act, "j")
	if collectionRegion(t, moved).Nav().Window().Cursor == collectionRegion(t, act).Nav().Window().Cursor {
		t.Fatal("opt-out disabled existing Act Picker motion")
	}
	help := listKeys(t, p, origin, "?")
	assertViewLayer(t, help, "help", 1)
}
