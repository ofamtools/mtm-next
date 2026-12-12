package subsystems

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/aitools"
	"ofam.dev/mtm-next/subsystems/filesystem"
	"ofam.dev/mtm-next/subsystems/values"
)

// A file is read from disk, yet everything that can be put on a stored record
// can be put on it, and one undo takes back the write with the shadow it made.
func TestServedFileTakesEveryWrite(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("one"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "b.txt"), []byte("two"), 0o644); err != nil {
		t.Fatal(err)
	}
	files := filesystem.New(root)
	registerFilesForTest(t, files)
	p, _ := filesTestPrototype(t, aitools.New(aitools.Options{Home: root, BinDir: root}))
	ref := values.Ref{Kind: filesystem.Kind, ID: filepath.Join(files.Root(), "a.txt")}
	load := func() values.Record {
		t.Helper()
		rec, err := p.reader.Load(values.Ref{Kind: filesystem.Kind, ID: "a.txt"})
		if err != nil || rec.Ref() != ref {
			t.Fatalf("Load = %v %v, want %v", rec.Ref(), err, ref)
		}
		return rec
	}
	stored := func() bool {
		_, err := p.store.Get(data.Record{Kind: ref.Kind, ID: ref.ID}.Ref())
		return err == nil
	}
	query := func(spec values.QuerySpec) []string {
		t.Helper()
		spec.Kind = filesystem.Kind
		set, err := p.reader.Query(spec)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, rec := range set.Items() {
			out = append(out, rec.Title())
		}
		return out
	}

	if load(); stored() {
		t.Fatal("reading a file stored it")
	}
	if _, err := load().Patch(values.Map{"starStatus": "starred"}); err != nil {
		t.Fatal(err)
	}
	if got := query(values.QuerySpec{Where: values.Map{"starStatus": "starred"}}); !slices.Equal(got, []string{"a.txt"}) {
		t.Fatalf("starred files = %v", got)
	}
	if _, err := p.records.Undo(); err != nil || stored() {
		t.Fatalf("undo left the shadow: %v", err)
	}

	task, err := p.records.Create("task", values.Map{"title": "Holder"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := load().Relate("related", task.Ref()); err != nil {
		t.Fatal(err)
	}
	back, err := p.reader.Related(task.Ref(), filesystem.Kind)
	if err != nil || len(back) != 1 || back[0].Ref() != ref {
		t.Fatalf("task's files = %v %v", back, err)
	}
	if _, err := p.records.Undo(); err != nil || stored() {
		t.Fatalf("undo left the shadow: %v", err)
	}

	res, err := load().Patch(values.Map{"reviewNote": "check me", "mode": "pinned"})
	if err != nil || res.Record().Field("reviewNote").DisplayText() != "check me" {
		t.Fatalf("patch = %v %v", res.Record().Raw(), err)
	}
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("longer now"), 0o644); err != nil {
		t.Fatal(err)
	}
	rec := load()
	if rec.Field("size").DisplayText() != "10" || rec.Field("reviewNote").DisplayText() != "check me" || rec.Field("mode").DisplayText() != "pinned" {
		t.Fatalf("after a change on disk: %v", rec.Raw())
	}
	if got := query(values.QuerySpec{SortBy: "name", Desc: true}); !slices.Equal(got, []string{"b.txt", "a.txt"}) {
		t.Fatalf("sorted files = %v", got)
	}
}

// A run belongs to the process that started it, but what is put on it stays.
func TestServedRunKeepsItsOwnFieldsAndTheStoresEdges(t *testing.T) {
	tools := aitools.New(aitools.Options{Home: t.TempDir(), BinDir: t.TempDir()})
	p, _ := filesTestPrototype(t, tools)
	run, err := tools.Prepare(aitools.RunSpec{Prompt: "first"})
	if err != nil {
		t.Fatal(err)
	}
	rec, err := p.reader.Load(run.Ref())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rec.Patch(values.Map{"prompt": "second", "pinStatus": "pinned"}); err != nil {
		t.Fatal(err)
	}
	own, err := tools.Reader().Load(run.Ref())
	if err != nil || own.Field("prompt").DisplayText() != "second" {
		t.Fatalf("the run's own prompt = %v %v", own.Raw(), err)
	}
	if rec, _ = p.reader.Load(run.Ref()); rec.Field("pinStatus").DisplayText() != "pinned" || rec.Field("prompt").DisplayText() != "second" {
		t.Fatalf("run = %v", rec.Raw())
	}
}

// A file in the Files browser takes tags and attachments like any record, and
// one undo takes back the attachment, its edge, its tags and the file's shadow.
func TestServedFileTakesAttachmentsAndTags(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("one"), 0o644); err != nil {
		t.Fatal(err)
	}
	files := filesystem.New(root)
	registerFilesForTest(t, files)
	p, _ := filesTestPrototype(t, aitools.New(aitools.Options{Home: root, BinDir: root}))
	ref := values.Ref{Kind: filesystem.Kind, ID: filepath.Join(files.Root(), "a.txt")}
	run := func(verb string, args values.Args) {
		t.Helper()
		page, err := p.ui.Open(values.Route{View: "show", Ref: &ref})
		if err != nil {
			t.Fatal(err)
		}
		target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 100, Height: 30}}
		if _, _, _, err := p.Step(p.ui.Mount(page), values.CommandEvent{Command: values.Command{Verb: verb, Args: args}}, target); err != nil {
			t.Fatal(err)
		}
	}
	related := func(hop string) int {
		t.Helper()
		rows, err := p.reader.Related(ref, hop)
		if err != nil {
			t.Fatal(err)
		}
		return len(rows)
	}
	run("attachment.create", values.Args{"text": "a remark"})
	if _, err := p.store.Get(data.Record{Kind: ref.Kind, ID: ref.ID}.Ref()); err != nil || related("attached") != 1 {
		t.Fatalf("attached %d, shadow %v", related("attached"), err)
	}
	run("records.undo", nil)
	made, err := p.reader.Query(values.QuerySpec{Kind: "attachment"})
	if _, gone := p.store.Get(data.Record{Kind: ref.Kind, ID: ref.ID}.Ref()); gone == nil || related("attached") != 0 || err != nil || !made.Empty() {
		t.Fatalf("undo left %d edges, %d attachments, shadow %v, %v", related("attached"), made.Len(), gone == nil, err)
	}
	run("record.tag", values.Args{"tag": "#Draft"})
	set, err := p.reader.Query(values.QuerySpec{Kind: filesystem.Kind, Query: "#draft"})
	if err != nil || set.Len() != 1 || related("tag") != 1 {
		t.Fatalf("#draft finds %d files, %d tags: %v", set.Len(), related("tag"), err)
	}
	run("records.undo", nil)
	if related("tag") != 0 {
		t.Fatal("undo left the tag on the file")
	}
}
