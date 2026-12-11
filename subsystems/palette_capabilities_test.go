package subsystems_test

import (
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
)

func TestCommandPaletteDoesNotBindOrRunRecordMutations(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	origin := mixedScreen(t, proto, values.RegionList)
	source, _ := origin.Top().Page().FocusedRegion()
	focused, ok := source.Selected()
	if !ok {
		t.Fatal("expected focused record on origin screen")
	}

	palette := prototypeKey(t, proto, origin, ":", "")
	paletteRegion(t, palette)

	eval := proto.Actions().Evaluate(values.KeyEvent{}, palette)
	for _, binding := range eval.Help() {
		switch binding.Rule.Verb {
		case "record.archive", "record.pin", "record.star":
			t.Errorf("palette Help() unexpectedly bound %q on key %v", binding.Rule.Verb, binding.Keys)
		}
	}

	pickerHintsSetting(t, proto, true)
	// With hints enabled these keys may select command rows or start a
	// multi-key hint. They must never dispatch a record mutation binding.
	for _, k := range []string{"a", "p", "s"} {
		ev := proto.Actions().Evaluate(values.KeyEvent{Key: k}, palette)
		if command, matched := ev.Command(); matched && command.Verb != "picker.chooseHint" {
			t.Errorf("palette key %q dispatched %s instead of a hint", k, command.Verb)
		}
		for _, next := range ev.Screen().Chord().NextKeys() {
			if next.Rule.Verb != "picker.chooseHint" {
				t.Errorf("palette prefix %q offered %s", k, next.Rule.Verb)
			}
		}
	}

	// Opting out keeps ordinary typing in the palette's filter. Running these
	// keys must leave the underlying record untouched.
	pickerHintsSetting(t, proto, false)
	for _, k := range []string{"a", "p", "s"} {
		ev := proto.Actions().Evaluate(values.KeyEvent{Key: k}, palette)
		command, matched := ev.Command()
		if !matched || command.Verb != "picker.search" && command.Verb != "text.insert" {
			t.Fatalf("palette typing %q dispatched %s, want filter input", k, command.Verb)
		}
		palette = prototypeKey(t, proto, palette, k, "")
		paletteRegion(t, palette)
		if toasts := palette.Notifications(); len(toasts) != 0 {
			t.Fatalf("typing %q emitted unexpected notifications: %+v", k, toasts)
		}
	}

	reloaded, err := proto.Records().Load(focused.Ref())
	if err != nil {
		t.Fatalf("load focused record: %v", err)
	}
	if got := reloaded.Field("archiveStatus").DisplayText(); got == "archived" {
		t.Errorf("focused record was archived from Command Palette: %q", got)
	}
	if got := reloaded.Field("pinStatus").DisplayText(); got == "pinned" {
		t.Errorf("focused record was pinned from Command Palette: %q", got)
	}
	if got := reloaded.Field("starStatus").DisplayText(); got == "starred" {
		t.Errorf("focused record was starred from Command Palette: %q", got)
	}
}
