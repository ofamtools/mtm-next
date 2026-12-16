package values

import (
	"slices"
	"testing"
)

type drawerTestSettings struct {
	bools map[string]bool
	ints  map[string]int
}

func (s drawerTestSettings) Bool(key string, fallback bool) bool {
	if v, ok := s.bools[key]; ok {
		return v
	}
	return fallback
}

func (s drawerTestSettings) String(_ string, fallback string) string { return fallback }

func (s drawerTestSettings) Int(key string, fallback int) int {
	if v, ok := s.ints[key]; ok {
		return v
	}
	return fallback
}

func TestOutlineDrawerGroupedSectionsAndPinnedRecentSurfacing(t *testing.T) {
	reader := &drawerCountingReader{records: map[Ref]Record{}, edges: map[Ref]map[string][]Record{}}
	mk := func(kind, id string, fields Map) Record {
		ref := Ref{Kind: kind, ID: id}
		rec := NewRecord(ref, Schema{Kind: kind, SummaryField: "title"}, fields, reader, nil)
		reader.records[ref] = rec
		return rec
	}
	task := mk("task", "t1", Map{"title": "Build explorer"})
	lane := mk("lane", "l1", Map{"title": "P1 design", "laneStatus": "done", "createdAt": "2026-12-16T10:00:00Z"})
	agentNote := mk("note", "n1", Map{"body": "Design done", "authorKind": "agent", "archiveStatus": "active", "readAt": "", "createdAt": "2026-12-16T10:05:00Z"})
	ownerNote := mk("note", "n2", Map{"body": "Ship it", "authorKind": "owner", "archiveStatus": "active", "createdAt": "2026-12-16T10:06:00Z"})
	pinnedDoc := mk("document", "d-pin", Map{"title": "Pinned Spec", "pinStatus": "pinned", "updatedAt": "2026-12-10T00:00:00Z"})
	starredLink := mk("link", "k-star", Map{"title": "Starred Ref", "starStatus": "starred", "updatedAt": "2026-12-11T00:00:00Z"})
	oldDoc := mk("document", "d-old", Map{"title": "Old Doc", "updatedAt": "2026-12-12T00:00:00Z"})
	midDoc := mk("document", "d-mid", Map{"title": "Mid Doc", "updatedAt": "2026-12-14T00:00:00Z"})
	newLink := mk("link", "k-new", Map{"title": "New Link", "updatedAt": "2026-12-16T09:00:00Z"})
	newestDoc := mk("document", "d-newest", Map{"title": "Newest Doc", "updatedAt": "2026-12-16T11:00:00Z"})

	reader.edges[task.Ref()] = map[string][]Record{
		"lane":     {lane},
		"note":     {agentNote, ownerNote},
		"document": {pinnedDoc, oldDoc, midDoc, newestDoc},
		"link":     {starredLink, newLink},
	}

	always := []PropertyPredicate{
		{Field: "pinStatus", Op: "eq", Value: "pinned"},
		{Field: "starStatus", Op: "eq", Value: "starred"},
	}
	baseCfg := OutlineConfig{
		OpenDrawers: true,
		Drawers: []OutlineDrawer{{
			Kind:           "task",
			SectionSetting: "tasks.drawer.grouped",
			SortBy:         []string{"createdAt"},
			Sources: []OutlineDrawerSource{
				{Section: "Lanes", OutlineRow: OutlineRow{Badge: "[LANE]", Tone: "info"}, Source: SourceConfig{From: SourceRelated, Kind: "lane"}},
				{
					Section: "Notes",
					OutlineRow: OutlineRow{
						Badge:       "[NOTE]",
						Tone:        "accent",
						Fields:      []string{"body", "title"},
						PrefixField: "authorKind",
						PrefixMap:   map[string]string{"agent": "[agent]"},
						UnreadWhere: []PropertyPredicate{
							{Field: "archiveStatus", Op: "eq", Value: "active"},
							{Field: "authorKind", Op: "eq", Value: "agent"},
							{Field: "readAt", Op: "empty"},
						},
					},
					Source: SourceConfig{From: SourceRelated, Kind: "note"},
				},
				{Section: "Sources", OutlineRow: OutlineRow{Badge: "↵", Tone: "muted"}, Source: SourceConfig{From: SourceRelated, Kind: "derived_from"}},
				{Section: "Artifacts", RecentLimit: 2, RecentLimitSetting: "tasks.drawer.artifactRecentLimit", AlwaysWhere: always, OutlineRow: OutlineRow{Badge: "[DOC]", Tone: "info"}, Source: SourceConfig{From: SourceRelated, Kind: "document"}},
				{Section: "Artifacts", RecentLimit: 2, RecentLimitSetting: "tasks.drawer.artifactRecentLimit", AlwaysWhere: always, OutlineRow: OutlineRow{Badge: "[LINK]", Tone: "accent"}, Source: SourceConfig{From: SourceRelated, Kind: "link"}},
			},
		}},
	}

	// Default grouped=true, artifactRecentLimit=2:
	// Empty "Sources" section is omitted. "Artifacts" keeps pinned + starred + 2 newest (4 of 6).
	groupedCfg := baseCfg.WithSettings(drawerTestSettings{
		bools: map[string]bool{"tasks.drawer.grouped": true},
		ints:  map[string]int{"tasks.drawer.artifactRecentLimit": 2},
	})
	outline := NewNav("Tasks", NewRecordSet([]Record{task}, reader)).WithOutline(groupedCfg)
	o, ok := outline.Outline()
	if !ok {
		t.Fatal("expected outline")
	}
	var titles []string
	var lanesHeader Ref
	var artifactSummary string
	for _, rec := range o.Visible().Items() {
		style, label, styled := o.Row(rec)
		if styled {
			titles = append(titles, label)
		} else {
			titles = append(titles, rec.Title())
		}
		if rec.Kind() == "group" && rec.Title() == "Lanes" {
			lanesHeader = rec.Ref()
		}
		if rec.Kind() == "group" && rec.Title() == "Artifacts" {
			artifactSummary = rec.Field("sectionSummary").DisplayText()
		}
		if rec.Ref() == agentNote.Ref() && !style.MatchesUnread(rec) {
			t.Errorf("agent note should match UnreadWhere")
		}
		if rec.Ref() == ownerNote.Ref() && style.MatchesUnread(rec) {
			t.Errorf("owner note should not match UnreadWhere")
		}
	}
	wantTitles := []string{
		"Build explorer",
		"Lanes", "P1 design",
		"Notes", "[agent] Design done", "Ship it",
		"Artifacts", "Pinned Spec", "Starred Ref", "Newest Doc", "New Link",
	}
	if !slices.Equal(titles, wantTitles) {
		t.Fatalf("grouped visible titles = %v, want %v", titles, wantTitles)
	}
	if artifactSummary != "4 of 6" {
		t.Fatalf("Artifacts sectionSummary = %q, want %q", artifactSummary, "4 of 6")
	}

	// Section header collapses independently via Outline.Fold.
	folded := o.Fold(lanesHeader, "close")
	for _, rec := range folded.Visible().Items() {
		if rec.Ref() == lane.Ref() {
			t.Fatalf("lane remained visible after closing Lanes section")
		}
	}

	// Opt-out tasks.drawer.grouped=false flattens sections, and limit=0 surfaces all artifacts.
	flatCfg := baseCfg.WithSettings(drawerTestSettings{
		bools: map[string]bool{"tasks.drawer.grouped": false},
		ints:  map[string]int{"tasks.drawer.artifactRecentLimit": 0},
	})
	flatOutline, _ := NewNav("Tasks", NewRecordSet([]Record{task}, reader)).WithOutline(flatCfg).Outline()
	for _, rec := range flatOutline.Visible().Items() {
		if rec.Kind() == "group" {
			t.Fatalf("opt-out flat drawer still emitted group header %q", rec.Title())
		}
	}
	if got, want := flatOutline.Visible().Len(), 10; got != want {
		t.Fatalf("flat unlimited visible count = %d, want %d (task + 1 lane + 2 notes + 6 artifacts)", got, want)
	}
}
