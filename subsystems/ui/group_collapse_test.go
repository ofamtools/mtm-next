package ui

import (
	"fmt"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

type collapseTestReader struct {
	records map[values.Ref]values.Record
	order   []values.Ref
	related map[values.Ref][]values.Record
}

func newCollapseTestReader() *collapseTestReader {
	return &collapseTestReader{
		records: map[values.Ref]values.Record{},
		related: map[values.Ref][]values.Record{},
	}
}

func (r *collapseTestReader) add(kind, id string, raw values.Map) values.Record {
	ref := values.Ref{Kind: kind, ID: id}
	fields := values.Map{"title": id, "archiveStatus": "active"}
	for k, v := range raw {
		fields[k] = v
	}
	rec := values.NewRecord(ref, values.Schema{Kind: kind}, fields, r, nil)
	if _, seen := r.records[ref]; !seen {
		r.order = append(r.order, ref)
	}
	r.records[ref] = rec
	return rec
}

func (r *collapseTestReader) link(from values.Record, to ...values.Record) {
	r.related[from.Ref()] = append(r.related[from.Ref()], to...)
}

func (r *collapseTestReader) Load(ref values.Ref) (values.Record, error) {
	rec, ok := r.records[ref]
	if !ok {
		return values.Record{}, fmt.Errorf("missing %s", ref)
	}
	return rec, nil
}

func (r *collapseTestReader) Query(spec values.QuerySpec) (values.RecordSet, error) {
	var out []values.Record
	for _, ref := range r.order {
		if ref.Kind == spec.Kind {
			out = append(out, r.records[ref])
		}
	}
	return values.NewRecordSet(out, r), nil
}

func (r *collapseTestReader) Related(from values.Ref, kind string) ([]values.Record, error) {
	var out []values.Record
	for _, rec := range r.related[from] {
		if rec.Kind() == kind {
			out = append(out, rec)
		}
	}
	return out, nil
}

func (r *collapseTestReader) Schema(kind string) (values.Schema, bool) {
	return values.Schema{Kind: kind}, true
}

func (r *collapseTestReader) Rev() int64 { return 1 }

func nodeTexts(node ochazukeui.ViewNode) []string {
	var out []string
	for _, child := range node.Children {
		if text, _ := child.Props["text"].(string); text != "" {
			out = append(out, text)
		}
	}
	return out
}

func TestCollapsedGroupRendersSingleLineWithOwnFlagsOnly(t *testing.T) {
	t.Parallel()
	reader := newCollapseTestReader()
	plainGroupItem := reader.add("project", "plain", values.Map{"title": "Plain Group"})
	starredGroupItem := reader.add("project", "starred", values.Map{"title": "Starred Group", "starStatus": "starred", "unread": true})

	// Child rows carry every workspace flag; none of them may leak onto Plain Group or Starred Group.
	plainChildren := []values.Record{
		reader.add("task", "p1", values.Map{"title": "Child Pinned", "project": plainGroupItem.Ref(), "pinStatus": "pinned", "starStatus": "starred", "markStatus": "marked"}),
		reader.add("task", "p2", values.Map{"title": "Child Archived", "project": plainGroupItem.Ref(), "archiveStatus": "archived"}),
		reader.add("task", "p3", values.Map{"title": "Child Plain", "project": plainGroupItem.Ref()}),
	}
	starredChildren := []values.Record{
		reader.add("task", "s1", values.Map{"title": "Child Under Starred", "project": starredGroupItem.Ref(), "pinStatus": "pinned", "markStatus": "marked"}),
		reader.add("task", "s2", values.Map{"title": "Second Under Starred", "project": starredGroupItem.Ref()}),
	}

	all := append(plainChildren, starredChildren...)
	nav := values.NewNav("Tasks", values.NewRecordSet(all, reader)).GroupBy("project").WithGroupCollapsed(true)

	view, err := buildSections(values.ViewInput{
		Nav:    &nav,
		Params: values.Map{"sectionGap": false},
	})
	if err != nil {
		t.Fatal(err)
	}
	lines := nodeTexts(view)
	if len(lines) != 2 {
		t.Fatalf("collapsed sections rendered %d lines %q, want exactly 2 (1 per group)", len(lines), lines)
	}
	// Plain Group has no own flags, so NO ★/▲/●/▣ may appear despite children having them.
	if lines[0] != "Plain Group (3)" {
		t.Fatalf("plain collapsed line = %q, want %q", lines[0], "Plain Group (3)")
	}
	// Starred Group has its OWN unread dot ● and star ★, and NEVER child's pin ▲.
	if lines[1] != "● ★ Starred Group (2)" {
		t.Fatalf("starred collapsed line = %q, want %q", lines[1], "● ★ Starred Group (2)")
	}
	for _, line := range lines {
		if strings.Contains(line, "Child ") || strings.Contains(line, "▲") || strings.Contains(line, "▣") {
			t.Fatalf("collapsed line leaked child row or child flag: %q", line)
		}
	}

	// Toggling one group expands ONLY that group while the peer stays collapsed on 1 line.
	nav = nav.ToggleGroup("Plain Group")
	expandedView, err := buildSections(values.ViewInput{
		Nav:    &nav,
		Params: values.Map{"sectionGap": false},
	})
	if err != nil {
		t.Fatal(err)
	}
	expandedLines := nodeTexts(expandedView)
	joined := strings.Join(expandedLines, "\n")
	if !strings.Contains(joined, "Child Pinned") || !strings.Contains(joined, "Child Plain") {
		t.Fatalf("expanding Plain Group did not show its child rows:\n%s", joined)
	}
	if strings.Contains(joined, "Child Under Starred") {
		t.Fatalf("expanding Plain Group leaked peer Starred Group's children:\n%s", joined)
	}
	if !strings.Contains(joined, "● ★ Starred Group (2)") {
		t.Fatalf("peer Starred Group did not stay collapsed as 1 line:\n%s", joined)
	}

	// Table view also renders collapsed groups as 1 row per group with own flags only.
	reg := NewViewRegistry(nil)
	collapsedNav := values.NewNav("Tasks", values.NewRecordSet(all, reader)).GroupBy("project").WithGroupCollapsed(true)
	tbl, err := reg.buildTable(values.ViewInput{
		Nav:        &collapsedNav,
		Decorators: []string{"flag_gutter"},
		Params:     values.Map{"columns": []string{"title"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	tableRows, _ := tbl.Props["rows"].([]ochazukeui.TableRowSpec)
	if len(tableRows) != 2 {
		t.Fatalf("collapsed table rendered %d rows, want 2", len(tableRows))
	}
	if gotFlags, _ := tableRows[0].Cells[0].(string); gotFlags != "" {
		t.Fatalf("plain table collapsed group flags = %q, want empty", gotFlags)
	}
	if gotTitle, _ := tableRows[0].Cells[1].(string); gotTitle != "Plain Group (3)" {
		t.Fatalf("plain table collapsed group title = %q, want %q", gotTitle, "Plain Group (3)")
	}
	if gotFlags, _ := tableRows[1].Cells[0].(string); gotFlags != "● ★" {
		t.Fatalf("starred table collapsed group flags = %q, want %q", gotFlags, "● ★")
	}
	if gotTitle, _ := tableRows[1].Cells[1].(string); gotTitle != "Starred Group (2)" {
		t.Fatalf("starred table collapsed group title = %q, want %q", gotTitle, "Starred Group (2)")
	}
}

func TestLivePanesUnread600ItemsRendersOneCrispLine(t *testing.T) {
	t.Parallel()
	reader := newCollapseTestReader()
	proj := reader.add("project", "alpha", values.Map{"title": "Alpha"})
	pane := reader.add("pane", "pane-1", values.Map{
		"title":     "Pane Title",
		"project":   proj.Ref(),
		"runStatus": "running",
	})
	for i := range 600 {
		// Child items are pinned & starred questions/docs to ensure zero child flags leak.
		doc := reader.add("document", fmt.Sprintf("d-%03d", i), values.Map{
			"title":      fmt.Sprintf("Unread item %d", i),
			"pinStatus":  "pinned",
			"starStatus": "starred",
		})
		reader.link(pane, doc)
	}

	cfg := values.PanesNavConfig{
		Kind:           "pane",
		LiveWhen:       []values.PropertyPredicate{{Field: "runStatus", Op: "eq", Value: "running"}},
		ProjectKind:    "project",
		ProjectFields:  []string{"project"},
		UngroupedLabel: "No project",
		Focus: values.PaneFocusConfig{
			PaneGlyphsSetting:     "panes.paneGlyphs",
			ShowUnreadSetting:     "panes.showUnreadSection",
			CollapseUnreadSetting: "panes.collapseUnreadGroups",
			UnfocusedUnreadLabel:  "Unread",
			Palette:               []string{"◈", "◆", "▲"},
			TurnKind:              "turn",
			UnreadTypes: []values.PaneExtraConfig{
				{Kind: "document", Glyph: "▤", Tone: "info"},
			},
		},
		Rank: values.RankConfig{
			Unread: []values.RankSignal{
				{Kinds: []string{"document"}, Field: "readAt", Op: "empty"},
			},
			Pinned: []values.RankSignal{
				{Field: "pinStatus", Op: "eq", Value: "pinned"},
			},
		},
		Gutter: []values.PaneGutterConfig{
			{Signal: "unread", Glyph: "●", Tone: "info"},
			{Signal: "pinned", Glyph: "⚑", Tone: "accent"},
		},
	}

	nav, err := cfg.PanesNav("Live Panes", values.Route{View: "panes"}, reader, nil)
	if err != nil {
		t.Fatal(err)
	}
	view, err := buildSections(values.ViewInput{
		Nav:    &nav,
		Params: values.Map{"sectionGap": false},
	})
	if err != nil {
		t.Fatal(err)
	}

	glyph := nav.PaneGlyph(pane.Ref())
	wantLine := fmt.Sprintf("● %s Pane Title (600)", glyph)
	lines := nodeTexts(view)
	collapsedMatches := 0
	for _, line := range lines {
		if line == wantLine {
			collapsedMatches++
		}
		if strings.Contains(line, "Unread item ") {
			t.Fatalf("collapsed Live Panes unread section leaked child row: %q", line)
		}
		if strings.Contains(line, "Pane Title (600)") && (strings.Contains(line, "⚑") || strings.Contains(line, "★") || strings.Contains(line, "▤")) {
			t.Fatalf("collapsed Live Panes unread line aggregated child flags/glyphs: %q", line)
		}
	}
	if collapsedMatches != 1 {
		t.Fatalf("expected 1 crisp line %q in Live Panes nav, got %d matches in %q", wantLine, collapsedMatches, lines)
	}
}
