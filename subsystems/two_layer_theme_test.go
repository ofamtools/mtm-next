package subsystems_test

import (
	"fmt"
	"maps"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/config"
	"ofam.dev/mtm-next/subsystems/rendering"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestTwoLayerThemeCatalogAndSignals(t *testing.T) {
	t.Parallel()
	proto, _ := openConfiguredPrototype(t, t.TempDir())
	names := strings.Fields("default quiet midnight-slate obsidian-indigo deep-forest carbon-amber nordic-dusk volcanic-ash abyssal-teal velvet-plum graphite-copper pine-shadow storm-blue espresso-dark paper-ink alabaster-sage warm-linen frost-mist")
	slots := strings.Fields("primary secondary text dim surface surface.raised border selection selection.parked")
	signals := strings.Fields("focus success warning error info")
	global := proto.Rendering().Resolve("default")
	modes := map[string]int{}
	for _, name := range names {
		rec := mustLoad(t, proto.Config(), values.Ref{Kind: "theme", ID: name})
		palette, ok := rec.Field("palette").Value.(map[string]any)
		if !ok || len(palette) != len(slots) {
			t.Fatalf("%s palette = %#v", name, palette)
		}
		mode := rec.Field("mode").DisplayText()
		if name != "default" && name != "quiet" {
			modes[mode]++
		}
		mustSet(t, mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "focus.color"}), "value", "theme")
		th := proto.Rendering().Resolve(name)
		for _, slot := range slots {
			role, _ := palette[slot].(string)
			if role == "" || !strings.HasPrefix(th.Color(role), "#") {
				t.Errorf("%s missing resolved %s: %q", name, slot, th.Color(role))
			}
		}
		allowed := make(map[string]bool)
		for _, role := range palette {
			allowed[th.Color(role.(string))] = true
		}
		for _, signal := range signals {
			allowed[global.Color(signal)] = true
		}
		// The focus signal follows the palette's own role under "theme".
		roles, _ := rec.Raw()["roles"].(map[string]any)
		own, _ := roles["focus"].(string)
		if th.Color("focus") != own {
			t.Errorf("%s focus = %s, want its own role %s", name, th.Color("focus"), own)
		}
		allowed[th.Color("focus")] = true
		for role := range th.Roles {
			if strings.HasPrefix(role, "noun.") || strings.HasPrefix(role, "card.") {
				continue
			}
			if !allowed[th.Color(role)] {
				t.Errorf("%s role %s escapes the palette slots and five signals", name, role)
			}
		}
		if th.Dark != (mode == "dark") {
			t.Errorf("%s mode not applied", name)
		}
		for _, signal := range signals[1:] {
			if th.Color(signal) != global.Color(signal) {
				t.Errorf("%s changed global %s", name, signal)
			}
		}
		for _, preset := range strings.Fields("amber cyan magenta green coral violet") {
			mustSet(t, mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "focus.color"}), "value", preset)
			focused := proto.Rendering().Resolve(name)
			if focused.Color("focus") != global.WithFocusColor(preset).Color("focus") {
				t.Errorf("%s/%s focus varies by palette", name, preset)
			}
			for _, signal := range signals[1:] {
				if focused.Color(signal) != global.Color(signal) {
					t.Errorf("focus changed %s", signal)
				}
			}
		}
	}
	if modes["dark"] != 12 || modes["light"] != 4 {
		t.Fatalf("curated modes = %v", modes)
	}
	if proto.Rendering().Resolve("midnight-slate").Color("accent") == proto.Rendering().Resolve("paper-ink").Color("accent") {
		t.Fatal("palettes do not change colors")
	}
	mustSet(t, mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "focus.color"}), "value", "theme")
	// A user record takes the identical pipeline, including global signal isolation.
	source := mustLoad(t, proto.Config(), values.Ref{Kind: "theme", ID: "paper-ink"})
	raw := source.Raw()
	raw["name"] = "custom-paper"
	roles := maps.Clone(raw["roles"].(map[string]any))
	for _, signal := range signals {
		roles[signal] = "accent"
	}
	raw["roles"] = roles
	if _, err := proto.Config().Create("theme", raw); err != nil {
		t.Fatal(err)
	}
	custom := proto.Rendering().Resolve("custom-paper")
	for _, signal := range signals[1:] {
		if custom.Color(signal) != global.Color(signal) {
			t.Errorf("user theme changed %s", signal)
		}
	}
	if custom.Color("focus") != custom.Color("accent") {
		t.Errorf("user theme focus = %s, want its own role %s", custom.Color("focus"), custom.Color("accent"))
	}
	// Editing the palette is live and changes the renderer cache version.
	before := custom
	rec := mustLoad(t, proto.Config(), values.Ref{Kind: "theme", ID: "custom-paper"})
	palette := maps.Clone(rec.Field("palette").Value.(map[string]any))
	palette["primary"] = "magenta"
	if _, err := rec.Set("palette", palette); err != nil {
		t.Fatal(err)
	}
	after := proto.Rendering().Resolve("custom-paper")
	if before.Color("accent") == after.Color("accent") || before.Version == after.Version {
		t.Fatal("palette edit failed to invalidate resolved theme")
	}
}

func TestTwoLayerThemePickerAppliesLive(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	proto, _ := openConfiguredPrototype(t, dir)
	origin := mountPickerOrigin(t, proto)
	picker := listKeys(t, proto, origin, "g", "p", "/")
	picker = prototypeKey(t, proto, picker, "paste", "Theme & Color Picker")
	screen := listKeys(t, proto, picker, "enter", "enter")
	assertRouteLayer(t, screen, "theme_picker", 0)
	if count := collectionRegion(t, screen).Nav().VisibleItems().Len(); count != 18 {
		t.Fatalf("picker has %d themes", count)
	}
	target := values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: 130, Height: 34}}
	before, err := proto.Rendering().Paint(proto.UI().Project(screen), target)
	if err != nil {
		t.Fatal(err)
	}
	screen = listKeys(t, proto, screen, "/")
	filterKey := proto.Actions().Evaluate(values.KeyEvent{Key: "f", Text: "f"}, screen)
	if cmd, ok := filterKey.Command(); !ok || cmd.Verb != "text.insert" {
		t.Fatalf("f in the theme filter = %s, want text.insert", cmd.Verb)
	}
	screen = prototypeKey(t, proto, screen, "paste", "paper-ink")
	screen = listKeys(t, proto, screen, "enter") // submit filter
	selected, ok := collectionRegion(t, screen).Nav().Selected()
	if !ok || selected.Ref().ID != "paper-ink" {
		t.Fatalf("filter selected %s", selected.Ref())
	}
	preview, err := proto.Rendering().Paint(proto.UI().Project(screen), target)
	if err != nil {
		t.Fatal(err)
	}
	sampleID := fmt.Sprintf("%s/preview/%d/0", values.RegionViewID(screen.Top().Z(), collectionRegion(t, screen).ID()), collectionRegion(t, screen).Nav().Window().Cursor)
	assertPreviewSample(t, preview, sampleID, previewFocusColor(t, proto.Rendering().Resolve("paper-ink").Color("accent")), "primary", true)
	if proto.Config().Settings().String("theme", "") != "default" {
		t.Fatal("preview applied theme before Enter")
	}
	for _, label := range strings.Fields("primary secondary text dim surface surface.raised border focus success warning error info theme amber cyan magenta green coral violet") {
		if !strings.Contains(rendering.StripEscapes(preview.String()), label) {
			t.Errorf("preview lacks %s", label)
		}
	}
	screen, after, _, err := proto.Step(screen, values.KeyEvent{Key: "enter"}, target)
	if err != nil {
		t.Fatal(err)
	}
	if got := proto.Config().Settings().String("theme", ""); got != "paper-ink" {
		t.Fatalf("Enter applied %q; notifications %v", got, screen.Notifications())
	}
	if before.String() == after.String() {
		t.Fatal("theme apply did not restyle frame")
	}
	expected := previewFocusColor(t, proto.Rendering().Resolve("paper-ink").Color("text"))
	if !strings.Contains(after.String(), expected) {
		t.Fatal("frame has no applied palette text color")
	}
	for i, preset := range strings.Fields("amber cyan magenta green coral violet theme") {
		screen, after, _, err = proto.Step(screen, values.KeyEvent{Key: "f"}, target)
		if err != nil {
			t.Fatal(err)
		}
		if got := proto.Config().Settings().String("focus.color", ""); got != preset {
			t.Fatalf("cycle %d: %s want %s", i, got, preset)
		}
		rgb := previewFocusColor(t, proto.Rendering().Resolve("paper-ink").Color("focus"))
		id := values.RegionViewID(screen.Top().Z(), collectionRegion(t, screen).ID()) + "/selector"
		assertPreviewSample(t, after, id, rgb, "paper-ink", true)
	}
	reloaded, err := config.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := reloaded.Settings().String("theme", ""); got != "paper-ink" {
		t.Fatalf("persisted theme=%s", got)
	}
	// The registered app verb works from its chord and command palette.
	assertRouteLayer(t, listKeys(t, proto, origin, "g", "C"), "theme_picker", 0)
	command := listKeys(t, proto, origin, ":", "/")
	command = prototypeKey(t, proto, command, "paste", "app.openThemePicker")
	command = listKeys(t, proto, command, "enter")
	assertRouteLayer(t, command, "palette", 1)
	command = listKeys(t, proto, command, "enter")
	assertRouteLayer(t, command, "theme_picker", 0)
}

func TestTwoLayerThemeScopePalette(t *testing.T) {
	t.Parallel()
	proto, _ := openConfiguredPrototype(t, t.TempDir())
	screen := mountPickerOrigin(t, proto)
	target := values.RenderTarget{Surface: values.SurfaceJSON, Size: values.Size{Width: 100, Height: 30}}
	setting := mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "theme.scopePalettes"})
	for _, overrides := range []values.Map{{"page:portal": "paper-ink"}, {}} {
		mustSet(t, setting, "value", overrides)
		frame, err := proto.Rendering().Paint(proto.UI().Project(screen), target)
		if err != nil {
			t.Fatal(err)
		}
		expected := "default"
		if len(overrides) > 0 {
			expected = "paper-ink"
		}
		if !strings.Contains(frame.String(), `"theme": "`+expected+`"`) {
			t.Fatalf("scope did not resolve to %s: %s", expected, frame.String())
		}
	}
}
