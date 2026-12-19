package values

import (
	"fmt"
	"testing"
)

func unreadPanesTestConfig(t *testing.T) PanesNavConfig {
	t.Helper()
	cfg := builtinPanesConfig(t)
	cfg.Focus = PaneFocusConfig{
		ShowUnreadSetting: "panes.showUnreadSection", CollapseUnreadSetting: "panes.collapseUnreadGroups",
		KeepUnreadListedSetting: "panes.keepUnreadPanesListed", UnfocusedUnreadLabel: "Unread", TurnKind: "turn",
		UnreadTypes: []PaneExtraConfig{{Kind: "document"}},
	}
	return cfg
}

// TestPanesNavKeepsUnreadPanesListed reads a live pane an extra list filter
// would drop: the Unread section shows its unread document, so the panes
// list keeps the pane too unless panes.keepUnreadPanesListed is off.
func TestPanesNavKeepsUnreadPanesListed(t *testing.T) {
	t.Parallel()
	for _, keep := range []bool{true, false} {
		t.Run(fmt.Sprint("keep=", keep), func(t *testing.T) {
			t.Parallel()
			base := newPanesTestReader()
			base.add("pane", "busy", Map{"title": "Busy", "runStatus": "running"})
			idle := base.add("pane", "idle", Map{"title": "Idle", "runStatus": "idle"})
			base.link(idle, base.add("document", "d1", Map{"title": "Unread doc", "unread": true}))
			base.known = true
			nav, err := unreadPanesTestConfig(t).PanesNav("Live Panes", Route{View: "panes"}, panesHostReader{base}, panesTestSettings{"panes.keepUnreadPanesListed": keep})
			if err != nil {
				t.Fatal(err)
			}
			wantIDs(t, "unfiltered panes list", railRows(nav)["No project"], "busy", "idle")
			filter := nav.Filter()
			nav = nav.WithFilter(filter.WithRules(append(filter.Rules(), EqualRule("runStatus", "running"))))
			rows := railRows(nav)
			wantIDs(t, "Unread / Idle", rows["Unread / Idle"], "d1")
			if keep {
				wantIDs(t, "panes list", rows["No project"], "busy", "idle")
			} else {
				wantIDs(t, "panes list", rows["No project"], "busy")
			}
		})
	}
}

// TestPanesNavExcludesExitedUnreadPanes reads panes whose host process is
// gone while their records still carry a live-looking status and an unread
// document: neither the Unread section nor the panes list shows them, even
// with panes.keepUnreadPanesListed on.
func TestPanesNavExcludesExitedUnreadPanes(t *testing.T) {
	t.Parallel()
	for _, status := range []string{"idle", "needs_you"} {
		t.Run(status, func(t *testing.T) {
			t.Parallel()
			base := newPanesTestReader()
			base.add("pane", "alive", Map{"title": "Alive", "runStatus": "running"})
			stale := base.add("pane", "stale", Map{"title": "Stale", "runStatus": status})
			base.link(stale, base.add("document", "d1", Map{"title": "Unread doc", "unread": true}))
			base.gone["stale"], base.known = true, true
			nav, err := unreadPanesTestConfig(t).PanesNav("Live Panes", Route{View: "panes"}, panesHostReader{base}, panesTestSettings{"panes.keepUnreadPanesListed": true})
			if err != nil {
				t.Fatal(err)
			}
			rows := railRows(nav)
			if got, shown := rows["Unread / Stale"]; shown {
				t.Fatalf("Unread shows the exited pane: %v", got)
			}
			wantIDs(t, "panes list", rows["No project"], "alive")
		})
	}
}
