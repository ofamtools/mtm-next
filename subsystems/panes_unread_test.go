package subsystems_test

import (
	"fmt"
	"strings"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

// seedUnreadKinds gives the Build pane one unread record of every unread type.
func seedUnreadKinds(t *testing.T, store *data.Store, proto *subsystems.Prototype, f panesFixture) {
	t.Helper()
	store.Registry().Register(data.NormalizeSchema(data.Schema{Kind: "artifact", Title: "Artifact"}))
	turn := createPortalRecord(t, proto, "turn", values.Map{"title": "Build turn", "pane": f.build.Ref()})
	createPortalRecord(t, proto, "artifact", values.Map{"title": "Unread artifact", "turn": turn.Ref(), "unread": true})
	createPortalRecord(t, proto, "command", values.Map{"title": "Unread command", "pane": f.build.Ref()})
	createPortalRecord(t, proto, "context", values.Map{
		"title": "Unread link", "pane": f.build.Ref(), "contextKind": "url", "value": "https://example.test", "readStatus": "unread",
	})
}

// TestPanesUnreadRowsOpenTheirOwnView selects every row of an Unread pane
// group: none opens the generic Show page unless panes.unreadOpensOwnView
// is off.
func TestPanesUnreadRowsOpenTheirOwnView(t *testing.T) {
	t.Parallel()
	for _, own := range []bool{true, false} {
		t.Run(fmt.Sprint("own=", own), func(t *testing.T) {
			t.Parallel()
			store, proto := openPrototypeStore(t)
			f := seedPanes(t, proto)
			seedUnreadKinds(t, store, proto, f)
			setSetting(t, proto, "panes.unreadOpensOwnView", own)
			h := mountPanes(t, proto)
			h.selectCollapsedGroup("Unread / Build")
			h.key("enter")
			rows := h.group("Unread / Build")
			if len(rows) < 8 {
				t.Fatalf("Unread / Build rows = %v, want one of every unread type", rows)
			}
			shows := 0
			for _, title := range rows {
				h.selectRow(title)
				if h.focusPage().Route().View == "show" {
					if own {
						t.Errorf("unread %q opened the Show page", title)
					}
					shows++
				}
			}
			if !own && shows == 0 {
				t.Fatal("panes.unreadOpensOwnView=false changed no unread row's page")
			}
		})
	}
}

// selectedGroupRow returns the group the selected rail row heads, if any.
func (h *panesHarness) selectedGroupRow() string {
	h.t.Helper()
	rec, _ := h.region("nav").Selected()
	label, _ := values.GroupRowLabel(rec)
	return label
}

// TestPanesGroupHeadingsFoldBothWays lands the cursor on every group heading
// of the rail and folds each one closed and open again with Enter and z a,
// for the Unread pane groups and the app-wide group alike.
func TestPanesGroupHeadingsFoldBothWays(t *testing.T) {
	t.Parallel()
	for _, headings := range []bool{true, false} {
		t.Run(fmt.Sprint("headings=", headings), func(t *testing.T) {
			t.Parallel()
			_, proto := openPrototypeStore(t)
			f := seedPanes(t, proto)
			setSetting(t, proto, "panes.focusableGroupHeaders", headings)
			h := mountPanes(t, proto)
			h.selectCollapsedGroup("Unread / Build")
			h.key("enter")
			nav := h.region("nav").Nav()
			if !nav.GroupExpanded("Unread / Build") {
				t.Fatal("Enter did not open Unread / Build")
			}
			if !headings {
				for _, row := range h.rail() {
					if label, ok := values.GroupRowLabel(row); ok && nav.GroupExpanded(label) {
						t.Fatalf("panes.focusableGroupHeaders=false drew a heading row for %q", label)
					}
				}
				return
			}
			// The cursor stays on the heading, so the same key closes it again.
			for i, key := range []string{"enter", "enter", "z a", "z a"} {
				if got := h.selectedGroupRow(); got != "Unread / Build" {
					t.Fatalf("step %d: cursor on %q, want the Unread / Build heading", i, got)
				}
				for _, k := range strings.Fields(key) {
					h.key(k)
				}
				if open := h.region("nav").Nav().GroupExpanded("Unread / Build"); open != (i%2 == 1) {
					t.Fatalf("step %d (%s): Unread / Build open = %t", i, key, open)
				}
			}
			// j reaches every heading: the project rows and the opened groups'.
			reached := map[values.Ref]bool{}
			h.key("g")
			h.key("g")
			for range len(h.rail()) {
				rec, _ := h.region("nav").Selected()
				reached[rec.Ref()] = true
				h.key("j")
			}
			for _, want := range []values.Ref{f.alpha.Ref(), f.beta.Ref(), {Kind: "group", ID: "Unread / Build"}, {Kind: "group", ID: "Everywhere"}, {Kind: "group", ID: "No project"}} {
				if !reached[want] {
					t.Errorf("j never landed on %s in %v", want, h.railTitles())
				}
			}
			// The app-wide group folds from its heading like the pane groups.
			h.selectRow("Tasks")
			h.key("k")
			if got := h.selectedGroupRow(); got != "Everywhere" {
				t.Fatalf("k from Tasks landed on %q, want the Everywhere heading", got)
			}
			h.key("enter")
			if h.region("nav").Nav().GroupExpanded("Everywhere") {
				t.Fatal("Enter on the Everywhere heading did not close it")
			}
			h.key("enter")
			if !h.region("nav").Nav().GroupExpanded("Everywhere") || h.selectedGroupRow() != "Everywhere" {
				t.Fatal("Enter on the closed Everywhere row did not reopen it with the cursor on its heading")
			}
		})
	}
}
