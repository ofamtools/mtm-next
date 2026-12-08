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

	for _, k := range []string{"a", "p", "s"} {
		ev := proto.Actions().Evaluate(values.KeyEvent{Key: k}, palette)
		cmd, ok := ev.Command()
		if ev.Outcome() != values.OutcomeMatched || !ok || cmd.Verb != "picker.search" {
			t.Errorf("palette Evaluate(%q) = %v (%+v, ok=%t), want picker.search", k, ev.Outcome(), cmd, ok)
		}
		palette = prototypeKey(t, proto, palette, k, "")
		paletteRegion(t, palette)
		if toasts := palette.Notifications(); len(toasts) != 0 {
			t.Fatalf("pressing %q in Command Palette emitted unexpected notifications: %+v", k, toasts)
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
