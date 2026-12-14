package data

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"ofam.dev/ochazuke/core"
)

func TestIDsAlwaysShareableAsContext(t *testing.T) {
	t.Parallel()
	for _, f := range UniversalFields() {
		if want := f.Name == ColID || f.Name == ColRecordKind; f.ShareableAsContext != want {
			t.Errorf("universal %s shareable = %v, want %v", f.Name, f.ShareableAsContext, want)
		}
	}
	for _, schema := range DefaultSchemas().List() {
		t.Run(schema.Kind, func(t *testing.T) {
			rec := Record{Kind: schema.Kind, ID: "sample", Fields: map[string]any{
				"shareableFields": map[string]bool{ColID: false, ColRecordKind: false},
			}}
			for _, field := range []string{ColID, ColRecordKind} {
				if !IsFieldShareableAsContext(schema, rec, field) {
					t.Errorf("identity %s was suppressed", field)
				}
			}
			for _, name := range append(slices.Clone(schema.UniqueFields), schema.SummaryField) {
				if name == "" || name == ColID {
					continue
				}
				if field, declared := schema.Field(name); !declared || !field.ShareableAsContext {
					t.Errorf("%s must be shareable", name)
				}
			}
			for _, field := range schema.AllFields() {
				if (field.Bookkeeping || field.Name == ColCreatedAt || field.Name == ColUpdatedAt ||
					field.Name == ColChangeSetNumber) && field.ShareableAsContext {
					t.Errorf("bookkeeping %s should default to excluded", field.Name)
				}
			}
		})
	}
}

func TestShareableContextProjectionDeterministic(t *testing.T) {
	t.Parallel()
	reg := DefaultSchemas()
	for _, tc := range []struct{ kind, content, lookup string }{
		{"task", "title", "workStatus"},
		{"note", "title", "filePath"},
		{"context", "value", "contextKind"},
		{"slack.message", "body", "messageKey"},
		{"slack.thread", "summary", "threadKey"},
		{"prompt", "body", "task"},
		{"agent.profile", "systemPrompt", "provider"},
		{"model", "notes", "name"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			schema, _ := reg.Get(tc.kind)
			rec := Record{Kind: tc.kind, ID: "sample", CreatedAt: time.Unix(123, 0), UpdatedAt: time.Unix(456, 0),
				Fields: map[string]any{
					tc.content: "unique body", tc.lookup: "lookup", "unused": "private",
					"extraB": 0, "extraA": false, "empty": []string{}, "skip": " ",
					"shareableFields": map[string]any{
						"id": false, "recordKind": false, "extraA": true, "extraB": true, "empty": true,
						"skip": true,
					},
				},
			}
			want := map[string]any{
				"id": "sample", "recordKind": tc.kind, tc.content: "unique body", tc.lookup: "lookup",
				"extraA": false, "extraB": 0,
			}
			if got := ShareableContextMap(schema, rec); !reflect.DeepEqual(got, want) {
				t.Fatalf("projection = %#v, want %#v", got, want)
			}
			names := ShareableFieldNames(schema, rec)
			if !slices.Equal(names[:2], []string{"id", "recordKind"}) ||
				!slices.Equal(names[len(names)-4:], []string{"empty", "extraA", "extraB", "skip"}) {
				t.Fatalf("field order = %v", names)
			}
			firstJSON, err := json.Marshal(want)
			if err != nil {
				t.Fatal(err)
			}
			firstMD := FormatShareableContextMarkdown(schema, rec)
			if !strings.Contains(firstMD, tc.kind+":sample") || !strings.Contains(firstMD, "unique body") ||
				strings.Contains(firstMD, "private") || strings.Contains(firstMD, "createdAt") {
				t.Fatalf("markdown = %s", firstMD)
			}
			for range 12 {
				got, err := json.Marshal(ShareableContextMap(schema, rec))
				if err != nil || string(got) != string(firstJSON) || FormatShareableContextMarkdown(schema, rec) != firstMD {
					t.Fatal("projection changed with identical inputs")
				}
			}
			rec.Local = map[string]any{"shareableFields": map[string]bool{tc.content: false, "id": false}}
			if got := ShareableContextMap(schema, rec); got[tc.content] != nil || got["extraA"] != nil || got["id"] != "sample" {
				t.Fatalf("local opt-out or replacement ignored: %v", got)
			}
		})
	}
}

func TestFieldMetaRecordsExposeShareableAsContext(t *testing.T) {
	t.Parallel()
	reg := DefaultSchemas()
	reg.Register(Schema{Kind: "test.noun", Fields: []FieldSpec{{Name: "foo.bar", ShareableAsContext: true}}})
	for id, share := range map[string]bool{"*.id": true, "*.createdAt": false, "task.title": true, "test.noun.foo.bar": true} {
		row, err := reg.FieldDefinition("field", id)
		if err != nil {
			t.Fatal(err)
		}
		if value, ok := row.Value("shareableAsContext"); !ok || value != share {
			t.Errorf("%s shareableAsContext = %v (%v), want %v", id, value, ok, share)
		}
	}
}

func TestShareableContextProjectAndThreadPrompt(t *testing.T) {
	t.Parallel()
	store := openTest(t)
	task := create(t, store, KindTask, map[string]any{
		"title": "task title", "description": "private task details",
		"shareableFields": map[string]any{"description": false},
	})
	note := create(t, store, KindNote, map[string]any{
		"task": task.Ref(), "body": "private note body", "title": "public note title",
		"shareableFields": map[string]any{"body": false},
	})
	ctx := create(t, store, KindContext, map[string]any{
		"title": "context label", "value": "https://example.test/private", "notes": "shared notes",
		"customNotes": "shared extra", "shareableFields": map[string]any{"value": false, "customNotes": true},
	})
	if _, _, err := store.Relate(RelateInput{From: note.Ref(), To: task.Ref(), Kind: RelAbout}, owner); err != nil {
		t.Fatal(err)
	}
	thread, err := store.ThreadForDispatch(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if thread.Description != "private task details" || thread.Messages[0].Body != "private note body" {
		t.Fatalf("ordinary thread read lost data: %+v", thread)
	}
	prompt := BuildThreadDispatchPrompt(thread, "", true, []Record{*ctx})
	for _, want := range []string{"task title", "public note title", "context label", "shared notes", "shared extra", RefText(ctx.Ref())} {
		if !strings.Contains(prompt, want) {
			t.Errorf("missing %q from prompt: %s", want, prompt)
		}
	}
	for _, absent := range []string{"private task details", "private note body", "example.test/private"} {
		if strings.Contains(prompt, absent) {
			t.Errorf("%q leaked into prompt: %s", absent, prompt)
		}
	}
}

func TestShareableContextBundleOneHop(t *testing.T) {
	t.Parallel()
	store := openTest(t)
	mk := func(kind, id string, fields map[string]any) core.Ref {
		t.Helper()
		rec, _, err := store.Create(CreateInput{Kind: kind, ID: id, Fields: fields}, owner)
		if err != nil {
			t.Fatal(err)
		}
		return rec.Ref()
	}
	task := mk(KindTask, "task-a", map[string]any{"title": "Root", "shareableFields": map[string]any{"pinStatus": true}})
	first := mk(KindNote, "a-note", map[string]any{"title": "A", "body": "private", "shareableFields": map[string]any{"body": false}})
	second := mk(KindNote, "b-note", map[string]any{"title": "B"})
	deep := mk(KindNote, "c-note", map[string]any{"title": "Two hops"})
	for _, edge := range [][2]core.Ref{{task, second}, {first, task}, {second, deep}, {task, task}} {
		if _, _, err := store.Relate(RelateInput{From: edge[0], To: edge[1], Kind: RelAbout}, owner); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.Pin(task, owner); err != nil {
		t.Fatal(err)
	}
	bundle, err := store.ShareableContextBundle([]core.Ref{task, task}, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(bundle.Records) != 1 || bundle.Records[0]["pinStatus"] != PinPinned ||
		len(bundle.Related) != 2 || bundle.Related[0]["id"] != first.ID || bundle.Related[1]["id"] != second.ID ||
		strings.Contains(bundle.Markdown, "private") || strings.Contains(bundle.Markdown, "Two hops") {
		t.Fatalf("unexpected bundle: %+v", bundle)
	}
}
