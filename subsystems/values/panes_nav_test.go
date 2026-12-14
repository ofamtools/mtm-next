package values

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
)

// panesTestReader is an in-memory graph: records by ref and the records
// related to each.
type panesTestReader struct {
	records map[Ref]Record
	order   []Ref
	related map[Ref][]Ref
	gone    map[string]bool
	known   bool
}

func newPanesTestReader() *panesTestReader {
	return &panesTestReader{records: map[Ref]Record{}, related: map[Ref][]Ref{}, gone: map[string]bool{}}
}

func (r *panesTestReader) add(kind, id string, raw Map) Record {
	ref := Ref{Kind: kind, ID: id}
	fields := Map{"title": id, "archiveStatus": "active"}
	for name, value := range raw {
		fields[name] = value
	}
	rec := NewRecord(ref, Schema{Kind: kind}, fields, r, nil)
	if _, seen := r.records[ref]; !seen {
		r.order = append(r.order, ref)
	}
	r.records[ref] = rec
	return rec
}

func (r *panesTestReader) link(from Record, to ...Record) {
	for _, rec := range to {
		r.related[from.Ref()] = append(r.related[from.Ref()], rec.Ref())
	}
}

func (r *panesTestReader) Load(ref Ref) (Record, error) {
	rec, ok := r.records[ref]
	if !ok {
		return Record{}, fmt.Errorf("no record %s", ref)
	}
	return rec, nil
}

func (r *panesTestReader) Query(spec QuerySpec) (RecordSet, error) {
	var out []Record
	for _, ref := range r.order {
		rec := r.records[ref]
		if ref.Kind != spec.Kind {
			continue
		}
		if !spec.IncludeArchived && rec.Field("archiveStatus").DisplayText() == "archived" {
			continue
		}
		out = append(out, rec)
	}
	return NewRecordSet(out, r).Filter(testPaneFilter(spec.Filter)).SortBy(spec.SortBy, spec.Desc), nil
}

func testPaneFilter(filter *FilterSpec) FilterSpec {
	if filter == nil {
		return FilterSpec{}
	}
	return *filter
}

func (r *panesTestReader) Related(from Ref, kind string) ([]Record, error) {
	var out []Record
	for _, ref := range r.related[from] {
		if ref.Kind == kind {
			out = append(out, r.records[ref])
		}
	}
	return out, nil
}

func (r *panesTestReader) Schema(kind string) (Schema, bool) { return Schema{Kind: kind}, true }
func (r *panesTestReader) Rev() int64                        { return 1 }

// panesHostReader also answers for a terminal host that runs panes.
type panesHostReader struct{ *panesTestReader }

func (r panesHostReader) PaneLive(id string) (bool, bool) { return !r.gone[id], r.known }

type panesTestSettings map[string]any

func (s panesTestSettings) String(key, fallback string) string {
	if value, ok := s[key].(string); ok {
		return value
	}
	return fallback
}

func (s panesTestSettings) Bool(key string, fallback bool) bool {
	if value, ok := s[key].(bool); ok {
		return value
	}
	return fallback
}

func (s panesTestSettings) Int(key string, fallback int) int {
	if value, ok := s[key].(int); ok {
		return value
	}
	return fallback
}

// builtinPanesConfig mirrors the panes config the built-in page ships; the
// page itself is exercised by the subsystems page tests.
func builtinPanesConfig(t *testing.T) PanesNavConfig {
	t.Helper()
	var cfg PanesNavConfig
	if err := json.Unmarshal([]byte(panesTestConfig), &cfg); err != nil {
		t.Fatal(err)
	}
	return cfg
}

const panesTestConfig = `{
  "kind": "pane",
  "liveWhen": [
    {"field": "runStatus", "op": "eq", "value": "needs_you"},
    {"field": "runStatus", "op": "eq", "value": "running"},
    {"field": "runStatus", "op": "eq", "value": "waiting"},
    {"field": "runStatus", "op": "eq", "value": "idle"},
    {"field": "runStatus", "op": "eq", "value": "done"}
  ],
  "showDefunctSetting": "panes.showDefunct",
  "childFields": ["parentPane", "parent"],
  "childWhen": [{"field": "paneKind", "op": "eq", "value": "subagent"}],
  "projectKind": "project",
  "projectFields": ["project"],
  "projectVia": ["task", "lane", "parent"],
  "projectRootKinds": ["task"],
  "projectRootEmpty": "parent",
  "ungroupedLabel": "No project",
  "paneView": "terminal",
  "paneViewSetting": "panes.paneView",
  "showExtrasSetting": "panes.showExtrasByDefault",
  "extras": [
    {"id": "subpanes", "label": "Subpanes", "children": true, "glyph": "▸"},
    {"id": "pages", "label": "Pages", "kind": "ui.page", "glyph": "¶"},
    {"id": "questions", "label": "Questions", "kind": "question", "glyph": "?"},
    {"id": "commands", "label": "Commands", "kind": "command", "glyph": "$"},
    {"id": "lanes", "label": "Lanes", "kind": "lane", "glyph": "≡"},
    {"id": "tasks", "label": "Tasks", "kind": "task", "fields": ["task"], "glyph": "☐"},
    {"id": "documents", "label": "Documents", "kind": "document", "glyph": "▤"}
  ],
  "global": {
    "label": "Everywhere",
    "items": [
      {"id": "tasks", "kind": "route", "title": "Tasks", "route": {"view": "panes_collection", "params": {"kind": "task", "title": "Tasks"}}},
      {"id": "lanes", "kind": "route", "title": "Lanes", "route": {"view": "panes_collection", "params": {"kind": "lane", "title": "Lanes"}}},
      {"id": "pages", "kind": "route", "title": "Pages", "route": {"view": "panes_collection", "params": {"kind": "ui.page", "title": "Pages"}}},
      {"id": "questions", "kind": "route", "title": "Questions", "route": {"view": "panes_collection", "params": {"kind": "question", "title": "Questions"}}},
      {"id": "commands", "kind": "route", "title": "Commands", "route": {"view": "panes_collection", "params": {"kind": "command", "title": "Commands"}}},
      {"id": "panes", "kind": "route", "title": "Panes", "route": {"view": "panes_collection", "params": {"kind": "pane", "title": "Panes"}}},
      {"id": "subpanes", "kind": "route", "title": "Subpanes", "route": {"view": "panes_collection", "params": {"kind": "pane", "title": "Subpanes", "children": true}}}
    ]
  },
  "rank": {
    "unread": [
      {"field": "unread", "op": "eq", "value": "true"},
      {"kinds": ["ui.page"], "field": "viewedAt", "op": "empty"},
      {"kinds": ["ui.page"], "field": "viewedAt", "op": "before", "value": "updatedAt"},
      {"kinds": ["task", "lane", "question", "command", "document"], "field": "readAt", "op": "empty"},
      {"kinds": ["pane"], "field": "runStatus", "op": "eq", "value": "needs_you"}
    ],
    "pinned": [
      {"field": "pinStatus", "op": "eq", "value": "pinned"},
      {"field": "pinned", "op": "eq", "value": "true"}
    ],
    "recent": ["updatedAt", "createdAt"]
  },
  "gutter": [
    {"signal": "unread", "glyph": "●", "tone": "info"},
    {"signal": "pinned", "glyph": "⚑", "tone": "accent"}
  ]
}`

func panesNav(t *testing.T, reader GraphReader, settings panesTestSettings) Nav {
	t.Helper()
	nav, err := builtinPanesConfig(t).PanesNav("Live Panes", Route{View: "panes"}, reader, settings)
	if err != nil {
		t.Fatal(err)
	}
	return nav
}

func recordIDs(records []Record) []string {
	out := make([]string, 0, len(records))
	for _, rec := range records {
		out = append(out, rec.Ref().ID)
	}
	return out
}

// railRows lists the rail by group: label, then the ids of its rows.
func railRows(nav Nav) map[string][]string {
	out := map[string][]string{}
	for _, group := range nav.Groups() {
		out[group.Label] = recordIDs(group.Items.Items())
	}
	return out
}

func groupLabels(nav Nav) []string {
	var out []string
	for _, group := range nav.Groups() {
		out = append(out, group.Label)
	}
	return out
}

func wantIDs(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("%s = %v, want %v", what, got, want)
	}
}

func selectRailRow(t *testing.T, nav Nav, id string) Nav {
	t.Helper()
	for index, rec := range nav.VisibleItems().Items() {
		if rec.Ref().ID == id {
			return nav.atIndex(index)
		}
	}
	t.Fatalf("rail has no row %s in %v", id, recordIDs(nav.VisibleItems().Items()))
	return nav
}

func TestRankOrdersUnreadThenPinnedThenNewest(t *testing.T) {
	t.Parallel()
	rank := builtinPanesConfig(t).Rank
	reader := newPanesTestReader()
	read := "2026-12-01T00:00:00Z"
	records := []Record{
		reader.add("task", "old", Map{"readAt": read, "updatedAt": "2026-12-01T10:00:00Z"}),
		reader.add("task", "pinned-old", Map{"readAt": read, "pinStatus": "pinned", "updatedAt": "2026-12-02T10:00:00Z"}),
		reader.add("task", "unread-old", Map{"updatedAt": "2026-12-03T10:00:00Z"}),
		reader.add("task", "new", Map{"readAt": read, "updatedAt": "2026-12-09T10:00:00Z"}),
		reader.add("task", "pinned-new", Map{"readAt": read, "pinStatus": "pinned", "updatedAt": "2026-12-08T10:00:00Z"}),
		reader.add("task", "unread-new", Map{"updatedAt": "2026-12-04T10:00:00Z"}),
		reader.add("task", "unread-pinned", Map{"pinStatus": "pinned", "updatedAt": "2026-12-03T12:00:00Z"}),
		reader.add("task", "created-only", Map{"readAt": read, "createdAt": "2026-12-05T10:00:00Z"}),
		reader.add("task", "undated", Map{"readAt": read}),
	}
	wantIDs(t, "rank order", recordIDs(rank.Rank(records)),
		"unread-new", "unread-pinned", "unread-old",
		"pinned-new", "pinned-old",
		"new", "created-only", "old", "undated")
	// Fractional seconds order by time, not by text.
	later := reader.add("task", "later", Map{"readAt": read, "updatedAt": "2026-12-09T10:00:00.5Z"})
	sooner := reader.add("task", "sooner", Map{"readAt": read, "updatedAt": "2026-12-09T10:00:00.25Z"})
	wantIDs(t, "sub-second order", recordIDs(rank.Rank([]Record{sooner, later})), "later", "sooner")
}

func TestRankSignalsPerKind(t *testing.T) {
	t.Parallel()
	rank := builtinPanesConfig(t).Rank
	reader := newPanesTestReader()
	for _, tc := range []struct {
		name   string
		rec    Record
		unread bool
		pinned bool
	}{
		{"unread flag on any kind", reader.add("note", "flag", Map{"unread": true}), true, false},
		{"page never viewed", reader.add("ui.page", "new-page", Map{"updatedAt": "2026-12-02T00:00:00Z"}), true, false},
		{"page changed after viewing", reader.add("ui.page", "stale", Map{"viewedAt": "2026-12-01T00:00:00Z", "updatedAt": "2026-12-02T00:00:00Z"}), true, false},
		{"page viewed at its last change", reader.add("ui.page", "seen", Map{"viewedAt": "2026-12-02T00:00:00Z", "updatedAt": "2026-12-02T00:00:00Z"}), false, false},
		{"question without readAt", reader.add("question", "q", Map{}), true, false},
		{"question read", reader.add("question", "q-read", Map{"readAt": "2026-12-02T00:00:00Z"}), false, false},
		{"pane has no readAt rule", reader.add("pane", "calm", Map{"runStatus": "running"}), false, false},
		{"pane asking for the owner", reader.add("pane", "asking", Map{"runStatus": "needs_you"}), true, false},
		{"pinStatus", reader.add("pane", "pin-status", Map{"pinStatus": "pinned"}), false, true},
		{"pinned bool", reader.add("pane", "pin-bool", Map{"pinned": true}), false, true},
		{"unpinned", reader.add("pane", "no-pin", Map{"pinStatus": "unpinned", "pinned": false}), false, false},
	} {
		if got := rank.IsUnread(tc.rec); got != tc.unread {
			t.Errorf("%s: unread = %v, want %v", tc.name, got, tc.unread)
		}
		if got := rank.IsPinned(tc.rec); got != tc.pinned {
			t.Errorf("%s: pinned = %v, want %v", tc.name, got, tc.pinned)
		}
	}
}

func TestPanesNavShowsOnlyLivePanes(t *testing.T) {
	t.Parallel()
	reader := newPanesTestReader()
	project := reader.add("project", "alpha", nil)
	for _, status := range []string{"needs_you", "running", "waiting", "idle", "done", "dead", "exited", "unknown", ""} {
		id := "pane-" + status
		reader.add("pane", id, Map{"runStatus": status, "project": project.Ref()})
	}
	reader.add("pane", "archived", Map{"runStatus": "done", "archiveStatus": "archived", "project": project.Ref()})

	nav := panesNav(t, reader, nil)
	got := railRows(nav)["alpha"]
	slices.Sort(got)
	wantIDs(t, "live panes", got, "pane-done", "pane-idle", "pane-needs_you", "pane-running", "pane-waiting")

	// The opt-out setting brings every pane back, archived ones included.
	shown := railRows(panesNav(t, reader, panesTestSettings{"panes.showDefunct": true}))["alpha"]
	if len(shown) != 10 {
		t.Fatalf("showDefunct rail = %v, want all 10 panes", shown)
	}
	off := railRows(panesNav(t, reader, panesTestSettings{"panes.showDefunct": false}))["alpha"]
	if len(off) != 5 {
		t.Fatalf("showDefunct=false rail = %v, want the 5 live panes", off)
	}
}

func TestPanesNavWithNoLivePaneShowsNoPane(t *testing.T) {
	t.Parallel()
	reader := newPanesTestReader()
	project := reader.add("project", "alpha", nil)
	reader.add("pane", "dead", Map{"runStatus": "dead", "project": project.Ref()})
	reader.add("pane", "exited", Map{"runStatus": "exited"})
	reader.add("pane", "done", Map{"runStatus": "done", "archiveStatus": "archived", "project": project.Ref()})

	nav := panesNav(t, reader, nil)
	wantIDs(t, "groups with no live pane", groupLabels(nav), "Everywhere")
	for _, rec := range nav.VisibleItems().Items() {
		if rec.Kind() == "pane" {
			t.Fatalf("rail shows %s with no live pane", rec.Ref())
		}
	}
	if nav.HasPaneExtras() || nav.CanTogglePaneExtras() {
		t.Fatal("an empty rail offers extras toggles")
	}
	if toggled := nav.ToggleAllPaneExtras().TogglePaneExtras(); toggled.VisibleItems().Len() != nav.VisibleItems().Len() {
		t.Fatal("toggling extras on an empty rail changed its rows")
	}

	empty := panesNav(t, newPanesTestReader(), nil)
	wantIDs(t, "groups with no pane at all", groupLabels(empty), "Everywhere")
}

func TestPanesNavTerminalHostLiveness(t *testing.T) {
	t.Parallel()
	base := newPanesTestReader()
	base.add("pane", "running", Map{"runStatus": "running"})
	base.add("pane", "stale", Map{"runStatus": "running"})
	base.add("pane", "dead", Map{"runStatus": "dead"})
	base.add("pane", "exited", Map{"runStatus": "exited"})
	base.add("pane", "unknown", Map{"runStatus": "unknown"})
	base.add("pane", "archived", Map{"runStatus": "running", "archiveStatus": "archived"})
	base.add("pane", "done", Map{"runStatus": "done"})
	base.add("pane", "done-gone", Map{"runStatus": "done"})
	base.gone["done-gone"] = true
	base.gone["stale"] = true

	// A host that knows its panes removes one whose record still says running.
	base.known = true
	wantIDs(t, "host-checked rail", railRows(panesNav(t, panesHostReader{base}, nil))["No project"], "running", "dead", "exited", "unknown", "done")
	// A running process stays visible regardless of the stored status.
	base.gone = map[string]bool{}
	wantIDs(t, "host says live, record says ended", railRows(panesNav(t, panesHostReader{base}, nil))["No project"], "running", "stale", "dead", "exited", "unknown", "done", "done-gone")
	// A host with no answer leaves the record to decide.
	base.gone["stale"] = true
	base.known = false
	wantIDs(t, "host without an answer", railRows(panesNav(t, panesHostReader{base}, nil))["No project"], "running", "stale", "done", "done-gone")
	// With no host wired, the record decides.
	wantIDs(t, "record-only rail", railRows(panesNav(t, base, nil))["No project"], "running", "stale", "done", "done-gone")
}

func TestPanesNavRanksProjectsAndSortsPanesByUpdatedAt(t *testing.T) {
	t.Parallel()
	reader := newPanesTestReader()
	read := "2026-12-01T00:00:00Z"
	older := reader.add("project", "Older", Map{"readAt": read, "updatedAt": "2026-12-01T00:00:00Z"})
	newer := reader.add("project", "Newer", Map{"readAt": read, "updatedAt": "2026-12-05T00:00:00Z"})
	pinned := reader.add("project", "Pinned", Map{"readAt": read, "pinStatus": "pinned", "updatedAt": "2026-11-01T00:00:00Z"})
	task := reader.add("task", "task", Map{"project": newer.Ref()})
	lane := reader.add("lane", "lane", Map{"project": pinned.Ref()})

	reader.add("pane", "old-1", Map{"runStatus": "idle", "project": older.Ref(), "updatedAt": "2026-12-02T00:00:00Z"})
	reader.add("pane", "old-2", Map{"runStatus": "idle", "project": older.Ref(), "updatedAt": "2026-12-03T00:00:00Z"})
	reader.add("pane", "old-pinned", Map{"runStatus": "idle", "project": older.Ref(), "pinStatus": "pinned", "updatedAt": "2026-12-01T00:00:00Z"})
	reader.add("pane", "old-asking", Map{"runStatus": "needs_you", "project": older.Ref(), "updatedAt": "2026-11-30T00:00:00Z"})
	reader.add("pane", "via-task", Map{"runStatus": "running", "task": task.Ref(), "updatedAt": "2026-12-02T00:00:00Z"})
	reader.add("pane", "via-lane", Map{"runStatus": "running", "lane": lane.Ref(), "updatedAt": "2026-12-02T00:00:00Z"})
	reader.add("pane", "loose-old", Map{"runStatus": "running", "updatedAt": "2026-12-02T00:00:00Z"})
	reader.add("pane", "loose-new", Map{"runStatus": "running", "updatedAt": "2026-12-09T00:00:00Z"})

	nav := panesNav(t, reader, nil)
	wantIDs(t, "group order", groupLabels(nav), "Pinned", "Newer", "Older", "No project", "Everywhere")
	rows := railRows(nav)
	wantIDs(t, "panes in Older", rows["Older"], "old-2", "old-1", "old-pinned", "old-asking")
	wantIDs(t, "pane found through its task", rows["Newer"], "via-task")
	wantIDs(t, "pane found through its lane", rows["Pinned"], "via-lane")
	wantIDs(t, "panes with no project", rows["No project"], "loose-new", "loose-old")
}

func TestPanesNavRootTaskIsItsPanesProject(t *testing.T) {
	t.Parallel()
	reader := newPanesTestReader()
	read := "2026-12-01T00:00:00Z"
	root := reader.add("task", "Root task", Map{"readAt": read, "updatedAt": "2026-12-02T00:00:00Z"})
	sub := reader.add("task", "sub", Map{"parent": root.Ref()})
	deep := reader.add("task", "deep", Map{"parent": sub.Ref()})
	project := reader.add("project", "Real project", Map{"readAt": read, "updatedAt": "2026-12-01T00:00:00Z"})
	owned := reader.add("task", "owned-root", Map{"project": project.Ref()})
	ownedSub := reader.add("task", "owned-sub", Map{"parent": owned.Ref()})
	lane := reader.add("lane", "lane", Map{"task": deep.Ref()})
	// Two tasks that name each other as parent never reach a root.
	loopA := reader.add("task", "loop-a", Map{"parent": Ref{Kind: "task", ID: "loop-b"}})
	reader.add("task", "loop-b", Map{"parent": loopA.Ref()})

	reader.add("pane", "on-root", Map{"runStatus": "running", "task": root.Ref(), "updatedAt": "2026-12-05T00:00:00Z"})
	reader.add("pane", "on-sub", Map{"runStatus": "running", "task": sub.Ref(), "updatedAt": "2026-12-04T00:00:00Z"})
	reader.add("pane", "on-deep", Map{"runStatus": "running", "task": deep.Ref(), "updatedAt": "2026-12-03T00:00:00Z"})
	reader.add("pane", "via-lane", Map{"runStatus": "running", "lane": lane.Ref(), "updatedAt": "2026-12-02T00:00:00Z"})
	reader.add("pane", "on-owned-sub", Map{"runStatus": "running", "task": ownedSub.Ref()})
	reader.add("pane", "in-loop", Map{"runStatus": "running", "task": loopA.Ref()})
	reader.add("pane", "missing-task", Map{"runStatus": "running", "task": Ref{Kind: "task", ID: "nope"}})

	nav := panesNav(t, reader, nil)
	wantIDs(t, "groups", groupLabels(nav), "Root task", "Real project", "No project", "Everywhere")
	rows := railRows(nav)
	wantIDs(t, "panes of the root task", rows["Root task"], "on-root", "on-sub", "on-deep", "via-lane")
	// A project named anywhere up the chain wins over the root task above it.
	wantIDs(t, "panes of the project", rows["Real project"], "on-owned-sub")
	wantIDs(t, "panes with no root", rows["No project"], "in-loop", "missing-task")

	// With no root kinds configured, only project records group panes.
	cfg := builtinPanesConfig(t)
	cfg.ProjectRootKinds = nil
	plain, err := cfg.PanesNav("Live Panes", Route{View: "panes"}, reader, nil)
	if err != nil {
		t.Fatal(err)
	}
	wantIDs(t, "groups without root kinds", groupLabels(plain), "Real project", "No project", "Everywhere")
}

func TestPanesNavSubpaneExtraKeepsItsRouteAcrossASave(t *testing.T) {
	t.Parallel()
	reader := newPanesTestReader()
	seedExtras(reader)
	// The pane kind is left to its default.
	cfg := builtinPanesConfig(t)
	cfg.Kind = ""
	nav, err := cfg.PanesNav("Live Panes", Route{View: "panes"}, reader, panesTestSettings{"panes.paneView": "pane-home"})
	if err != nil {
		t.Fatal(err)
	}
	nav = selectRailRow(t, nav, "a").TogglePaneExtras()
	view := func(nav Nav, id string) string {
		t.Helper()
		for _, rec := range nav.VisibleItems().Items() {
			if rec.Ref().ID == id {
				return rec.DefaultRoute().View
			}
		}
		t.Fatalf("no rail row %s", id)
		return ""
	}
	if got := view(nav, "a-side"); got != "pane-home" {
		t.Fatalf("subpane extra opens %q, want pane-home", got)
	}
	saved := reader.add("pane", "a-side", Map{"runStatus": "running", "parentPane": Ref{Kind: "pane", ID: "a"}, "title": "renamed"})
	nav = nav.refreshPanesRecord(saved.Ref(), saved).projectPanes()
	if got := view(nav, "a-side"); got != "pane-home" {
		t.Fatalf("subpane extra opens %q after a save, want pane-home", got)
	}
	top := reader.add("pane", "a", Map{"runStatus": "running", "title": "renamed"})
	nav = nav.refreshPanesRecord(top.Ref(), top).projectPanes()
	if got := view(nav, "a"); got != "pane-home" {
		t.Fatalf("pane opens %q after a save, want pane-home", got)
	}
}

func TestPanesNavGlobalEntriesInExactOrder(t *testing.T) {
	t.Parallel()
	reader := newPanesTestReader()
	reader.add("pane", "one", Map{"runStatus": "running"})
	nav := panesNav(t, reader, nil)

	groups := nav.Groups()
	last := groups[len(groups)-1]
	if last.Label != "Everywhere" {
		t.Fatalf("last group = %q, want the app-wide entries below the panes", last.Label)
	}
	var titles, kinds []string
	for _, entry := range last.Items.Items() {
		titles = append(titles, entry.Title())
		route := entry.DefaultRoute()
		if route.View != "panes_collection" {
			t.Fatalf("%s opens %q, want panes_collection", entry.Title(), route.View)
		}
		kinds = append(kinds, Args(route.Params).String("kind", ""))
	}
	wantIDs(t, "app-wide entries", titles, "Tasks", "Lanes", "Pages", "Questions", "Commands", "Panes", "Subpanes")
	wantIDs(t, "app-wide kinds", kinds, "task", "lane", "ui.page", "question", "command", "pane", "pane")
	panes, _ := last.Items.At(5)
	if Args(panes.DefaultRoute().Params).Bool("children", false) {
		t.Fatal("Panes only lists child panes")
	}
	subpanes, _ := last.Items.At(6)
	if !Args(subpanes.DefaultRoute().Params).Bool("children", false) {
		t.Fatal("Subpanes does not list child panes")
	}
	visible := nav.VisibleItems().Items()
	if visible[len(visible)-1].Title() != "Subpanes" {
		t.Fatalf("last rail row = %q, want Subpanes", visible[len(visible)-1].Title())
	}
}

// seedExtras builds two panes, each with its own extras, and a child pane of
// the first found three different ways.
func seedExtras(reader *panesTestReader) {
	read := "2026-12-01T00:00:00Z"
	work := reader.add("project", "Work", Map{"readAt": read})
	task := reader.add("task", "a-task", Map{"readAt": read, "project": work.Ref()})
	a := reader.add("pane", "a", Map{"runStatus": "running", "task": task.Ref(), "updatedAt": "2026-12-09T00:00:00Z"})
	b := reader.add("pane", "b", Map{"runStatus": "running", "project": work.Ref(), "updatedAt": "2026-12-08T00:00:00Z"})
	reader.add("pane", "a-side", Map{"runStatus": "running", "parentPane": a.Ref(), "updatedAt": "2026-12-02T00:00:00Z"})
	reader.add("pane", "a-agent", Map{"runStatus": "idle", "parent": a.Ref(), "paneKind": "subagent", "updatedAt": "2026-12-03T00:00:00Z"})
	reader.add("pane", "a-dead-side", Map{"runStatus": "exited", "parentPane": a.Ref()})
	reader.add("pane", "orphan-agent", Map{"runStatus": "running", "paneKind": "subagent"})
	reader.link(a,
		reader.add("document", "a-doc", Map{"readAt": read}),
		reader.add("task", "a-other-task", Map{"readAt": read, "updatedAt": "2026-12-02T00:00:00Z"}),
		reader.add("lane", "a-lane", Map{"readAt": read}),
		reader.add("command", "a-cmd", Map{"readAt": read}),
		reader.add("question", "a-q-read", Map{"readAt": read, "updatedAt": "2026-12-08T00:00:00Z"}),
		reader.add("question", "a-qa-unread", Map{"questionKind": "qa", "updatedAt": "2026-12-01T00:00:00Z"}),
		reader.add("question", "a-q-pinned", Map{"readAt": read, "pinStatus": "pinned", "updatedAt": "2026-12-02T00:00:00Z"}),
		reader.add("ui.page", "a-page", Map{"viewedAt": read, "updatedAt": read}),
	)
	reader.link(b, reader.add("question", "b-q", Map{"readAt": read}), reader.records[Ref{Kind: "lane", ID: "a-lane"}])
}

func TestPanesNavSubpanesAreExtrasNotTopLevel(t *testing.T) {
	t.Parallel()
	reader := newPanesTestReader()
	seedExtras(reader)
	nav := panesNav(t, reader, nil)

	wantIDs(t, "top-level panes", railRows(nav)["Work"], "a", "b")
	cfg := builtinPanesConfig(t)
	list, err := cfg.CollectionNav("Subpanes", Route{View: "panes_collection", Params: Map{"kind": "pane", "children": true}}, reader, nil)
	if err != nil {
		t.Fatal(err)
	}
	wantIDs(t, "app-wide Subpanes", recordIDs(list.VisibleItems().Items()), "a-agent", "a-side", "orphan-agent")
	all, err := cfg.CollectionNav("Subpanes", Route{Params: Map{"kind": "pane", "children": true}}, reader, panesTestSettings{"panes.showDefunct": true})
	if err != nil {
		t.Fatal(err)
	}
	if got := recordIDs(all.VisibleItems().Items()); !slices.Contains(got, "a-dead-side") || len(got) != 4 {
		t.Fatalf("Subpanes with showDefunct = %v, want the exited child too", got)
	}
}

func TestPanesNavTogglesExtrasForTheFocusedPaneOnly(t *testing.T) {
	t.Parallel()
	reader := newPanesTestReader()
	seedExtras(reader)
	nav := panesNav(t, reader, nil)
	wantIDs(t, "default rail", railRows(nav)["Work"], "a", "b")

	// Extras come grouped by kind in the configured order, ranked in each kind.
	aExtras := []string{"a-agent", "a-side", "a-page", "a-qa-unread", "a-q-pinned", "a-q-read", "a-cmd", "a-lane", "a-other-task", "a-task", "a-doc"}
	onA := selectRailRow(t, nav, "a").TogglePaneExtras()
	wantIDs(t, "rail after toggling a", railRows(onA)["Work"], append(append([]string{"a"}, aExtras...), "b")...)
	if selected, _ := onA.Selected(); selected.Ref().ID != "a" {
		t.Fatalf("cursor after toggle = %s, want pane a", selected.Ref())
	}
	if !onA.PaneExtrasShown(Ref{Kind: "pane", ID: "a"}) || onA.PaneExtrasShown(Ref{Kind: "pane", ID: "b"}) {
		t.Fatal("toggling pane a changed pane b")
	}

	// From one of its extras, the toggle still belongs to pane a.
	fromExtra := selectRailRow(t, onA, "a-q-read").TogglePaneExtras()
	wantIDs(t, "rail after toggling from an extra", railRows(fromExtra)["Work"], "a", "b")
	if selected, _ := fromExtra.Selected(); selected.Ref().ID != "a" {
		t.Fatalf("cursor after closing from an extra = %s, want pane a", selected.Ref())
	}

	// Pane b opens on its own; a record both panes relate to shows under each.
	both := selectRailRow(t, onA, "b").TogglePaneExtras()
	wantIDs(t, "rail with both open", railRows(both)["Work"], append(append([]string{"a"}, aExtras...), "b", "b-q", "a-lane")...)

	// An app-wide entry has no pane to toggle.
	onGlobal := selectRailRow(t, nav, "panes/Everywhere/tasks")
	if onGlobal.CanTogglePaneExtras() {
		t.Fatal("an app-wide entry offers the per-pane toggle")
	}
	if got := onGlobal.TogglePaneExtras(); got.VisibleItems().Len() != nav.VisibleItems().Len() {
		t.Fatal("the per-pane toggle on an app-wide entry changed the rail")
	}
}

func TestPanesNavTogglesExtrasForAllPanes(t *testing.T) {
	t.Parallel()
	reader := newPanesTestReader()
	seedExtras(reader)
	a, b := Ref{Kind: "pane", ID: "a"}, Ref{Kind: "pane", ID: "b"}
	nav := panesNav(t, reader, nil)

	all := nav.ToggleAllPaneExtras()
	if !all.PaneExtrasShown(a) || !all.PaneExtrasShown(b) {
		t.Fatal("toggle-all from all closed did not open every pane")
	}
	none := all.ToggleAllPaneExtras()
	if none.PaneExtrasShown(a) || none.PaneExtrasShown(b) {
		t.Fatal("toggle-all from all open did not close every pane")
	}
	wantIDs(t, "rail after closing all", railRows(none)["Work"], "a", "b")

	// With only some panes open, toggle-all opens the rest rather than closing.
	some := selectRailRow(t, nav, "a").TogglePaneExtras().ToggleAllPaneExtras()
	if !some.PaneExtrasShown(a) || !some.PaneExtrasShown(b) {
		t.Fatal("toggle-all with one pane open did not open every pane")
	}
	// After toggle-all, the per-pane toggle still closes one pane only.
	one := selectRailRow(t, some, "b").TogglePaneExtras()
	if !one.PaneExtrasShown(a) || one.PaneExtrasShown(b) {
		t.Fatal("per-pane toggle after toggle-all did not close pane b alone")
	}
	// Toggle-all keeps the cursor on the pane it was on.
	if selected, _ := selectRailRow(t, nav, "b").ToggleAllPaneExtras().Selected(); selected.Ref().ID != "b" {
		t.Fatalf("cursor after toggle-all = %s, want pane b", selected.Ref())
	}
}

func TestPanesNavShowExtrasByDefaultSetting(t *testing.T) {
	t.Parallel()
	reader := newPanesTestReader()
	seedExtras(reader)
	a, b := Ref{Kind: "pane", ID: "a"}, Ref{Kind: "pane", ID: "b"}

	off := panesNav(t, reader, panesTestSettings{"panes.showExtrasByDefault": false})
	if off.PaneExtrasShown(a) || off.PaneExtrasShown(b) {
		t.Fatal("extras show with panes.showExtrasByDefault=false")
	}
	on := panesNav(t, reader, panesTestSettings{"panes.showExtrasByDefault": true})
	if !on.PaneExtrasShown(a) || !on.PaneExtrasShown(b) {
		t.Fatal("extras stay closed with panes.showExtrasByDefault=true")
	}
	if rows := railRows(on)["Work"]; !slices.Contains(rows, "a-doc") || !slices.Contains(rows, "b-q") {
		t.Fatalf("default-open rail = %v, want both panes' extras", rows)
	}
	// With everything open, toggle-all closes everything and the per-pane toggle closes one.
	if closed := on.ToggleAllPaneExtras(); closed.PaneExtrasShown(a) || closed.PaneExtrasShown(b) {
		t.Fatal("toggle-all did not close the default-open extras")
	}
	if one := selectRailRow(t, on, "a").TogglePaneExtras(); one.PaneExtrasShown(a) || !one.PaneExtrasShown(b) {
		t.Fatal("per-pane toggle did not close pane a alone")
	}
}

func TestPanesNavKeepsOpenExtrasAcrossRefresh(t *testing.T) {
	t.Parallel()
	reader := newPanesTestReader()
	seedExtras(reader)
	a, b := Ref{Kind: "pane", ID: "a"}, Ref{Kind: "pane", ID: "b"}
	open := selectRailRow(t, panesNav(t, reader, nil), "a").TogglePaneExtras()

	// The store changes: pane b ends, a new question arrives for pane a.
	reader.add("pane", "b", Map{"runStatus": "exited"})
	reader.link(reader.records[a], reader.add("question", "a-q-new", Map{"updatedAt": "2026-12-10T00:00:00Z"}))
	fresh := open.refresh(panesNav(t, reader, nil))

	rows := railRows(fresh)["Work"]
	if !fresh.PaneExtrasShown(a) || !slices.Contains(rows, "a-q-new") {
		t.Fatalf("refreshed rail = %v, want pane a still open with its new question", rows)
	}
	if slices.Contains(rows, "b") || fresh.PaneExtrasShown(b) {
		t.Fatalf("refreshed rail = %v, want the ended pane b gone", rows)
	}
	if selected, _ := fresh.Selected(); selected.Ref() != a {
		t.Fatalf("cursor after refresh = %s, want pane a", selected.Ref())
	}

	// Changing the default setting starts again from the new default.
	reset := open.refresh(panesNav(t, reader, panesTestSettings{"panes.showExtrasByDefault": true}))
	if closed := reset.ToggleAllPaneExtras(); closed.PaneExtrasShown(a) {
		t.Fatal("a changed default kept the earlier per-pane choice")
	}
}

func TestPanesNavRowGutter(t *testing.T) {
	t.Parallel()
	reader := newPanesTestReader()
	seedExtras(reader)
	reader.add("pane", "b", Map{"runStatus": "needs_you", "pinStatus": "pinned"})
	nav := selectRailRow(t, panesNav(t, reader, nil), "a").TogglePaneExtras()

	labels := func(id string) []string {
		t.Helper()
		for _, rec := range nav.VisibleItems().Items() {
			if rec.Ref().ID == id {
				var out []string
				for _, part := range nav.RowGutter(rec) {
					out = append(out, part.Label)
				}
				return out
			}
		}
		t.Fatalf("no rail row %s", id)
		return nil
	}
	wantIDs(t, "calm pane gutter", labels("a"), " ", " ")
	wantIDs(t, "unread pinned pane gutter", labels("b"), "●", "⚑")
	wantIDs(t, "unread Q&A extra gutter", labels("a-qa-unread"), " ", "●", " ", "?")
	wantIDs(t, "pinned question extra gutter", labels("a-q-pinned"), " ", " ", "⚑", "?")
	wantIDs(t, "child pane extra gutter", labels("a-side"), " ", " ", " ", "▸")
	wantIDs(t, "app-wide entry gutter", labels("panes/Everywhere/tasks"), " ", " ")
	if gutter := NewNav("plain", NewRecordSet(nil, nil)).RowGutter(reader.records[Ref{Kind: "pane", ID: "a"}]); gutter != nil {
		t.Fatalf("a plain Nav draws a gutter: %v", gutter)
	}
}

func TestPaneCollectionNavSortsAnAppWideKind(t *testing.T) {
	t.Parallel()
	reader := newPanesTestReader()
	read := "2026-12-01T00:00:00Z"
	reader.add("lane", "read-old", Map{"readAt": read, "updatedAt": "2026-12-01T00:00:00Z"})
	reader.add("lane", "unread-old", Map{"updatedAt": "2026-12-02T00:00:00Z"})
	reader.add("lane", "pinned", Map{"readAt": read, "pinStatus": "pinned", "updatedAt": "2026-12-03T00:00:00Z"})
	reader.add("lane", "read-new", Map{"readAt": read, "updatedAt": "2026-12-08T00:00:00Z"})
	reader.add("lane", "unread-new", Map{"updatedAt": "2026-12-04T00:00:00Z"})
	reader.add("task", "other-kind", nil)
	cfg := builtinPanesConfig(t)

	nav, err := cfg.CollectionNav("Lanes", Route{View: "panes_collection", Params: Map{"kind": "lane"}}, reader, nil)
	if err != nil {
		t.Fatal(err)
	}
	wantIDs(t, "app-wide lanes", recordIDs(nav.VisibleItems().Items()), "read-new", "unread-new", "pinned", "unread-old", "read-old")
	if nav.Title() != "Lanes" {
		t.Fatalf("title = %q, want Lanes", nav.Title())
	}
	if _, err := cfg.CollectionNav("?", Route{View: "panes_collection"}, reader, nil); err == nil {
		t.Fatal("a collection with no kind did not fail")
	}
}

func TestPanesNavSelectableProjectHeader(t *testing.T) {
	t.Parallel()
	reader := newPanesTestReader()
	project := reader.add("project", "Alpha", nil)
	reader.add("pane", "Build", Map{"project": project.Ref(), "runStatus": "running"})
	reader.add("pane", "Scratch", Map{"runStatus": "running"})
	cfg := builtinPanesConfig(t)
	cfg.ProjectView = "project-live"
	cfg.ProjectViewSetting = "panes.projectView"
	cfg.SelectableProjectsSetting = "panes.selectableProjects"

	for _, enabled := range []bool{true, false} {
		nav, err := cfg.PanesNav("Live Panes", Route{View: "panes"}, reader, panesTestSettings{cfg.SelectableProjectsSetting: enabled})
		if err != nil {
			t.Fatal(err)
		}
		first, _ := nav.Groups()[0].Items.First()
		if nav.IsProjectRow(project.Ref()) != enabled {
			t.Fatalf("enabled %t: project row marker differs", enabled)
		}
		if enabled {
			if first.Ref() != project.Ref() || first.DefaultRoute().View != "project-live" || nav.ProjectPaneCount(first.Ref()) != 1 {
				t.Fatalf("project heading row is %s on %s", first.Ref(), first.DefaultRoute().Key())
			}
			if nav.CanTogglePaneExtras() {
				t.Fatal("project heading toggles pane extras")
			}
		} else if first.Ref().ID != "Build" {
			t.Fatalf("first pane is %s", first.Ref())
		}
		wantIDs(t, "ungrouped panes", railRows(nav)["No project"], "Scratch")
	}
}

func TestPanesNavConfiguredExtraFiltering(t *testing.T) {
	reader := newPanesTestReader()
	pane := reader.add("pane", "live", Map{"runStatus": "running"})
	extra := reader.add("custom-artifact", "attachment", nil)
	reader.link(pane, extra)
	cfg := builtinPanesConfig(t)
	cfg.Extras = []PaneExtraConfig{{ID: "custom-type", Kind: "custom-artifact", Label: "Custom", Glyph: "!"}}
	cfg.HiddenExtrasSetting = "custom.hidden"
	for _, hidden := range [][]string{{}, {"custom-type"}} {
		reader.add("setting", "custom.hidden", Map{"value": hidden})
		nav, err := cfg.PanesNav("Custom rail", Route{}, reader, panesTestSettings{cfg.ShowExtrasSetting: true})
		if err != nil {
			t.Fatal(err)
		}
		found := slices.Contains(recordIDs(nav.VisibleItems().Items()), extra.Ref().ID)
		if found != (len(hidden) == 0) {
			t.Fatalf("hidden=%v, extra visible=%v", hidden, found)
		}
		nav = nav.ToggleAllPaneExtras().ToggleAllPaneExtras()
		if got := slices.Contains(recordIDs(nav.VisibleItems().Items()), extra.Ref().ID); got != found {
			t.Fatalf("master changed type filter: hidden=%v visible=%v", hidden, got)
		}
	}
}
