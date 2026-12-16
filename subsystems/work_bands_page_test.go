package subsystems_test

import (
	"regexp"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

// rawRecordID matches a record id however it leaks: bare hex or kind:hex.
var rawRecordID = regexp.MustCompile(`\b(?:[a-z][a-z_.]*[:/])?[0-9a-f]{12,}\b`)

// bandsFixture is the Work fixture plus a running pipeline on Child, its
// steps, and a document in Child's drawer.
type bandsFixture struct {
	workFixture
	run, doc values.Record
}

func seedBands(t *testing.T, proto *subsystems.Prototype) bandsFixture {
	t.Helper()
	f := bandsFixture{workFixture: seedWork(t, proto)}
	recs := proto.Records()
	mustSet(t, f.child, "description", "Render the description under the title. Keep a blank line between features, and wrap the focused body in full.")
	f.run = mustCreate(t, recs, "pipeline.run", values.Map{
		"title": "Readable unfocused panes", "runStatus": "running", "summary": "Re-running after the QA walk failed.",
		"stageSlugs": []any{"plan", "build", "test", "review", "qa", "merge", "release"},
	})
	if _, err := f.run.Relate("task", f.child.Ref()); err != nil {
		t.Fatal(err)
	}
	for _, step := range []values.Map{
		{"title": "plan", "stageSlug": "plan", "stepStatus": "passed", "attempt": 1},
		{"title": "build", "stageSlug": "build", "stepStatus": "passed", "attempt": 1},
		{"title": "test", "stageSlug": "test", "stepStatus": "running", "attempt": 2},
	} {
		step["run"] = f.run.Ref()
		mustCreate(t, recs, "pipeline.step", step)
	}
	f.doc = mustCreate(t, recs, "document", values.Map{"title": "Banded outline design spec", "task": f.child.Ref()})
	return f
}

// bandsUI drives the work_bands page at one terminal size.
type bandsUI struct {
	proto  *subsystems.Prototype
	screen values.Screen
	target values.RenderTarget
}

func openBands(t *testing.T, proto *subsystems.Prototype, view string, scope *values.Ref, width, height int) *bandsUI {
	t.Helper()
	page, err := proto.UI().Open(values.Route{View: view, Ref: scope})
	if err != nil {
		t.Fatal(err)
	}
	ui := &bandsUI{proto: proto, screen: proto.UI().Mount(page), target: values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: width, Height: height}}}
	ui.frame(t)
	return ui
}

func (ui *bandsUI) frame(t *testing.T) string {
	t.Helper()
	next, frame, _, err := ui.proto.Step(ui.screen, values.LayoutEvent{}, ui.target)
	if err != nil {
		t.Fatal(err)
	}
	ui.screen = next
	text := frame.String()
	if leaked := rawRecordID.FindString(text); leaked != "" {
		t.Errorf("work bands shows the raw record id %q:\n%s", leaked, text)
	}
	return text
}

func (ui *bandsUI) region(t *testing.T, id string) values.Region {
	t.Helper()
	page := ui.screen.Top().Page()
	region, ok := page.RegionByID(page.Route().Key() + "/" + id)
	if !ok {
		t.Fatalf("work bands has no %s region", id)
	}
	return region
}

func (ui *bandsUI) selectTask(t *testing.T, task values.Ref) string {
	t.Helper()
	page := ui.screen.Top().Page()
	ui.screen = ui.screen.UpdateRegion(page.Route().Key()+"/tasks", func(r values.Region) values.Region {
		r = r.Move(values.Motion{Direction: values.DirTop, Unit: values.UnitEdge})
		for range r.Nav().VisibleItems().Len() {
			if rec, _ := r.Selected(); rec.Ref() == task {
				break
			}
			r = r.Move(values.Motion{Direction: values.DirDown, Unit: values.UnitItem})
		}
		return r
	})
	return ui.frame(t)
}

func (ui *bandsUI) command(t *testing.T, verb string, args values.Args) string {
	t.Helper()
	ui.screen = commandCollection(t, ui.proto, ui.screen, verb, args)
	return ui.frame(t)
}

func (ui *bandsUI) keys(t *testing.T, keys ...string) string {
	t.Helper()
	ui.screen = listKeys(t, ui.proto, ui.screen, keys...)
	return ui.frame(t)
}

// collapsed reports which of the page's regions are out of the layout.
func (ui *bandsUI) collapsed(t *testing.T) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	for _, id := range []string{"pipeline", "lanes", "tasks", "thread", "prompt"} {
		out[id] = ui.region(t, id).Collapsed()
	}
	return out
}

func requireCollapsed(t *testing.T, label string, got map[string]bool, want ...string) {
	t.Helper()
	for id, collapsed := range got {
		if collapsed != strings.Contains(" "+strings.Join(want, " ")+" ", " "+id+" ") {
			t.Fatalf("%s: collapsed regions %v, want only %v", label, got, want)
		}
	}
}

// The page at the design's two sizes, chat closed and open: the bands, the
// rich rows, the stage strip, and z i opening a chat addressed to the task.
func TestWorkBandsPageFrames(t *testing.T) {
	_, proto := openPrototypeStore(t)
	f := seedBands(t, proto)
	scope := f.north.Ref()
	for _, size := range []struct {
		w, h    int
		compact bool
	}{{120, 34, false}, {60, 24, true}} {
		ui := openBands(t, proto, "work_bands", &scope, size.w, size.h)
		closed := ui.selectTask(t, f.child.Ref())
		requireCollapsed(t, "chat closed", ui.collapsed(t), "thread", "prompt")
		present := []string{"Readable unfocused panes", "running", "Child lane", "planned", "Render the description", "Grand"}
		absent := []string{"To a new agent", "Conversation"}
		if size.compact {
			absent = append(absent, "▶▶ ○○")
		} else {
			present = append(present, "✓✓ ✓✓ ▶▶ ○○ ○○ ○○ ○○", "Re-running after the QA walk failed.")
		}
		requireBandsFrame(t, closed, present, absent)
		if _, compact, _ := ui.region(t, "pipeline").FitGeometry(size.h); (compact != nil) != size.compact {
			t.Fatalf("%dx%d: pipeline compact = %t", size.w, size.h, compact != nil)
		}

		open := ui.keys(t, "z", "i")
		requireCollapsed(t, "chat open", ui.collapsed(t))
		requireBandsFrame(t, open, []string{"To a new agent on Child", "Readable unfocused panes"}, nil)
		if focused, _ := ui.screen.Top().Page().FocusedRegion(); !strings.HasSuffix(focused.ID(), "/prompt") {
			t.Fatalf("z i focused %s, want the prompt", focused.ID())
		}
		ui.command(t, "work.chat.toggle", nil)
		requireCollapsed(t, "chat closed again", ui.collapsed(t), "thread", "prompt")
		if focused, _ := ui.screen.Top().Page().FocusedRegion(); !strings.HasSuffix(focused.ID(), "/tasks") {
			t.Fatalf("closing the chat left focus on %s", focused.ID())
		}
	}
}

// work.bands.mode: auto and exclusive follow the rows; always keeps both
// bands open with none.
func TestWorkBandsModeSetting(t *testing.T) {
	_, proto := openPrototypeStore(t)
	f := seedBands(t, proto)
	scope := f.north.Ref()
	for _, tc := range []struct {
		mode             string
		task             values.Ref
		collapsed        []string
		emptyBandVisible bool
	}{
		{"auto", f.child.Ref(), []string{"thread", "prompt"}, false},
		{"auto", f.sibling.Ref(), []string{"pipeline", "thread", "prompt"}, false},
		{"exclusive", f.child.Ref(), []string{"lanes", "thread", "prompt"}, false},
		{"exclusive", f.sibling.Ref(), []string{"pipeline", "thread", "prompt"}, false},
		{"always", f.sibling.Ref(), []string{"thread", "prompt"}, true},
	} {
		setWorkSetting(t, proto, "work.bands.mode", tc.mode)
		ui := openBands(t, proto, "work_bands", &scope, 120, 34)
		ui.selectTask(t, tc.task)
		requireCollapsed(t, tc.mode, ui.collapsed(t), tc.collapsed...)
	}
}

func TestWorkBandsViewSetting(t *testing.T) {
	_, proto := openPrototypeStore(t)
	f := seedBands(t, proto)
	scope := f.north.Ref()
	for _, view := range []string{"rich", "tree", "table", "cards"} {
		setWorkSetting(t, proto, "work.bands.view", view)
		ui := openBands(t, proto, "work_bands", &scope, 120, 34)
		if got := ui.region(t, "tasks").ViewKey(); got != view {
			t.Fatalf("work.bands.view=%s opened %s", view, got)
		}
	}
}

// work.bands.bodyLines caps an unfocused row's body; 0 hides it.
func TestWorkBandsBodyLinesSetting(t *testing.T) {
	_, proto := openPrototypeStore(t)
	f := seedBands(t, proto)
	scope := f.north.Ref()
	for _, tc := range []struct {
		lines           int
		present, absent []string
	}{
		{3, []string{"Render the description", "body in full."}, nil},
		{1, []string{"Render the description under the title. Keep a…"}, []string{"body in full."}},
		{0, nil, []string{"Render the description"}},
	} {
		setWorkSetting(t, proto, "work.bands.bodyLines", tc.lines)
		ui := openBands(t, proto, "work_bands", &scope, 120, 34)
		requireBandsFrame(t, ui.selectTask(t, f.root.Ref()), tc.present, tc.absent)
	}
}

// work.page routes Work to the banded page; work leaves today's Work as it
// is, and work_bands still opens by its own name either way.
func TestWorkBandsPageSetting(t *testing.T) {
	_, proto := openPrototypeStore(t)
	f := seedBands(t, proto)
	scope := f.north.Ref()
	for _, tc := range []struct{ setting, want string }{{"work", "work"}, {"work_bands", "work_bands"}} {
		setWorkSetting(t, proto, "work.page", tc.setting)
		screen := openWork(t, proto, &scope)
		next := commandCollection(t, proto, screen, "route.open", values.Args{"view": "work", "ref": scope})
		if got := next.Top().Page().Route().View; got != tc.want {
			t.Fatalf("work.page=%s opened %s", tc.setting, got)
		}
		direct := commandCollection(t, proto, screen, "route.open", values.Args{"view": "work_bands", "ref": scope})
		if got := direct.Top().Page().Route().View; got != "work_bands" {
			t.Fatalf("work_bands by name opened %s with work.page=%s", got, tc.setting)
		}
	}
	setWorkSetting(t, proto, "work.page", "work")
	screen := openWork(t, proto, &scope)
	if got := screen.Top().Page().Route().View; got != "work" {
		t.Fatalf("Work opened %s", got)
	}
	// z i on today's Work changes nothing it shows.
	before := workStack(t, proto, screen)
	after := workStack(t, proto, listKeys(t, proto, screen, "z", "i"))
	if before.kind != after.kind || len(before.panels) != len(after.panels) {
		t.Fatalf("z i changed Work: %+v -> %+v", before, after)
	}
}

// tasks.drawer.artifacts adds a task's documents to every drawer that
// shares the task outline: the rich rows and the inline chat thread.
func TestWorkBandsDrawerArtifactsSetting(t *testing.T) {
	_, proto := openPrototypeStore(t)
	f := seedBands(t, proto)
	scope := f.north.Ref()
	for _, on := range []bool{true, false} {
		setWorkSetting(t, proto, "tasks.drawer.artifacts", on)
		ui := openBands(t, proto, "work_bands", &scope, 120, 34)
		ui.selectTask(t, f.child.Ref())
		rich := ui.command(t, "outline.toggleDrawer", nil)
		ui.command(t, "outline.toggleDrawer", nil)
		chat := ui.command(t, "work.chat.toggle", nil)
		for _, frame := range []string{rich, chat} {
			if got := strings.Contains(frame, "[DOC]") && strings.Contains(frame, "Banded outline design spec"); got != on {
				t.Fatalf("tasks.drawer.artifacts=%t drawer shows the document: %t\n%s", on, got, frame)
			}
			if !strings.Contains(frame, "[LANE]") {
				t.Fatalf("drawer lost its lanes:\n%s", frame)
			}
		}
	}
}

func requireBandsFrame(t *testing.T, frame string, present, absent []string) {
	t.Helper()
	for _, want := range present {
		if !strings.Contains(frame, want) {
			t.Errorf("frame omits %q", want)
		}
	}
	for _, bad := range absent {
		if strings.Contains(frame, bad) {
			t.Errorf("frame shows %q", bad)
		}
	}
	if t.Failed() {
		t.Fatalf("frame:\n%s", frame)
	}
}
