package subsystems_test

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

func assertPickerKeyIsolation(t *testing.T, p *subsystems.Prototype, picker values.Screen) {
	t.Helper()
	base := picker.Layers()[0].Page()
	baseLeaf, baseFocus := base.FocusedLeaf()
	baseTabs := topViews(picker)
	rev := p.Records().Reader().Rev()
	for _, seq := range []string{
		"o", "O", "e", "Z", "S", "C", "g c", "g S", "g r", "g p", "g l", "g t", "g T",
		"g w", "g G", "g f", "g B", "g a", "g @", "g #", "[", "]", ":", "!", "|",
		"ctrl+w", "ctrl+o", "ctrl+i", "ctrl+s", "ctrl+q", "alt+a", "alt+p", "+", "-", "~", ".", "b", "B", "n",
	} {
		next := picker
		for _, key := range strings.Fields(seq) {
			ev := values.KeyEvent{Key: key}
			if len(key) == 1 {
				ev.Text = key
			}
			before := next
			eval := p.Actions().Evaluate(ev, before)
			command, _ := eval.Command()
			var effects []values.Effect
			next, effects = collectionEvent(t, p, before, ev)
			if eval.PassThrough() || slices.ContainsFunc(effects, func(fx values.Effect) bool {
				return fx.Kind == "pty.send" || fx.Kind == "pty.spawn"
			}) {
				t.Fatalf("%q leaked input: %v, effects %v", seq, eval.Outcome(), effects)
			}
			if next.Top().Z() != picker.Top().Z() || next.ActiveRoute().Key() != picker.ActiveRoute().Key() {
				t.Fatalf("%q escaped picker to %s at Z=%d (verb %s)", seq, next.ActiveRoute().Key(), next.Top().Z(), command.Verb)
			}
			got := next.Layers()[0].Page()
			gotLeaf, gotFocus := got.FocusedLeaf()
			if !slices.Equal(topViews(next), baseTabs) || next.Tabs().Active() != picker.Tabs().Active() ||
				next.ActiveProject() != picker.ActiveProject() || got.Route().Key() != base.Route().Key() ||
				got.FocusID() != base.FocusID() || gotLeaf.Route().Key() != baseLeaf.Route().Key() ||
				gotFocus.Ref() != baseFocus.Ref() || gotFocus.LocalMode() != baseFocus.LocalMode() ||
				gotFocus.Nav().Window() != baseFocus.Nav().Window() ||
				gotFocus.Nav().Filter().Query != baseFocus.Nav().Filter().Query ||
				next.TerminalInputPane() != "" || p.Records().Reader().Rev() != rev {
				t.Fatalf("%q mutated the base page, terminal, tabs or store (verb %s)", seq, command.Verb)
			}
		}
	}
}

func TestNoKeyLeakOnGInAnyModalOrTextInput(t *testing.T) {
	t.Parallel()
	proto, origin, alpha, _ := modalLockTasksFixture(t)
	bindingSet, err := proto.Config().Query(values.QuerySpec{Kind: "binding"})
	if err != nil || bindingSet.Empty() {
		t.Fatalf("query bindings: %v", err)
	}
	bindingRec, _ := bindingSet.First()

	// 1. Typing modes: pressing 'g' (and every other printable char) must be
	// consumed directly by the input/filter — never starting a chord or escaping.
	qmPattern := listKeys(t, proto, origin, "g", "f")
	qmPattern = typeQueryBadgeFilter(t, proto, qmPattern, "title")
	qmPattern = listKeys(t, proto, qmPattern, "ctrl+n", "space", "ctrl+n", "l", "l", "space")

	paintScreen := commandCollection(t, proto, origin, "paint.open", nil)
	paintText := listKeys(t, proto, paintScreen, "i")

	typingCases := []struct {
		name   string
		screen values.Screen
		verb   string
	}{
		{"query_modal/query-input", listKeys(t, proto, origin, "g", "f", "/"), "query.edit"},
		{"query_modal/query-pattern", qmPattern, "query.edit"},
		{"page_picker/filter", listKeys(t, proto, origin, "g", "p", "/"), "text.insert"},
		{"palette/filter", listKeys(t, proto, origin, ":", "/"), "text.insert"},
		{"act_picker/filter", listKeys(t, proto, origin, ";", "/"), "text.insert"},
		{"theme_picker/filter", listKeys(t, proto, origin, "g", "C", "/"), "text.insert"},
		{"noun_picker/filter", listKeys(t, proto, origin, "C", "/"), "text.insert"},
		{"details_modal/filter", listKeys(t, proto, origin, "g", "i", "/"), "text.insert"},
		{"modal.picker/filter", listKeys(t, proto, openEditField(t, proto, alpha, "workStatus"), "/"), "text.insert"},
		{"ref_picker/filter", listKeys(t, proto, openEditField(t, proto, alpha, "parent"), "/"), "text.insert"},
		{"edit-text/insert", openEditField(t, proto, alpha, "title"), "text.insert"},
		{"paint/paint-text", paintText, "paint.typeChar"},
	}

	for _, tc := range typingCases {
		t.Run("typing/"+tc.name, func(t *testing.T) {
			for _, key := range []string{"g", "e", "i", "j", "k", "p", "a", "s", "q", ":", ";", "?"} {
				ev := proto.Actions().Evaluate(values.KeyEvent{Key: key, Text: key}, tc.screen)
				cmd, ok := ev.Command()
				if ev.Outcome() != values.OutcomeMatched || !ok || cmd.Verb != tc.verb || !ev.Screen().Chord().Idle() {
					t.Fatalf("%s key %q leaked: outcome=%v cmd=%+v chord=%v", tc.name, key, ev.Outcome(), cmd, ev.Screen().Chord().Keys())
				}
			}
		})
	}

	// Multi-select filters as the user types. Switches can take the complete
	// chord, and other printable keys stay with that picker.
	t.Run("typing/multi_picker/multi-select", func(t *testing.T) {
		multi := openEditField(t, proto, bindingRec, "exceptModes")
		for _, key := range []string{"e", "i", "j", "k", "p", "a", "s", "q", ":", ";", "?"} {
			ev := proto.Actions().Evaluate(values.KeyEvent{Key: key, Text: key}, multi)
			cmd, ok := ev.Command()
			if ev.Outcome() != values.OutcomeMatched || !ok || cmd.Verb != "picker.search" || !ev.Screen().Chord().Idle() {
				t.Fatalf("multi-select key %q leaked: outcome=%v cmd=%+v chord=%v", key, ev.Outcome(), cmd, ev.Screen().Chord().Keys())
			}
		}

		pending := listKeys(t, proto, multi, "g")
		if !slices.Equal(pending.Chord().Keys(), []string{"g"}) {
			t.Fatalf("g started chord %v, want [g]", pending.Chord().Keys())
		}
		switched := listKeys(t, proto, pending, "e")
		assertViewLayer(t, switched, "modal.picker", 2)
		if mode := collectionRegion(t, switched).LocalMode(); mode != "view-switches" {
			t.Fatalf("g e opened %q, want Switches", mode)
		}

		timedOut, _ := collectionEvent(t, proto, pending, values.TimeoutEvent{Token: pending.Chord().Token()})
		assertViewLayer(t, timedOut, "multi_picker", 1)
		if got := collectionRegion(t, timedOut).Nav().Filter().Query; got != "g" || !timedOut.Chord().Idle() {
			t.Fatalf("timeout left filter %q and chord %v, want literal g and no chord", got, timedOut.Chord().Keys())
		}
		unmatched := listKeys(t, proto, pending, "p")
		assertViewLayer(t, unmatched, "multi_picker", 1)
		if got := collectionRegion(t, unmatched).Nav().Filter().Query; got != "gp" || !unmatched.Chord().Idle() {
			t.Fatalf("unmatched g p left filter %q and chord %v, want literal gp and no chord", got, unmatched.Chord().Keys())
		}
	})

	// 2. TextInput normal mode (after Esc inside an edit field): MUST NOT leak
	// g p / g n / g t / g i / g G / : / ; to app, screen, page, or record!
	t.Run("textinput-normal-never-leaks-to-app", func(t *testing.T) {
		editNormal := listKeys(t, proto, openEditField(t, proto, alpha, "title"), "esc")
		for _, seq := range [][]string{{"g", "e"}, {"g", "p"}, {"g", "n"}, {"g", "C"}, {"g", "A"}, {"g", "U"}, {"g", "t"}, {"g", "i"}, {"g", "G"}, {":"}, {";"}} {
			next := listKeys(t, proto, editNormal, seq...)
			if next.Top().Z() != 0 || next.ActiveRoute().View != "edit" {
				t.Fatalf("TextInput normal leaked %v -> view=%s Z=%d", seq, next.ActiveRoute().View, next.Top().Z())
			}
		}
	})

	// 3. Picker browse modes (page_picker, palette, multi_picker-browse, modal.picker, ref_picker):
	// Background chords must leave the active picker on top.
	browseCases := []struct {
		name   string
		screen values.Screen
		view   string
	}{
		{"page_picker", listKeys(t, proto, origin, "g", "p"), "page_picker"},
		{"palette", listKeys(t, proto, origin, ":"), "palette"},
		{"modal.picker", openEditField(t, proto, alpha, "workStatus"), "modal.picker"},
		{"ref_picker", openEditField(t, proto, alpha, "parent"), "ref_picker"},
		{"multi_picker-browse", listKeys(t, proto, openEditField(t, proto, bindingRec, "exceptModes"), "esc"), "multi_picker"},
	}

	for _, tc := range browseCases {
		t.Run("picker-browse/"+tc.name, func(t *testing.T) {
			for _, seq := range [][]string{{"g", "G"}, {"g", "f"}, {"g", "B"}, {"g", "b"}, {"g", "s"}, {"g", "v"}, {"g", "p"}, {"g", "U"}, {"ctrl+q"}} {
				next := listKeys(t, proto, tc.screen, seq...)
				if next.Top().Z() != 1 || next.ActiveRoute().View != tc.view {
					t.Fatalf("%s browse leaked %v -> view=%s Z=%d", tc.name, seq, next.ActiveRoute().View, next.Top().Z())
				}
			}
		})
	}
}

func TestModalKeyIsolation(t *testing.T) {
	t.Parallel()
	proto, origin, _, _ := modalLockTasksFixture(t)
	badges := listKeys(t, proto, origin, "g", "f", "f")
	config := listKeys(t, proto, badges, "tab")
	for _, tc := range []struct {
		screen values.Screen
		mode   string
	}{{badges, "query-badges"}, {config, "query-config"}} {
		if mode := collectionRegion(t, tc.screen).LocalMode(); mode != tc.mode {
			t.Fatalf("test setup opened in %q, want %q", mode, tc.mode)
		}
		pending := proto.Actions().Evaluate(values.KeyEvent{Key: "g", Text: "g"}, tc.screen)
		if pending.Outcome() != values.OutcomePending || !slices.Equal(pending.Screen().Chord().Keys(), []string{"g"}) {
			t.Fatalf("g in %s: outcome=%v chord=%v", tc.mode, pending.Outcome(), pending.Screen().Chord().Keys())
		}
		for _, binding := range pending.Chain().Bindings() {
			if len(binding.Keys) > 1 && binding.Keys[0] == "g" && !slices.Equal(binding.Keys, []string{"g", "i"}) && !slices.Equal(binding.Keys, []string{"g", "e"}) {
				t.Errorf("%s has a background g prefix %v for %s", tc.mode, binding.Keys, binding.Rule.Verb)
			}
		}
		if inspected := listKeys(t, proto, tc.screen, "g", "i"); inspected.Top().Z() != 2 || inspected.ActiveRoute().View != "details_modal" {
			t.Errorf("g i in %s reached %s at Z=%d", tc.mode, inspected.ActiveRoute().View, inspected.Top().Z())
		}
		switches := listKeys(t, proto, tc.screen, "g", "e")
		assertViewLayer(t, switches, "modal.picker", 2)
		if mode := collectionRegion(t, switches).LocalMode(); mode != "view-switches" {
			t.Errorf("g e in %s opened %q, want Switches", tc.mode, mode)
		}
		timedOut := values.TimeoutEvent{Token: pending.Screen().Chord().Token()}
		grouped, _ := collectionEvent(t, proto, pending.Screen(), timedOut)
		if !grouped.Chord().Idle() || queryDraftAt(t, grouped).Mode() != values.QueryGroup {
			t.Errorf("g fallback in %s did not group: outcome mode=%v chord=%v", tc.mode, queryDraftAt(t, grouped).Mode(), grouped.Chord().Keys())
		}
	}
	setSetting(t, proto, "modal.universalIntrospection", false)
	pending := proto.Actions().Evaluate(values.KeyEvent{Key: "g", Text: "g"}, badges)
	if pending.Outcome() != values.OutcomePending {
		t.Fatalf("expected g to offer the Switches chord, got %v", pending.Outcome())
	}
	for _, binding := range pending.Chain().Bindings() {
		if len(binding.Keys) > 1 && binding.Keys[0] == "g" && !slices.Equal(binding.Keys, []string{"g", "e"}) {
			t.Errorf("opting out retained background chord %v for %s", binding.Keys, binding.Rule.Verb)
		}
	}
	grouped, _ := collectionEvent(t, proto, pending.Screen(), values.TimeoutEvent{Token: pending.Screen().Chord().Token()})
	if !grouped.Chord().Idle() || queryDraftAt(t, grouped).Mode() != values.QueryGroup {
		t.Fatal("bare g did not group after the remaining Switches chord timed out")
	}
}

func TestTwoPanePickerModalLAndRightFocusFollower(t *testing.T) {
	t.Parallel()
	proto, origin, _, _ := modalLockTasksFixture(t)
	// Disable picker hint keys so graphic keys like "l" would trigger picker.search
	// if list.focusFollower didn't capture them on mode "picker".
	setSetting(t, proto, "picker.hintKeys", false)
	setSetting(t, proto, "explorer.crossref.pickerLayout", "split")

	cases := []struct {
		name     string
		openKeys []string
		wantView string
		leftID   string
		follower string
	}{
		{"details_modal", []string{"g", "i"}, "details_modal", "context", "details"},
		{"crossref_picker", []string{"C"}, "crossref_picker", "nouns", "records"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			modal := listKeys(t, proto, origin, tc.openKeys...)
			assertViewLayer(t, modal, tc.wantView, 1)
			for _, moveKey := range []string{"l", "right"} {
				moved := listKeys(t, proto, modal, moveKey)
				focused, ok := moved.Top().Page().FocusedRegion()
				if !ok {
					t.Fatalf("%s (%s): no focused region", tc.name, moveKey)
				}
				if !strings.HasSuffix(focused.ID(), "/"+tc.follower) {
					t.Fatalf("%s (%s): focus = %q, want follower %q (must not type into left filter)", tc.name, moveKey, focused.ID(), tc.follower)
				}
				if left, ok := moved.Top().Page().RegionByID(moved.Top().Page().Route().Key() + "/" + tc.leftID); ok {
					if _, hasInput := left.Input(); hasInput {
						t.Fatalf("%s (%s): left region unexpectedly opened filter input", tc.name, moveKey)
					}
				}
			}
		})
	}
}

func TestBindingReloadAndAppUpgradeActions(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	origin := mountPickerOrigin(t, proto)

	// 1. binding.reload runs via command and g B shortcut, reloading config & notifying.
	reloaded := listKeys(t, proto, origin, "g", "B")
	if !slices.ContainsFunc(reloaded.Notifications(), func(n values.Toast) bool {
		return strings.Contains(strings.ToLower(n.Message), "reloaded")
	}) {
		t.Fatalf("g B did not emit reload toast: %+v", reloaded.Notifications())
	}

	// 2. app.upgrade emits EffectUpgrade via g U (default "auto") and explicit binary arg ("mtm").
	_, fxAuto := collectionEvent(t, proto, origin, values.CommandEvent{Command: values.Command{Verb: "app.upgrade"}})
	if !slices.ContainsFunc(fxAuto, func(e values.Effect) bool {
		return e.Kind == values.EffectUpgrade && values.Args(e.Payload).String("binary", "") == "auto"
	}) {
		t.Fatalf("app.upgrade did not emit EffectUpgrade(auto): %+v", fxAuto)
	}

	_, fxSwitch := collectionEvent(t, proto, origin, values.CommandEvent{Command: values.Command{
		Verb: "app.upgrade",
		Args: values.Args{"binary": "mtm", "skipDaemon": true},
	}})
	if !slices.ContainsFunc(fxSwitch, func(e values.Effect) bool {
		a := values.Args(e.Payload)
		return e.Kind == values.EffectUpgrade && a.String("binary", "") == "mtm" && a.Bool("skipDaemon", false)
	}) {
		t.Fatalf("app.upgrade(mtm) did not emit expected payload: %+v", fxSwitch)
	}
}
