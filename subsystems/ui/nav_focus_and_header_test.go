package ui

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func TestThemeSelectionLuminanceLadders(t *testing.T) {
	raw, err := os.ReadFile("../config/defaults/themes.json")
	if err != nil {
		t.Fatal(err)
	}
	var themes []struct {
		Name, Mode string
		Roles      map[string]string
	}
	if err = json.Unmarshal(raw, &themes); err != nil {
		t.Fatal(err)
	}
	rgb := func(raw string) [3]int {
		var r, g, b int
		if n, err := fmt.Sscanf(raw, "#%02x%02x%02x", &r, &g, &b); err != nil || n != 3 {
			t.Fatalf("color %q: %v", raw, err)
		}
		return [3]int{r, g, b}
	}
	for _, theme := range themes {
		t.Run(theme.Name, func(t *testing.T) {
			surface, focus, parked, selected, card := rgb(theme.Roles["surface"]), rgb(theme.Roles["surface.focus"]), rgb(theme.Roles["selection.inactive"]), rgb(theme.Roles["selection"]), rgb(theme.Roles["card.focus.bg"])
			direction := 1
			if theme.Mode == "light" {
				direction = -1
			}
			for c := range 3 {
				if direction*(focus[c]-surface[c]) <= 0 || direction*(parked[c]-focus[c]) <= 0 || direction*(selected[c]-parked[c]) <= 0 {
					t.Errorf("channel %d ladder: %v < %v < %v < %v (direction %d)", c, surface, focus, parked, selected, direction)
				}
				if lift := direction * (selected[c] - focus[c]); lift < 30 {
					t.Errorf("selection channel %d lift %d < 30", c, lift)
				}
				if lift := direction * (card[c] - focus[c]); lift < 28 {
					t.Errorf("card channel %d lift %d < 28", c, lift)
				}
			}
		})
	}
}

func TestLivePaneNavigationFocusTitleAndParkedSelection(t *testing.T) {
	record := values.NewRecord(values.Ref{Kind: "pane", ID: "p"}, values.Schema{}, values.Map{"title": "Live pane", "runStatus": "running"}, nil, nil)
	for _, focused := range []bool{true, false} {
		rows := sectionRows{id: "nav", cursor: 0, focused: focused}
		rows.addGutter("Live pane", []values.ChoiceOption{{Label: "▶", Tone: "status.running"}, {Label: "◉", Tone: "status.needs_you"}})
		rows.record(record, []string{"runStatus"})
		node := withRecordThemes(rows.nodes[0], values.ViewInput{Record: &record})
		if node.Facts["selected"] != true {
			t.Fatalf("focused=%t missing parked selection", focused)
		}
		runs := node.Props["runs"].([]ochazukeui.InlineRun)
		want := "text"
		if focused {
			want = "focus"
		}
		if runs[2].Label != "Live pane" || runs[2].Tone != want {
			t.Errorf("focused=%t title=%+v", focused, runs[2])
		}
		if runs[0].Tone != "status.running" || runs[1].Tone != "status.needs_you" {
			t.Errorf("gutter semantic tones lost: %+v", runs)
		}
		everywhere := sectionRows{id: "everywhere", cursor: 0, focused: focused}
		everywhere.add("Live pane", "text", true)
		everywhere.record(record, nil)
		if got := everywhere.nodes[0].Props["runs"].([]ochazukeui.InlineRun)[0].Tone; got != runs[2].Tone {
			t.Errorf("Everywhere tone %q differs from Live Panes %q", got, runs[2].Tone)
		}
		rows.addGutter("Other", nil)
		if rows.nodes[1].Facts["selected"] == true {
			t.Fatal("unselected item marked selected")
		}
	}
}

func TestTerminalHeaderPromptedAtAndSemanticHook(t *testing.T) {
	now := time.Date(2026, 12, 11, 17, 30, 0, 0, time.UTC)
	rec := values.NewRecord(values.Ref{Kind: "pane", ID: "p"}, values.Schema{}, values.Map{"title": "Pane", "promptedAt": now.Add(-4 * time.Minute).Format(time.RFC3339)}, nil, nil)
	buffer := values.NewTerminalBuffer("p", []string{"output"}, nil, nil, values.Size{Width: 40, Height: 8}).WithStatus("Pane", true, "needs_you", "")
	for _, tc := range []struct {
		name   string
		params values.Map
		prompt string
		badges bool
	}{
		{"relative", values.Map{}, "prompted 4m ago", true},
		{"absolute", values.Map{"timeRelative": false}, "prompted 2026-12-11 17:26", true},
		{"prompt off", values.Map{"terminalHeaderPromptedAt": false}, "", true},
		{"all off", values.Map{"terminalBadges": false}, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.params["now"] = now
			tc.params["statusGlyphs"] = values.Map{"needs_you": "◉"}
			node, err := buildScreen(values.ViewInput{Record: &rec, Terminal: &buffer, TerminalInput: true, Params: tc.params})
			if err != nil {
				t.Fatal(err)
			}
			badges := node.Props["panelBadges"].([]ochazukeui.Badge)
			if !tc.badges {
				if len(badges) != 0 {
					t.Fatal(badges)
				}
				return
			}
			var prompt string
			var hook, live, input bool
			for _, badge := range badges {
				if strings.HasPrefix(badge.Text, "prompted ") {
					prompt = badge.Text
				}
				if badge.Text == "◉ needs_you" && badge.Tone == "status.needs_you" {
					hook = true
				}
				if badge.Text == "LIVE" && badge.Tone == "success" {
					live = true
				}
				if badge.Text == "INPUT" && badge.Tone == "accent" {
					input = true
				}
			}
			if prompt != tc.prompt || !hook || !live || !input {
				t.Fatalf("badges=%+v; want prompt=%q and semantic status/input", badges, tc.prompt)
			}
			if tc.prompt != "" && badges[len(badges)-1].Text != tc.prompt {
				t.Fatal("timestamp precedes primary state badges")
			}
		})
	}
	// A header remains informative before the first terminal frame arrives.
	_, _, badges := terminalContents(values.ViewInput{Record: &rec, Params: values.Map{"now": now}})
	if len(badges) != 1 || badges[0].Text != "prompted 4m ago" {
		t.Fatal(badges)
	}
	empty := values.NewRecord(rec.Ref(), values.Schema{}, values.Map{"title": "Pane"}, nil, nil)
	_, _, badges = terminalContents(values.ViewInput{Record: &empty})
	if len(badges) != 0 {
		t.Fatal("missing timestamp created a badge", badges)
	}
}

type headerTestSettings struct{ mapSettings }

func (s headerTestSettings) Map(key string) values.Map {
	v, _ := s.mapSettings[key].(values.Map)
	return v
}

func TestTerminalHeaderSettingsReachRegionProjection(t *testing.T) {
	graph, views, loader, _ := setup(t)
	raw := "2026-12-11T17:26:00Z"
	graph.raw[values.Ref{Kind: "pane", ID: "p1"}]["promptedAt"] = raw
	ref := values.Ref{Kind: "pane", ID: "p1"}
	page, err := loader.Open(values.Route{View: "terminal", Ref: &ref})
	if err != nil {
		t.Fatal(err)
	}
	screen := loader.Mount(page).WithTerminalBuffer(values.NewTerminalBuffer(ref.ID, []string{"output"}, nil, nil, values.Size{Width: 40, Height: 8}).WithStatus("Pane", true, "running", ""))
	for _, enabled := range []bool{true, false} {
		settings := headerTestSettings{mapSettings{"time.relative": false, "terminal.headerPromptedAt": enabled, "status.glyphs": values.Map{"running": "R"}}}
		tree := NewProjector(views, settings).Project(screen)
		node, ok := findNode(tree.Root(), values.RegionViewID(0, page.Regions()[0].ID()))
		if !ok {
			t.Fatal("terminal node missing")
		}
		badges := node.Props["panelBadges"].([]ochazukeui.Badge)
		var prompted, hook bool
		for _, badge := range badges {
			if badge.Text == "prompted 2026-12-11 17:26" {
				prompted = true
			}
			if badge.Text == "R running" && badge.Tone == "status.running" {
				hook = true
			}
		}
		if prompted != enabled || !hook {
			t.Fatalf("headerPromptedAt=%t badges=%+v", enabled, badges)
		}
	}
}
