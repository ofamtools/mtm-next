package subsystems_test

import (
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

func latestFrame(t *testing.T, p *subsystems.Prototype) subsystems.Frame {
	t.Helper()
	frame, ok := p.Frames().Latest()
	if !ok {
		t.Fatal("the turn left no frame")
	}
	return frame
}

func must[T any](t *testing.T) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func recordRefs(records []values.Record) []string {
	out := make([]string, len(records))
	for i, rec := range records {
		out[i] = rec.Ref().String()
	}
	slices.Sort(out)
	return out
}

// twiceMounted shows rec in two regions of one page with the second focused.
func twiceMounted(p *subsystems.Prototype, rec values.Record) values.Screen {
	region := func(id string) values.Region {
		return values.NewRegion(values.RegionSpec{
			ID: id, Title: id, Kind: values.RegionList, ViewKey: "table",
			Nav: values.NewNav(id, values.NewRecordSet([]values.Record{rec}, p.Records().Reader())),
		})
	}
	return p.UI().Mount(values.NewPage(values.PageSpec{
		ID: "twice", Title: "Twice", FocusID: "twice/right",
		Regions: []values.Region{region("twice/left"), region("twice/right")},
	}))
}

func TestFrameOccurrenceReadsItsOwnRevision(t *testing.T) {
	t.Parallel()
	_, p := openPrototypeStore(t)
	tasks, lanes, _ := seedPrototypeGraph(t, p)
	live := p.Records().Reader()
	load := must[values.Record](t)
	related := must[[]values.Record](t)
	query := must[values.RecordSet](t)
	open := values.QuerySpec{Kind: "task", Where: values.Map{"workStatus": "open"}}

	prototypeKey(t, p, twiceMounted(p, tasks[1]), "f12", "")
	frame := latestFrame(t, p)
	focused, ok := frame.Tree().Focused()
	if !ok || focused.Ref() != tasks[1].Ref() || !strings.Contains(focused.Node(), "twice/right") {
		t.Fatalf("focused occurrence %+v", focused)
	}
	var places int
	for _, place := range frame.Tree().Occurrences() {
		if place.Ref() == focused.Ref() {
			places++
			if node, ok := frame.Tree().Resolve(place); !ok || node.ID != place.Node() || (place == focused) != (place.Node() == focused.Node()) {
				t.Fatalf("%+v resolves to %q", place, node.ID)
			}
		}
	}
	if places != 2 {
		t.Fatalf("one record drawn twice has %d occurrences", places)
	}

	refs := []values.Ref{tasks[0].Ref(), tasks[1].Ref(), tasks[2].Ref(), lanes[1].Ref(), lanes[2].Ref()}
	was := map[values.Ref]values.Map{}
	for _, ref := range refs {
		was[ref] = load(live.Load(ref)).Raw()
	}
	wasOpen := recordRefs(query(live.Query(open)).Items())
	wasLanes := recordRefs(related(live.Related(tasks[1].Ref(), "lane")))

	// Change a property, a relation, a list's membership, an ID, a status
	// and the set of records itself.
	mustSet(t, load(live.Load(tasks[1].Ref())), "title", "Changed since")
	mustSet(t, load(live.Load(tasks[1].Ref())), "workStatus", "done")
	mustSet(t, load(live.Load(tasks[0].Ref())), "pinStatus", "pinned")
	mustSet(t, load(live.Load(tasks[0].Ref())), "extra", "added since")
	if _, err := load(live.Load(lanes[1].Ref())).Unrelate("track", tasks[1].Ref()); err != nil {
		t.Fatal(err)
	}
	mustSet(t, load(live.Load(lanes[2].Ref())), "id", "renamed-since")
	if _, err := load(live.Load(tasks[2].Ref())).Archive(); err != nil {
		t.Fatal(err)
	}
	created := load(p.Records().Create("task", values.Map{"title": "Newer", "workStatus": "open"}))

	past := must[values.GraphReader](t)(p.FrameReader(frame))
	for _, ref := range refs {
		got := load(past.Load(ref)).Raw()
		maps.DeleteFunc(got, func(key string, value any) bool { return reflect.DeepEqual(value, was[ref][key]) })
		if len(got) > 0 {
			t.Errorf("%s reads %v, captured %v", ref, got, was[ref])
		}
	}
	if got := recordRefs(query(past.Query(open)).Items()); !slices.Equal(got, wasOpen) {
		t.Errorf("open tasks were %v, read %v", wasOpen, got)
	}
	if got := recordRefs(related(past.Related(focused.Ref(), "lane"))); !slices.Equal(got, wasLanes) {
		t.Errorf("lanes were %v, read %v", wasLanes, got)
	}
	if _, err := past.Load(created.Ref()); err == nil {
		t.Error("a record made later is in the past graph")
	}
	if load(live.Load(tasks[1].Ref())).Title() != "Changed since" {
		t.Error("reading the past changed the live record")
	}
}

func TestFrameReplayUsesRecordedOutcomes(t *testing.T) {
	t.Parallel()
	store, p := openPrototypeStore(t)
	tasks, _, _ := seedPrototypeGraph(t, p)
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 90, Height: 24}}
	command := values.CommandEvent{Command: values.Command{Verb: "record.prop.toggle", Args: values.Args{
		"ref": tasks[0].Ref(), "field": "starStatus", "on": "starred", "off": "unstarred",
	}}}
	before := twiceMounted(p, tasks[0])
	after, painted, effects, err := p.Step(before, command, target)
	if err != nil {
		t.Fatal(err)
	}
	frame := latestFrame(t, p)
	if err := frame.Err(); err != nil || len(frame.Steps()) == 0 {
		t.Fatalf("steps %v, %v", frame.Steps(), err)
	}
	written, _ := store.LatestChangeSetNumber()
	kept := len(p.Frames().Frames())

	replay := p.ReplayFrame(frame)
	if got := replay.Commands(); len(got) != 1 || got[0].Verb != command.Command.Verb || !reflect.DeepEqual(got, frame.Commands()) {
		t.Errorf("replay resolved %v, captured %v", got, frame.Commands())
	}
	if !reflect.DeepEqual(replay.Steps(), frame.Steps()) || !reflect.DeepEqual(replay.RecordedEffects(), effects) {
		t.Error("replay does not carry the recorded outcomes")
	}
	// Painting the captured projection again gives the captured output.
	mustSet(t, must[values.Record](t)(p.Records().Load(tasks[0].Ref())), "title", "Changed since")
	written++
	again, err := p.Rendering().Paint(replay.Tree(), frame.Target())
	if err != nil || again.String() != painted.String() || replay.Paint().String() != painted.String() {
		t.Errorf("replay painted %v\n%s\nwant\n%s", err, again.String(), painted.String())
	}
	if now, _ := store.LatestChangeSetNumber(); now != written || len(p.Frames().Frames()) != kept {
		t.Errorf("replay wrote change set %d after %d, or a frame", now, written)
	}
	if after.Top().Page().FocusID() != replay.Screen().Top().Page().FocusID() {
		t.Error("replay lost the resulting focus")
	}
}

func TestFrameIsOneEntryAcrossReflow(t *testing.T) {
	t.Parallel()
	_, p := openPrototypeStore(t)
	titles := make([]string, 100)
	for i := range titles {
		titles[i] = strings.Repeat("row ", i%3+1)
	}
	screen := vimStep(t, p, vimScreen(values.NewNav("rows", vimRows(titles...))), "f12", "G")
	kept := len(p.Frames().Frames())
	event := values.KeyEvent{Key: "f12", Text: "f12"}
	after, painted, _, err := p.Step(screen, event, values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 60, Height: 12}})
	if err != nil {
		t.Fatal(err)
	}
	frame := latestFrame(t, p)
	if frame.Paints() != 2 || len(p.Frames().Frames()) != kept+1 {
		t.Fatalf("%d paints made %d entries", frame.Paints(), len(p.Frames().Frames())-kept)
	}
	if frame.Event() != values.InputEvent(event) || frame.Before().Size() != screen.Size() || frame.After().Size() != after.Size() {
		t.Fatal("the entry lost its input or the states around it")
	}
	if again, err := p.Rendering().Paint(frame.Tree(), frame.Target()); err != nil || frame.Paint().String() != painted.String() || again.String() != painted.String() {
		t.Fatalf("the entry does not hold the final paint: %v", err)
	}
}

type frameDepth int

func (d frameDepth) String(_, fallback string) string  { return fallback }
func (d frameDepth) Bool(_ string, fallback bool) bool { return fallback }
func (d frameDepth) Int(key string, fallback int) int {
	if key == "frames.historyDepth" {
		return int(d)
	}
	return fallback
}

func TestFrameHistoryDepth(t *testing.T) {
	t.Parallel()
	for depth, want := range map[int]int{0: 0, 3: 3} {
		p := subsystems.NewPrototype(openTestStore(t, "mtm.db"), frameDepth(depth))
		tasks, _, _ := seedPrototypeGraph(t, p)
		listKeys(t, p, twiceMounted(p, tasks[0]), "f12", "f12", "f12", "f12", "f12")
		stats := p.Frames().Stats()
		if stats.Frames != want || stats.Revisions > 1 || (stats.PaintBytes > 0) != (want > 0) {
			t.Errorf("depth %d keeps %+v", depth, stats)
		}
		var numbers []int64
		for _, frame := range p.Frames().Frames() {
			numbers = append(numbers, frame.Number())
			if same, ok := p.Frames().Frame(frame.Number()); !ok || same.Number() != frame.Number() {
				t.Errorf("frame %d is not found by its number", frame.Number())
			}
		}
		if _, evicted := p.Frames().Frame(2); evicted || want > 0 && !slices.Equal(numbers, []int64{3, 4, 5}) {
			t.Errorf("depth %d keeps frames %v", depth, numbers)
		}
	}
}

func TestDesignerSandboxOnFrame(t *testing.T) {
	t.Parallel()
	p, tasks := openConfiguredPrototype(t, t.TempDir())
	live := p.Records().Reader()
	load := must[values.Record](t)
	origin := twiceMounted(p, tasks[0])
	origin = prototypeKey(t, p, origin, "f12", "")
	frame := latestFrame(t, p)
	tpl := values.Ref{Kind: "template", ID: "record.title"}
	mustSet(t, load(live.Load(tasks[0].Ref())), "title", "Live title")
	mustSet(t, mustLoad(t, p.Config(), tpl), "title", "Live template")

	focus := origin.Top().Page().FocusID()
	s := commandCollection(t, p, origin, "designer.open", values.Args{"frame": int(frame.Number()), "occurrence": "z0/twice/right/view"})
	text := func() string { return designText(t, p, s) }
	selects := func(ref values.Ref) {
		s = commandCollection(t, p, s, "designer.select", values.Args{"definition": ref})
	}
	stage := func(field, value string) {
		t.Helper()
		s = commandCollection(t, p, s, "designer.set", values.Args{"field": field, "value": value})
	}
	lane := values.Ref{}
	for _, rec := range must[[]values.Record](t)(must[values.GraphReader](t)(p.FrameReader(frame)).Related(tasks[0].Ref(), "lane")) {
		lane = rec.Ref()
	}
	// Every property goes through the one editor: text, bool, ref, one no
	// schema declares, and the ID.
	selects(tasks[0].Ref())
	if got := text(); !strings.Contains(got, "Auth token refresh") || strings.Contains(got, "Live title") {
		t.Fatalf("the sandbox reads the live record:\n%s", got)
	}
	stage("forAgent", "true")
	stage("parent", tasks[1].Ref().String())
	stage("id", "renamed-draft")
	renamed := values.Ref{Kind: "task", ID: "renamed-draft"}
	selects(lane)
	stage("title", "Drafted lane")
	selects(tpl)
	stage("title", "Drafted template")
	// Following back by the new identity finds the same draft.
	selects(renamed)
	s = commandCollection(t, p, s, "designer.json", nil)
	if got := text(); !strings.Contains(got, `"renamed-draft"`) && !strings.Contains(got, "task:renamed-draft") {
		t.Fatalf("the draft lost its identity:\n%s", got)
	}
	s = commandCollection(t, p, s, "designer.json", nil)
	s = commandCollection(t, p, s, "designer.undo", nil)
	s = commandCollection(t, p, s, "designer.replay", nil)

	// Another frame has its own drafts; coming back finds these.
	s = commandCollection(t, p, s, "designer.frame", values.Args{"delta": 1})
	if got := text(); strings.Contains(got, "renamed-draft") || !strings.Contains(got, "Sandbox 0/0") {
		t.Fatalf("drafts leaked into another source:\n%s", got)
	}
	s = commandCollection(t, p, s, "designer.frame", values.Args{"delta": -1})
	if got := text(); !strings.Contains(got, "Sandbox 5/5") {
		t.Fatalf("drafts were lost between frames:\n%s", got)
	}

	s = commandCollection(t, p, s, "designer.discard", nil)
	if got := text(); strings.Contains(got, "renamed-draft") || !strings.Contains(got, "Sandbox 0/0") {
		t.Fatalf("discard kept a draft:\n%s", got)
	}
	if got := load(live.Load(tasks[0].Ref())); got.Title() != "Live title" || got.Raw()["forAgent"] == true || mustLoad(t, p.Config(), tpl).Title() != "Live template" {
		t.Fatalf("the sandbox wrote to the live graph: %v", got.Raw())
	}
	if got := load(live.Load(lane)).Title(); got != "Auth refactor lane" {
		t.Fatalf("the sandbox wrote lane %q", got)
	}
	if origin.Top().Page().FocusID() != focus {
		t.Fatal("the live focus moved")
	}
}

func TestFrameProbeComparesReboundCharacterAction(t *testing.T) {
	t.Parallel()
	p, _ := openConfiguredPrototype(t, t.TempDir())
	page := must[values.Page](t)(p.UI().Open(values.Route{View: "index", Params: values.Map{"kind": "task"}}))
	screen := listKeys(t, p, p.UI().Mount(page), "f12")
	frame := latestFrame(t, p)
	original, _, err := p.ProbeFrame(frame, nil, nil, []string{"T", "b"})
	if err != nil {
		t.Fatal(err)
	}
	command, ok := original.Command()
	rule, _ := original.Rule()
	if !ok || command.Verb != "list.findChar" || command.Args.String("char", "") != "b" {
		t.Fatalf("captured dispatch is %v", command)
	}
	binding := values.Ref{}
	for _, rec := range must[values.RecordSet](t)(p.Config().Query(values.QuerySpec{Kind: "binding"})).Items() {
		if rec.Raw()["verb"] == rule.Verb && rec.Raw()["nounKind"] == rule.NounKind && rec.Raw()["mode"] == rule.Mode && rec.Field("keys").DisplayText() == "T" {
			binding = rec.Ref()
		}
	}
	s := commandCollection(t, p, screen, "designer.open", values.Args{"frame": int(frame.Number()), "definition": binding})
	s = commandCollection(t, p, s, "designer.set", values.Args{"field": "keys", "value": `["ctrl+f12"]`})
	s = commandCollection(t, p, s, "designer.probe", values.Args{"value": "ctrl+f12 b"})
	if got := designText(t, p, s); !strings.Contains(got, "original unbound · rebound list.findChar b") {
		t.Fatalf("probe shows\n%s", got)
	}
	s = commandCollection(t, p, s, "designer.probe", values.Args{"value": "T b"})
	if got := designText(t, p, s); !strings.Contains(got, "original list.findChar b · rebound") || strings.Contains(got, "rebound list.findChar") {
		t.Fatalf("probe shows\n%s", got)
	}
	s = commandCollection(t, p, s, "designer.diff", nil)
	if got := designText(t, p, s); !strings.Contains(got, "binding:") || !strings.Contains(got, "ctrl+f12") {
		t.Fatalf("diff leaves out the binding:\n%s", got)
	}
	if eval := p.Actions().Evaluate(values.KeyEvent{Key: "T", Text: "T"}, screen); !eval.Pending() || eval.Trace().Winner.Rule.Verb != "list.findChar" {
		t.Fatal("the live dispatch changed")
	}
}

func TestFrameIsOneEntryAcrossChordReplay(t *testing.T) {
	t.Parallel()
	_, p := openPrototypeStore(t)
	for _, rule := range []values.BindingRule{
		{NounKind: "list", Keys: []string{"f11"}, Verb: "list.down"},
		{NounKind: "list", Keys: []string{"f11", "q"}, Verb: "list.bottom"},
		{NounKind: "list", Keys: []string{"f9"}, Verb: "list.bottom"},
	} {
		if _, err := p.Catalog().Writer().Bind(rule); err != nil {
			t.Fatal(err)
		}
	}
	screen := vimStep(t, p, vimScreen(values.NewNav("rows", vimRows("a", "b", "c"))), "f11")
	kept := len(p.Frames().Frames())
	vimStep(t, p, screen, "f9")
	frame := latestFrame(t, p)
	var verbs []string
	for _, command := range frame.Commands() {
		verbs = append(verbs, command.Verb)
	}
	if len(p.Frames().Frames()) != kept+1 || !slices.Equal(verbs, []string{"list.down", "list.bottom"}) {
		t.Fatalf("%d entries, commands %v", len(p.Frames().Frames())-kept, verbs)
	}
	if got := p.ReplayFrame(frame).Commands(); !reflect.DeepEqual(got, frame.Commands()) {
		t.Fatalf("replay resolved %v", got)
	}
}

func TestFrameHistoryDoesNotEvictKeystrokesOnHeartbeatTicks(t *testing.T) {
	t.Parallel()
	p := subsystems.NewPrototype(openTestStore(t, "mtm.db"), frameDepth(5))
	tasks, _, _ := seedPrototypeGraph(t, p)
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 90, Height: 24}}

	screen := twiceMounted(p, tasks[0])
	for range 3 {
		var err error
		screen, _, _, err = p.Step(screen, values.KeyEvent{Key: "f12", Text: "f12"}, target)
		if err != nil {
			t.Fatal(err)
		}
	}
	beforeFrames := p.Frames().Frames()
	if len(beforeFrames) != 3 {
		t.Fatalf("expected 3 keystroke frames, got %d", len(beforeFrames))
	}

	// Deliver 100 high-frequency heartbeat ticks (TerminalFrameEvent, LayoutEvent, PaneLivenessEvent).
	buf := values.NewTerminalBuffer("p-live", []string{"hello"}, nil, nil, values.Size{Width: 80, Height: 24}).
		WithStatus("Shell", true, "", "")
	for i := range 100 {
		var ev values.InputEvent
		switch i % 3 {
		case 0:
			ev = values.NewTerminalFrameEvent(buf)
		case 1:
			ev = values.LayoutEvent{}
		default:
			ev = values.PaneLivenessEvent{Running: map[string]bool{"p-live": true}}
		}
		var err error
		screen, _, _, err = p.Step(screen, ev, target)
		if err != nil {
			t.Fatal(err)
		}
	}

	afterFrames := p.Frames().Frames()
	if len(afterFrames) != 3 {
		t.Fatalf("100 tick events changed FrameHistory ring length from 3 to %d", len(afterFrames))
	}
	for i := range 3 {
		if afterFrames[i].Number() != beforeFrames[i].Number() {
			t.Fatalf("keystroke frame #%d evicted: got %d want %d", i, afterFrames[i].Number(), beforeFrames[i].Number())
		}
	}
	if _, ok := p.Frames().LatestLive(); !ok {
		t.Fatal("LatestLive() returned false after tick frames")
	}
}

func TestActiveProjectLabelAndPageQueryKindsUseEntityCache(t *testing.T) {
	t.Parallel()
	store, p := openPrototypeStore(t)
	proj, err := p.Records().Create("project", values.Map{"title": "Zero SQLite Project"})
	if err != nil {
		t.Fatal(err)
	}
	setting, err := p.Config().Load(values.Ref{Kind: "setting", ID: "app.activeProject"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := setting.Set("value", proj.Ref().String()); err != nil {
		t.Fatal(err)
	}

	// Verify built-in pages report non-nil precise QueryKinds().
	task, err := p.Records().Create("task", values.Map{"title": "Sample Task"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		route values.Route
		want  []string
	}{
		{"panes", values.Route{View: "panes"}, []string{"pane", "project", "task"}},
		{"portal", values.Route{View: "portal"}, []string{}},
		{"show", task.Route("show"), []string{"task"}},
		{"work", values.Route{View: "work"}, []string{"lane", "task"}},
		{"explorer", values.Route{View: "explorer", Params: values.Map{"kinds": []string{"task", "lane"}}}, []string{"task", "lane"}},
		{"approvals", values.Route{View: "approvals"}, []string{"question", "signal"}},
	} {
		page, err := p.UI().Open(tc.route)
		if err != nil {
			t.Fatalf("open %s: %v", tc.name, err)
		}
		got := page.QueryKinds()
		if got == nil {
			t.Fatalf("page %s returned nil QueryKinds() (full bailout)", tc.name)
		}
		for _, wantKind := range tc.want {
			if !slices.Contains(got, wantKind) {
				t.Fatalf("page %s QueryKinds() = %v, missing %q", tc.name, got, wantKind)
			}
		}
	}

	// Render once to warm activeProjectLabel cache.
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 90, Height: 24}}
	screen := twiceMounted(p, task)
	screen, _, _, err = p.Step(screen, values.LayoutEvent{}, target)
	if err != nil {
		t.Fatal(err)
	}
	if screen.ActiveProject() != "Zero SQLite Project" {
		t.Fatalf("activeProject = %q, want %q", screen.ActiveProject(), "Zero SQLite Project")
	}

	// Close SQLite completely; subsequent LayoutEvent render must hit EntityCache + activeProjectCache with 0 SQLite queries.
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	screen, _, _, err = p.Step(screen, values.LayoutEvent{}, target)
	if err != nil {
		t.Fatalf("Step after store.Close() failed (unexpected SQLite access): %v", err)
	}
	if screen.ActiveProject() != "Zero SQLite Project" {
		t.Fatalf("cached activeProject after store.Close() = %q", screen.ActiveProject())
	}
}
