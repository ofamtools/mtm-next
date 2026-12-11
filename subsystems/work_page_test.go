package subsystems_test

import (
	"slices"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

// These tests run serially: each mounts a full Work page, and run beside
// the parallel move-budget checks they push those over their 10ms budget.

// workFixture is one project tree three levels deep (plus a second root
// task with a child), a second project, a pane, and lanes whose parent
// chains reach two levels up.
type workFixture struct {
	north, south, root, child, grand, sibling, kid, other, pane           values.Record
	rootLane, midLane, grandChildLane, grandOwnLane, childLane, southLane values.Record
}

func seedWork(t *testing.T, proto *subsystems.Prototype) workFixture {
	t.Helper()
	recs := proto.Records()
	var f workFixture
	f.north = mustCreate(t, recs, "project", values.Map{"title": "North", "order": 1})
	f.south = mustCreate(t, recs, "project", values.Map{"title": "South", "order": 2})
	f.root = mustCreate(t, recs, "task", values.Map{"title": "Root", "project": f.north.Ref(), "order": 1})
	f.child = mustCreate(t, recs, "task", values.Map{"title": "Child", "parent": f.root.Ref(), "project": f.north.Ref(), "order": 1})
	f.grand = mustCreate(t, recs, "task", values.Map{"title": "Grand", "parent": f.child.Ref(), "project": f.north.Ref(), "order": 1})
	f.sibling = mustCreate(t, recs, "task", values.Map{"title": "Sibling", "project": f.north.Ref(), "order": 2})
	f.kid = mustCreate(t, recs, "task", values.Map{"title": "Sibling kid", "parent": f.sibling.Ref(), "project": f.north.Ref(), "order": 1})
	f.other = mustCreate(t, recs, "task", values.Map{"title": "Other", "project": f.south.Ref(), "order": 1})
	f.pane = mustCreate(t, recs, "pane", values.Map{"title": "Child pane", "task": f.child.Ref()})
	f.rootLane = mustCreate(t, recs, "lane", values.Map{"title": "North root lane", "project": f.north.Ref(), "laneStatus": "running"})
	f.midLane = mustCreate(t, recs, "lane", values.Map{"title": "Mid lane", "parent": f.rootLane.Ref(), "laneStatus": "running"})
	f.grandChildLane = mustCreate(t, recs, "lane", values.Map{"title": "Grand child lane", "parent": f.midLane.Ref(), "task": f.grand.Ref(), "laneStatus": "review"})
	f.grandOwnLane = mustCreate(t, recs, "lane", values.Map{"title": "Grand own lane", "task": f.grand.Ref(), "laneStatus": "merged"})
	f.childLane = mustCreate(t, recs, "lane", values.Map{"title": "Child lane", "task": f.child.Ref(), "laneStatus": "planned"})
	f.southLane = mustCreate(t, recs, "lane", values.Map{"title": "South lane", "project": f.south.Ref(), "laneStatus": "review"})
	return f
}

func openWork(t *testing.T, proto *subsystems.Prototype, scope *values.Ref) values.Screen {
	t.Helper()
	page, err := proto.UI().Open(values.Route{View: "work", Ref: scope})
	if err != nil {
		t.Fatal(err)
	}
	// Lay the page out once, as the app does before the first key.
	target := values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: 100, Height: 30}}
	screen, _, _, err := proto.Step(proto.UI().Mount(page), values.LayoutEvent{}, target)
	if err != nil {
		t.Fatal(err)
	}
	return screen
}

func setWorkSetting(t *testing.T, proto *subsystems.Prototype, key string, value any) {
	t.Helper()
	mustSet(t, mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: key}), "value", value)
}

func workRegion(t *testing.T, screen values.Screen, id string) values.Region {
	t.Helper()
	page := screen.Tabs().Pages()[screen.Tabs().Active()]
	region, ok := page.RegionByID(page.Route().Key() + "/" + id)
	if !ok {
		t.Fatalf("work page has no %s region: %s", id, screen.FormatSummary())
	}
	return region
}

func workVisibleTitles(nav values.Nav) []string {
	var titles []string
	for _, rec := range nav.VisibleItems().Items() {
		titles = append(titles, rec.Title())
	}
	return titles
}

// assertLanes compares the Lanes region's rows as a set.
func assertLanes(t *testing.T, label string, screen values.Screen, want ...string) {
	t.Helper()
	got := workVisibleTitles(workRegion(t, screen, "lanes").Nav())
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("%s: lanes %q, want %q", label, got, want)
	}
}

func assertVisible(t *testing.T, label string, nav values.Nav, want ...string) {
	t.Helper()
	if got := workVisibleTitles(nav); !slices.Equal(got, want) {
		t.Fatalf("%s shows %q, want %q", label, got, want)
	}
}

// stackPanel is one region panel of the stacked right column.
type stackPanel struct {
	title string
	flex  int
}

// workLayout is the projected nav-stack: the body's kind, its two children
// (the nav and the stacked column) and the column's region panels.
type workLayout struct {
	kind             string
	navTitle         string
	navFlex, colFlex int
	panels           []stackPanel
}

func workStack(t *testing.T, proto *subsystems.Prototype, screen values.Screen) workLayout {
	t.Helper()
	nodes := proto.UI().Project(screen).Nodes()
	var out workLayout
	column := ""
	for _, n := range nodes {
		if n.Facts["stacked"] != nil {
			column = n.ID
			for _, kid := range n.Children {
				out.panels = append(out.panels, stackPanel{kid.Title, kid.Box.Flex})
			}
		}
	}
	if column == "" {
		t.Fatal("work page drew no stacked column")
	}
	for _, n := range nodes {
		if len(n.Children) == 2 && n.Children[1].ID == column {
			out.kind = string(n.Kind)
			out.navTitle, out.navFlex = n.Children[0].Title, n.Children[0].Box.Flex
			out.colFlex = n.Children[1].Box.Flex
		}
	}
	return out
}

func TestWorkPageNavStackLayout(t *testing.T) {
	_, proto := openPrototypeStore(t)
	seedWork(t, proto)

	screen := openWork(t, proto, nil)
	layout := workStack(t, proto, screen)
	if layout.kind != "hstack" || layout.navTitle != "Linked" || layout.navFlex != 22 || layout.colFlex != 78 {
		t.Fatalf("nav-stack body is %+v", layout)
	}
	if want := []stackPanel{{"Lanes", 35}, {"Tasks", 65}}; !slices.Equal(layout.panels, want) {
		t.Fatalf("stacked right column %+v, want %+v", layout.panels, want)
	}
	if focused := collectionRegion(t, screen); focused.ID() != "work/tasks" || focused.LocalMode() != "work-outline" {
		t.Fatalf("Work opened focused on %s (%s), want the task outline", focused.ID(), focused.LocalMode())
	}
	// Unscoped, every lane rolls up to its root lane, once.
	assertLanes(t, "unscoped", screen, "North root lane", "Grand own lane", "Child lane", "South lane")
	// Lanes sit directly above Tasks: one focus move up.
	if up := listKeys(t, proto, screen, "ctrl+k"); collectionRegion(t, up).ID() != "work/lanes" {
		t.Fatalf("one move up from Tasks focused %s, want Lanes", collectionRegion(t, up).ID())
	}

	setWorkSetting(t, proto, "work.lanesHeightPct", 50)
	if want, got := []stackPanel{{"Lanes", 50}, {"Tasks", 50}}, workStack(t, proto, openWork(t, proto, nil)).panels; !slices.Equal(got, want) {
		t.Fatalf("work.lanesHeightPct=50 gave %+v, want %+v", got, want)
	}
}

func TestWorkLanesClosestScopeRollUpToRootLanes(t *testing.T) {
	_, proto := openPrototypeStore(t)
	f := seedWork(t, proto)
	scoped := func(rec values.Record) values.Screen {
		ref := rec.Ref()
		return openWork(t, proto, &ref)
	}
	// Grand's own lanes match; its child lane walks two parents up to the root.
	assertLanes(t, "Grand", scoped(f.grand), "North root lane", "Grand own lane")
	// A pane with no lanes walks up to its task.
	assertLanes(t, "pane", scoped(f.pane), "Child lane")
	// A task's lanes include its subtree's, each rolled up to its root.
	assertLanes(t, "Root", scoped(f.root), "North root lane", "Grand own lane", "Child lane")
	// A task with no lanes in its subtree walks up to its project.
	assertLanes(t, "Sibling", scoped(f.sibling), "North root lane", "Grand own lane", "Child lane")

	setWorkSetting(t, proto, "work.rootLanesOnly", false)
	assertLanes(t, "Grand without rollup", scoped(f.grand), "Grand child lane", "Grand own lane")
}

func TestWorkPageOutlineEnterCreatesTaskBelow(t *testing.T) {
	_, proto := openPrototypeStore(t)
	f := seedWork(t, proto)
	scope := f.north.Ref()
	screen := openWork(t, proto, &scope)
	assertVisible(t, "North outline", collectionRegion(t, screen).Nav(), "Root", "Child", "Grand", "Sibling", "Sibling kid")

	screen = listKeys(t, proto, screen, "enter")
	assertOutlineInput(t, screen, "")
	screen = prototypeKey(t, proto, screen, "paste", "Next step")
	screen = listKeys(t, proto, screen, "enter")
	created, ok := collectionRegion(t, screen).Selected()
	if !ok || created.Title() != "Next step" {
		t.Fatalf("Enter did not create and select the task: %s", screen.FormatSummary())
	}
	saved := loadPrototypeRecord(t, proto, created.Ref())
	if project, _ := saved.Field("project").AsRef(); project != f.north.Ref() {
		t.Fatalf("task created in North's outline has project %v", saved.Field("project").Value)
	}
	if parent, has := saved.Field("parent").AsRef(); has && !parent.IsZero() {
		t.Fatalf("Enter on Root created a task under %v, want Root's sibling below it", parent)
	}
	screen = listKeys(t, proto, screen, "enter") // a blank draft closes the editor
	if _, editing := collectionRegion(t, screen).Input(); editing || screen.Top().Z() != 0 {
		t.Fatalf("a blank draft left the editor open: %s", screen.FormatSummary())
	}
	assertVisible(t, "North outline", collectionRegion(t, screen).Nav(), "Root", "Child", "Grand", "Next step", "Sibling", "Sibling kid")

	// The Outline page keeps its own Enter: the Work row is additive.
	outline := openInlineOutline(t, proto, proto.TasksRoute())
	outline = listKeys(t, proto, outline, "enter")
	if _, editing := collectionRegion(t, outline).Input(); editing {
		t.Fatal("Enter on the Outline page opened the Work page's create-below editor")
	}
}

func TestWorkScopePickerWalksCollapsedTreeAndScopesAtAnyDepth(t *testing.T) {
	_, proto := openPrototypeStore(t)
	f := seedWork(t, proto)
	screen := openWork(t, proto, nil)
	tabs := len(screen.Tabs().Pages())

	picker := listKeys(t, proto, screen, "P")
	assertRouteLayer(t, picker, "work_scope_picker", 1)
	assertVisible(t, "collapsed picker", collectionRegion(t, picker).Nav(), "North", "South")

	// Depth 0: Enter on a project scopes Work to it.
	scoped := listKeys(t, proto, picker, "enter")
	assertWorkScope(t, scoped, f.north.Ref(), tabs)
	assertVisible(t, "North tasks", collectionRegion(t, scoped).Nav(), "Root", "Child", "Grand", "Sibling", "Sibling kid")
	assertLanes(t, "North", scoped, "North root lane", "Grand own lane", "Child lane")

	// l opens a fold then steps into it; h closes it again.
	picker = listKeys(t, proto, scoped, "P", "l")
	assertVisible(t, "North opened", collectionRegion(t, picker).Nav(), "North", "Root", "Sibling", "South")
	picker = listKeys(t, proto, picker, "l", "l", "l", "l", "l")
	assertSelection(t, collectionRegion(t, picker).Nav(), "Grand")
	assertVisible(t, "walked to depth 3", collectionRegion(t, picker).Nav(), "North", "Root", "Child", "Grand", "Child pane", "Sibling", "South")
	back := listKeys(t, proto, picker, "h")
	assertSelection(t, collectionRegion(t, back).Nav(), "Child")

	// Depth 3: Enter on the sub-task scopes Work to it, in the same tab.
	scoped = listKeys(t, proto, picker, "enter")
	assertWorkScope(t, scoped, f.grand.Ref(), tabs)
	assertVisible(t, "Grand tasks", collectionRegion(t, scoped).Nav(), "Grand")
	assertLanes(t, "Grand", scoped, "North root lane", "Grand own lane")
}

func assertWorkScope(t *testing.T, screen values.Screen, scope values.Ref, tabs int) {
	t.Helper()
	route := screen.ActiveRoute()
	if screen.Top().Z() != 0 || route.View != "work" || route.Ref == nil || *route.Ref != scope {
		t.Fatalf("Enter did not scope Work to %s: %s", scope, screen.FormatSummary())
	}
	if got := len(screen.Tabs().Pages()); got != tabs {
		t.Fatalf("scoping opened %d tabs, want the Work tab replaced in place (%d)", got, tabs)
	}
}

func TestWorkLanesScopeFollowsPickOrOwningProject(t *testing.T) {
	_, proto := openPrototypeStore(t)
	f := seedWork(t, proto)
	scope := f.grand.Ref()
	screen := openWork(t, proto, &scope)
	assertLanes(t, "scope", screen, "North root lane", "Grand own lane")

	screen = listKeys(t, proto, screen, "g", "P")
	if got := mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "work.lanesScope"}).Field("value").DisplayText(); got != "project" {
		t.Fatalf("g P left work.lanesScope at %q", got)
	}
	// Every root lane of the owning project, never another project's.
	assertLanes(t, "project", screen, "North root lane", "Grand own lane", "Child lane")
	// The outline stays zoomed on the sub-task three levels down.
	assertVisible(t, "project: tasks", workRegion(t, screen, "tasks").Nav(), "Grand")

	screen = listKeys(t, proto, screen, "g", "P")
	assertLanes(t, "scope again", screen, "North root lane", "Grand own lane")
}

// queuedTitles reads the work items of the one queue, in dispatch order.
func queuedTitles(t *testing.T, proto *subsystems.Prototype) (string, []string) {
	t.Helper()
	set, err := proto.Records().Query(values.QuerySpec{Kind: "queue"})
	if err != nil {
		t.Fatal(err)
	}
	var queues []string
	var items []values.Record
	for _, rec := range set.Items() {
		if parent, _ := rec.Field("parent").AsRef(); parent.IsZero() {
			queues = append(queues, rec.Title())
		} else {
			items = append(items, rec)
		}
	}
	if len(queues) != 1 {
		t.Fatalf("dispatch made queues %q, want one", queues)
	}
	var titles []string
	for _, rec := range values.NewRecordSet(items, proto.Records().Reader()).SortBy("order", false).Items() {
		titles = append(titles, rec.Title())
	}
	return queues[0], titles
}

func TestWorkDispatchQueuesTasksWithDescendants(t *testing.T) {
	for _, tc := range []struct {
		name     string
		keys     []string
		children bool
		want     []string
	}{
		{"focused parent brings its subtree", []string{"Q"}, true, []string{"Root", "Child", "Grand"}},
		{"marked rows dedupe in outline order", []string{"j", "j", "m", "k", "m", "j", "j", "m", "Q"}, true, []string{"Child", "Grand", "Sibling", "Sibling kid"}},
		{"children opt-out", []string{"j", "m", "Q"}, false, []string{"Child"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, proto := openPrototypeStore(t)
			f := seedWork(t, proto)
			if !tc.children {
				setWorkSetting(t, proto, "work.dispatchIncludeChildren", false)
			}
			scope := f.north.Ref()
			screen := listKeys(t, proto, openWork(t, proto, &scope), tc.keys...)
			queue, titles := queuedTitles(t, proto)
			if queue != "North work queue" || !slices.Equal(titles, tc.want) {
				t.Fatalf("queued %q on %q, want %q on North work queue (%s)", titles, queue, tc.want, screen.FormatSummary())
			}
		})
	}
}

func TestWorkOpensScopedToWhereItCameFrom(t *testing.T) {
	_, proto := openPrototypeStore(t)
	f := seedWork(t, proto)
	page, err := proto.UI().Open(values.Route{View: "index", Params: values.Map{"kind": "pane"}})
	if err != nil {
		t.Fatal(err)
	}
	screen := commandCollection(t, proto, proto.UI().Mount(page), "app.openWork", nil)
	if route := screen.ActiveRoute(); route.View != "work" || route.Ref == nil || *route.Ref != f.pane.Ref() {
		t.Fatalf("Work opened from a pane got %s", screen.FormatSummary())
	}
	// A pane scope zooms the outline on the pane's task.
	assertVisible(t, "pane tasks", workRegion(t, screen, "tasks").Nav(), "Child", "Grand")

	lanes, err := proto.UI().Open(values.Route{View: "index", Params: values.Map{"kind": "lane"}})
	if err != nil {
		t.Fatal(err)
	}
	screen = commandCollection(t, proto, proto.UI().Mount(lanes), "app.openWork", nil)
	if route := screen.ActiveRoute(); route.View != "work" || route.Ref != nil {
		t.Fatalf("Work opened from a lane should be unscoped, got %s", screen.FormatSummary())
	}
}
