package values

import (
	"reflect"
	"testing"
)

func TestExtractLinksSourceOrderAndByteSpans(t *testing.T) {
	const source = "🍵 [label](checklist:abc) + [[checklist:abc|Release]], checklist:abc. (https://example.com/x_(y)), http://example.org! [file](~/notes/file.md) [a [b](c)](ui.page:foo) custom.note:α"
	want := []struct {
		span, label, target, kind string
	}{
		{"[label](checklist:abc)", "label", "checklist:abc", "record"},
		{"[[checklist:abc|Release]]", "Release", "checklist:abc", "record"},
		{"checklist:abc", "checklist:abc", "checklist:abc", "record"},
		{"https://example.com/x_(y)", "https://example.com/x_(y)", "https://example.com/x_(y)", "url"},
		{"http://example.org", "http://example.org", "http://example.org", "url"},
		{"[file](~/notes/file.md)", "file", "~/notes/file.md", "file"},
		{"[a [b](c)](ui.page:foo)", "a [b](c)", "ui.page:foo", "record"},
		{"custom.note:α", "custom.note:α", "custom.note:α", "record"},
	}
	links := ExtractLinks(source)
	if len(links) != len(want) {
		t.Fatalf("links = %+v, want %d", links, len(want))
	}
	end := 0
	for i, link := range links {
		if link.StartCol < end || link.EndCol > len(source) || link.StartCol >= link.EndCol {
			t.Fatalf("link %d has invalid byte span %+v", i, link)
		}
		if (struct{ span, label, target, kind string }{source[link.StartCol:link.EndCol], link.Label, link.Target, link.Kind}) != want[i] {
			t.Errorf("link %d = %+v, source span %q, want %+v", i, link, source[link.StartCol:link.EndCol], want[i])
		}
		if want[i].kind == "record" && link.TargetRef.String() != want[i].target {
			t.Errorf("link %d target ref = %v", i, link.TargetRef)
		}
		end = link.EndCol
	}
}

func TestExtractRecordLinksPropertyTargetsAndFieldOrder(t *testing.T) {
	rec := NewRecord(Ref{Kind: "checklist_item", ID: "a"}, Schema{}, Map{
		"title":  "[B](checklist:B) and [B again](checklist:B)",
		"notes":  "🍵 first\nsee task:second",
		"target": Ref{Kind: "document", ID: "direct"},
		"url":    "https://example.org/manual",
		"path":   "./notes.md",
		"value":  "checklist:B",
	}, nil, nil)
	var targets []string
	for _, link := range ExtractRecordLinks(rec, nil) {
		targets = append(targets, link.Target)
	}
	if want := []string{"checklist:B", "checklist:B", "task:second", "document:direct", "https://example.org/manual", "./notes.md"}; !reflect.DeepEqual(targets, want) {
		t.Fatalf("targets = %v, want %v", targets, want)
	}
	links := extractRecordLinks(rec, []string{"notes", "title", "target"})
	first := links[0]
	const field = "🍵 first\nsee task:second"
	if first.field != "notes" || first.line != 1 || first.StartCol-first.lineOffset != len("see ") || field[first.StartCol:first.EndCol] != "task:second" {
		t.Errorf("first explicit-field result = %+v", first)
	}
}
