package data

import (
	"path/filepath"
	"reflect"
	"testing"

	"ofam.dev/ochazuke/core"
)

func TestSpecificContextInput(t *testing.T) {
	t.Parallel()
	cases := []struct {
		kind, value, noun, property, want string
	}{
		{"url", "https://example.org/a", "link", "url", "https://example.org/a"},
		{"gdoc", "https://docs.google.com/document/d/a", "link", "linkKind", "gdoc"},
		{"sheet", "https://docs.google.com/spreadsheets/d/a", "link", "domain", "docs.google.com"},
		{"issue", "https://example.org/issues/12", "link", "linkKind", "issue"},
		{"code", "fmt.Println()", "snippet", "code", "fmt.Println()"},
		{"file", "./src.go:4:8", "file.ref", "path", "./src.go:4:8"},
		{"path", "/tmp/src", "file.ref", "path", "/tmp/src"},
		{"dir", "/tmp", "file.ref", "isDir", "true"},
		{"image", "https://example.org/img.jpg", "image", "uri", "https://example.org/img.jpg"},
		{"commit", "beef012", "commit", "sha", "beef012"},
		{"error", "a problem", "error", "message", "a problem"},
		{"ref", "abcdef", "reference", "value", "abcdef"},
		{"custom-kind", "abcdef", "reference", "refKind", "custom-kind"},
		{"pr", "https://example.org/pull/10", "pr", "url", "https://example.org/pull/10"},
		{"doc", "./notes.md", KindDocument, "filePath", "./notes.md"},
		{"doc", "https://example.org/doc", KindDocument, "url", "https://example.org/doc"},
		{"repo", "https://example.org/team/repo.git", KindRepo, "remoteUrl", "https://example.org/team/repo.git"},
		{"repo", "local", KindRepo, "name", "local"},
		{"branch", "main", "branch", "name", "main"},
		{"command", "go test ./...", KindCommand, "command", "go test ./..."},
	}
	for _, tc := range cases {
		t.Run(tc.kind+"/"+tc.property, func(t *testing.T) {
			task := core.Ref{Kind: KindTask, ID: "work"}
			fields := map[string]any{"value": tc.value, "contextKind": tc.kind, "title": "Item", "task": task, "canonKey": "provided"}
			if tc.kind == "file" {
				fields["line"], fields["col"] = 4, 8
			}
			input, err := SpecificContextInput(CreateInput{Kind: KindContext, ID: "item", Fields: fields})
			if err != nil {
				t.Fatal(err)
			}
			if input.Kind != tc.noun || Text(input.Fields[tc.property]) != tc.want {
				t.Fatalf("projection = %#v", input)
			}
			if input.ID != "item" || input.Fields["task"] != task || input.Fields["canonKey"] != "provided" {
				t.Fatalf("provenance = %#v", input)
			}
			if fields["contextKind"] != tc.kind || fields["value"] != tc.value {
				t.Fatalf("projection mutated the input: %#v", fields)
			}
		})
	}
}

func TestMigrateLegacyContextRetypeAndMerge(t *testing.T) {
	t.Parallel()
	s := openTest(t)
	task := create(t, s, KindTask, map[string]any{"title": "project task"})
	link := create(t, s, KindContext, map[string]any{
		"title": "Plan", "value": "https://example.org/plan", "contextKind": "url",
		"notes": "important background", "official": true, "task": task.Ref(),
	})
	prURL := "https://git.example.org/team/repo/pulls/10"
	pr := create(t, s, "pr", map[string]any{"title": "Canonical PR", "url": prURL})
	duplicate := create(t, s, KindContext, map[string]any{"title": "Extracted PR", "value": prURL, "contextKind": "pr"})
	occurrence := create(t, s, "context.occurrence", map[string]any{"context": link.Ref()})
	for _, input := range []RelateInput{
		{From: task.Ref(), Kind: RelContext, To: link.Ref(), Meta: map[string]any{"rule": "test"}},
		{From: link.Ref(), Kind: RelContext, To: duplicate.Ref(), Meta: map[string]any{"rule": "second"}},
		{From: duplicate.Ref(), Kind: RelTag, To: core.Ref{Kind: KindTag, ID: "test"}},
	} {
		if input.Kind == RelTag {
			if _, err := s.EnsureTag("test", owner); err != nil {
				t.Fatal(err)
			}
		}
		if _, _, err := s.Relate(input, owner); err != nil {
			t.Fatal(err)
		}
	}
	preview, err := s.PreviewLegacyContext()
	if err != nil || preview.Migrated != 2 || preview.Merged != 1 {
		t.Fatalf("preview = %+v, %v", preview, err)
	}
	if old, err := s.Get(link.Ref()); err != nil || old.Kind != KindContext {
		t.Fatalf("preview changed record: %+v, %v", old, err)
	}
	result, err := s.MigrateLegacyContext(owner)
	if err != nil || !reflect.DeepEqual(preview, result) {
		t.Fatalf("migration = %+v, %v; preview %+v", result, err, preview)
	}
	linkRef := core.Ref{Kind: "link", ID: link.ID}
	got, err := s.Get(linkRef)
	if err != nil || got.Text("notes") != "important background" || got.Text("domain") != "example.org" ||
		!got.CreatedAt.Equal(link.CreatedAt) || !got.UpdatedAt.Equal(link.UpdatedAt) {
		t.Fatalf("migrated link = %+v, %v", got, err)
	}
	if tags, err := s.Tags(linkRef); err != nil || !reflect.DeepEqual(tags, []string{"context"}) {
		t.Fatalf("migrated official tags = %v, %v", tags, err)
	}
	if tags, err := s.Tags(pr.Ref()); err != nil || !reflect.DeepEqual(tags, []string{"test"}) {
		t.Fatalf("merged PR tags = %v, %v", tags, err)
	}
	if edges, err := s.Related(task.Ref(), RelContext, Outgoing); err != nil || len(edges) != 1 ||
		edges[0].To != linkRef || edges[0].Meta["rule"] != "test" {
		t.Fatalf("inbound edges = %+v, %v", edges, err)
	}
	if edges, err := s.Related(linkRef, RelContext, Outgoing); err != nil || len(edges) != 1 ||
		edges[0].To != pr.Ref() || edges[0].Meta["rule"] != "second" {
		t.Fatalf("outgoing edges = %+v, %v", edges, err)
	}
	gotOccurrence, err := s.Get(occurrence.Ref())
	if err != nil {
		t.Fatal(err)
	}
	if ref, ok := gotOccurrence.RefField("context"); !ok || ref != linkRef {
		t.Fatalf("occurrence pointer = %v, %v", ref, ok)
	}
	if repeat, err := s.MigrateLegacyContext(owner); err != nil || repeat.Migrated != 0 || len(repeat.ByKind) != 0 {
		t.Fatalf("repeat = %+v, %v", repeat, err)
	}
}

func TestOpenMigratesLegacyContext(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "mtm.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	legacy := create(t, s, KindContext, map[string]any{"title": "Trace", "value": "some error", "contextKind": "error"})
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ref := core.Ref{Kind: "error", ID: legacy.ID}
	if got, err := s.Get(ref); err != nil || got.Ref() != ref || got.Text("message") != "some error" {
		t.Fatalf("reopened record = %+v, %v", got, err)
	}
}
