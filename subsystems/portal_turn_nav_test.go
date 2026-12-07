package subsystems_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

type turnNavFixture struct {
	proto         *subsystems.Prototype
	pane, project values.Record
	turns, items  []values.Record
}

func seedTurnNav(t *testing.T) turnNavFixture {
	t.Helper()
	proto, _ := openConfiguredPrototype(t, t.TempDir())
	project := createPortalRecord(t, proto, "project", values.Map{"title": "Project"})
	pane := createPortalRecord(t, proto, "pane", values.Map{"title": "Pane", "project": project.Ref(), "runStatus": "running"})
	mustSet(t, mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "portal.seedKind"}), "value", "pane")
	f := turnNavFixture{proto: proto, pane: pane, project: project}
	for i := range 4 {
		f.turns = append(f.turns, createPortalRecord(t, proto, "turn", values.Map{"title": fmt.Sprintf("Turn %d", i), "pane": pane.Ref(), "createdAt": fmt.Sprintf("2026-12-07T09:%02d:00Z", i)}))
	}
	specs := []struct {
		kind   string
		fields values.Map
	}{
		{"question", values.Map{"title": "Why?", "questionKind": "qa", "prompt": "Why this design?", "answer": "## Reason\n\n- One system"}},
		{"document", values.Map{"title": "Design doc", "body": "Document body", "readAt": "2026-12-07T10:00:00Z"}},
		{"ui.page", values.Map{"title": "Result page", "body": "Page body"}},
		{"lane", values.Map{"title": "Implemented lane", "laneStatus": "done", "readAt": "2026-12-07T10:00:00Z"}},
		{"context", values.Map{"title": "Source file", "contextKind": "file", "path": "/tmp/source.go"}},
		{"context", values.Map{"title": "Reference URL", "contextKind": "url", "url": "https://example.com"}},
		{"context", values.Map{"title": "Review PR", "contextKind": "pr", "url": "https://example.com/pr/1"}},
	}
	for i, spec := range specs {
		spec.fields["createdAt"] = fmt.Sprintf("2026-12-07T09:%02d:01Z", i)
		rec := createPortalRecord(t, proto, spec.kind, spec.fields)
		parent := f.turns[0]
		if i > 1 {
			parent = f.turns[2]
		}
		if _, err := parent.Relate("artifact", rec.Ref()); err != nil {
			t.Fatal(err)
		}
		f.items = append(f.items, rec)
	}
	if _, err := f.items[3].Relate("created", f.items[1].Ref()); err != nil {
		t.Fatal(err)
	}
	empty := createPortalRecord(t, proto, "lane", values.Map{"title": "Empty lane"})
	if _, err := f.turns[1].Relate("artifact", empty.Ref()); err != nil {
		t.Fatal(err)
	}
	return f
}

func mountTurns(t *testing.T, p *subsystems.Prototype) *portalV2Harness {
	t.Helper()
	page, err := p.UI().Open(values.Route{View: "portal"})
	if err != nil {
		t.Fatal(err)
	}
	h := &portalV2Harness{t: t, proto: p, screen: p.UI().Mount(page)}
	h.step(values.LayoutEvent{})
	return h
}

func TestPortalTurnNavChronologyAndTopLinks(t *testing.T) {
	t.Parallel()
	f := seedTurnNav(t)
	h := mountTurns(t, f.proto)
	nav := h.region("nav").Nav()
	if summary, ok := nav.ActivitySummary(); !ok || summary != "2 turns · 5 unread" {
		t.Fatalf("summary %q (%v)", summary, ok)
	}
	var titles []string
	for _, rec := range nav.LeadingItems().Items() {
		titles = append(titles, rec.Title())
	}
	want := []string{"● Live", "⌂ Home", "Work", "Turns", "Q&A", "Docs", "Pages", "Lanes", "Files", "URLs", "PRs", "Paths"}
	if !slices.Equal(titles, want) {
		t.Fatalf("leading = %v", titles)
	}
	if len(nav.Groups()) != 2 {
		t.Fatalf("groups = %v", nav.Groups())
	}
	if got := portalRefs(nav.Groups()[0].Items.Items()); !slices.Equal(got, portalRefs(f.items[:2])) {
		t.Fatalf("first group = %v", got)
	}
	if got := portalRefs(nav.Groups()[1].Items.Items()); !slices.Equal(got, portalRefs(f.items[2:])) {
		t.Fatalf("second group = %v", got)
	}
	var lines []string
	for _, node := range f.proto.UI().Project(h.screen).Nodes() {
		if strings.Contains(node.ID, "portal/nav/view/") && node.Kind == "text" {
			if text, ok := node.Props["text"].(string); ok {
				lines = append(lines, text)
			}
		}
	}
	header := slices.Index(lines, "2 turns · 5 unread")
	if header < 1 || lines[header-1] != "" {
		t.Fatalf("missing summary separator: %q", lines)
	}
	for _, line := range lines[:header-1] {
		if line == "" {
			t.Fatalf("blank among top links: %q", lines)
		}
	}
	blanks := 0
	for _, line := range lines[header+1:] {
		if line == "" {
			blanks++
		}
	}
	if blanks != 1 {
		t.Fatalf("group gaps = %d: %q", blanks, lines)
	}
	h.selectNavRef(f.items[0].Ref())
	h.key("enter")
	h.focusNav()
	if summary, _ := h.region("nav").Nav().ActivitySummary(); summary != "2 turns · 4 unread" {
		t.Fatalf("read summary = %s", summary)
	}
	fresh, err := f.proto.Records().Load(f.items[0].Ref())
	if err != nil {
		t.Fatal(err)
	}
	if fresh.Field("readAt").IsZero() {
		t.Fatal("Enter did not mark read")
	}
}

func TestPortalTurnNavBadgesCompose(t *testing.T) {
	t.Parallel()
	f := seedTurnNav(t)
	h := mountTurns(t, f.proto)
	h.selectNavTitle("Turns")
	h.key("enter")
	feed := func() values.Nav {
		child, _ := h.region("focus").InnerTabs().ActivePage()
		return child.Regions()[0].Nav()
	}
	badges := feed().ActivityBadges()
	if len(badges) != 8 || badges[0].Count() != 2 || badges[1].Label() != "Q&A" {
		t.Fatalf("badges = %+v", badges)
	}
	for _, node := range f.proto.UI().Project(h.screen).Nodes() {
		if strings.Contains(node.ID, "/type/") {
			if strings.ContainsAny(fmt.Sprint(node.Props["text"]), "[]") {
				t.Fatal("bracketed type pill")
			}
		}
	}
	h.key("1")
	h.key("2")
	if got := portalRefs(feed().Items().Items()); !slices.Equal(got, []values.Ref{f.items[0].Ref()}) {
		t.Fatalf("QA-only feed = %v", got)
	}
	if !strings.Contains(h.frame.String(), "Why this design?") || !strings.Contains(h.frame.String(), "One system") {
		t.Fatalf("Q&A prompt and answer missing:\n%s", h.frame.String())
	}
	h.key("3")
	if got := portalRefs(feed().Items().Items()); !slices.Equal(got, portalRefs(f.items[:2])) {
		t.Fatalf("combined feed = %v", got)
	}
	h.key("1")
	if got := feed().Items().Len(); got != 1 {
		t.Fatalf("turn wrapper filtered to QA + docs = %d", got)
	}
	// A nav category retains its own classification; Q&A never leaks into Pages.
	h.focusNav()
	h.selectNavTitle("Pages")
	h.key("enter")
	if got := portalRefs(feed().Items().Items()); !slices.Equal(got, []values.Ref{f.items[2].Ref()}) {
		t.Fatalf("Pages = %v", got)
	}
}

func TestPortalTurnNavFlagsSurfaceOnBothHomes(t *testing.T) {
	t.Parallel()
	f := seedTurnNav(t)
	h := mountTurns(t, f.proto)
	home := func(ref values.Ref) []values.Ref {
		page, err := f.proto.UI().Open(values.Route{View: "pane-home", Ref: &ref})
		if err != nil {
			t.Fatal(err)
		}
		return portalRefs(page.Regions()[0].Nav().Items().Items())
	}
	for _, scope := range []values.Ref{f.pane.Ref(), f.project.Ref()} {
		if slices.Contains(home(scope), f.items[1].Ref()) {
			t.Fatal("read unflagged doc on Home")
		}
	}
	for _, key := range []string{"s", "p"} {
		h.selectNavRef(f.items[1].Ref())
		h.key(key)
		for _, scope := range []values.Ref{f.pane.Ref(), f.project.Ref()} {
			if !slices.Contains(home(scope), f.items[1].Ref()) {
				t.Fatalf("%s missing flagged doc after %s", scope, key)
			}
		}
		h.key(key)
		for _, scope := range []values.Ref{f.pane.Ref(), f.project.Ref()} {
			if slices.Contains(home(scope), f.items[1].Ref()) {
				t.Fatalf("%s retained unflagged doc", scope)
			}
		}
	}
	// Project Home also includes flagged artifacts from another pane and records
	// directly attached to the project, without restricting to target panes.
	other := createPortalRecord(t, f.proto, "pane", values.Map{"title": "Other", "project": f.project.Ref()})
	turn := createPortalRecord(t, f.proto, "turn", values.Map{"title": "Other turn", "pane": other.Ref()})
	doc := createPortalRecord(t, f.proto, "document", values.Map{"title": "Other saved doc", "starStatus": "starred", "readAt": "read"})
	if _, err := turn.Relate("artifact", doc.Ref()); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(home(f.project.Ref()), doc.Ref()) || slices.Contains(home(f.pane.Ref()), doc.Ref()) {
		t.Fatal("Home scope leaked or omitted another pane")
	}
}

func TestPortalTurnNavSettingsAreScopedAndPersisted(t *testing.T) {
	t.Parallel()
	f := seedTurnNav(t)
	h := mountTurns(t, f.proto)
	h.key("N")
	if h.screen.Top().Page().Route().View != "portal-nav-settings" {
		t.Fatal("N did not open shared picker page")
	}
	picker := h.screen.Top().Page().Regions()[0]
	index := slices.IndexFunc(picker.Nav().Items().Items(), func(r values.Record) bool { return r.Field("value").DisplayText() == "files" })
	for range index {
		h.key("ctrl+n")
	}
	h.key("space")
	h.key("ctrl+s")
	for _, r := range h.region("nav").Nav().LeadingItems().Items() {
		if r.Title() == "Files" {
			t.Fatal("Files toggle not applied")
		}
	}
	if err := f.proto.Config().Reload(); err != nil {
		t.Fatal(err)
	}
	reopened := mountTurns(t, f.proto)
	for _, r := range reopened.region("nav").Nav().LeadingItems().Items() {
		if r.Title() == "Files" {
			t.Fatal("Files preference not persisted")
		}
	}
	other := createPortalRecord(t, f.proto, "pane", values.Map{"title": "Other", "runStatus": "running"})
	// The same pure source against another scope uses its independent defaults.
	cfg, _, err := f.proto.Config().Pages().PageConfig("portal")
	if err != nil {
		t.Fatal(err)
	}
	nav, err := cfg.Regions[0].Source.RelatedNav("Other", other, values.Route{}, h.screen.Top().Page().Reader())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(nav.LeadingItems().Items(), func(r values.Record) bool { return r.Title() == "Files" }) {
		t.Fatal("preference leaked to another tab")
	}
}

func TestPortalTurnNavLegacyOptOut(t *testing.T) {
	t.Parallel()
	f := seedTurnNav(t)
	mustSet(t, mustLoad(t, f.proto.Config(), values.Ref{Kind: "setting", ID: "portal.navStyle"}), "value", "sections")
	h := mountTurns(t, f.proto)
	if _, activity := h.region("nav").Nav().ActivitySummary(); activity {
		t.Fatal("legacy opt-out still uses activity")
	}
	if !h.region("nav").Nav().HasSections() {
		t.Fatal("legacy sections absent")
	}
	h.wantGroup("Turns", f.turns[3].Ref(), f.turns[2].Ref(), f.turns[1].Ref())
}

func TestPortalTurnNavScrollAndLiveHome(t *testing.T) {
	t.Parallel()
	f := seedTurnNav(t)
	var last values.Record
	for i := range 45 {
		turn := createPortalRecord(t, f.proto, "turn", values.Map{"title": fmt.Sprintf("More %d", i), "pane": f.pane.Ref(), "createdAt": fmt.Sprintf("2026-12-08T09:%02d:00Z", i)})
		last = createPortalRecord(t, f.proto, "document", values.Map{"title": fmt.Sprintf("Artifact %02d", i), "readAt": "read", "createdAt": fmt.Sprintf("2026-12-08T09:%02d:01Z", i)})
		if _, err := turn.Relate("artifact", last.Ref()); err != nil {
			t.Fatal(err)
		}
	}
	h := mountTurns(t, f.proto)
	h.selectNavTitle("⌂ Home")
	h.key("enter")
	h.focusNav()
	h.selectNavRef(last.Ref())
	if h.region("nav").Nav().Window().Cursor < 45 {
		t.Fatal("navigation was paginated or truncated")
	}
	if !strings.Contains(h.frame.String(), last.Title()) {
		t.Fatalf("scroll did not reveal focused artifact:\n%s", h.frame.String())
	}
	homeContains := func(ref values.Ref) bool {
		child, _ := h.region("focus").InnerTabs().ActivePage()
		return slices.Contains(portalRefs(child.Regions()[0].Nav().Items().Items()), ref)
	}
	if homeContains(last.Ref()) {
		t.Fatal("read unflagged item in mounted Home")
	}
	h.key("s")
	if !homeContains(last.Ref()) {
		t.Fatal("mounted Home did not refresh after star")
	}
	h.key("s")
	if homeContains(last.Ref()) {
		t.Fatal("mounted Home did not refresh after unstar")
	}
	// Each status occupies its own column, even when the other flags are absent.
	h.key("p")
	gutter := h.region("nav").Nav().ActivityGutter(mustTurnNavLoad(t, f.proto, last.Ref()))
	if len(gutter) != 4 || gutter[0].Label != " " || gutter[1].Label != " " || gutter[2].Label != "⚑" || gutter[3].Label != "▤" {
		t.Fatalf("gutter = %+v", gutter)
	}
}

func mustTurnNavLoad(t *testing.T, p *subsystems.Prototype, ref values.Ref) values.Record {
	t.Helper()
	rec, err := p.Records().Load(ref)
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

func TestPortalTurnNavProjectAndLiveBadgeCounts(t *testing.T) {
	t.Parallel()
	f := seedTurnNav(t)
	mustSet(t, mustLoad(t, f.proto.Config(), values.Ref{Kind: "setting", ID: "portal.seedKind"}), "value", "project")
	h := mountTurns(t, f.proto)
	host := h.region("focus")
	child, ok := host.InnerTabs().ActivePage()
	if !ok || host.InnerTabs().Active() != 0 || child.Route().View != "pane-home" {
		t.Fatalf("project default is not Home: %+v", child.Route())
	}
	var titles []string
	for _, r := range h.region("nav").Nav().LeadingItems().Items() {
		titles = append(titles, r.Title())
	}
	if !slices.Equal(titles[:3], []string{"⌂ Home", "Target Panes", "Work"}) || slices.Contains(titles, "● Live") {
		t.Fatalf("project links=%v", titles)
	}
	h.selectNavTitle("Turns")
	h.key("enter")
	// Verb invocation and key presses use the same generic selection action.
	h.step(values.CommandEvent{Command: values.Command{Verb: "portal.toggleTypeBadge", Args: values.Args{"type": "turns"}}})
	h.step(values.CommandEvent{Command: values.Command{Verb: "portal.toggleTypeBadge", Args: values.Args{"type": "docs"}}})
	direct := createPortalRecord(t, f.proto, "document", values.Map{"title": "Direct saved document", "saved": true, "readAt": "read", "project": f.project.Ref()})
	page, err := f.proto.UI().Open(values.Route{View: "pane-home", Ref: refPointer(f.project.Ref())})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(portalRefs(page.Regions()[0].Nav().Items().Items()), direct.Ref()) {
		t.Fatal("direct saved item missing from Project Home")
	}
	extra := createPortalRecord(t, f.proto, "document", values.Map{"title": "New live doc"})
	if _, err := f.turns[3].Relate("artifact", extra.Ref()); err != nil {
		t.Fatal(err)
	}
	h.step(values.LayoutEvent{})
	child, _ = h.region("focus").InnerTabs().ActivePage()
	nav := child.Regions()[0].Nav()
	if !slices.Contains(portalRefs(nav.Items().Items()), extra.Ref()) {
		t.Fatalf("new artifact missing: route=%+v items=%v badges=%+v setting=%v frame=\n%s", child.Route(), portalRefs(nav.Items().Items()), nav.ActivityBadges(), mustLoad(t, f.proto.Config(), values.Ref{Kind: "setting", ID: "portal.feedTypes"}).Raw(), h.frame.String())
	}
	badges := nav.ActivityBadges()
	if badges[0].Count() != 3 || badges[2].Count() != 2 {
		t.Fatalf("live counts = %+v", badges)
	}
	// A category can be multi-selected too, without its opening filter overriding
	// subsequent badge changes.
	h.focusNav()
	h.selectNavTitle("Pages")
	h.key("enter")
	h.key("3")
	child, _ = h.region("focus").InnerTabs().ActivePage()
	if child.Regions()[0].Nav().Items().Len() != 3 {
		t.Fatal("category badge toggle did not add Docs")
	}
}

func refPointer(ref values.Ref) *values.Ref { return &ref }
