package subsystems_test

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestPaneLiveLanesHeader(t *testing.T) {
	_, proto := openPrototypeStore(t)
	pane := createPortalRecord(t, proto, "pane", values.Map{"title": "Lane owner", "runStatus": "running"})
	stale := time.Now().Add(-2 * time.Hour).Format(time.RFC3339Nano)
	claim := func(lane values.Record) {
		t.Helper()
		if _, err := lane.Relate("claim", pane.Ref()); err != nil {
			t.Fatal(err)
		}
	}
	assertHeader := func(shown, hidden, total int) []string {
		t.Helper()
		page, err := proto.UI().Open(pane.Route("pane-workspace"))
		if err != nil {
			t.Fatal(err)
		}
		for _, node := range proto.UI().Project(proto.UI().Mount(page)).Nodes() {
			if !strings.HasSuffix(node.ID, "/tab-header") {
				continue
			}
			if node.Box.FixedH != 2+shown || len(node.Children) != 2+shown ||
				node.Facts["laneLinesShown"] != shown || node.Facts["laneTreesHidden"] != hidden ||
				node.Facts["laneTreesTotal"] != total {
				t.Fatalf("height=%d children=%d facts=%v, want shown=%d hidden=%d total=%d",
					node.Box.FixedH, len(node.Children), node.Facts, shown, hidden, total)
			}
			suffixes := []string{"/identity", "/badges"}
			for i := range shown {
				suffixes = append(suffixes, fmt.Sprintf("/lanes/%d", i))
			}
			var lines []string
			for i, child := range node.Children {
				if !strings.HasSuffix(child.ID, suffixes[i]) {
					t.Fatalf("child %d = %s, want suffix %s", i, child.ID, suffixes[i])
				}
				var text strings.Builder
				for _, run := range decodeFeatureProjection[[]featureRun](t, child.Props["runs"]) {
					text.WriteString(run.Text)
				}
				lines = append(lines, text.String())
			}
			return lines
		}
		t.Fatal("workspace header missing")
		return nil
	}
	staleLane := createPortalRecord(t, proto, "lane", values.Map{"title": "Stale", "laneStatus": "done"})
	claim(staleLane)
	mustSet(t, staleLane, "updatedAt", stale)
	assertHeader(0, 0, 0)
	setSetting(t, proto, "panes.liveLanesOnly", false)
	if lines := assertHeader(1, 0, 1); !strings.Contains(lines[2], "Stale") {
		t.Fatal("disabling live-only should retain stale root")
	}
	setSetting(t, proto, "panes.liveLanesOnly", true)

	for _, title := range []string{"Alpha root", "Beta root"} {
		root := createPortalRecord(t, proto, "lane", values.Map{"title": title, "laneStatus": "done", "updatedAt": stale})
		child := createPortalRecord(t, proto, "lane", values.Map{"title": title + " child", "parentLane": root.Ref(), "laneStatus": "running"})
		createPortalRecord(t, proto, "lane", values.Map{"title": title + " grandchild", "parentLane": child.Ref(), "laneStatus": "review"})
		claim(child)
	}
	lines := assertHeader(2, 0, 2)
	for _, text := range lines[2:] {
		root := strings.Index(text, " root")
		child := strings.Index(text, "▶")
		grandchild := strings.Index(text, "◈")
		if root < 0 || child < root || grandchild < child {
			t.Fatalf("want root title, child, grandchild on one line, got %q", text)
		}
	}
	if text := lines[0]; strings.Contains(text, "▶") {
		t.Fatalf("default identity contains inline swatches: %q", text)
	}
	for _, title := range []string{"Gamma", "Delta", "Epsilon"} {
		lane := createPortalRecord(t, proto, "lane", values.Map{"title": title, "laneStatus": "running"})
		claim(lane)
	}
	lines = assertHeader(3, 2, 5)
	if text := lines[4]; !strings.HasSuffix(text, "  +2 more") {
		t.Fatalf("overflow line = %q, want +2 more", text)
	}
	setSetting(t, proto, "panes.headerMaxLaneLines", 0)
	assertHeader(5, 0, 5)
	setSetting(t, proto, "panes.headerLaneRows", false)
	lines = assertHeader(0, 0, 5)
	if text := lines[0]; !strings.Contains(text, "  |  ") || !strings.Contains(text, "▶") {
		t.Fatalf("inline opt-out identity = %q", text)
	}
}

func TestPaneLiveLanesRailAndCollections(t *testing.T) {
	_, proto := openPrototypeStore(t)
	setSetting(t, proto, "panes.showExtrasByDefault", true)
	task := createPortalRecord(t, proto, "task", values.Map{"title": "Lane task"})
	pane := createPortalRecord(t, proto, "pane", values.Map{"title": "Lane owner", "runStatus": "running", "task": task.Ref()})
	now := time.Now()
	lane := func(title, status string, age time.Duration, parent values.Ref, claimed bool) values.Record {
		t.Helper()
		row := createPortalRecord(t, proto, "lane", values.Map{"title": title, "laneStatus": status, "task": task.Ref(), "parentLane": parent})
		if claimed {
			if _, err := row.Relate("claim", pane.Ref()); err != nil {
				t.Fatal(err)
			}
		}
		mustSet(t, row, "updatedAt", now.Add(-age).Format(time.RFC3339Nano))
		return row
	}
	root := lane("Active tree", "done", 2*time.Hour, values.Ref{}, false)
	lane("Running child", "running", time.Hour, root.Ref(), true)
	lane("Done sibling", "done", time.Hour, root.Ref(), false)
	lane("Recent complete", "done", 10*time.Minute, values.Ref{}, true)
	lane("Older complete", "merged", 50*time.Minute, values.Ref{}, true)
	lane("Cancelled", "cancelled", time.Hour, values.Ref{}, true)
	lane("Planned", "planned", time.Hour, values.Ref{}, true)

	h := mountPanes(t, proto)
	assertRail := func(want ...string) {
		t.Helper()
		var titles []string
		for _, row := range h.rail() {
			if row.Kind() == "lane" {
				titles = append(titles, row.Title())
			}
		}
		assertScopeTitles(t, titles, want...)
	}
	assertCollections := func(want ...string) {
		t.Helper()
		var route values.Route
		for _, row := range h.rail() {
			if row.Title() == "Lanes" {
				route = row.DefaultRoute()
				break
			}
		}
		for _, scope := range []values.Ref{{}, task.Ref(), pane.Ref()} {
			target := route
			if !scope.IsZero() {
				target.Params = maps.Clone(target.Params)
				target.Params["scopeRef"] = scope.String()
			}
			assertLiveLaneCollection(t, proto, target, want)
		}
	}
	defaultLanes := []string{"Active tree", "Running child", "Done sibling", "Recent complete"}
	assertRail(defaultLanes...)
	assertCollections(defaultLanes...)

	setSetting(t, proto, "panes.liveLaneRecentWindow", "1h")
	h.step(values.LayoutEvent{})
	wider := append(slices.Clone(defaultLanes), "Older complete")
	assertRail(wider...)
	assertCollections(wider...)

	h.key("g")
	h.key("e")
	pickPanesSwitch(t, h, "setting:panes.liveLanesOnly")
	h.key("esc")
	all := append(wider, "Cancelled", "Planned")
	assertRail(all...)
	assertCollections(all...)
}

func assertLiveLaneCollection(t *testing.T, proto *subsystems.Prototype, route values.Route, want []string) {
	t.Helper()
	page, err := proto.UI().Open(route)
	if err != nil {
		t.Fatal(err)
	}
	assertScopeTitles(t, visibleTitles(workspaceRegion(t, page, "list")), slices.Clone(want)...)
}
