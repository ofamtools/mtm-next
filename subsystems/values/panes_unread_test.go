package values

import (
	"fmt"
	"testing"
)

// TestPanesNavKeepsUnreadPanesListed reads a pane whose host process is gone
// while its record still says it needs you: the Unread section shows its
// unread document, so the panes list keeps the pane too unless
// panes.keepUnreadPanesListed is off.
func TestPanesNavKeepsUnreadPanesListed(t *testing.T) {
	t.Parallel()
	for _, keep := range []bool{true, false} {
		t.Run(fmt.Sprint("keep=", keep), func(t *testing.T) {
			t.Parallel()
			base := newPanesTestReader()
			base.add("pane", "alive", Map{"title": "Alive", "runStatus": "running"})
			stale := base.add("pane", "stale", Map{"title": "Stale", "runStatus": "needs_you"})
			base.link(stale, base.add("document", "d1", Map{"title": "Unread doc", "unread": true}))
			base.gone["stale"], base.known = true, true
			cfg := builtinPanesConfig(t)
			cfg.Focus = PaneFocusConfig{
				ShowUnreadSetting: "panes.showUnreadSection", CollapseUnreadSetting: "panes.collapseUnreadGroups",
				KeepUnreadListedSetting: "panes.keepUnreadPanesListed", UnfocusedUnreadLabel: "Unread", TurnKind: "turn",
				UnreadTypes: []PaneExtraConfig{{Kind: "document"}},
			}
			nav, err := cfg.PanesNav("Live Panes", Route{View: "panes"}, panesHostReader{base}, panesTestSettings{"panes.keepUnreadPanesListed": keep})
			if err != nil {
				t.Fatal(err)
			}
			rows := railRows(nav)
			wantIDs(t, "Unread / Stale", rows["Unread / Stale"], "d1")
			if keep {
				wantIDs(t, "panes list", rows["No project"], "alive", "stale")
			} else {
				wantIDs(t, "panes list", rows["No project"], "alive")
			}
		})
	}
}
