package subsystems_test

import (
	"fmt"
	"hash/fnv"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestPanesFocusRootTask(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	root := createPortalRecord(t, proto, "task", values.Map{"title": "Root"})
	child := createPortalRecord(t, proto, "task", values.Map{"title": "Child", "parent": root.Ref()})
	pane := createPortalRecord(t, proto, "pane", values.Map{"title": "Root pane", "task": root.Ref(), "runStatus": "running"})
	createPortalRecord(t, proto, "document", values.Map{"title": "Root pane notes", "pane": pane.Ref()})
	h := mountPanes(t, proto)

	h.wantGroup("Root", "Root", "Root pane")
	h.selectRow("Root")
	if !h.region("nav").Nav().IsProjectRow(root.Ref()) {
		t.Fatal("root task header is not selectable")
	}
	h.key("enter")
	page := h.focusPage()
	if page.Route().Key() != root.Route("project-live").Key() {
		t.Fatalf("root header opened %s", page.Route().Key())
	}
	section := workspaceRegion(t, page, "sections")
	requireWorkspaceGroup(t, section, "Panes", pane.Title())
	requireWorkspaceGroup(t, section, "Tasks", child.Title())
	requireWorkspaceGroup(t, section, "Documents", "Root pane notes")
}

func TestPanesFocusProjectAndPane(t *testing.T) {
	t.Parallel()
	store, proto := openPrototypeStore(t)
	f := seedPanes(t, proto)
	store.Registry().Register(data.NormalizeSchema(data.Schema{Kind: "artifact", Title: "Artifact"}))
	turn := createPortalRecord(t, proto, "turn", values.Map{"title": "Build turn", "pane": f.build.Ref()})
	artifact := createPortalRecord(t, proto, "artifact", values.Map{"title": "Unread artifact", "turn": turn.Ref(), "unread": true})
	link := createPortalRecord(t, proto, "context", values.Map{
		"title": "Unread link", "pane": f.build.Ref(), "contextKind": "url", "value": "https://example.test",
		"readStatus": "unread",
	})
	createPortalRecord(t, proto, "context", values.Map{"title": "Read other context", "pane": f.review.Ref(), "contextKind": "file", "value": "other.go"})
	createPortalRecord(t, proto, "context", values.Map{"title": "Project-only context", "project": f.alpha.Ref(), "contextKind": "file", "value": "project.go"})
	createPortalRecord(t, proto, "context", values.Map{"title": "Turn context", "turn": turn.Ref(), "contextKind": "file", "value": "turn.go"})
	createPortalRecord(t, proto, "document", values.Map{"title": "Outside document", "pane": f.review.Ref()})
	createPortalRecord(t, proto, "document", values.Map{"title": "Ungrouped notes", "pane": f.loose.Ref()})
	if _, err := link.Relate("about", f.review.Ref()); err != nil {
		t.Fatal(err)
	}

	h := mountPanes(t, proto)
	h.selectRow("Alpha")
	h.key("F")
	wantPanesFocus(t, h, []string{"⚙ Switches", "← Back to all projects"}, "Unread (other projects)", "Unread (Alpha)", "Alpha", "Everywhere (Alpha)")
	h.wantGroup("Alpha", "Alpha", "Build")
	if slices.Contains(h.sectionItems("Unread (other projects)"), "Ungrouped notes") {
		t.Fatal("ungrouped pane's unread item appeared under other projects")
	}
	h.wantGroup("Everywhere (Alpha)", everywhereTitles()...)
	if page := h.focusPage(); page.Route().Key() != f.alpha.Route("project-live").Key() {
		t.Fatalf("project focus opened %s", page.Route().Key())
	}
	nav := h.region("nav").Nav()
	buildGlyph, reviewGlyph := nav.PaneGlyph(f.build.Ref()), nav.PaneGlyph(f.review.Ref())
	if buildGlyph == "" || reviewGlyph == "" || buildGlyph == reviewGlyph {
		t.Fatalf("pane glyphs: Build %q, Review %q", buildGlyph, reviewGlyph)
	}
	assertUnread := func(section string, ref values.Ref, glyph, kindGlyph string) {
		t.Helper()
		nav := h.region("nav").Nav()
		found := false
		for _, group := range nav.Groups() {
			if group.Section() != section && group.Label != section {
				continue
			}
			for _, row := range group.Items.Items() {
				if row.Kind() == "pane" {
					t.Fatalf("%q contains pane %s", section, row.Ref())
				}
				if row.Ref() != ref {
					continue
				}
				found = true
				if gutter := nav.RowGutter(row); len(gutter) < 2 ||
					gutter[len(gutter)-2].Label != glyph || gutter[len(gutter)-1].Label != kindGlyph {
					t.Fatalf("%s gutter in %q = %#v, want %q then %q", ref, section, gutter, glyph, kindGlyph)
				}
			}
		}
		if !found {
			t.Fatalf("%q has no %s", section, ref)
		}
	}
	assertUnread("Unread (Alpha)", artifact.Ref(), buildGlyph, "◇")
	assertUnread("Unread (Alpha)", link.Ref(), buildGlyph, "↗")
	assertUnread("Unread (other projects)", link.Ref(), reviewGlyph, "↗")
	// Expand only the Build unread group on demand; peer unread group stays collapsed.
	h.selectCollapsedGroup("Unread (Alpha) / Build")
	h.key("enter")
	if nav := h.region("nav").Nav(); !nav.GroupExpanded("Unread (Alpha) / Build") || nav.GroupExpanded("Unread (other projects) / Review") {
		t.Fatal("expanding Unread (Alpha) / Build did not keep peer unread group collapsed")
	}
	h.selectRow(artifact.Title())
	h.key("enter")
	// An unread artifact opens the workspace of the pane it is unread for.
	if route := h.focusPage().Route(); route.Ref == nil || *route.Ref != f.build.Ref() || route.View == "show" {
		t.Fatalf("unread item opened %s", route.Key())
	}
	h.key("h")
	h.selectRow("Context")
	h.key("enter")
	wantScopedPaneCollection(t, h, f.alpha.Ref(), []string{"Unread link", "Project-only context", "Turn context"}, []string{"Read other context"})
	h.key("h")
	h.selectRow("Build")
	h.key("x")
	h.selectRow("Build helper")
	h.key("F")
	wantPanesFocus(t, h, []string{"⚙ Switches", "← Back to all projects", "← Back to Alpha"}, "Unread (other panes)", "Unread (Build)", "Build", "Everywhere (Build)")
	h.wantGroup("Build", append([]string{"Build"}, buildExtras...)...)
	h.wantGroup("Everywhere (Build)", everywhereTitles()...)
	assertUnread("Unread (Build)", link.Ref(), buildGlyph, "↗")
	assertUnread("Unread (other panes)", link.Ref(), reviewGlyph, "↗")
	h.selectRow("Context")
	h.key("enter")
	wantScopedPaneCollection(t, h, f.build.Ref(), []string{"Unread link", "Turn context"}, []string{"Project-only context", "Read other context"})
	h.key("h")
	h.selectRow("← Back to Alpha")
	h.key("enter")
	wantPanesFocus(t, h, []string{"⚙ Switches", "← Back to all projects"}, "Unread (other projects)", "Unread (Alpha)", "Alpha", "Everywhere (Alpha)")
	h.selectRow("Alpha")
	h.key("F")
	wantUnfocusedPanes(t, h, f.alpha.Ref())

	h.key("F")
	if err := h.selectUnreadOccurrence(link.Ref(), buildGlyph); err != nil {
		t.Fatal(err)
	}
	h.key("F")
	wantPanesFocus(t, h, []string{"⚙ Switches", "← Back to all projects", "← Back to Alpha"}, "Unread (other panes)", "Unread (Build)", "Build", "Everywhere (Build)")
	h.selectRow("← Back to all projects")
	h.key("enter")

	h.selectRow("Scratch")
	h.key("F")
	wantPanesFocus(t, h, []string{"⚙ Switches", "← Back to all projects"}, "Unread (other panes)", "Unread (Scratch)", "Scratch", "Everywhere (Scratch)")
	h.selectRow("← Back to all projects")
	h.key("enter")
	wantUnfocusedPanes(t, h, f.loose.Ref())
}

// TestPanesFocusTasksScopeSetting opens Tasks from a focused project: the
// outline stays whole unless panes.tasksScopeToFocus narrows it.
func TestPanesFocusTasksScopeSetting(t *testing.T) {
	t.Parallel()
	for _, scoped := range []bool{false, true} {
		t.Run(fmt.Sprint("scoped=", scoped), func(t *testing.T) {
			t.Parallel()
			_, proto := openPrototypeStore(t)
			f := seedPanes(t, proto)
			createPortalRecord(t, proto, "task", values.Map{"title": "Outside task", "project": f.beta.Ref()})
			setSetting(t, proto, "panes.tasksScopeToFocus", scoped)
			h := mountPanes(t, proto)
			h.selectRow("Alpha")
			h.key("F")
			h.selectRow("Tasks")
			h.key("enter")
			if scoped {
				wantScopedPaneCollection(t, h, f.alpha.Ref(), []string{"Ship it"}, []string{"Outside task"})
				return
			}
			wantScopedPaneCollection(t, h, values.Ref{}, []string{"Ship it", "Outside task"}, nil)
		})
	}
}

func TestPanesFocusPickerAndSettings(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	f := seedPanes(t, proto)
	unconnected := createPortalRecord(t, proto, "project", values.Map{"title": "Unconnected project"})
	root := createPortalRecord(t, proto, "task", values.Map{"title": "Root without a pane"})
	child := createPortalRecord(t, proto, "task", values.Map{"title": "Child without a pane", "parent": root.Ref()})
	archivedRoot := createPortalRecord(t, proto, "task", values.Map{"title": "Archived root"})
	archivedProject := createPortalRecord(t, proto, "project", values.Map{"title": "Archived project"})
	for _, rec := range []values.Record{archivedRoot, archivedProject} {
		if _, err := rec.Archive(); err != nil {
			t.Fatal(err)
		}
	}

	h := mountPanes(t, proto)
	h.selectRow("Build")
	h.key("g")
	h.key("F")
	top := h.screen.Top()
	if top.Z() != 1 || top.Page().Route().View != "modal.picker" {
		t.Fatalf("g F opened %s at z=%d", top.Page().Route().View, top.Z())
	}
	picker, _ := top.Page().FocusedRegion()
	list := picker.Nav().VisibleItems().Items()
	for _, test := range []struct {
		rec  values.Record
		want bool
	}{
		{f.alpha, true}, {unconnected, true}, {root, true},
		{child, false}, {archivedRoot, false}, {archivedProject, false},
	} {
		if got := slices.ContainsFunc(list, func(row values.Record) bool { return row.Ref() == test.rec.Ref() }); got != test.want {
			t.Fatalf("picker contains %s = %t", test.rec.Ref(), got)
		}
	}
	for _, rec := range list {
		if rec.Ref() == root.Ref() {
			break
		}
		h.key("j")
	}
	h.key("enter")
	wantPanesFocus(t, h, []string{"⚙ Switches", "← Back to all projects"}, "Unread (other projects)", "Root without a pane", "Everywhere (Root without a pane)")
	if got := h.focusPage().Route().Key(); got != root.Route("project-live").Key() {
		t.Fatalf("picker opened %s", got)
	}
	h.selectRow("← Back to all projects")
	h.key("enter")
	wantUnfocusedPanes(t, h, f.build.Ref())

	h.selectRow("Build")
	h.key("F")
	nav := h.region("nav").Nav()
	if nav.PaneGlyph(f.build.Ref()) == "" || len(h.sectionItems("Unread (other panes)")) == 0 {
		t.Fatal("focused settings defaults missing")
	}
	setSetting(t, proto, "panes.paneGlyphs", false)
	setSetting(t, proto, "panes.focusShowOtherUnread", false)
	h.step(values.LayoutEvent{})
	wantPanesFocus(t, h, []string{"⚙ Switches", "← Back to all projects", "← Back to Alpha"}, "Unread (Build)", "Build", "Everywhere (Build)")
	nav = h.region("nav").Nav()
	if got := nav.PaneGlyph(f.build.Ref()); got != "" {
		t.Fatalf("glyph after opt-out: %q", got)
	}
	for _, group := range nav.Groups() {
		if group.Section() == "Unread (Build)" || group.Label == "Unread (Build)" {
			for _, row := range group.Items.Items() {
				if got := nav.RowGutter(row); len(got) != 3 {
					t.Fatalf("unread row gutter with pane glyphs disabled: %#v", got)
				}
			}
		}
	}
}

func TestPanesFocusGlyphsResolveCollisionsDeterministically(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	var panes []values.Record
	// More panes than the initial palette ensures a collision and exercises overflow.
	for range 27 {
		panes = append(panes, createPortalRecord(t, proto, "pane", values.Map{"title": "Glyph pane", "runStatus": "running"}))
	}
	h := mountPanes(t, proto)
	slices.SortFunc(panes, func(a, b values.Record) int { return strings.Compare(a.Ref().ID, b.Ref().ID) })
	palette := []rune("◈◆▲●■✦❖◉★✚♦✧◐◑◒◓✪✺❂✹✵⬟⬢⬣")
	used := map[string]bool{}
	nav := h.region("nav").Nav()
	for i, pane := range panes {
		glyph := nav.PaneGlyph(pane.Ref())
		if glyph == "" || len([]rune(glyph)) != 1 || used[glyph] {
			t.Fatalf("pane %s has non-unique or invalid glyph %q", pane.Ref(), glyph)
		}
		if i < len(palette) {
			hash := fnv.New32a()
			_, _ = hash.Write([]byte(pane.Ref().ID))
			index := int(hash.Sum32() % uint32(len(palette)))
			for used[string(palette[index])] {
				index = (index + 1) % len(palette)
			}
			if want := string(palette[index]); glyph != want {
				t.Fatalf("pane %s glyph = %q, want %q from the probe", pane.Ref(), glyph, want)
			}
		}
		used[glyph] = true
	}
	fresh := mountPanes(t, proto).region("nav").Nav()
	for _, pane := range panes {
		if fresh.PaneGlyph(pane.Ref()) != nav.PaneGlyph(pane.Ref()) {
			t.Fatalf("reloading changed %s's glyph", pane.Ref())
		}
	}
}

func (h *panesHarness) selectUnreadOccurrence(ref values.Ref, glyph string) error {
	nav := h.region("nav").Nav()
	for i, row := range h.rail() {
		gutter := nav.RowGutter(row)
		// The unread marker can share a glyph with a pane identity.
		if row.Ref() == ref && len(gutter) >= 2 && gutter[len(gutter)-2].Label == glyph {
			for range len(h.rail()) {
				switch cursor := h.region("nav").Nav().Window().Cursor; {
				case cursor < i:
					h.key("j")
				case cursor > i:
					h.key("k")
				default:
					return nil
				}
			}
			return fmt.Errorf("could not reach %s's occurrence at %d", ref, i)
		}
	}
	return fmt.Errorf("no occurrence of %s with pane glyph %q", ref, glyph)
}

func (h *panesHarness) sectionLabels() []string {
	var out []string
	for _, group := range h.region("nav").Nav().Groups() {
		name := group.Section()
		if name == "" {
			name = group.Label
		}
		if len(out) == 0 || out[len(out)-1] != name {
			out = append(out, name)
		}
	}
	return out
}

func (h *panesHarness) sectionItems(section string) []string {
	var out []string
	for _, group := range h.region("nav").Nav().Groups() {
		if group.Section() == section || group.Label == section {
			for _, rec := range group.Items.Items() {
				out = append(out, rec.Title())
			}
		}
	}
	return out
}

func (h *panesHarness) selectCollapsedGroup(label string) {
	h.t.Helper()
	for i, row := range h.rail() {
		if got, ok := values.CollapsedGroupLabel(row); ok && got == label {
			for range len(h.rail()) + 1 {
				switch cursor := h.region("nav").Nav().Window().Cursor; {
				case cursor < i:
					h.key("j")
				case cursor > i:
					h.key("k")
				default:
					return
				}
			}
			h.t.Fatalf("could not reach collapsed group %q at %d", label, i)
		}
	}
	h.t.Fatalf("rail has no collapsed group %q in %v", label, h.railTitles())
}

func wantPanesFocus(t *testing.T, h *panesHarness, links []string, sections ...string) {
	t.Helper()
	if got := h.sectionLabels(); !slices.Equal(got, sections) {
		t.Fatalf("sections = %v, want %v", got, sections)
	}
	if got := h.railTitles(); len(got) < len(links) || !slices.Equal(got[:len(links)], links) {
		t.Fatalf("rail rows = %v, want prefix %v", got, links)
	}
}

func wantUnfocusedPanes(t *testing.T, h *panesHarness, selected values.Ref) {
	t.Helper()
	row, _ := h.region("nav").Selected()
	if row.Ref() != selected || !slices.Contains(h.groupLabels(), "Everywhere") || slices.Contains(h.railTitles(), "← Back to all projects") {
		t.Fatalf("clear focus left %s selected in %v, want %s in All Projects", row.Ref(), h.groupLabels(), selected)
	}
}

func wantScopedPaneCollection(t *testing.T, h *panesHarness, ref values.Ref, include, exclude []string) {
	t.Helper()
	page := h.focusPage()
	route := page.Route()
	scope, _ := values.Args(route.Params).Ref("scopeRef")
	if route.View != "panes_collection" || scope != ref {
		t.Fatalf("collection route = %s, want scope %s", route.Key(), ref)
	}
	list := workspaceRegion(t, page, "list").Nav().Items().Items()
	titles := make([]string, 0, len(list))
	for _, rec := range list {
		titles = append(titles, rec.Title())
	}
	for _, title := range include {
		if !slices.Contains(titles, title) {
			t.Fatalf("collection %v is missing %q", titles, title)
		}
	}
	for _, title := range exclude {
		if slices.Contains(titles, title) {
			t.Fatalf("collection %v includes %q from outside the scope", titles, title)
		}
	}
}
