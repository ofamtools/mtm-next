package ui

import (
	"regexp"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func TestTerminalThemeBackgroundSetting(t *testing.T) {
	_, views, loader, _ := setup(t)
	ref := values.Ref{Kind: "pane", ID: "p1"}
	page, err := loader.Open(values.Route{View: "terminal", Ref: &ref})
	if err != nil {
		t.Fatal(err)
	}
	screen := loader.Mount(page).WithTerminalBuffer(
		values.NewTerminalBuffer(ref.ID, []string{"PTY\x1b[48;2;7;8;9m!\x1b[0m"}, nil, nil, values.Size{Width: 40, Height: 6}).
			WithStatus("Shell", true, "", ""),
	)
	region := page.Regions()[0]
	for _, tc := range []struct {
		name     string
		settings mapSettings
		native   bool
	}{
		{name: "default", settings: mapSettings{}, native: true},
		{name: "theme", settings: mapSettings{"terminal.themeBg": true}, native: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tree := NewProjector(views, tc.settings).Project(screen)
			node, found := findNode(tree.Root(), values.RegionViewID(0, region.ID()))
			if !found || node.Kind != ochazukeui.KindTerminal || node.Props["nativeBg"] != tc.native {
				t.Fatalf("terminal nativeBg=%t: %+v", tc.native, node)
			}
			for _, focusFill := range []bool{false, true} {
				theme := ochazukeui.DefaultDarkTheme()
				theme.Tones["canvas"] = ochazukeui.ToneStyle{Bg: "#010203"}
				wantBG := "48;2;1;2;3"
				if focusFill {
					theme.Tones["panel.focus.bg"] = ochazukeui.ToneStyle{Bg: "#040506"}
					wantBG = "48;2;4;5;6"
				}
				frame, solved := ochazukeui.Render(tree.Root(), theme, tree.FocusID(), 80, 24)
				rect := solved.InnerRects[node.ID]
				if rect.W < 4 || rect.H < 2 {
					t.Fatalf("terminal has no testable output area: %+v", rect)
				}
				rows := strings.Split(frame.ANSI, "\n")
				cellAt := func(x, y int) string {
					return terminalBackgroundCell(t, rows[y], x)
				}
				for _, pos := range [][2]int{{rect.X, rect.Y}, {rect.X + rect.W - 1, rect.Y + rect.H - 1}} {
					cell := cellAt(pos[0], pos[1])
					if tc.native && strings.Contains(cell, "\x1b[") {
						t.Errorf("focusFill=%t: native terminal cell %v acquired theme style: %q", focusFill, pos, cell)
					}
					if !tc.native && !strings.Contains(cell, wantBG) {
						t.Errorf("focusFill=%t: theme terminal cell %v lacks %q: %q", focusFill, pos, wantBG, cell)
					}
				}
				if cell := cellAt(rect.X+3, rect.Y); !strings.Contains(cell, "48;2;7;8;9") {
					t.Errorf("focusFill=%t: PTY background was changed: %q", focusFill, cell)
				}
			}
		})
	}
}

// The fixture uses only single-cell glyphs. Preserve active SGR sequences when
// locating a cell so an inherited background cannot disappear during slicing.
func terminalBackgroundCell(t *testing.T, row string, column int) string {
	t.Helper()
	style := ""
	for _, token := range regexp.MustCompile(`\x1b\[[0-9;]*m|.`).FindAllString(row, -1) {
		if strings.HasPrefix(token, "\x1b[") {
			if token == "\x1b[0m" || token == "\x1b[m" {
				style = ""
			} else {
				style += token
			}
			continue
		}
		if column == 0 {
			return style + token
		}
		column--
	}
	t.Fatalf("rendered row has no cell at the requested column: %q", row)
	return ""
}
