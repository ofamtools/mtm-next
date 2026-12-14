package rendering

import (
	"reflect"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"ofam.dev/ochazuke/ui"
)

func TestHeaderBadgeOverflowTracksThemedSizeAndPreservesContract(t *testing.T) {
	original := ui.ViewNode{ID: "region", Kind: ui.KindPanel, Border: true, Title: "Context", Badges: []ui.Badge{{Text: "▾ Table · gV", Tone: "accent"}, {Text: "Page 2/20 · 1,000 total"}, {Text: "Presets 1"}}, Actions: []ui.ActionHint{{Command: "view.pick"}}, Props: map[string]any{"currentView": "table"}}
	for _, density := range []string{ui.DensityCompact, ui.DensityBalanced, ui.DensitySpacious} {
		theme := ui.DefaultLightTheme()
		theme.Density = density
		node := original
		for _, width := range []int{42, 120, 42} {
			geometry := ui.Measure(node, theme, "", width, 12)
			node = flowHeaderBadges(node, geometry)
			node = flowHeaderBadges(node, geometry)
			if !reflect.DeepEqual(node.Badges, original.Badges) || !reflect.DeepEqual(node.Actions, original.Actions) || !reflect.DeepEqual(node.Props, original.Props) {
				t.Fatal("panel contract changed")
			}
			wantRows := 1
			if width == 120 {
				wantRows = 0
			}
			if len(node.Children) != wantRows {
				t.Fatalf("width %d: %d overflow containers, want %d", width, len(node.Children), wantRows)
			}
			frame, _ := ui.Render(node, theme, "", width, 12)
			plain := ansi.Strip(frame.ANSI)
			for _, badge := range original.Badges {
				if !strings.Contains(plain, badge.Text) {
					t.Fatalf("%s width %d lost %q:\n%s", density, width, badge.Text, plain)
				}
			}
		}
	}
}

func TestHeaderBadgeOverflowPreservesLeadingContentInset(t *testing.T) {
	node := ui.ViewNode{ID: "panel", Kind: ui.KindPanel, Border: true, Title: "Content", Badges: []ui.Badge{{Text: "A long metadata label"}}, Children: []ui.ViewNode{{ID: "body", Kind: ui.KindText, Padding: [4]int{1, 0, 0, 0}, Props: map[string]any{"text": "Body"}}}}
	theme := ui.DefaultDarkTheme()
	node = flowHeaderBadges(node, ui.Measure(node, theme, "", 28, 10))
	frame, _ := ui.Render(node, theme, "", 28, 10)
	lines := strings.Split(ansi.Strip(frame.ANSI), "\n")
	if len(lines) < 3 || strings.Trim(lines[1], " │┃\r") != "" {
		t.Fatalf("header metadata consumed leading inset: %q", lines)
	}
	if node.Children[1].Padding[0] != 1 {
		t.Fatal("content spacing changed")
	}
}
