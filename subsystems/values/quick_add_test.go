package values

import (
	"reflect"
	"testing"
)

func TestQuickAddParser(t *testing.T) {
	kinds := []string{"note", "task", "link", "snippet", "file.ref", "pr", "document", "agent.profile"}
	for _, tt := range []struct {
		input, kind, body string
		explicit          bool
		tags              []string
	}{
		{"/task Fix it #Urgent #urgent", "task", "Fix it", true, []string{"urgent"}},
		{"/agent.profile\nFriendly", "agent.profile", "Friendly", true, nil},
		{"/doc\tTitle", "document", "Title", true, nil},
		{"https://example.com/page#section #context", "link", "https://example.com/page#section", false, []string{"context"}},
		{"https://github.com/acme/repo/pull/123", "pr", "https://github.com/acme/repo/pull/123", false, nil},
		{"~/notes/", "file.ref", "~/notes/", false, nil},
		{"/Users/me/file", "file.ref", "/Users/me/file", false, nil},
		{"./file", "file.ref", "./file", false, nil},
		{"../file", "file.ref", "../file", false, nil},
		{"```css\ncolor: #ff00aa\n``` #urgent", "snippet", "```css\ncolor: #ff00aa\n```", false, []string{"urgent"}},
		{"# Heading\n`#ff00aa` x#ff00aa #p1-bug", "note", "# Heading\n`#ff00aa` x#ff00aa", false, []string{"p1-bug"}},
		{"/unknown content", "note", "/unknown content", false, nil},
	} {
		t.Run(tt.input, func(t *testing.T) {
			p := ParseQuickAdd(tt.input, kinds, "note", true)
			if p.Kind != tt.kind || p.CleanBody != tt.body || p.ExplicitType != tt.explicit || !reflect.DeepEqual(p.Tags, tt.tags) {
				t.Fatalf("got %+v", p)
			}
		})
	}
	if p := ParseQuickAdd("/ta", kinds, "", true); !reflect.DeepEqual(p.PrefixHint, []string{"task"}) {
		t.Fatal(p)
	}
	if p := ParseQuickAdd("https://example.com", kinds, "task", false); p.Kind != "task" || p.URL == "" || p.InferredType {
		t.Fatal(p)
	}
	if p := ParseQuickAdd("/note https://example.com", kinds, "task", true); p.Kind != "note" || !p.ExplicitType || p.InferredType {
		t.Fatal(p)
	}
}

func TestQuickAddInferredDefault(t *testing.T) {
	p := ParseQuickAdd("https://example.com", []string{"link"}, "link", true)
	if !p.InferredType {
		t.Fatal(p)
	}
}

func TestQuickAddFields(t *testing.T) {
	for _, tt := range []struct {
		input string
		names []string
		want  Map
	}{
		{"https://example.com", []string{"url", "domain", "title"}, Map{"url": "https://example.com", "domain": "example.com", "title": "https://example.com"}},
		{"```go\nfmt.Println(1)\n```", []string{"code", "language", "title"}, Map{"code": "fmt.Println(1)", "language": "go", "title": "fmt.Println(1)"}},
		{"~/docs/", []string{"path", "isDir", "title"}, Map{"path": "~/docs/", "isDir": true, "title": "docs"}},
		{"Title\nMore detail", []string{"title", "body", "description"}, Map{"title": "Title", "body": "Title\nMore detail", "description": "More detail"}},
		{"Named", []string{"name"}, Map{"name": "Named"}},
		{"Custom", []string{"label"}, Map{"label": "Custom"}},
	} {
		s := Schema{SummaryField: tt.names[0]}
		for _, n := range tt.names {
			s.Fields = append(s.Fields, Field{Name: n})
		}
		got := QuickAddFields(ParseQuickAdd(tt.input, nil, "note", true), s)
		if !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%q: %#v", tt.input, got)
		}
	}
}
