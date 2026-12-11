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

func TestUIPickOnPickAndOnPickArgs(t *testing.T) {
	t.Parallel()
	store, err := data.OpenTestDB(filepath.Join(t.TempDir(), "mtm.db"))
	if err != nil {
		t.Fatalf("data.OpenTestDB: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	proto := NewPrototype(store, nil)

	t1, err := proto.Records().Create("task", values.Map{"title": "Alpha task", "workStatus": "open"})
	if err != nil {
		t.Fatalf("create task 1: %v", err)
	}
	t2, err := proto.Records().Create("task", values.Map{"title": "Beta task", "workStatus": "open"})
	if err != nil {
		t.Fatalf("create task 2: %v", err)
	}
	tasks := []values.Record{t1, t2}

	if _, err := proto.Catalog().ForNoun("test").RegisterVerb(values.VerbSpec{
		ID:          "test.renameFromPick",
		Description: "Composed verb invoked by ui.pick",
		ComposedOf: []values.StepSpec{
			{Verb: "record.set", Args: values.Args{"field": "title"}},
		},
	}); err != nil {
		t.Fatalf("RegisterVerb: %v", err)
	}

	base, err := proto.UI().Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	if err != nil {
		t.Fatalf("ui.Open: %v", err)
	}
	screen := proto.UI().Mount(base)
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 100, Height: 30}}

	// 1. ui.pick with onPickArgs ($picked, $picked.ref, $picked.<field>) invoking a composedOf verb.
	pickedTitle := t2.Field("title").DisplayText()
	s1, _, _, err := proto.Step(screen, values.CommandEvent{Command: values.Command{
		Verb: "ui.pick",
		Args: values.Args{
			"items":      tasks,
			"title":      "Pick task",
			"onPick":     "test.renameFromPick",
			"onPickArgs": values.Map{"record": "$picked", "value": "Chosen $picked.title ($picked.ref)"},
		},
	}}, target)
	if err != nil {
		t.Fatalf("ui.pick push: %v", err)
	}
	if s1.Top().Z() != 1 || s1.Top().Page().Route().View != "modal.picker" {
		t.Fatalf("expected Z=1 modal.picker, got Z=%d id=%s", s1.Top().Z(), s1.Top().Page().ID())
	}

	s2, _, _, err := proto.Step(s1, values.KeyEvent{Key: "j"}, target)
	if err != nil {
		t.Fatalf("picker down: %v", err)
	}
	s3, _, _, err := proto.Step(s2, values.KeyEvent{Key: "enter"}, target)
	if err != nil {
		t.Fatalf("picker accept: %v", err)
	}
	if s3.Top().Z() != 0 {
		t.Fatalf("expected picker popped to Z=0, got Z=%d", s3.Top().Z())
	}
	reloaded, err := proto.Records().Load(t2.Ref())
	if err != nil {
		t.Fatalf("Load task: %v", err)
	}
	wantTitle := "Chosen " + pickedTitle + " (" + t2.Ref().String() + ")"
	if got := reloaded.Field("title").DisplayText(); got != wantTitle {
		t.Fatalf("updated title = %q, want %q", got, wantTitle)
	}

	// 2. ui.pick with omitted onPickArgs defaults to {"ref": picked.Ref()} (e.g., onPick: "route.open").
	s4, _, _, err := proto.Step(screen, values.CommandEvent{Command: values.Command{
		Verb: "ui.pick",
		Args: values.Args{"items": tasks, "title": "Open task", "onPick": "route.open"},
	}}, target)
	if err != nil {
		t.Fatalf("ui.pick default args: %v", err)
	}
	s5, _, _, err := proto.Step(s4, values.KeyEvent{Key: "enter"}, target)
	if err != nil {
		t.Fatalf("picker enter default args: %v", err)
	}
	if s5.Top().Z() != 0 || s5.Top().Page().Route().View != "show" || s5.Top().Page().Route().Ref == nil || *s5.Top().Page().Route().Ref != t1.Ref() {
		t.Fatalf("expected route.open on %s, got route=%+v Z=%d", t1.Ref(), s5.Top().Page().Route(), s5.Top().Z())
	}
}

func TestFilesBookmarkDirAndPickBookmarkDir(t *testing.T) {
	dirA := t.TempDir()
	dirB := t.TempDir()
	for _, spec := range []struct {
		dir  string
		file string
	}{
		{dirA, "alpha.txt"},
		{dirA, "zeta.txt"},
		{dirB, "beta.txt"},
	} {
		if err := os.WriteFile(filepath.Join(spec.dir, spec.file), []byte("hi\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	subA := filepath.Join(dirA, "subA")
	if err := os.Mkdir(subA, 0o755); err != nil {
		t.Fatal(err)
	}

	fsys := filesystem.New(dirA)
	realA := fsys.Root()
	realB := filesTestRealPath(t, dirB)
	registerFilesForTest(t, fsys)

	p, screen := filesTestPrototype(t, aitools.New(aitools.Options{Home: realA, BinDir: realA}))
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 140, Height: 35}}

	stepKey := func(s values.Screen, key string) values.Screen {
		t.Helper()
		next, _, _, err := p.Step(s, values.KeyEvent{Key: key}, target)
		if err != nil {
			t.Fatalf("key %q: %v", key, err)
		}
		return next
	}
	visibleTitles := func(s values.Screen) []string {
		var out []string
		for _, rec := range s.Top().Page().Regions()[0].Nav().VisibleItems().Items() {
			out = append(out, rec.Title())
		}
		return out
	}

	// Open Files at dirA (contains subA dir + files, so cursor sits on a file record).
	screen = filesTestCommand(t, p, screen, "route.open", values.Args{"view": "files"})
	if got := visibleTitles(screen); !slices.Equal(got, []string{"subA", "alpha.txt", "zeta.txt"}) {
		t.Fatalf("initial dirA entries = %v", got)
	}

	// Pressing b before any bookmark exists emits the helpful empty toast.
	screen = stepKey(screen, "b")
	if screen.Top().Z() != 0 || len(screen.Notifications()) == 0 || screen.Notifications()[0].Message != "No bookmarked directories yet (press B to bookmark current dir)" {
		t.Fatalf("empty bookmarks = Z:%d toasts:%+v", screen.Top().Z(), screen.Notifications())
	}
	screen = screen.ClearToasts()

	// Pressing B bookmarks current directory (realA, NOT subA).
	screen = stepKey(screen, "B")
	if len(screen.Notifications()) == 0 || screen.Notifications()[0].Message != "Bookmarked "+realA {
		t.Fatalf("bookmark toast = %+v", screen.Notifications())
	}
	screen = screen.ClearToasts()

	// Verify stored list:file-bookmarks and directory record + member relation.
	listRec, err := p.Records().Load(values.Ref{Kind: "list", ID: "file-bookmarks"})
	if err != nil {
		t.Fatalf("Load list:file-bookmarks: %v", err)
	}
	dirs := listRec.Related("directory")
	if dirs.Len() != 1 {
		t.Fatalf("expected 1 bookmarked directory, got %d", dirs.Len())
	}
	if first, _ := dirs.First(); first.Ref() != (values.Ref{Kind: "directory", ID: realA}) || first.Field("path").DisplayText() != realA {
		t.Fatalf("bookmarked record = %+v", first.Raw())
	}

	// Switch root to dirB directly via files.setRoot, verify Files page refreshes and toast fires.
	screen, _, _, err = p.Step(screen, values.CommandEvent{Command: values.Command{
		Verb: "files.setRoot",
		Args: values.Args{"path": realB},
	}}, target)
	if err != nil {
		t.Fatalf("files.setRoot: %v", err)
	}
	if fsys.Root() != realB || fsys.CurrentDir() != realB {
		t.Fatalf("root/dir after setRoot = %q / %q, want %q", fsys.Root(), fsys.CurrentDir(), realB)
	}
	if got := visibleTitles(screen); !slices.Equal(got, []string{"beta.txt"}) {
		t.Fatalf("dirB entries after setRoot = %v", got)
	}
	if len(screen.Notifications()) == 0 || screen.Notifications()[0].Message != "Files root: "+realB {
		t.Fatalf("setRoot toast = %+v", screen.Notifications())
	}
	screen = screen.ClearToasts()

	// Bookmark dirB too, then press b -> picker opens -> pick dirA -> switches back to dirA!
	screen = stepKey(screen, "B")
	screen = screen.ClearToasts()
	screen = stepKey(screen, "b")
	if screen.Top().Z() != 1 || screen.Top().Page().Route().View != "modal.picker" {
		t.Fatalf("expected modal.picker at Z=1, got Z=%d id=%s", screen.Top().Z(), screen.Top().Page().ID())
	}
	if got := screen.Top().Page().Title(); got != "Bookmarked Directories" {
		t.Fatalf("picker title = %q, want %q", got, "Bookmarked Directories")
	}

	pickerItems := screen.Top().Page().Regions()[0].Nav().VisibleItems().Items()
	if len(pickerItems) != 2 {
		t.Fatalf("expected 2 bookmarked directories, got %d", len(pickerItems))
	}
	for i, item := range pickerItems {
		if item.Field("path").DisplayText() == realA {
			for range i {
				screen = stepKey(screen, "j")
			}
			break
		}
	}
	screen = stepKey(screen, "enter")
	if screen.Top().Z() != 0 {
		t.Fatalf("expected picker closed, got Z=%d", screen.Top().Z())
	}
	if fsys.Root() != realA || fsys.CurrentDir() != realA {
		t.Fatalf("root/dir after picking bookmark = %q / %q, want %q", fsys.Root(), fsys.CurrentDir(), realA)
	}
	if got := visibleTitles(screen); !slices.Equal(got, []string{"subA", "alpha.txt", "zeta.txt"}) {
		t.Fatalf("dirA entries after picking bookmark = %v", got)
	}
	if len(screen.Notifications()) == 0 || screen.Notifications()[0].Message != "Files root: "+realA {
		t.Fatalf("picked setRoot toast = %+v", screen.Notifications())
	}

	// Invalid path (non-existent or file) fails cleanly without changing root.
	badFile := filepath.Join(realA, "alpha.txt")
	for _, bad := range []string{filepath.Join(realA, "does-not-exist"), badFile} {
		errScreen, _, _, err := p.Step(screen.ClearToasts(), values.CommandEvent{Command: values.Command{
			Verb: "files.setRoot",
			Args: values.Args{"path": bad},
		}}, target)
		if err != nil {
			t.Fatalf("Step error: %v", err)
		}
		if fsys.Root() != realA || len(errScreen.Notifications()) == 0 || errScreen.Notifications()[0].Tone != "error" {
			t.Fatalf("expected error toast and unchanged root for %q, got root=%q toasts=%+v", bad, fsys.Root(), errScreen.Notifications())
		}
	}
}
