package ui

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func TestKeyboardPresentationAndAlignedCells(t *testing.T) {
	var keys []values.KeyboardKey
	for _, state := range []string{"normal", "dimmed", "highlighted", "prefix", "depressed"} {
		keys = append(keys, values.KeyboardKey{Key: state, State: state, Legend: "長い名前表示", Badge: "▸14", Sublabel: "long caption", BgTone: "lesson.background"})
	}
	keys[0].Tone = "lesson.foreground"
	keys[0].Facts = values.Map{"lesson": "practice"}
	keys[0].Actions = []values.KeyboardAction{{Label: "Choose", Command: values.Command{Verb: "lesson.choose", Args: values.Args{"key": "normal"}}}}
	spec := values.KeyboardSpec{KeyWidth: 10, Rows: []values.KeyboardRow{{Offset: 2, Keys: keys}}, OtherKeys: []values.KeyboardKey{{Key: "custom"}}}
	board, err := NewViewRegistry(nil).Build("keyboard", values.ViewInput{Params: values.Map{"id": "lesson", "keyboard": spec}})
	if err != nil {
		t.Fatal(err)
	}
	board = board.Children[0]
	if len(board.Children) != 2 || board.Children[0].Padding[3] != 2 || len(board.Children[1].Children) != 1 {
		t.Fatalf("authored layout lost: %+v", board)
	}
	for i, cap := range board.Children[0].Children {
		if cap.Box.FixedW != 10 || cap.Box.FixedH != 4 || cap.Facts["state"] != keys[i].State {
			t.Fatalf("key geometry/state: %+v", cap)
		}
		lines := strings.Split(cap.Props["text"].(string), "\n")
		if len(lines) != 2 || ansi.StringWidth(lines[0]) != 8 || ansi.StringWidth(lines[1]) != 8 || !strings.HasSuffix(lines[1], "▸14") || !strings.Contains(lines[0], "…") {
			t.Fatalf("unaligned cells: %q", lines)
		}
		runs := cap.Props["runs"].([]ochazukeui.InlineRun)
		if runs[0].Bg != "lesson.background" {
			t.Fatalf("background token lost: %+v", runs)
		}
		if i > 0 && cap.Tone != "keyboard."+keys[i].State {
			t.Fatalf("state token = %q", cap.Tone)
		}
	}
	first := board.Children[0].Children[0]
	if first.Tone != "lesson.foreground" || first.Facts["lesson"] != "practice" || first.Actions[0].Command != "lesson.choose" || first.Actions[0].Args["key"] != "normal" {
		t.Fatalf("caller presentation/action lost: %+v", first)
	}
}

func TestKeyboardMountsAuthoredRecordAndDirectProps(t *testing.T) {
	authored := values.Map{"rows": []any{values.Map{"keys": []any{values.Map{"key": "left", "legend": "←", "state": "depressed"}}}}}
	rec := values.NewRecord(values.Ref{Kind: "lesson", ID: "one"}, values.Schema{Kind: "lesson"}, values.Map{"keyboard": authored}, nil, nil)
	for _, input := range []values.ViewInput{{Record: &rec}, {Params: authored}} {
		board, err := NewViewRegistry(nil).Build("keyboard", input)
		if err != nil {
			t.Fatal(err)
		}
		if len(board.Children) != 1 || board.Children[0].Children[0].Children[0].Facts["key"] != "left" {
			t.Fatalf("authored keyboard not rendered: %+v", board)
		}
	}
}

func TestKeyboardAdaptsAllRowsToAvailableWidth(t *testing.T) {
	keys := make([]values.KeyboardKey, 13)
	for i := range keys {
		keys[i] = values.KeyboardKey{Key: "a", Legend: "Ctrl"}
	}
	spec := values.KeyboardSpec{Rows: []values.KeyboardRow{{Keys: keys}, {Offset: 2, Keys: keys[:12]}}}
	board, err := NewViewRegistry(nil).Build("keyboard", values.ViewInput{Params: values.Map{"keyboard": spec, "width": 84}})
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range board.Children[0].Children {
		for _, cap := range row.Children {
			if cap.Box.FixedW != 6 {
				t.Fatalf("cap width = %d, want 6", cap.Box.FixedW)
			}
			if legend := strings.Split(cap.Props["text"].(string), "\n")[0]; legend != "Ctrl" {
				t.Fatalf("legend = %q, want Ctrl", legend)
			}
		}
	}
}

func TestKeyboardNarrowRowsRemainReachable(t *testing.T) {
	keys := make([]values.KeyboardKey, 13)
	for i := range keys {
		keys[i] = values.KeyboardKey{Key: string(rune('a' + i))}
	}
	spec := values.KeyboardSpec{Rows: []values.KeyboardRow{{Offset: 2, Keys: keys}}}
	board, err := NewViewRegistry(nil).Build("keyboard", values.ViewInput{Params: values.Map{"keyboard": spec, "width": 40}})
	if err != nil {
		t.Fatal(err)
	}
	if board.Kind != ochazukeui.KindScroll {
		t.Fatalf("narrow keyboard kind = %q", board.Kind)
	}
	var got []string
	for _, row := range board.Children[0].Children {
		if row.Padding[3] != 2 || len(row.Children)*6+2 > 39 {
			t.Fatalf("row exceeds viewport or lost stagger: %+v", row)
		}
		for _, key := range row.Children {
			got = append(got, key.Facts["key"].(string))
		}
	}
	if strings.Join(got, "") != "abcdefghijklm" {
		t.Fatalf("key order or reachability lost: %v", got)
	}
	frame, _ := ochazukeui.Render(board, ochazukeui.Theme{}, "keyboard.key.0.12", 40, 8)
	if !strings.Contains(ansi.Strip(frame.ANSI), "m") {
		t.Fatalf("scroll did not reveal focused final key: %q", frame.ANSI)
	}
}

func TestKeyboardThemeStatesReachRenderedInlineRuns(t *testing.T) {
	data, err := os.ReadFile("../config/defaults/themes.json")
	if err != nil {
		t.Fatal(err)
	}
	var themes []ochazukeui.Theme
	if err := json.Unmarshal(data, &themes); err != nil {
		t.Fatal(err)
	}
	for _, theme := range themes {
		for _, state := range []string{"normal", "dimmed", "highlighted", "prefix", "depressed"} {
			if _, ok := theme.Tones["keyboard."+state]; !ok {
				t.Fatalf("%s lacks keyboard.%s", theme.Name, state)
			}
		}
	}
	cap := keyboardKeyNode("pressed", values.KeyboardKey{Key: "a", State: "depressed"}, 8)
	frame, _ := ochazukeui.Render(cap, themes[0], "", 8, 4)
	sgr := regexp.MustCompile("\x1b\\[([0-9;]*)m")
	reverse, bold := false, false
	for _, match := range sgr.FindAllStringSubmatch(frame.ANSI, -1) {
		for _, code := range strings.Split(match[1], ";") {
			reverse = reverse || code == "7"
			bold = bold || code == "1"
		}
	}
	if !reverse || !bold || !strings.Contains(ansi.Strip(frame.ANSI), "a") {
		t.Fatalf("pressed style did not reach render: %q", frame.ANSI)
	}
}

func TestKeyboardCallerControlsAreActivatable(t *testing.T) {
	spec := values.KeyboardSpec{Actions: []values.KeyboardAction{
		{Label: "Next lesson", Command: values.Command{Verb: "lesson.next", Args: values.Args{"number": 2}}},
		{Label: "Previous", Command: values.Command{Verb: "lesson.previous"}},
	}}
	board, err := NewViewRegistry(nil).Build("keyboard", values.ViewInput{Params: values.Map{"keyboard": spec}})
	if err != nil {
		t.Fatal(err)
	}
	controls := board.Children[0].Children[0].Children
	if len(controls) != 2 || controls[0].Actions[0].Command != "lesson.next" || controls[0].Actions[0].Args["number"] != float64(2) {
		t.Fatalf("caller controls lost: %+v", controls)
	}
	for _, control := range controls {
		if !control.Focusable || control.Box.FixedW != 14 || ansi.StringWidth(control.Props["text"].(string)) != 14 {
			t.Fatalf("control geometry/focus: %+v", control)
		}
	}
}
