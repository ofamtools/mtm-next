package subsystems_test

import (
	"fmt"
	"maps"
	"math"
	"strconv"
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
	slots := strings.Fields("primary secondary text dim surface surface.raised border")
	signals := strings.Fields("focus success warning error info")
	globalDark := proto.Rendering().Resolve("default")
	globalLight := proto.Rendering().Resolve("paper-ink")
	for _, signal := range signals {
		if globalLight.Color(signal) == globalDark.Color(signal) {
			t.Errorf("light global %s (%s) did not adapt from dark global", signal, globalLight.Color(signal))
		}
	}
	modes := map[string]int{}
	for _, name := range names {
		rec := mustLoad(t, proto.Config(), values.Ref{Kind: "theme", ID: name})
		palette, ok := rec.Field("palette").Value.(map[string]any)
		if !ok || len(palette) != 7 {
			t.Fatalf("%s palette = %#v", name, palette)
		}
		mode := rec.Field("mode").DisplayText()
		if name != "default" && name != "quiet" {
			modes[mode]++
		}
		global := globalDark
		globalName := "default"
		if mode == "light" {
			global = globalLight
			globalName = "paper-ink"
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
		for role := range th.Roles {
			if !allowed[th.Color(role)] {
				t.Errorf("%s role %s escapes the seven-slot palette and five signals", name, role)
			}
		}
		if th.Dark != (mode == "dark") {
			t.Errorf("%s mode not applied", name)
		}
		for _, signal := range signals {
			if th.Color(signal) != global.Color(signal) {
				t.Errorf("%s changed global %s", name, signal)
			}
		}
		for _, preset := range strings.Fields("theme amber cyan magenta green coral violet") {
			mustSet(t, mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "focus.color"}), "value", preset)
			focused := proto.Rendering().Resolve(name)
			wantFocus := proto.Rendering().Resolve(globalName).Color("focus")
			if focused.Color("focus") != wantFocus {
				t.Errorf("%s/%s focus = %s, want %s", name, preset, focused.Color("focus"), wantFocus)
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
	// A user record takes the identical pipeline, including polarity-aware global signal isolation.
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
	for _, signal := range signals {
		if custom.Color(signal) != globalLight.Color(signal) {
			t.Errorf("user theme changed %s: got %s, want %s", signal, custom.Color(signal), globalLight.Color(signal))
		}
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

func TestBuiltinThemesWCAGContrast(t *testing.T) {
	t.Parallel()
	proto, _ := openConfiguredPrototype(t, t.TempDir())
	names := strings.Fields("default quiet midnight-slate obsidian-indigo deep-forest carbon-amber nordic-dusk volcanic-ash abyssal-teal velvet-plum graphite-copper pine-shadow storm-blue espresso-dark paper-ink alabaster-sage warm-linen frost-mist")
	fgRoles := strings.Fields("text muted accent magenta focus success warning error info")
	bgRoles := strings.Fields("surface surface.focus")
	focusPresets := strings.Fields("amber cyan magenta green coral violet")
	focusSetting := mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "focus.color"})
	const (
		minTextContrast   = 4.5
		minBorderContrast = 3.0
	)
	for _, name := range names {
		mustSet(t, focusSetting, "value", "theme")
		th := proto.Rendering().Resolve(name)
		for _, fg := range fgRoles {
			fgHex := th.Color(fg)
			for _, bg := range bgRoles {
				bgHex := th.Color(bg)
				ratio := wcagContrastRatio(t, fgHex, bgHex)
				if ratio < minTextContrast {
					t.Errorf("%s: %s (%s) on %s (%s) contrast = %.2f:1, want >= %.1f:1", name, fg, fgHex, bg, bgHex, ratio, minTextContrast)
				}
			}
		}
		borderHex := th.Color("border")
		for _, bg := range bgRoles {
			bgHex := th.Color(bg)
			borderRatio := wcagContrastRatio(t, borderHex, bgHex)
			if borderRatio < minBorderContrast {
				t.Errorf("%s: border (%s) on %s (%s) contrast = %.2f:1, want >= %.1f:1", name, borderHex, bg, bgHex, borderRatio, minBorderContrast)
			}
		}
		for _, preset := range focusPresets {
			mustSet(t, focusSetting, "value", preset)
			focused := proto.Rendering().Resolve(name)
			focusHex := focused.Color("focus")
			for _, bg := range bgRoles {
				bgHex := focused.Color(bg)
				ratio := wcagContrastRatio(t, focusHex, bgHex)
				if ratio < minTextContrast {
					t.Errorf("%s: focus preset %s (%s) on %s (%s) contrast = %.2f:1, want >= %.1f:1", name, preset, focusHex, bg, bgHex, ratio, minTextContrast)
				}
			}
		}
	}
}

func wcagContrastRatio(t *testing.T, fgHex, bgHex string) float64 {
	t.Helper()
	l1 := relativeLuminance(t, fgHex)
	l2 := relativeLuminance(t, bgHex)
	if l1 < l2 {
		l1, l2 = l2, l1
	}
	return (l1 + 0.05) / (l2 + 0.05)
}

func relativeLuminance(t *testing.T, hex string) float64 {
	t.Helper()
	value, err := strconv.ParseUint(strings.TrimPrefix(hex, "#"), 16, 24)
	if err != nil {
		t.Fatalf("invalid hex color %q: %v", hex, err)
	}
	linear := func(channel uint64) float64 {
		c := float64(channel) / 255.0
		if c <= 0.04045 {
			return c / 12.92
		}
		return math.Pow((c+0.055)/1.055, 2.4)
	}
	r := linear((value >> 16) & 0xff)
	g := linear((value >> 8) & 0xff)
	b := linear(value & 0xff)
	return 0.2126*r + 0.7152*g + 0.0722*b
}

func TestTwoLayerThemePickerAppliesLive(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	proto, _ := openConfiguredPrototype(t, dir)
	origin := mountPickerOrigin(t, proto)
	screen := listKeys(t, proto, origin, "g", "C")
	assertRouteLayer(t, screen, "theme_picker", 1)
	if count := collectionRegion(t, screen).Nav().VisibleItems().Len(); count != 18 {
		t.Fatalf("picker has %d themes", count)
	}
	target := values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: 130, Height: 34}}
	before, err := proto.Rendering().Paint(proto.UI().Project(screen), target)
	if err != nil {
		t.Fatal(err)
	}
	beforePlain := rendering.StripEscapes(before.String())
	if !strings.Contains(beforePlain, "● default") || !strings.Contains(beforePlain, "● theme") {
		t.Fatalf("theme picker missing active theme/focus ● indicators:\n%s", beforePlain)
	}
	screen = listKeys(t, proto, screen, "/")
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
	if !strings.Contains(rendering.StripEscapes(after.String()), "● paper-ink") {
		t.Fatalf("applied theme missing ● indicator:\n%s", rendering.StripEscapes(after.String()))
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
		if !strings.Contains(rendering.StripEscapes(after.String()), "● "+preset) {
			t.Fatalf("cycle %d: focus preset %q missing ● indicator:\n%s", i, preset, rendering.StripEscapes(after.String()))
		}
		rgb := previewFocusColor(t, proto.Rendering().Resolve("paper-ink").Color("focus"))
		id := values.RegionViewID(screen.Top().Z(), collectionRegion(t, screen).ID()) + "/selector"
		assertPreviewSample(t, after, id, rgb, "paper-ink", true)
	}
	// Esc closes the Theme Picker overlay cleanly back to Z=0.
	closed := listKeys(t, proto, screen, "esc")
	if closed.Top().Z() != 0 {
		t.Fatalf("Esc did not close theme_picker overlay: Z=%d route=%s", closed.Top().Z(), closed.ActiveRoute().Key())
	}
	reloaded, err := config.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := reloaded.Settings().String("theme", ""); got != "paper-ink" {
		t.Fatalf("persisted theme=%s", got)
	}
	// The registered app verb works from its chord and command palette as a Z=1 overlay.
	assertRouteLayer(t, listKeys(t, proto, origin, "g", "C"), "theme_picker", 1)
	command := listKeys(t, proto, origin, ":", "/")
	command = prototypeKey(t, proto, command, "paste", "app.openThemePicker")
	command = listKeys(t, proto, command, "enter")
	assertRouteLayer(t, command, "palette", 1)
	command = listKeys(t, proto, command, "enter")
	assertRouteLayer(t, command, "theme_picker", 1)
	if escBack := listKeys(t, proto, command, "esc"); escBack.Top().Z() != 0 {
		t.Fatalf("Esc from palette-opened theme_picker stayed at Z=%d", escBack.Top().Z())
	}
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
