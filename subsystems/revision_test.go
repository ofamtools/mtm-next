package subsystems

import (
	"errors"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"weak"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/values"
)

// busyReader writes to the store during every read, as another process may.
type busyReader struct {
	values.GraphReader
	write func()
}

func (r busyReader) Load(ref values.Ref) (values.Record, error) {
	r.write()
	return r.GraphReader.Load(ref)
}

func TestRevisionReadsFailRatherThanMix(t *testing.T) {
	t.Parallel()
	store, err := data.OpenTestDB(filepath.Join(t.TempDir(), "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	p := NewPrototype(store, nil)
	rec, err := p.records.Create("task", values.Map{"title": "Steady"})
	if err != nil {
		t.Fatal(err)
	}
	rev, err := store.LatestChangeSetNumber()
	if err != nil {
		t.Fatal(err)
	}
	busy := busyReader{p.records.Reader(), func() {
		if _, err := p.records.Create("note", values.Map{"title": "Meanwhile"}); err != nil {
			t.Fatal(err)
		}
	}}
	if got, err := newRevisionReader(store, busy, rev).Load(rec.Ref()); !errors.Is(err, errRevisionMoving) || !got.Ref().IsZero() {
		t.Fatalf("a moving store answered %v, %v", got.Ref(), err)
	}
	prior := p.captureRevision(frameRevision{})
	reader := newRevisionReader(store, p.records.Reader(), rev)
	_ = store.Close()
	if got, err := reader.Load(rec.Ref()); err == nil {
		t.Fatalf("an unreadable store answered %v", got.Ref())
	}
	if _, err := p.FrameReader(Frame{number: 1, revision: p.captureRevision(prior)}); err == nil {
		t.Fatal("a frame with an unknown revision reads as an older one")
	}
}

func TestFrameHistoryFollowsDepth(t *testing.T) {
	t.Parallel()
	var h FrameHistory
	for _, step := range []struct{ depth, add, oldest, kept int }{{3, 5, 3, 3}, {5, 1, 3, 4}, {5, 4, 6, 5}, {2, 1, 10, 2}} {
		for range step.add {
			h.record(Frame{}, step.depth)
		}
		frames := h.Frames()
		if len(frames) != step.kept || frames[0].number != int64(step.oldest) {
			t.Fatalf("%+v kept %d from %d", step, len(frames), frames[0].number)
		}
		for i, frame := range frames {
			if got, ok := h.Frame(frame.number); !ok || got.number != int64(step.oldest+i) {
				t.Fatalf("%+v: frame %d is %d", step, frame.number, got.number)
			}
		}
	}
	h.clear()
	if _, ok := h.Latest(); ok {
		t.Fatal("a cleared history keeps a frame")
	}
}

// openDesign opens a designer over screen and returns it with its session.
func openDesign(t *testing.T, p *Prototype, screen values.Screen, args values.Args) (values.Screen, designer) {
	t.Helper()
	command := values.CommandEvent{Command: values.Command{Verb: "designer.open", Args: args}}
	next, _, _, err := p.Step(screen, command, values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 100, Height: 30}})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range next.Top().Page().Regions() {
		if d, ok := r.ViewParams()["design"].(designer); ok {
			return next, d
		}
	}
	t.Fatal("no designer opened")
	return values.Screen{}, designer{}
}

func designPrototype(t *testing.T) *Prototype {
	t.Helper()
	store, err := data.OpenTestDB(filepath.Join(t.TempDir(), "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return NewPrototype(store, nil)
}

func TestPreviewFollowsFrameClockAndSettingDrafts(t *testing.T) {
	t.Parallel()
	p := designPrototype(t)
	if _, err := p.records.Create("task", values.Map{"title": "Aged"}); err != nil {
		t.Fatal(err)
	}
	// A frame three days on shows the record as three days old, whatever today is.
	frame := Frame{at: time.Now().Add(72 * time.Hour), revision: p.captureRevision(frameRevision{})}
	source, err := p.frameSource(frame)
	if err != nil {
		t.Fatal(err)
	}
	sandbox := designSandbox{GraphReader: source.reader}
	cfg := values.PageConfig{ID: "aged", Title: "Aged", Regions: []values.RegionConfig{{
		ID: "list", Title: "Tasks", Kind: values.RegionList, ViewKey: "table", Columns: []string{"title", "updatedAt"},
		Source:            values.SourceConfig{From: "query"},
		ViewParams:        values.Map{"drafted": 3},
		ViewParamSettings: map[string]string{"drafted": "cards.lines"},
	}}}
	route := values.Route{View: "aged", SetSpec: &values.QuerySpec{Kind: "task"}}
	draw := func() (values.Page, string) {
		t.Helper()
		page, err := p.preview(source, sandbox, cfg, route)
		if err != nil {
			t.Fatal(err)
		}
		paint, err := p.Rendering().Paint(p.ui.Project(p.ui.Mount(page)), values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 120, Height: 30}})
		if err != nil {
			t.Fatal(err)
		}
		return page, paint.String()
	}
	if _, text := draw(); !strings.Contains(text, "3d") {
		t.Fatalf("the preview shows another clock:\n%s", text)
	}
	ref := values.Ref{Kind: "setting", ID: "cards.lines"}
	setting, err := sandbox.Load(ref)
	if err != nil {
		t.Fatal(err)
	}
	sandbox = sandbox.edit(setting, values.Map{"value": 7})
	page, _ := draw()
	if got := page.Regions()[0].ViewParams()["drafted"]; got != 7 || page.Settings().Int(ref.ID, 0) != 7 {
		t.Fatalf("the preview reads setting %v", got)
	}
	if got := p.config.Settings().Int(ref.ID, 0); got == 7 {
		t.Fatal("the draft changed the live setting")
	}
}

func TestNestedDesignersReleaseEvictedFrames(t *testing.T) {
	t.Parallel()
	p := designPrototype(t)
	depth, err := p.config.Load(values.Ref{Kind: "setting", ID: "frames.historyDepth"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := depth.Set("value", 2); err != nil {
		t.Fatal(err)
	}
	page, err := p.ui.Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	if err != nil {
		t.Fatal(err)
	}
	origin := p.ui.Mount(page)
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 100, Height: 30}}
	turn := func(screen values.Screen) int {
		if _, _, _, err := p.Step(screen, values.KeyEvent{Key: "f12"}, target); err != nil {
			t.Fatal(err)
		}
		frame, _ := p.frames.Latest()
		return int(frame.Number())
	}
	// Each designer reads the frame that shows the one before it.
	number := turn(origin)
	var readers []weak.Pointer[peerReader]
	var last designer
	for range 5 {
		var screen values.Screen
		screen, last = openDesign(t, p, origin, values.Args{"frame": number})
		readers = append(readers, weak.Make(last.source.reader.(*peerReader)))
		number = turn(screen)
	}
	turn(origin)
	turn(origin)
	runtime.GC()
	runtime.GC()
	for i, reader := range readers[:len(readers)-1] {
		if reader.Value() != nil {
			t.Errorf("designer %d is still held", i)
		}
	}
	runtime.KeepAlive(last)
}

// A setting the projector reads itself is drawn as drafted in the sample,
// while the page around it keeps the live one.
func TestDesignerDrawsDraftedProjectorSetting(t *testing.T) {
	t.Parallel()
	p := designPrototype(t)
	rec, err := p.records.Create("task", values.Map{"title": "Sampled"})
	if err != nil {
		t.Fatal(err)
	}
	page, err := p.ui.Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	if err != nil {
		t.Fatal(err)
	}
	screen, d := openDesign(t, p, p.ui.Mount(page), values.Args{"ref": rec.Ref(), "definition": values.Ref{Kind: "page", ID: "show"}})
	draw := func() string {
		t.Helper()
		d.notice = ""
		if d.refresh(p); d.notice != "" {
			t.Fatal(d.notice)
		}
		shown := screen.UpdateRegion(d.target, func(r values.Region) values.Region {
			return r.WithViewParams(values.Map{"samplePage": d.sample})
		})
		paint, err := p.Rendering().Paint(p.ui.Project(shown), values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 138, Height: 36}})
		if err != nil {
			t.Fatal(err)
		}
		return paint.String()
	}
	live := draw()
	setting, err := d.sandbox.Load(values.Ref{Kind: "setting", ID: "show.layout"})
	if err != nil {
		t.Fatal(err)
	}
	d.sandbox = d.sandbox.edit(setting, values.Map{"value": "classic"})
	if draw() == live {
		t.Fatal("the sample ignores the drafted layout")
	}
	if d.sandbox = d.sandbox.replay(0); draw() != live {
		t.Fatal("undoing the draft does not restore the sample")
	}
}
