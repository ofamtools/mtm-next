package rendering

import (
	"encoding/json"
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/mtm-next/subsystems/viewtree"
	"ofam.dev/ochazuke/buffer"
	"ofam.dev/ochazuke/layout"
	"ofam.dev/ochazuke/ui"
)

// bundledThemes loads the shipped theme records exactly as the host hands
// them to SetThemes, so these tests read the same data the app draws with.
func bundledThemes(t *testing.T, settings values.SettingsReader) (*Rendering, []string) {
	t.Helper()
	data, err := os.ReadFile("../config/defaults/themes.json")
	if err != nil {
		t.Fatal(err)
	}
	var raw []values.Map
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	records := make([]values.Record, 0, len(raw))
	names := make([]string, 0, len(raw))
	for _, theme := range raw {
		name, _ := theme["name"].(string)
		names = append(names, name)
		records = append(records, values.NewRecord(values.Ref{Kind: "theme", ID: name}, values.Schema{Kind: "theme"}, theme, nil, nil))
	}
	r := NewWithSettings(settings)
	if err := r.SetThemes(records, nil); err != nil {
		t.Fatal(err)
	}
	return r, names
}

func wcagContrast(t *testing.T, a, b string) float64 {
	t.Helper()
	luminance := func(hex string) float64 {
		n, err := strconv.ParseUint(strings.TrimPrefix(hex, "#"), 16, 24)
		if err != nil || len(hex) != 7 {
			t.Fatalf("invalid color %q", hex)
		}
		channel := func(v uint64) float64 {
			c := float64(v) / 255
			if c <= 0.03928 {
				return c / 12.92
			}
			return math.Pow((c+0.055)/1.055, 2.4)
		}
		return 0.2126*channel(n>>16) + 0.7152*channel(n>>8&255) + 0.0722*channel(n&255)
	}
	la, lb := luminance(a), luminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

func TestWorkbenchThemesKeepFocusAndSelectionLegible(t *testing.T) {
	r, names := bundledThemes(t, statusThemeSettings{"ui.dimUnfocused": true})
	if len(names) != 18 {
		t.Fatalf("bundled themes = %d, want 18", len(names))
	}
	for _, name := range names {
		theme := r.Resolve(name)
		focus, surface, raised := theme.Color("focus"), theme.Color("surface"), theme.Color("surface.focus")
		selection, parked := theme.Color("selection"), theme.Color("selection.inactive")
		live, idle := theme.Tone("selected"), theme.Tone("selected.inactive")
		if live.Fg != focus || live.Bg != selection {
			t.Errorf("%s: selected %+v is not focus %s on selection %s", name, live, focus, selection)
		}
		if idle.Bg != parked || idle.Fg == focus || idle == live {
			t.Errorf("%s: selected.inactive %+v reads as the live row", name, idle)
		}
		if surface == raised || raised == selection || selection == surface || parked == selection || parked == raised {
			t.Errorf("%s: surfaces collapse: surface %s, raised %s, selection %s, parked %s", name, surface, raised, selection, parked)
		}
		for label, pair := range map[string][2]string{
			"selected":           {live.Fg, live.Bg},
			"selected.inactive":  {idle.Fg, idle.Bg},
			"focus on surface":   {focus, surface},
			"focus on raised":    {focus, raised},
			"focus on selection": {focus, selection},
		} {
			if ratio := wcagContrast(t, pair[0], pair[1]); ratio < 4.5 {
				t.Errorf("%s: %s contrast %.2f (%s on %s)", name, label, ratio, pair[0], pair[1])
			}
		}
		if got := theme.Tone("panel.focus.bg").Bg; got != raised {
			t.Errorf("%s: panel.focus.bg = %q, want %s", name, got, raised)
		}
		if got := theme.Tone("panel.focus.border"); got.Fg != focus || !got.Bold {
			t.Errorf("%s: panel.focus.border = %+v", name, got)
		}
		if got := theme.Tone("panel.focus.title"); got.Fg != focus || got.Bg != raised || !got.Bold {
			t.Errorf("%s: panel.focus.title = %+v", name, got)
		}
		if !theme.Tone("panel.unfocused").Dim {
			t.Errorf("%s: panel.unfocused does not dim", name)
		}
	}
}

func TestWorkbenchFocusColorHonorsPaletteUnlessPreset(t *testing.T) {
	settings := statusThemeSettings{"focus.color": "theme"}
	r, names := bundledThemes(t, settings)
	own := map[string]string{}
	for _, name := range names {
		own[name] = r.Resolve(name).Color("focus")
	}
	if own["abyssal-teal"] != "#22d3ee" || own["default"] != "#f59e0b" {
		t.Fatalf("theme focus: abyssal-teal %s, default %s", own["abyssal-teal"], own["default"])
	}
	if own["paper-ink"] == own["default"] || wcagContrast(t, own["paper-ink"], "#ffffff") < 4.5 {
		t.Fatalf("paper-ink focus %s is not its own deep role", own["paper-ink"])
	}
	// A palette that declares no focus role falls back to the global layer.
	bare := values.NewRecord(values.Ref{Kind: "theme", ID: "bare"}, values.Schema{Kind: "theme"},
		values.Map{"name": "bare", "mode": "dark", "roles": values.Map{"surface": "#101010"}}, nil, nil)
	global := values.NewRecord(values.Ref{Kind: "theme", ID: "default"}, values.Schema{Kind: "theme"},
		values.Map{"name": "default", "mode": "dark", "signals": []any{"focus"}, "roles": values.Map{"focus": "#f59e0b"}}, nil, nil)
	fallback := NewWithSettings(settings)
	if err := fallback.SetThemes([]values.Record{global, bare}, nil); err != nil {
		t.Fatal(err)
	}
	if got := fallback.Resolve("bare").Color("focus"); got != "#f59e0b" {
		t.Errorf("undeclared focus = %s, want the global #f59e0b", got)
	}
	// A named preset or an explicit hex overrides every palette alike.
	coral := ui.DefaultDarkTheme().WithFocusColor("coral").Color("focus")
	if coral == "" || coral == ui.DefaultDarkTheme().Color("focus") {
		t.Fatalf("coral preset resolves to %q", coral)
	}
	for choice, want := range map[string]string{"coral": coral, "#fb7185": "#fb7185"} {
		settings["focus.color"] = choice
		for _, name := range names {
			theme := r.Resolve(name)
			if got := theme.Color("focus"); got != want {
				t.Errorf("%s/%s: focus = %s, want %s", name, choice, got, want)
			}
			if got := theme.Tone("panel.focus.border").Fg; got != want {
				t.Errorf("%s/%s: panel.focus.border ignores the override: %s", name, choice, got)
			}
		}
	}
}

func workbenchTree(size values.Size) viewtree.ViewTree {
	pane := func(id, text string, focusable bool) ui.ViewNode {
		return ui.ViewNode{ID: id, Kind: ui.KindPanel, Title: id, Box: layout.Constraints{Flex: 1}, Children: []ui.ViewNode{
			{ID: id + "/text", Kind: ui.KindText, Focusable: focusable, Props: map[string]any{"text": text}},
		}}
	}
	root := ui.ViewNode{ID: "root", Kind: ui.KindPanel, Title: "Workbench", Children: []ui.ViewNode{
		{ID: "row", Kind: ui.KindHStack, Children: []ui.ViewNode{pane("active", "live words", true), pane("resting", "calm words", false)}},
	}}
	screen := values.NewScreen(values.NewPage(values.PageSpec{ID: "workbench-test"}), "", size)
	return viewtree.New(root, "active/text", nil, nil, screen)
}

var sgrSequence = regexp.MustCompile("\x1b\\[([0-9;]*)m")

// cellStyle reports the faint attribute and whether the cell at (x, y)
// carries the given foreground or background SGR color.
func cellStyle(t *testing.T, frame values.Frame, x, y int, color string) (faint, colored bool) {
	t.Helper()
	width := frame.Size().Width
	row := buffer.New(width, 1)
	row.SetLine(0, frame.Lines()[y])
	cell := focusCell(row, x, width)
	for _, match := range sgrSequence.FindAllStringSubmatch(cell, -1) {
		params := strings.Split(match[1], ";")
		for i := 0; i < len(params); i++ {
			switch params[i] {
			case "38", "48":
				if i+1 < len(params) && params[i+1] == "2" {
					i += 4
				} else {
					i += 2
				}
			case "2":
				faint = true
			}
		}
	}
	return faint, strings.Contains(cell, color)
}

func TestWorkbenchStyleSettingsShapePanelChrome(t *testing.T) {
	size := values.Size{Width: 60, Height: 9}
	tree := workbenchTree(size)
	for _, tc := range []struct {
		name            string
		settings        statusThemeSettings
		glow, dimmed    bool
		wantPanelTones  int
		wantUnfocusTone bool
	}{
		{name: "workbench default", settings: statusThemeSettings{"theme": "abyssal-teal"}, glow: true, dimmed: false, wantPanelTones: 3, wantUnfocusTone: false},
		{name: "classic", settings: statusThemeSettings{"theme": "abyssal-teal", "ui.style": "classic"}},
		{name: "with dimming", settings: statusThemeSettings{"theme": "abyssal-teal", "ui.dimUnfocused": true}, glow: true, dimmed: true, wantPanelTones: 3, wantUnfocusTone: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, _ := bundledThemes(t, tc.settings)
			theme := r.Resolve("")
			tones := 0
			for _, tone := range panelFocusTones {
				if _, ok := theme.Tones[tone]; ok {
					tones++
				}
			}
			_, unfocused := theme.Tones[panelUnfocusedTone]
			if tones != tc.wantPanelTones || unfocused != tc.wantUnfocusTone {
				t.Fatalf("panel tones = %d, panel.unfocused = %v", tones, unfocused)
			}
			frame, err := r.Paint(tree, values.RenderTarget{Surface: values.SurfaceTerminal, Size: size})
			if err != nil {
				t.Fatal(err)
			}
			focus, raised := rgbSGR(t, "38", theme.Color("focus")), rgbSGR(t, "48", theme.Color("surface.focus"))
			active, _ := frame.Layout().RectOf("active")
			resting, _ := frame.Layout().RectOf("resting")
			outer, _ := frame.Layout().RectOf("root")
			if active.W < 4 || resting.W < 4 {
				t.Fatalf("panes not laid out: %+v %+v", active, resting)
			}
			// The innermost focused panel glows: border, title and interior.
			if _, border := cellStyle(t, frame, active.X, active.Y+1, focus); border != tc.glow {
				t.Errorf("active border in focus color = %v, want %v", border, tc.glow)
			}
			if _, title := cellStyle(t, frame, active.X+2, active.Y, raised); title != tc.glow {
				t.Errorf("active title on the raised surface = %v, want %v", title, tc.glow)
			}
			if _, wash := cellStyle(t, frame, active.X+active.W-2, active.Y+active.H-2, raised); wash != tc.glow {
				t.Errorf("active interior on the raised surface = %v, want %v", wash, tc.glow)
			}
			// Only the innermost panel takes the glow; its parent keeps a plain frame.
			if _, parent := cellStyle(t, frame, outer.X+outer.W-1, outer.Y+outer.H-1, raised); parent {
				t.Error("outer panel border drew the raised surface")
			}
			if _, wash := cellStyle(t, frame, resting.X+resting.W-2, resting.Y+resting.H-2, raised); wash {
				t.Error("unfocused panel drew the raised surface")
			}
			// Sibling panels without the focus dim; the active pane never does.
			if faint, _ := cellStyle(t, frame, resting.X+2, resting.Y+1, focus); faint != tc.dimmed {
				t.Errorf("unfocused pane faint = %v, want %v", faint, tc.dimmed)
			}
			if faint, _ := cellStyle(t, frame, active.X+2, active.Y+1, focus); faint {
				t.Error("focused pane content is dimmed")
			}
		})
	}
}

func TestWorkbenchSettingsInvalidateTheme(t *testing.T) {
	settings := statusThemeSettings{}
	r, _ := bundledThemes(t, settings)
	seen := map[uint64]string{}
	for _, step := range []struct {
		name  string
		style string
		dim   bool
	}{{"workbench", "workbench", true}, {"no dimming", "workbench", false}, {"classic", "classic", true}} {
		settings["ui.style"], settings["ui.dimUnfocused"] = step.style, step.dim
		version := r.Resolve("default").Version
		if other, dup := seen[version]; dup {
			t.Errorf("%s shares theme version with %s", step.name, other)
		}
		seen[version] = step.name
	}
}
