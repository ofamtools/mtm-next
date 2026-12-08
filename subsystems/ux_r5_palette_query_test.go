package subsystems_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/aitools"
	"ofam.dev/mtm-next/subsystems/filesystem"
	"ofam.dev/mtm-next/subsystems/rendering"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestR5PaletteInstantSearchHumanLabelsAndSingleKeyExit(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	task, err := proto.Records().Create("task", values.Map{"title": "Instant search task"})
	if err != nil {
		t.Fatal(err)
	}
	page, err := proto.UI().Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	if err != nil {
		t.Fatal(err)
	}
	origin := proto.UI().Mount(page)

	// Opening ':' puts high-cardinality Command Palette directly in picker-search mode.
	palette := prototypeKey(t, proto, origin, ":", "")
	region := paletteRegion(t, palette)
	if region.LocalMode() != "picker-search" {
		t.Fatalf("palette mode = %q, want picker-search", region.LocalMode())
	}

	// Labels are human-first (not raw dot-IDs), while canonical verb IDs remain in verb/description.
	first, ok := region.Selected()
	if !ok {
		t.Fatal("palette has no selected row")
	}
	if strings.Contains(first.Title(), ".") {
		t.Fatalf("palette row 0 title = %q, want human label without dot-ID", first.Title())
	}
	if first.Field("verb").DisplayText() != "route.open" {
		t.Fatalf("palette row 0 verb = %q, want route.open", first.Field("verb").DisplayText())
	}
	if desc := first.Field("description").DisplayText(); !strings.Contains(desc, "route.open") || !strings.HasPrefix(desc, "Task · ") {
		t.Fatalf("palette row 0 description = %q, want Task · route.open ...", desc)
	}

	// Single Esc closes immediately in 1 keypress.
	if closed := prototypeKey(t, proto, palette, "esc", ""); closed.Top().Z() != 0 {
		t.Fatalf("single Esc did not close palette: Z=%d", closed.Top().Z())
	}

	// Typing "set" filters live without pressing '/'.
	typed := listKeys(t, proto, palette, "s", "e", "t")
	typedRegion := paletteRegion(t, typed)
	if typedRegion.Nav().Filter().Query != "set" {
		t.Fatalf("filter query = %q, want set", typedRegion.Nav().Filter().Query)
	}
	if typedRegion.Nav().VisibleItems().Len() == 0 || typedRegion.Nav().VisibleItems().Len() >= region.Nav().Items().Len() {
		t.Fatalf("typing 'set' left %d of %d rows", typedRegion.Nav().VisibleItems().Len(), region.Nav().Items().Len())
	}

	// down and ctrl+n navigate filtered rows; up and ctrl+p move back.
	if typedRegion.Nav().VisibleItems().Len() >= 2 {
		before := typedRegion.Nav().Window().Cursor
		if before+1 < typedRegion.Nav().VisibleItems().Len() {
			moved := listKeys(t, proto, typed, "down")
			if got := paletteRegion(t, moved).Nav().Window().Cursor; got != before+1 {
				t.Fatalf("down cursor = %d, want %d", got, before+1)
			}
			moved = listKeys(t, proto, moved, "up")
			if got := paletteRegion(t, moved).Nav().Window().Cursor; got != before {
				t.Fatalf("up cursor = %d, want %d", got, before)
			}
			moved = listKeys(t, proto, moved, "ctrl+n")
			if got := paletteRegion(t, moved).Nav().Window().Cursor; got != before+1 {
				t.Fatalf("ctrl+n cursor = %d, want %d", got, before+1)
			}
			moved = listKeys(t, proto, moved, "ctrl+p")
			if got := paletteRegion(t, moved).Nav().Window().Cursor; got != before {
				t.Fatalf("ctrl+p cursor = %d, want %d", got, before)
			}
		} else {
			moved := listKeys(t, proto, typed, "up")
			if got := paletteRegion(t, moved).Nav().Window().Cursor; got != before-1 {
				t.Fatalf("up cursor = %d, want %d", got, before-1)
			}
			moved = listKeys(t, proto, moved, "down")
			if got := paletteRegion(t, moved).Nav().Window().Cursor; got != before {
				t.Fatalf("down cursor = %d, want %d", got, before)
			}
		}
	}

	// Exact verb typing finds record.set and Tab opens Command Arguments immediately.
	exactSet := prototypeKey(t, proto, listKeys(t, proto, typed, "ctrl+u"), "paste", "record.set")
	if sel, ok := paletteRegion(t, exactSet).Selected(); !ok || sel.Field("verb").DisplayText() != "record.set" {
		t.Fatalf("selected after typing record.set = %+v", sel)
	}
	argsOverlay := listKeys(t, proto, exactSet, "tab")
	if argsOverlay.Top().Z() != 2 || argsOverlay.ActiveRoute().View != "arguments" {
		t.Fatalf("Tab did not open Command Arguments: Z=%d view=%s", argsOverlay.Top().Z(), argsOverlay.ActiveRoute().View)
	}

	// Single Enter executes a 0-arg command immediately (1 keypress).
	exactStar := prototypeKey(t, proto, palette, "paste", "record.star")
	ran := listKeys(t, proto, exactStar, "enter")
	if ran.Top().Z() != 0 {
		t.Fatalf("single Enter did not execute and close palette: Z=%d", ran.Top().Z())
	}
	reloaded, err := proto.Records().Load(task.Ref())
	if err != nil || reloaded.Field("starStatus").DisplayText() != "starred" {
		t.Fatalf("single Enter did not star task: status=%q err=%v", reloaded.Field("starStatus").DisplayText(), err)
	}

	// Pressing '/' from picker-search still opens the full Filter (substring/fuzzy/regex) query bar.
	slash := listKeys(t, proto, palette, "/")
	in, ok := paletteRegion(t, slash).Input()
	if !ok || !in.IsCollectionQuery() {
		t.Fatal("pressing '/' in picker-search did not open collection query bar")
	}

	// Small 2-item confirm_quit picker stays in direct browse mode (j/k navigate, 1-key Esc closes).
	confirm := listKeys(t, proto, origin, "ctrl+q")
	cRegion := collectionRegion(t, confirm)
	if cRegion.LocalMode() != "browse" {
		t.Fatalf("confirm_quit mode = %q, want browse", cRegion.LocalMode())
	}
	confirm = listKeys(t, proto, confirm, "j")
	if got := collectionRegion(t, confirm).Nav().Window().Cursor; got != 1 {
		t.Fatalf("confirm_quit j cursor = %d, want 1", got)
	}
	if closed := listKeys(t, proto, confirm, "esc"); closed.Top().Z() != 0 {
		t.Fatalf("confirm_quit Esc did not close: Z=%d", closed.Top().Z())
	}
}

func TestR5QueryHeadersHumanizedNoMidTokenClipAndDownTriangleMarker(t *testing.T) {
	t.Parallel()
	proto, _ := openConfiguredPrototype(t, t.TempDir())
	if _, err := proto.Records().Create("task", values.Map{"title": "Alpha", "workStatus": "active"}); err != nil {
		t.Fatal(err)
	}
	if _, err := proto.Records().Create("task", values.Map{"title": "Beta", "workStatus": "todo"}); err != nil {
		t.Fatal(err)
	}
	page, err := proto.UI().Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	if err != nil {
		t.Fatal(err)
	}
	screen := proto.UI().Mount(page)

	// Move to second column (workStatus) and sort + filter it so active summaries contain camelCase fields.
	screen = listKeys(t, proto, screen, "right", "S", "B")
	region := collectionRegion(t, screen)
	table := tableNode(t, proto, screen, region.ID())
	cols, _ := table.props["columns"].([]string)
	if !slices.ContainsFunc(cols, func(col string) bool { return strings.HasPrefix(col, "▾ ") }) {
		t.Fatalf("focused table column header missing ▾ marker: %v", cols)
	}
	for _, col := range cols {
		if strings.HasPrefix(col, "▸ ") {
			t.Fatalf("table column header still uses row focus marker ▸: %q", col)
		}
	}

	// Render column query header at both 80x23 and 120x38: humanized labels, ▾ marker, zero raw camelCase or mid-token clips.
	for _, size := range []values.Size{{Width: 80, Height: 23}, {Width: 120, Height: 38}} {
		frame, err := proto.Rendering().Paint(proto.UI().Project(screen), values.RenderTarget{Surface: values.SurfaceTerminal, Size: size})
		if err != nil {
			t.Fatal(err)
		}
		plain := rendering.StripEscapes(frame.String())
		if strings.Contains(plain, "workStatus") || strings.Contains(plain, "updatedAt") {
			t.Fatalf("%dx%d column query header leaked raw camelCase:\n%s", size.Width, size.Height, plain)
		}
		if !strings.Contains(plain, "▾ ") {
			t.Fatalf("%dx%d column query header missing ▾ marker:\n%s", size.Width, size.Height, plain)
		}
		for _, clipped := range []string{"· B\n", "· X\n", "· B ┃", "· X ┃", "· V ┃"} {
			if strings.Contains(plain, clipped) {
				t.Fatalf("%dx%d column query header clipped mid-token %q:\n%s", size.Width, size.Height, clipped, plain)
			}
		}
	}

	// Switch to inline header mode and confirm humanization of workStatus too.
	setting := mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "table.queryHeader"})
	mustSet(t, setting, "value", "inline")
	if err := proto.Config().Reload(); err != nil {
		t.Fatal(err)
	}
	frame, err := proto.Rendering().Paint(proto.UI().Project(screen), values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: 140, Height: 25}})
	if err != nil {
		t.Fatal(err)
	}
	inlinePlain := rendering.StripEscapes(frame.String())
	if strings.Contains(inlinePlain, "workStatus") {
		t.Fatalf("inline query header leaked raw workStatus:\n%s", inlinePlain)
	}
	if !strings.Contains(inlinePlain, "Work status") {
		t.Fatalf("inline query header missing humanized Work status:\n%s", inlinePlain)
	}
}

func TestR5FilesAutoPreviewsOnSelectionAndPreservesOpenedViewer(t *testing.T) {
	root := t.TempDir()
	files := filesystem.New(root)
	root = files.Root()
	alpha := filepath.Join(root, "alpha.md")
	beta := filepath.Join(root, "beta.txt")
	gamma := filepath.Join(root, "gamma.md")
	if err := os.WriteFile(alpha, []byte("# Alpha heading\n\nBody text.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(beta, []byte("Beta plain text.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(gamma, []byte("# Gamma heading\n\nSecond markdown file.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	previous, hadPrevious := filesystem.Get(filesystem.DefaultKey)
	filesystem.Register(filesystem.DefaultKey, files)
	t.Cleanup(func() {
		if hadPrevious {
			filesystem.Register(filesystem.DefaultKey, previous)
		} else {
			filesystem.Remove(filesystem.DefaultKey)
		}
	})

	_, proto := openPrototypeStore(t)
	_ = aitools.New(aitools.Options{Home: root, BinDir: root})
	base, err := proto.UI().Open(values.Route{View: "files"})
	if err != nil {
		t.Fatal(err)
	}
	screen := proto.UI().Mount(base)

	// Opening Files auto-previews the first selected entry in the right pane.
	viewer := screen.Top().Page().Regions()[1]
	preview, ok := viewer.InnerTabs().ActivePage()
	if !ok || preview.Route().Ref == nil || !strings.HasSuffix(preview.Route().Ref.ID, "alpha.md") {
		t.Fatalf("initial Files preview = ok:%t route:%+v, want alpha.md", ok, preview.Route())
	}

	// Navigating with j updates the right-pane preview automatically to beta.txt.
	screen = prototypeKey(t, proto, screen, "j", "")
	viewer = screen.Top().Page().Regions()[1]
	preview, ok = viewer.InnerTabs().ActivePage()
	if !ok || preview.Route().Ref == nil || !strings.HasSuffix(preview.Route().Ref.ID, "beta.txt") {
		t.Fatalf("after j Files preview = ok:%t route:%+v, want beta.txt", ok, preview.Route())
	}

	// Navigating back with k previews alpha.md again.
	screen = prototypeKey(t, proto, screen, "k", "")
	viewer = screen.Top().Page().Regions()[1]
	preview, ok = viewer.InnerTabs().ActivePage()
	if !ok || preview.Route().Ref == nil || !strings.HasSuffix(preview.Route().Ref.ID, "alpha.md") {
		t.Fatalf("after k Files preview = ok:%t route:%+v, want alpha.md", ok, preview.Route())
	}

	// Pressing o opens the markdown viewer in Tab 1 (replacing transient preview, never overwritten).
	screen = prototypeKey(t, proto, screen, "o", "")
	viewer = screen.Top().Page().Regions()[1]
	opened, ok := viewer.InnerTabs().ActivePage()
	if !ok || viewer.InnerTabs().Len() != 1 || opened.Route().View != "markdown" {
		t.Fatalf("after o viewer tabs = len:%d active:%+v, want 1 markdown tab", viewer.InnerTabs().Len(), opened.Route())
	}

	// Tab back to entries and press j: right pane must NOT stay frozen on alpha.md;
	// it previews beta.txt in a transient slot while preserving the explicit alpha.md tab.
	screen = prototypeKey(t, proto, screen, "tab", "")
	screen = prototypeKey(t, proto, screen, "j", "")
	viewer = screen.Top().Page().Regions()[1]
	preview, ok = viewer.InnerTabs().ActivePage()
	if !ok || viewer.InnerTabs().Len() != 2 || preview.Route().Ref == nil || !strings.HasSuffix(preview.Route().Ref.ID, "beta.txt") {
		t.Fatalf("after tab+j viewer = len:%d active:%+v, want 2 tabs with beta.txt preview active", viewer.InnerTabs().Len(), preview.Route())
	}

	// Moving j again to gamma.md replaces the single transient preview slot (no tab explosion).
	screen = prototypeKey(t, proto, screen, "j", "")
	viewer = screen.Top().Page().Regions()[1]
	preview, ok = viewer.InnerTabs().ActivePage()
	if !ok || viewer.InnerTabs().Len() != 2 || preview.Route().Ref == nil || !strings.HasSuffix(preview.Route().Ref.ID, "gamma.md") {
		t.Fatalf("after second j viewer = len:%d active:%+v, want 2 tabs with gamma.md preview active", viewer.InnerTabs().Len(), preview.Route())
	}

	// Pressing Enter on gamma.md promotes it to a 2nd explicit markdown tab alongside alpha.md.
	screen = prototypeKey(t, proto, screen, "enter", "")
	viewer = screen.Top().Page().Regions()[1]
	opened, ok = viewer.InnerTabs().ActivePage()
	if !ok || viewer.InnerTabs().Len() != 2 || opened.Route().View != "markdown" || opened.Route().Ref == nil || !strings.HasSuffix(opened.Route().Ref.ID, "gamma.md") {
		t.Fatalf("after Enter on gamma.md viewer = len:%d active:%+v, want 2 explicit markdown tabs with gamma.md active", viewer.InnerTabs().Len(), opened.Route())
	}

	// Pressing '(' switches to alpha.md without snapping back to gamma.md.
	screen = prototypeKey(t, proto, screen, "(", "")
	viewer = screen.Top().Page().Regions()[1]
	switched, ok := viewer.InnerTabs().ActivePage()
	if !ok || viewer.InnerTabs().Active() != 0 || switched.Route().Ref == nil || !strings.HasSuffix(switched.Route().Ref.ID, "alpha.md") {
		t.Fatalf("after ( viewer = activeIdx:%d route:%+v, want Tab 0 alpha.md", viewer.InnerTabs().Active(), switched.Route())
	}

	// Tabbing back to entries and pressing k to beta.txt previews beta.txt in slot 2 while keeping both explicit tabs.
	screen = prototypeKey(t, proto, screen, "tab", "")
	screen = prototypeKey(t, proto, screen, "k", "")
	viewer = screen.Top().Page().Regions()[1]
	preview, ok = viewer.InnerTabs().ActivePage()
	if !ok || viewer.InnerTabs().Len() != 3 || preview.Route().Ref == nil || !strings.HasSuffix(preview.Route().Ref.ID, "beta.txt") {
		t.Fatalf("after tab+k viewer = len:%d active:%+v, want 3 tabs with beta.txt preview active", viewer.InnerTabs().Len(), preview.Route())
	}

	// Pressing k again to alpha.md activates existing explicit Tab 0 and drops the transient preview tab.
	screen = prototypeKey(t, proto, screen, "k", "")
	viewer = screen.Top().Page().Regions()[1]
	back, ok := viewer.InnerTabs().ActivePage()
	if !ok || viewer.InnerTabs().Len() != 2 || viewer.InnerTabs().Active() != 0 || back.Route().View != "markdown" {
		t.Fatalf("after returning to alpha.md viewer = len:%d activeIdx:%d route:%+v, want 2 explicit tabs with markdown Tab 0 active", viewer.InnerTabs().Len(), viewer.InnerTabs().Active(), back.Route())
	}
}
