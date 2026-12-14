package ui

import (
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func TestScopeHighlightRecordFieldOnListSurfaces(t *testing.T) {
	ref := values.Ref{Kind: "sample", ID: "row"}
	const link = "[Read](https://example.test)"
	const noteLine = "  λ " + link
	rec := values.NewRecord(ref, values.Schema{}, values.Map{
		"title": "Row title", "notes": "First line\n" + noteLine,
	}, nil, nil)
	target := &values.ScopeTarget{
		RecordRef: ref, Field: "notes", Line: 1, StartCol: strings.Index(noteLine, link), EndCol: len(noteLine),
		Label: "Read", Kind: "url",
	}
	set := values.NewRecordSet([]values.Record{rec}, nil)
	in := values.ViewInput{Set: &set, Params: values.Map{"columns": []string{"title"}}, ScopeTarget: target}
	views := NewViewRegistry(nil)
	tree, err := views.Build("tree", in)
	if err != nil {
		t.Fatal(err)
	}
	item := tree.Props["nodes"].([]ochazukeui.TreeNode)[0]
	assertScopeSpan(t, item.Label, item.LabelSpans, link)

	table, err := views.Build("table", in)
	if err != nil {
		t.Fatal(err)
	}
	row := table.Props["rows"].([]ochazukeui.TableRowSpec)[0]
	assertScopeSpan(t, row.Cells[0].(string), row.CellSpans[0], link)

	cards, err := views.Build("cards", in)
	if err != nil {
		t.Fatal(err)
	}
	card := cards.Children[0]
	excerpt := card.Find(card.ID + "/scope-target")
	if excerpt == nil {
		t.Fatalf("card did not expose the active note link: %+v", card)
	}
	assertScopeSpan(t, excerpt.Props["text"].(string), excerpt.Props["spans"].([]ochazukeui.ToneSpan), link)
}

func TestScopeHighlightRepeatedRowTextUsesByteOffsets(t *testing.T) {
	const link = "checklist:abc"
	const label = "☐ λ " + link + " / " + link
	line := strings.TrimPrefix(label, "☐ ")
	start := strings.LastIndex(line, link)
	shown, span := scopeRowSpan(label, line, start, start+len(link))
	assertScopeSpan(t, shown, []ochazukeui.ToneSpan{span}, link)
	runes := []rune(shown)
	if before := string(runes[:span.From]); before != "☐ λ "+link+" / " {
		t.Fatalf("highlight begins after %q, want second occurrence", before)
	}
}

func assertScopeSpan(t *testing.T, text string, spans []ochazukeui.ToneSpan, want string) {
	t.Helper()
	if len(spans) != 1 || spans[0].Tone != "link" {
		t.Fatalf("scope spans = %+v in %q", spans, text)
	}
	if span := spans[0]; string([]rune(text)[span.From:span.To]) != want {
		t.Fatalf("scope span %+v in %q does not mark %q", span, text, want)
	}
}

func TestStoredMarkdownPreservesScopeSpan(t *testing.T) {
	const source = "# Document\n\n[one](https://example.test)"
	const start = 0
	target := &values.ScopeTarget{Line: 2, StartCol: start, EndCol: len(source[strings.LastIndexByte(source, '\n')+1:]), Label: "one"}
	node, err := buildStoredMarkdown(values.ViewInput{ScopeTarget: target}, source)
	if err != nil {
		t.Fatal(err)
	}
	props := node.Children[0].Props
	span, ok := props["highlightSpan"].(values.Map)
	if !ok || span["line"] != target.Line || span["startCol"] != target.StartCol || span["endCol"] != target.EndCol || props["markdown"] != source {
		t.Fatalf("stored Markdown projection did not preserve source span %+v: %+v", target, props)
	}
}
