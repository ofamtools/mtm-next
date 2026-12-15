package ui

import (
	"strings"
	"testing"
)

func TestUnifiedFilterActionHintsWrapAtRegionWidth(t *testing.T) {
	const actions = "enter apply · esc cancel · tab/alt+s Switches · alt+o Sort · alt+g Group · alt+v Columns · alt+f Query"
	for _, width := range []int{23, 42, 120} {
		nodes := inputActionNodes("actions", actions, width)
		var rows []string
		for _, node := range nodes {
			row, _ := node.Props["text"].(string)
			if displayWidth(row) > width {
				t.Errorf("row exceeds width %d: %q", width, row)
			}
			rows = append(rows, row)
		}
		if (len(rows) == 1) != (width >= displayWidth(actions)) || strings.Join(rows, " · ") != actions {
			t.Errorf("wrapping width %d changed the actions: %q", width, rows)
		}
	}
	if got := inputActionNodes("actions", "alt+s Switches", 5)[0].Props["text"]; got != "alt+…" {
		t.Errorf("overflow hint = %q, want ellipsis", got)
	}
}
