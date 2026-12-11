package mtmnext_test

import (
	"encoding/json"
	"os"
	"testing"

	mtmconfig "ofam.dev/mtm-next/internal/config"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/ui/themecheck"
)

// TestNoColourLiterals checks both the Go renderers and their JSON assets.
func TestNoColourLiterals(t *testing.T) {
	set := declaredThemeTokens(t)
	for _, dir := range []string{"subsystems", "cmd"} {
		hits, err := themecheck.Scan(dir, set)
		if err != nil {
			t.Fatal(err)
		}
		for _, h := range hits {
			t.Errorf("%s/%s:%d: %s %s: %s", dir, h.File, h.Line, h.Category, h.Name, h.Text)
		}
	}
}

// TestBuiltinThemesDefineEveryToken: every theme Matomeru offers (each
// ochazuke preset with Matomeru's tones laid over it) defines every colour
// and tone of the token set and nothing unknown, and every tone names the
// theme's colours.
func TestBuiltinThemesDefineEveryToken(t *testing.T) {
	appTones := themecheck.AppTones(mtmconfig.DefaultThemeTokens)
	themes := mtmconfig.BuiltinThemes()
	if len(themes) != len(ui.ThemePresets()) {
		t.Fatalf("built-in themes = %d, presets = %d", len(themes), len(ui.ThemePresets()))
	}
	for name, th := range themes {
		for _, issue := range th.CheckTokens(appTones...) {
			t.Errorf("%s: %s %s %s", name, issue.Kind, issue.Name, issue.Note)
		}
		for _, tone := range appTones {
			if _, ok := th.Tones[tone]; !ok {
				t.Errorf("%s: app tone %s missing", name, tone)
			}
		}
	}
}

// declaredThemeTokens inventories the same declarative roles and tones consumed
// by the renderer. Unknown uses still fail the scanner; declarations live in data.
func declaredThemeTokens(t *testing.T) themecheck.TokenSet {
	t.Helper()
	set := themecheck.DefaultTokenSet(themecheck.AppTones(mtmconfig.DefaultThemeTokens)...)
	content, err := os.ReadFile("subsystems/config/defaults/themes.json")
	if err != nil {
		t.Fatal(err)
	}
	var themes []struct {
		Roles map[string]json.RawMessage `json:"roles"`
		Tones map[string]json.RawMessage `json:"tones"`
	}
	if err := json.Unmarshal(content, &themes); err != nil {
		t.Fatal(err)
	}
	for _, theme := range themes {
		for name := range theme.Roles {
			set.Roles[name] = true
		}
		for name := range theme.Tones {
			set.Tones[name] = true
		}
	}
	return set
}
