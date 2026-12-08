package rendering

import (
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/ui"
)

type mapSettings map[string]string

func (m mapSettings) String(key, fallback string) string {
	if v, ok := m[key]; ok {
		return v
	}
	return fallback
}
func (m mapSettings) Bool(_ string, fallback bool) bool { return fallback }
func (m mapSettings) Int(_ string, fallback int) int    { return fallback }

func themeRecord(id string, raw values.Map) values.Record {
	return values.NewRecord(values.Ref{Kind: "theme", ID: id}, values.Schema{Kind: "theme"}, raw, nil, nil)
}

func TestResolveThemePolarityAwareSignalsAndFocusPresets(t *testing.T) {
	settings := mapSettings{
		"theme":         "default",
		"theme.signals": "default",
		"focus.color":   "theme",
	}
	r := NewWithSettings(settings)
	palette := values.Map{
		"primary":        "accent",
		"secondary":      "magenta",
		"text":           "text",
		"dim":            "muted",
		"surface":        "surface",
		"surface.raised": "surface.focus",
		"border":         "border",
	}
	defaultRec := themeRecord("default", values.Map{
		"name":    "default",
		"mode":    "dark",
		"palette": palette,
		"roles": values.Map{
			"accent":        "#82aaff",
			"magenta":       "#c099ff",
			"text":          "#c8d3f5",
			"muted":         "#959dbf",
			"surface":       "#1e2030",
			"surface.focus": "#2d3352",
			"border":        "#626a93",
			"focus":         "#f59e0b",
			"success":       "#c3e88d",
			"warning":       "#ffc777",
			"error":         "#ff848d",
			"info":          "#86e1fc",
		},
		"signals": []any{"focus", "success", "warning", "error", "info"},
		"signalModes": values.Map{
			"light": values.Map{
				"roles": values.Map{
					"focus":   "#a24a08",
					"success": "#137236",
					"warning": "#855a06",
					"error":   "#b91c1c",
					"info":    "#0369a1",
				},
			},
		},
		"focusPresets": values.Map{
			"dark": values.Map{
				"roles": values.Map{
					"cyan": "#22d3ee",
				},
			},
			"light": values.Map{
				"roles": values.Map{
					"cyan": "#076985",
				},
			},
		},
	})
	lightRec := themeRecord("paper", values.Map{
		"name":    "paper",
		"mode":    "light",
		"palette": palette,
		"roles": values.Map{
			"accent":        "#305e9a",
			"magenta":       "#79579b",
			"text":          "#222b38",
			"muted":         "#5f6b7c",
			"surface":       "#fafbfc",
			"surface.focus": "#e9edf3",
			"border":        "#88919f",
		},
	})
	overrideSignals := themeRecord("custom-signals", values.Map{
		"name":    "custom-signals",
		"mode":    "dark",
		"palette": palette,
		"roles": values.Map{
			"focus":   "#112233",
			"success": "#223344",
			"warning": "#334455",
			"error":   "#445566",
			"info":    "#556677",
		},
		"signals": []any{"focus", "success", "warning", "error", "info"},
	})
	if err := r.SetThemes([]values.Record{defaultRec, lightRec, overrideSignals}, nil); err != nil {
		t.Fatal(err)
	}

	dark := r.Resolve("default")
	light := r.Resolve("paper")
	if got := dark.Color("focus"); got != "#f59e0b" {
		t.Fatalf("dark focus = %s, want #f59e0b", got)
	}
	if got := light.Color("focus"); got != "#a24a08" {
		t.Fatalf("light focus = %s, want #a24a08", got)
	}
	if got := light.Color("success"); got != "#137236" {
		t.Fatalf("light success = %s, want #137236", got)
	}
	if got := light.Color("error"); got != "#b91c1c" {
		t.Fatalf("light error = %s, want #b91c1c", got)
	}

	// Focus presets resolve using polarity-appropriate data-driven focusPresets first.
	settings["focus.color"] = "cyan"
	darkCyan := r.Resolve("default").Color("focus")
	lightCyan := r.Resolve("paper").Color("focus")
	if darkCyan != "#22d3ee" {
		t.Errorf("dark cyan preset = %s, want #22d3ee", darkCyan)
	}
	if lightCyan != "#076985" {
		t.Errorf("light cyan preset = %s, want #076985", lightCyan)
	}
	if darkCyan == lightCyan {
		t.Errorf("light and dark cyan presets collided on %s", lightCyan)
	}

	// Presets not overridden in focusPresets fall back cleanly to ochazuke's polarity-aware presets.
	settings["focus.color"] = "violet"
	if got, want := r.Resolve("default").Color("focus"), ui.DefaultDarkTheme().WithFocusColor("violet").Color("focus"); got != want {
		t.Errorf("dark violet fallback = %s, want %s", got, want)
	}
	if got, want := r.Resolve("paper").Color("focus"), ui.DefaultLightTheme().WithFocusColor("violet").Color("focus"); got != want {
		t.Errorf("light violet fallback = %s, want %s", got, want)
	}

	// Explicit hex values pass through unchanged.
	settings["focus.color"] = "#123456"
	if got := r.Resolve("paper").Color("focus"); got != "#123456" {
		t.Errorf("explicit hex focus = %s, want #123456", got)
	}

	// User theme.signals override without signalModes falls back cleanly to its own roles.
	settings["focus.color"] = "theme"
	settings["theme.signals"] = "custom-signals"
	overridden := r.Resolve("paper")
	if got := overridden.Color("focus"); got != "#112233" {
		t.Errorf("overridden focus = %s, want #112233", got)
	}
	if got := overridden.Color("info"); got != "#556677" {
		t.Errorf("overridden info = %s, want #556677", got)
	}

	// Editing signalModes invalidates the resolved theme version.
	settings["theme.signals"] = "default"
	beforeVersion := r.Resolve("paper").Version
	updatedDefault := themeRecord("default", values.Map{
		"name":    "default",
		"mode":    "dark",
		"palette": palette,
		"roles":   defaultRec.Raw()["roles"],
		"signals": []any{"focus", "success", "warning", "error", "info"},
		"signalModes": values.Map{
			"light": values.Map{
				"roles": values.Map{
					"focus":   "#994400",
					"success": "#137236",
					"warning": "#855a06",
					"error":   "#b91c1c",
					"info":    "#0369a1",
				},
			},
		},
	})
	if err := r.SetThemes([]values.Record{updatedDefault, lightRec, overrideSignals}, nil); err != nil {
		t.Fatal(err)
	}
	afterLight := r.Resolve("paper")
	if afterLight.Color("focus") != "#994400" || afterLight.Version == beforeVersion {
		t.Errorf("signalModes edit failed to update focus/version: focus=%s version=%d (was %d)", afterLight.Color("focus"), afterLight.Version, beforeVersion)
	}
}
