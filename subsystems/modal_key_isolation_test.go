package subsystems_test

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
)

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
	qmPattern := listKeys(t, proto, origin, "/")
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
		{"crossref_picker/filter", listKeys(t, proto, origin, "C", "/"), "text.insert"},
		{"details_modal/filter", listKeys(t, proto, origin, "g", "i", "/"), "text.insert"},
		{"modal.picker/filter", listKeys(t, proto, openEditField(t, proto, alpha, "workStatus"), "/"), "text.insert"},
		{"ref_picker/filter", listKeys(t, proto, openEditField(t, proto, alpha, "parent"), "/"), "text.insert"},
		{"multi_picker/multi-select", openEditField(t, proto, bindingRec, "exceptModes"), "picker.search"},
		{"edit-text/insert", openEditField(t, proto, alpha, "title"), "text.insert"},
		{"paint/paint-text", paintText, "paint.typeChar"},
	}

	for _, tc := range typingCases {
		t.Run("typing/"+tc.name, func(t *testing.T) {
			for _, key := range []string{"g", "p", "a", "s", "q", ":", ";", "?"} {
				ev := proto.Actions().Evaluate(values.KeyEvent{Key: key, Text: key}, tc.screen)
				cmd, ok := ev.Command()
				if ev.Outcome() != values.OutcomeMatched || !ok || cmd.Verb != tc.verb || !ev.Screen().Chord().Idle() {
					t.Fatalf("%s key %q leaked: outcome=%v cmd=%+v chord=%v", tc.name, key, ev.Outcome(), cmd, ev.Screen().Chord().Keys())
				}
			}
		})
	}

	// 2. TextInput normal mode (after Esc inside an edit field): MUST NOT leak
	// g p / g n / g t / g i / g G / : / ; to app, screen, page, or record!
	t.Run("textinput-normal-never-leaks-to-app", func(t *testing.T) {
		editNormal := listKeys(t, proto, openEditField(t, proto, alpha, "title"), "esc")
		for _, seq := range [][]string{{"g", "p"}, {"g", "n"}, {"g", "C"}, {"g", "A"}, {"g", "U"}, {"g", "t"}, {"g", "i"}, {"g", "G"}, {":"}, {";"}} {
			next := listKeys(t, proto, editNormal, seq...)
			if next.Top().Z() != 0 || next.ActiveRoute().View != "edit" {
				t.Fatalf("TextInput normal leaked %v -> view=%s Z=%d", seq, next.ActiveRoute().View, next.Top().Z())
			}
		}
	})

	// 3. Picker browse modes (page_picker, palette, multi_picker-browse, modal.picker, ref_picker):
	// g G / g i / g f / g b / g s / g v / g p MUST NOT escape the modal or stack overlays!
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
			for _, seq := range [][]string{{"g", "G"}, {"g", "i"}, {"g", "f"}, {"g", "b"}, {"g", "s"}, {"g", "v"}, {"g", "p"}, {"g", "U"}} {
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
	badges := listKeys(t, proto, origin, "/", "f")
	config := listKeys(t, proto, badges, "tab")
	for _, tc := range []struct {
		screen values.Screen
		mode   string
	}{{badges, "query-badges"}, {config, "query-config"}} {
		if mode := collectionRegion(t, tc.screen).LocalMode(); mode != tc.mode {
			t.Fatalf("test setup opened in %q, want %q", mode, tc.mode)
		}
		ev := proto.Actions().Evaluate(values.KeyEvent{Key: "g", Text: "g"}, tc.screen)
		cmd, ok := ev.Command()
		if ev.Outcome() != values.OutcomeMatched || !ok || cmd.Verb != "query.edit" ||
			cmd.Args.String("action", "") != "mode" || cmd.Args.String("text", "") != "g" || !ev.Screen().Chord().Idle() {
			t.Fatalf("bare g in %s: outcome=%v command=%+v chord=%v", tc.mode, ev.Outcome(), cmd, ev.Screen().Chord().Keys())
		}
		for _, binding := range ev.Chain().Bindings() {
			if len(binding.Keys) > 1 && binding.Keys[0] == "g" {
				t.Errorf("%s still has live g prefix %v for %s", tc.mode, binding.Keys, binding.Rule.Verb)
			}
		}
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
