package ui

import (
	"fmt"
	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
	"strings"
	"testing"
)

func TestRichRowsWindowAndFallback(t *testing.T) {
	records := make([]values.Record, 1000)
	for i := range records {
		records[i] = values.NewRecord(values.Ref{Kind: "item", ID: fmt.Sprint(i)}, values.Schema{SummaryField: "title"}, values.Map{"title": fmt.Sprintf("row %d", i)}, nil, nil)
	}
	set := values.NewRecordSet(records, nil)
	nav := values.NewNav("items", set).WithOutline(values.OutlineConfig{})
	for range 500 {
		nav, _ = nav.ApplyMotion(values.Motion{Direction: values.DirDown, Unit: values.UnitItem})
	}
	c := &composition{templates: map[string]*part{"item": {Leaf: "{{title}}"}}}
	in := values.ViewInput{Nav: &nav, Params: values.Map{"composition": c, "rich": values.Map{"levels": []any{values.Map{"templateRef": "item"}}}}, TerminalSize: values.Size{Width: 60, Height: 24}}
	new(ViewRegistry).prepareRich(in, nil, &viewPreparation{})
	node, err := new(ViewRegistry).buildRich(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(node.Children) > 56 {
		t.Fatalf("built %d rows", len(node.Children))
	}
	if node.Facts["rows"] != 1000 {
		t.Fatalf("lost row count: %v", node.Facts)
	}
	if !strings.HasSuffix(node.Props["focusTarget"].(string), "/500") {
		t.Fatalf("lost first row: %+v", node.Children[0])
	}
}

func TestRichColumnsShareEdges(t *testing.T) {
	for _, width := range []int{120, 60} {
		look := richLook{Columns: []richColumn{{ID: "title", Flex: 1, MinWidth: 30}, {ID: "status", Width: 8, Field: "status"}}}
		for _, title := range []string{"short", strings.Repeat("long", 40)} {
			rec := values.NewRecord(values.Ref{}, values.Schema{}, values.Map{"status": "active"}, nil, nil)
			n := richColumns(values.ViewInput{TerminalSize: values.Size{Width: width}}, look, rec, textNode("body", title, ""))
			if n.Children[0].Box.FixedW != width-8 || n.Children[1].Box.FixedW != 8 {
				t.Fatalf("width %d: %+v", width, n.Children)
			}
		}
	}
}

func TestRichBodyWrapAndCap(t *testing.T) {
	for _, focused := range []bool{false, true} {
		n := ochazukeui.ViewNode{Props: values.Map{"markdown": strings.Repeat("word ", 30)}}
		n = richBody(n, 20, 2, focused)
		text := n.Props["markdown"].(string)
		if focused && strings.Count(text, "\n") < 2 {
			t.Fatal("focused body clipped")
		}
		if !focused && (strings.Count(text, "\n") != 1 || !strings.HasSuffix(text, "…")) {
			t.Fatalf("uncapped body %q", text)
		}
	}
}

func TestRichTemplateDiscovery(t *testing.T) {
	refs := regionTemplateRefs(values.RegionConfig{ViewParams: values.Map{"rich": values.Map{"levels": []any{values.Map{"templateRef": "sample"}}}}})
	if len(refs) != 1 || refs[0] != "sample" {
		t.Fatalf("refs %v", refs)
	}
}

func TestRichPreparedTemplatePaint(t *testing.T) {
	registry := NewViewRegistry(nil)
	rec := values.NewRecord(values.Ref{Kind: "item", ID: "one"}, values.Schema{SummaryField: "title"}, values.Map{"title": "template content"}, richNoRead{}, nil)
	set := values.NewRecordSet([]values.Record{rec}, nil)
	c := &composition{templates: map[string]*part{"sample": {Leaf: "{{title}}"}}}
	in := values.ViewInput{Set: &set, Params: values.Map{"composition": c, "rich": values.Map{"levels": []any{values.Map{"templateRef": "sample"}}}}, TerminalSize: values.Size{Width: 60, Height: 24}}
	registry.prepareRich(in, nil, &viewPreparation{})
	// Once prepared, rendering cannot consult the composition or a reader.
	delete(in.Params, "composition")
	node, err := registry.buildRich(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(node.Children) != 1 || node.Children[0].Props["text"] != "template content" {
		t.Fatalf("template paint: %+v", node.Children)
	}
}

type richNoRead struct{ values.GraphReader }

func (richNoRead) Load(values.Ref) (values.Record, error)              { panic("paint read") }
func (richNoRead) Query(values.QuerySpec) (values.RecordSet, error)    { panic("paint query") }
func (richNoRead) Related(values.Ref, string) ([]values.Record, error) { panic("paint related") }
func (richNoRead) Schema(string) (values.Schema, bool)                 { panic("paint schema") }
func (richNoRead) Rev() int64                                          { panic("paint revision") }

func TestRichNamedGutterColumn(t *testing.T) {
	index := 1
	ref := values.Ref{Kind: "item", ID: "one"}
	rec := values.NewRecord(ref, values.Schema{}, nil, nil, nil)
	in := values.ViewInput{TerminalSize: values.Size{Width: 60}, Params: values.Map{"rowGutters": []any{values.Map{"width": 2}, values.Map{"width": 1}}, paramOutlineGutters: preparedOutlineGutters{cells: map[values.Ref][]ochazukeui.GutterCell{ref: {{Glyph: "a"}, {Glyph: "b"}, {}, {Glyph: "Z", Tone: "good"}}}}}}
	node := richColumns(in, richLook{Columns: []richColumn{{ID: "gutter", Width: 1, Gutter: &index}}}, rec, textNode("row", "", ""))
	runs := node.Children[0].Props["runs"]
	if runs == nil || node.Children[0].Props["text"] != "Z" {
		t.Fatalf("missing gutter runs: %+v", node.Children[0])
	}
}

func TestRichRowMetadata(t *testing.T) {
	rec := values.NewRecord(values.Ref{Kind: "artifact", ID: "a"}, values.Schema{SummaryField: "title"}, values.Map{"title": "Document"}, nil, nil)
	nav := values.NewNav("items", values.NewRecordSet([]values.Record{rec}, nil)).WithOutline(values.OutlineConfig{Rows: []values.OutlineRow{{Kind: "artifact", Badge: "DOC", Tone: "accent", Fields: []string{"title"}}}})
	outline, _ := nav.Outline()
	row := outline.RowContext(rec)
	if row["drawer"] != false || row["badge"] != "DOC" || row["tone"] != "accent" {
		t.Fatalf("row metadata %v", row)
	}
	projected := richRecord(rec, row)
	if projected.Title() != "Document" || projected.Raw()["row"] == nil {
		t.Fatalf("lost record projection: %v", projected.Raw())
	}
}

type richDrawerReader struct {
	richNoRead
	child values.Record
}

func (r richDrawerReader) Related(values.Ref, string) ([]values.Record, error) {
	return []values.Record{r.child}, nil
}
func (r richDrawerReader) Schema(kind string) (values.Schema, bool) {
	return values.Schema{Kind: kind, SummaryField: "title"}, true
}
func (r richDrawerReader) Rev() int64 { return 1 }

func TestRichDrawerContext(t *testing.T) {
	child := values.NewRecord(values.Ref{Kind: "artifact", ID: "doc"}, values.Schema{SummaryField: "title"}, values.Map{"title": "Attached"}, nil, nil)
	reader := richDrawerReader{child: child}
	owner := values.NewRecord(values.Ref{Kind: "item", ID: "owner"}, values.Schema{SummaryField: "title"}, values.Map{"title": "Owner"}, reader, nil)
	nav := values.NewNav("items", values.NewRecordSet([]values.Record{owner}, reader)).WithOutline(values.OutlineConfig{OpenDrawers: true, Drawers: []values.OutlineDrawer{{Kind: "item", Sources: []values.OutlineDrawerSource{{OutlineRow: values.OutlineRow{Badge: "DOC", Tone: "accent", Fields: []string{"title"}}, Source: values.SourceConfig{From: values.SourceRelated, Kind: "artifact"}}}}}})
	outline, _ := nav.Outline()
	rows := outline.Visible()
	if rows.Len() != 2 {
		t.Fatalf("drawer row count %d", rows.Len())
	}
	rec, _ := rows.At(1)
	row := outline.RowContext(rec)
	if row["drawer"] != true || row["badge"] != "DOC" || row["tone"] != "accent" {
		t.Fatalf("drawer context %v", row)
	}
}

func TestRichRenderedColumnEdges(t *testing.T) {
	for _, width := range []int{120, 60} {
		root := ochazukeui.ViewNode{ID: "root", Kind: ochazukeui.KindVStack}
		for i, title := range []string{"short", strings.Repeat("long title", 20)} {
			rec := values.NewRecord(values.Ref{}, values.Schema{}, values.Map{"status": "active"}, nil, nil)
			root.Children = append(root.Children, richColumns(values.ViewInput{TerminalSize: values.Size{Width: width}}, richLook{Columns: []richColumn{{ID: "title", Flex: 1, MinWidth: 30}, {ID: "status", Width: 8, Field: "status"}}}, rec, textNode(fmt.Sprintf("row%d", i), title, "")))
		}
		_, solved := ochazukeui.Render(root, ochazukeui.DefaultDarkTheme(), "", width, 8)
		a, b := solved.Rects["row0/status"], solved.Rects["row1/status"]
		if a.X != width-8 || b.X != a.X {
			t.Fatalf("width %d edges: %+v %+v", width, a, b)
		}
	}
}

func TestRichTemplateMarkdownBody(t *testing.T) {
	registry := NewViewRegistry(nil)
	recs := []values.Record{}
	for _, id := range []string{"one", "two"} {
		recs = append(recs, values.NewRecord(values.Ref{Kind: "item", ID: id}, values.Schema{SummaryField: "title"}, values.Map{"title": id}, nil, nil))
	}
	set := values.NewRecordSet(recs, nil)
	c := &composition{templates: map[string]*part{"body": {Leaf: values.Map{"viewKey": "md.paragraph", "text": strings.Repeat("word ", 40)}}}}
	in := values.ViewInput{Set: &set, Params: values.Map{"composition": c, "bodyLines": 2, "rich": values.Map{"levels": []any{values.Map{"templateRef": "body"}}}}, TerminalSize: values.Size{Width: 20, Height: 24}}
	registry.prepareRich(in, nil, &viewPreparation{})
	n, err := registry.buildRich(in)
	if err != nil {
		t.Fatal(err)
	}
	focused := n.Children[0].Props["markdown"].(string)
	other := n.Children[1].Props["markdown"].(string)
	if strings.Count(focused, "\n") <= 1 || strings.Count(other, "\n") != 1 || !strings.HasSuffix(other, "…") {
		t.Fatalf("body focus/cap: %q / %q", focused, other)
	}
}

func TestRichMissingTemplateReportsError(t *testing.T) {
	r := NewViewRegistry(nil)
	in := values.ViewInput{Params: values.Map{"rich": values.Map{"levels": []any{values.Map{"templateRef": "missing"}}}}}
	r.prepareRich(in, nil, &viewPreparation{})
	if _, err := r.buildRich(in); err == nil {
		t.Fatal("missing template silently fell back")
	}
}
