package subsystems

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/daemon"
	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/config"
	"ofam.dev/mtm-next/subsystems/serving"
	"ofam.dev/mtm-next/subsystems/values"
)

type taskThreadPaneControl struct {
	stubPhase2PaneCtrl
	status map[string]PaneLiveInfo
	sends  []struct{ pane, prompt string }
}

func (c *taskThreadPaneControl) PaneStatus(_ context.Context, id string) (PaneLiveInfo, error) {
	return c.status[id], nil
}

func (c *taskThreadPaneControl) SendPane(_ context.Context, id, text string, enter bool) (int, error) {
	if !enter {
		return 0, errors.New("expected pane prompt submission")
	}
	c.sends = append(c.sends, struct{ pane, prompt string }{id, text})
	return len(text) + 1, nil
}

func openTaskThreadStore(t *testing.T) *data.Store {
	t.Helper()
	store, err := data.OpenTestDB(filepath.Join(t.TempDir(), "threads.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func TestSendToAgentAndFollowUpMCP(t *testing.T) {
	store := openTaskThreadStore(t)
	ctrl := &taskThreadPaneControl{status: make(map[string]PaneLiveInfo)}
	proto := NewPrototype(store, nil, WithPaneControl(ctrl))
	makeRecord := func(kind string, props values.Map) values.Record {
		t.Helper()
		rec, err := proto.records.Create(kind, props)
		if err != nil {
			t.Fatal(err)
		}
		return rec
	}
	profile := makeRecord(data.KindAgentProfile, values.Map{
		"name": "Reviewer", "model": values.Ref{Kind: "model", ID: "review-model"},
	})
	root := makeRecord(data.KindTask, values.Map{"title": "Root"})
	parent := makeRecord(data.KindTask, values.Map{"title": "Parent", "parent": root.Ref(), "defaultHarness": "worker"})
	task := makeRecord(data.KindTask, values.Map{"title": "Leaf", "description": "Repair the parser.", "parent": parent.Ref()})
	pane := makeRecord(data.KindPane, values.Map{"title": "Live worker"})
	ctrl.status[pane.Ref().ID] = PaneLiveInfo{Live: true}
	meta := serving.CallContext{PaneID: pane.Ref().ID, TaskID: task.Ref().ID}
	cwd := t.TempDir()
	mustCallTaskMCP(t, proto, meta, "task.setBaseDir", values.Map{"task": root.Ref(), "cwd": cwd})
	mustCallTaskMCP(t, proto, meta, "task.setAgentProfile", values.Map{"task": root.Ref(), "agentProfile": profile.Ref()})

	mustCallTaskMCP(t, proto, meta, "task.sendToAgent", values.Map{"pane": pane.Ref(), "prompt": "Check token order."})
	if len(ctrl.sends) != 1 || ctrl.sends[0].pane != pane.Ref().ID {
		t.Fatalf("existing dispatch sent %+v", ctrl.sends)
	}
	for _, want := range []string{"Repair the parser.", "Root / Parent", "Check token order.", "concise summary", "details"} {
		if !strings.Contains(ctrl.sends[0].prompt, want) {
			t.Errorf("existing dispatch prompt omitted %q", want)
		}
	}
	reply := mustCallTaskMCP(t, proto, meta, "task.note", values.Map{"body": "Found it", "details": "Full token trace."})
	replyRef := values.Ref{Kind: data.KindNote, ID: values.Args(reply["note"].(values.Map)).String("id", "")}
	if replyRef.IsZero() {
		t.Fatal("task.note returned no note reference")
	}
	for i := 0; i < data.ThreadPromptRecentMessages+1; i++ {
		mustCallTaskMCP(t, proto, meta, "task.note", values.Map{"body": fmt.Sprintf("Update %d", i)})
	}
	mustCallTaskMCP(t, proto, meta, "task.replyFollowUp", values.Map{"ref": replyRef, "target": "existing", "message": "Try a fix."})
	if len(ctrl.sends) != 2 || ctrl.sends[1].pane != pane.Ref().ID || !strings.Contains(ctrl.sends[1].prompt, "Try a fix.") {
		t.Fatalf("live follow-up sent %+v", ctrl.sends)
	}

	ctrl.status[pane.Ref().ID] = PaneLiveInfo{Live: true, Exited: true}
	newPane := mustCallTaskMCP(t, proto, meta, "task.replyFollowUp", values.Map{"ref": replyRef, "target": "existing", "message": "Check the result."})
	if len(ctrl.spawned) != 1 || newPane["spawned"] != true {
		t.Fatalf("dead follow-up = %+v, launches = %+v", newPane, ctrl.spawned)
	}
	launch := ctrl.spawned[0]
	if launch.Model != "review-model" || launch.Harness != "worker" || launch.Cwd != cwd || launch.TaskID != task.Ref().ID || launch.ProjectID != root.Ref().ID {
		t.Fatalf("follow-up launch defaults = %+v", launch)
	}
	spawnedRef, ok := values.Args(newPane).Ref("pane")
	if !ok || spawnedRef.ID != launch.PaneID {
		t.Fatalf("returned pane = %+v", newPane)
	}
	for _, want := range []string{"Full token trace.", "Check token order.", "Try a fix.", "Check the result.", "## Thread History"} {
		if !strings.Contains(launch.Prompt, want) {
			t.Errorf("full follow-up prompt omitted %q", want)
		}
	}
	if strings.Count(launch.Prompt, "Check the result.") != 1 {
		t.Fatal("new follow-up appears more than once in the prompt")
	}
	saved, err := proto.records.Load(task.Ref())
	if err != nil {
		t.Fatal(err)
	}
	dispatched, _ := saved.Field("agentDispatchedPane").AsRef()
	if dispatched != spawnedRef || saved.Field("agentStatus").DisplayText() != data.AgentStatusWorking {
		t.Fatalf("task dispatch state = %+v", saved.Raw())
	}
	spawned, err := proto.records.Load(spawnedRef)
	if err != nil {
		t.Fatal(err)
	}
	if ref, _ := spawned.Field("parentPane").AsRef(); ref != pane.Ref() {
		t.Fatalf("spawned parent = %s, want %s", ref, pane.Ref())
	}
	notes, err := store.TaskNotes(task.Ref().ID)
	if err != nil {
		t.Fatal(err)
	}
	var ownerBodies []string
	for _, note := range notes {
		if note.Text("authorKind") == "owner" {
			ownerBodies = append(ownerBodies, note.Text("body"))
		}
	}
	if !slices.Equal(ownerBodies, []string{"Check token order.", "Try a fix.", "Check the result."}) {
		t.Fatalf("owner notes = %q", ownerBodies)
	}

	mustCallTaskMCP(t, proto, meta, "task.sendToAgent", values.Map{
		"task": root.Ref(), "harness": "override", "model": "manual", "cwd": "/override",
	})
	got := ctrl.spawned[1]
	if got.TaskID != root.Ref().ID || got.Harness != "override" || got.Model != "manual" || got.Cwd != "/override" {
		t.Fatalf("root dispatch overrides = %+v", got)
	}
}

func TestFollowUpPaneUsesLivePIDWithoutHostObservation(t *testing.T) {
	store := openTaskThreadStore(t)
	proto := NewPrototype(store, nil, WithPaneControl(&taskThreadPaneControl{}))
	pane, err := proto.records.Create(data.KindPane, values.Map{"title": "Process", "pid": os.Getpid()})
	if err != nil {
		t.Fatal(err)
	}
	if !proto.threadPaneLive(pane.Ref().ID) {
		t.Fatalf("expected current test PID to be live")
	}
}

func TestTaskThreadPickersFromBindings(t *testing.T) {
	store := openTaskThreadStore(t)
	ctrl := &taskThreadPaneControl{status: map[string]PaneLiveInfo{
		"live": {Live: true}, "other": {Live: true},
	}}
	proto := NewPrototype(store, nil, WithPaneControl(ctrl))
	parent := makeThreadRecord(t, proto, data.KindTask, values.Map{"title": "Parent", "defaultDir": "/work", "defaultHarness": "agent"})
	task := makeThreadRecord(t, proto, data.KindTask, values.Map{"title": "Picker task", "parent": parent.Ref()})
	makeThreadRecord(t, proto, data.KindPane, values.Map{"id": "live", "title": "Live worker", "task": task.Ref(), "runStatus": "running"})
	makeThreadRecord(t, proto, data.KindPane, values.Map{"id": "other", "title": "Other worker", "runStatus": "idle"})
	profile := makeThreadRecord(t, proto, data.KindAgentProfile, values.Map{
		"name": "Test Reviewer", "harness": values.Ref{Kind: "harness", ID: "reviewer"}, "model": values.Ref{Kind: "model", ID: "review-model"},
	})
	makeThreadRecord(t, proto, data.KindAgentProfile, values.Map{"name": "Test Disabled", "disabled": true})

	ui := newTaskThreadUI(t, proto, task.Route("show"))
	ui.keys(t, "z", "s")
	want := []string{"Send to active pane: Live worker (running)", "+ New agent pane (agent · /work)", "+ New agent with profile…", "Other worker"}
	if got := ui.pickerTitles(t); !slices.Equal(got, want) {
		t.Fatalf("dispatch destinations = %q, want %q", got, want)
	}
	ui.keys(t, "enter", "x", "enter")
	if len(ctrl.sends) != 1 || ctrl.sends[0].pane != "live" || !strings.Contains(ctrl.sends[0].prompt, "## New Message From The Owner\nx") {
		t.Fatalf("active pane picker did not send inline instructions: %+v", ctrl.sends)
	}

	ui.keys(t, "z", "s")
	ui.pick(t, "+ New agent with profile…")
	if slices.Contains(ui.pickerTitles(t), "Test Disabled") {
		t.Fatal("launch picker included a disabled profile")
	}
	ui.pick(t, "Test Reviewer")
	ui.keys(t, "enter")
	if len(ctrl.spawned) != 1 || ctrl.spawned[0].Harness != "reviewer" || ctrl.spawned[0].Model != "review-model" || ctrl.spawned[0].Cwd != "/work" {
		t.Fatalf("profile picker did not launch with selected profile: %+v", ctrl.spawned)
	}
	pane := values.Ref{Kind: data.KindPane, ID: ctrl.spawned[0].PaneID}
	saved, err := proto.records.Load(pane)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := saved.Field("agentProfile").AsRef(); got != profile.Ref() {
		t.Fatalf("spawned pane profile = %v, want %v", got, profile.Ref())
	}

	ui.keys(t, "z", "P")
	ui.pick(t, "Test Reviewer")
	assertTaskProfile(t, proto, task.Ref(), profile.Ref())
	ui.keys(t, "z", "P")
	ui.pick(t, "(inherit from parent/project)")
	assertTaskProfile(t, proto, task.Ref(), values.Ref{})

	ui.keys(t, "z", "t")
	ui.requireRoute(t, "classic_task_threads", task.Ref())
	ui.keys(t, "esc")
	ui.requireRoute(t, "show", task.Ref())
}

func TestTaskThreadConversationFromWorkOutline(t *testing.T) {
	store := openTaskThreadStore(t)
	ctrl := &taskThreadPaneControl{status: map[string]PaneLiveInfo{"live": {Live: true}}}
	proto := NewPrototype(store, nil, WithPaneControl(ctrl))
	profile := makeThreadRecord(t, proto, data.KindAgentProfile, values.Map{
		"name": "Test Reviewer", "harness": values.Ref{Kind: "harness", ID: "agent"}, "model": values.Ref{Kind: "model", ID: "review-model"},
	})
	task := makeThreadRecord(t, proto, data.KindTask, values.Map{
		"title": "Conversation task", "defaultAgentProfile": profile.Ref(),
	})
	pane := makeThreadRecord(t, proto, data.KindPane, values.Map{
		"id": "live", "title": "Live worker", "task": task.Ref(), "runStatus": "needs_you",
	})
	meta := serving.CallContext{PaneID: pane.Ref().ID, TaskID: task.Ref().ID}
	mustCallTaskMCP(t, proto, meta, "task.note", values.Map{"body": "Latest reply", "authorKind": "agent"})
	mustCallTaskMCP(t, proto, meta, "ui.ask", values.Map{
		"title": "Which plan?", "choices": []values.Map{{"id": "first", "label": "First option"}, {"id": "second", "label": "Second option"}},
	})
	paneQuestion := makeThreadRecord(t, proto, data.KindDecision, values.Map{
		"prompt": "Pane-only question", "pane": pane.Ref(), "status": "answered",
	})
	if _, err := paneQuestion.Relate("about", task.Ref()); err != nil {
		t.Fatal(err)
	}
	makeThreadRecord(t, proto, data.KindDecision, values.Map{
		"prompt": "Pane-only pending question", "pane": pane.Ref(),
	})
	other := makeThreadRecord(t, proto, data.KindTask, values.Map{"title": "Other task", "parent": task.Ref()})
	makeThreadRecord(t, proto, data.KindDecision, values.Map{
		"prompt": "Question for a different task", "pane": pane.Ref(), "task": other.Ref(),
	})

	ui := newTaskThreadUI(t, proto, values.Route{View: "work"})
	selected, ok := ui.region(t, "").Selected()
	if !ok || selected.Ref() != task.Ref() {
		t.Fatalf("work outline selection = %v, want %v", selected.Ref(), task.Ref())
	}
	ui.keys(t, "z", "r")
	input, ok := ui.region(t, "").Input()
	if !ok || !strings.Contains(input.Label(), "Latest reply") {
		t.Fatalf("reply prompt lost thread context: %q", input.Label())
	}
	ui.keys(t, "x", "enter")
	if len(ctrl.sends) != 1 || ctrl.sends[0].pane != pane.Ref().ID {
		t.Fatalf("reply did not send directly to task's linked live pane: %+v", ctrl.sends)
	}

	ui.keys(t, "z")
	eval := proto.Actions().Evaluate(values.KeyEvent{Key: "t", Text: "t"}, ui.screen)
	cmd, _ := eval.Command()
	if cmd.Verb != "task.openThread" {
		t.Fatalf("z t dispatched %q on the task row: %+v", cmd.Verb, eval.Trace())
	}
	ui.keys(t, "t")
	ui.requireRoute(t, "classic_task_threads", task.Ref())
	if region := ui.region(t, "threads.transcript"); region.Nav().Items().Len() != 2 {
		t.Fatalf("thread omitted agent or owner note: %v", region.Nav().Items().Items())
	}
	questions := ui.region(t, "threads.decisions").Nav().Items()
	var labels []string
	for _, question := range questions.Items() {
		labels = append(labels, question.Field("prompt").DisplayText())
	}
	slices.Sort(labels)
	want := []string{"Pane-only pending question", "Pane-only question", "Which plan?"}
	if !slices.Equal(labels, want) {
		t.Fatalf("thread questions = %q, want %q", labels, want)
	}
	currentPane, ok := ui.region(t, "threads.panes").Nav().Items().First()
	if !ok || currentPane.Ref() != pane.Ref() || currentPane.Field("runStatus").DisplayText() != "needs_you" {
		t.Fatalf("thread lost agent pane state: %v", currentPane.Raw())
	}
	ui.keys(t, "a")
	if got := ui.pickerTitles(t); len(got) != 2 || !slices.Contains(got, "Pane-only pending question") || !slices.Contains(got, "Which plan?") {
		t.Fatalf("pending questions in answer picker = %q", got)
	}
	ui.pick(t, "Which plan?")
	if ui.screen.ActiveRoute().View != "decision" {
		t.Fatalf("a did not open the standard decision page: %+v", ui.screen.ActiveRoute())
	}
	question := *ui.screen.ActiveRoute().Ref
	ui.keys(t, "enter")
	record, err := proto.records.Load(question)
	if err != nil || record.Field("answer").DisplayText() != "first" {
		t.Fatalf("question answer = %v, error = %v", record.Raw(), err)
	}
	ui.keys(t, "esc")
	ui.requireRoute(t, "classic_task_threads", task.Ref())
	ui.keys(t, "esc")

	ui.keys(t, "z", "p")
	ui.requireRoute(t, "terminal", pane.Ref())
	ui.keys(t, "esc")
	selected, ok = ui.region(t, "").Selected()
	if !ok || selected.Ref() != task.Ref() || ui.screen.ActiveRoute().View != "work" {
		t.Fatalf("peek did not restore the exact outline row: %+v, %v", ui.screen.ActiveRoute(), selected.Ref())
	}

	ctrl.status[pane.Ref().ID] = PaneLiveInfo{Exited: true}
	ui.keys(t, "z", "t", "r", "y", "enter")
	if len(ctrl.spawned) != 1 || ctrl.spawned[0].Model != "review-model" ||
		!strings.Contains(ctrl.spawned[0].Prompt, "## Thread History") ||
		!strings.Contains(ctrl.spawned[0].Prompt, "Latest reply") ||
		strings.Count(ctrl.spawned[0].Prompt, "## New Message From The Owner\ny") != 1 {
		t.Fatalf("reply from thread did not reopen with inherited profile and history: %+v", ctrl.spawned)
	}
	notes, err := store.TaskNotes(task.Ref().ID)
	if err != nil || len(notes) != 3 || notes[1].Text("body") != "x" || notes[2].Text("body") != "y" ||
		notes[2].Text("authorKind") != "owner" {
		t.Fatalf("thread notes = %+v, error = %v", notes, err)
	}
}

func makeThreadRecord(t *testing.T, proto *Prototype, kind string, props values.Map) values.Record {
	t.Helper()
	record, err := proto.records.Create(kind, props)
	if err != nil {
		t.Fatal(err)
	}
	return record
}

func assertTaskProfile(t *testing.T, proto *Prototype, task, want values.Ref) {
	t.Helper()
	saved, err := proto.records.Load(task)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := saved.Field("defaultAgentProfile").AsRef(); got != want {
		t.Fatalf("task profile = %v, want %v", got, want)
	}
}

type taskThreadUI struct {
	proto  *Prototype
	screen values.Screen
	target values.RenderTarget
}

func newTaskThreadUI(t *testing.T, proto *Prototype, route values.Route) *taskThreadUI {
	t.Helper()
	page, err := proto.UI().Open(route)
	if err != nil {
		t.Fatal(err)
	}
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 120, Height: 40}}
	screen, _, _, err := proto.Step(proto.UI().Mount(page), values.LayoutEvent{}, target)
	if err != nil {
		t.Fatal(err)
	}
	return &taskThreadUI{proto: proto, screen: screen, target: target}
}

func (ui *taskThreadUI) keys(t *testing.T, keys ...string) {
	t.Helper()
	for _, key := range keys {
		next, _, _, err := ui.proto.Step(ui.screen, values.KeyEvent{Key: key, Text: key}, ui.target)
		if err != nil {
			t.Fatalf("key %s: %v", key, err)
		}
		ui.screen = next
	}
}

func (ui *taskThreadUI) region(t *testing.T, id string) values.Region {
	t.Helper()
	page := ui.screen.Top().Page()
	var region values.Region
	var ok bool
	if id == "" {
		region, ok = page.FocusedRegion()
	} else {
		region, ok = page.RegionByID(page.Route().Key() + "/" + id)
	}
	if !ok {
		t.Fatalf("route %v has no region %q", page.Route(), id)
	}
	return region
}

func (ui *taskThreadUI) pickerTitles(t *testing.T) []string {
	t.Helper()
	if route := ui.screen.ActiveRoute(); route.View != "modal.picker" {
		t.Fatalf("expected picker, got %+v", route)
	}
	var titles []string
	for _, record := range ui.region(t, "").Nav().Items().Items() {
		titles = append(titles, record.Title())
	}
	return titles
}

func (ui *taskThreadUI) pick(t *testing.T, title string) {
	t.Helper()
	titles := ui.pickerTitles(t)
	index := slices.Index(titles, title)
	if index < 0 {
		t.Fatalf("picker omitted %q from %q", title, titles)
	}
	for range index {
		ui.keys(t, "j")
	}
	ui.keys(t, "enter")
}

func (ui *taskThreadUI) requireRoute(t *testing.T, view string, ref values.Ref) {
	t.Helper()
	if route := ui.screen.ActiveRoute(); route.View != view || route.Ref == nil || *route.Ref != ref {
		t.Fatalf("route = %+v, want %s for %v, notices: %+v", route, view, ref, ui.screen.Notifications())
	}
}

type busyThreadPaneControl struct {
	stubPhase2PaneCtrl
	status map[string]PaneLiveInfo
	sends  []struct {
		pane, text string
		enter      bool
	}
	notified []MailNoticeData
}

func (c *busyThreadPaneControl) PaneStatus(_ context.Context, id string) (PaneLiveInfo, error) {
	return c.status[id], nil
}

func (c *busyThreadPaneControl) SendPane(_ context.Context, id, text string, enter bool) (int, error) {
	c.sends = append(c.sends, struct {
		pane, text string
		enter      bool
	}{id, text, enter})
	if enter {
		return len(text) + 1, nil
	}
	return len(text), nil
}

func (c *busyThreadPaneControl) NotifyMail(_ context.Context, notice MailNoticeData) error {
	c.notified = append(c.notified, notice)
	return nil
}

func TestTaskThreadDispatchCarriesProjectAndTaskContext(t *testing.T) {
	store := openTaskThreadStore(t)
	ctrl := &taskThreadPaneControl{status: make(map[string]PaneLiveInfo)}
	proto := NewPrototype(store, nil, WithPaneControl(ctrl))

	root := makeThreadRecord(t, proto, data.KindTask, values.Map{"title": "Apollo"})
	task := makeThreadRecord(t, proto, data.KindTask, values.Map{
		"title":       "Fix parser",
		"description": "Handle nested expressions",
		"parent":      root.Ref(),
		"attachments": []any{map[string]any{"kind": "file", "path": "/tmp/spec.md", "label": "Spec"}},
	})
	projCtx := makeThreadRecord(t, proto, data.KindContext, values.Map{
		"title": "Architecture doc", "value": "https://example.test/arch", "official": true, "task": root.Ref(),
	})
	if _, err := root.Relate(data.RelContext, projCtx.Ref()); err != nil {
		t.Fatal(err)
	}
	taskCtx := makeThreadRecord(t, proto, data.KindContext, values.Map{
		"title": "Repro trace", "value": "/tmp/repro.log",
	})
	if _, err := task.Relate(data.RelContext, taskCtx.Ref()); err != nil {
		t.Fatal(err)
	}
	archivedCtx := makeThreadRecord(t, proto, data.KindContext, values.Map{
		"title": "Stale note", "value": "/tmp/stale.log", "archiveStatus": "archived",
	})
	if _, err := task.Relate(data.RelContext, archivedCtx.Ref()); err != nil {
		t.Fatal(err)
	}
	pane := makeThreadRecord(t, proto, data.KindPane, values.Map{"title": "Live worker"})
	ctrl.status[pane.Ref().ID] = PaneLiveInfo{Live: true, HookState: "idle"}
	meta := serving.CallContext{PaneID: pane.Ref().ID, TaskID: task.Ref().ID}

	mustCallTaskMCP(t, proto, meta, "task.sendToAgent", values.Map{"pane": pane.Ref(), "prompt": "Start work."})
	if len(ctrl.sends) != 1 {
		t.Fatalf("expected 1 send, got %+v", ctrl.sends)
	}
	sentPrompt := ctrl.sends[0].prompt
	for _, want := range []string{
		"## Project Context", "Architecture doc", "https://example.test/arch",
		"## Task Context", "Repro trace", "/tmp/repro.log",
		"## Attachments", "/tmp/spec.md", "(Spec)",
	} {
		if !strings.Contains(sentPrompt, want) {
			t.Errorf("dispatch prompt omitted %q:\n%s", want, sentPrompt)
		}
	}
	if strings.Contains(sentPrompt, "Stale note") {
		t.Errorf("dispatch prompt included archived context:\n%s", sentPrompt)
	}

	// Opt-out via includeProjectContext: false omits Project Context while keeping Task Context and Attachments.
	mustCallTaskMCP(t, proto, meta, "task.sendToAgent", values.Map{
		"pane": pane.Ref(), "prompt": "Without project ctx.", "includeProjectContext": false,
	})
	if len(ctrl.sends) != 2 {
		t.Fatalf("expected 2 sends, got %+v", ctrl.sends)
	}
	noProj := ctrl.sends[1].prompt
	if strings.Contains(noProj, "## Project Context") || strings.Contains(noProj, "Architecture doc") {
		t.Errorf("includeProjectContext=false still embedded project context:\n%s", noProj)
	}
	for _, want := range []string{"## Task Context", "Repro trace", "## Attachments", "/tmp/spec.md"} {
		if !strings.Contains(noProj, want) {
			t.Errorf("includeProjectContext=false omitted %q:\n%s", want, noProj)
		}
	}

	// Dead pane follow-up spawns a new pane with full history AND project/task context + attachments.
	ctrl.status[pane.Ref().ID] = PaneLiveInfo{Exited: true}
	mustCallTaskMCP(t, proto, meta, "task.replyFollowUp", values.Map{"ref": task.Ref(), "message": "Resume work."})
	if len(ctrl.spawned) != 1 {
		t.Fatalf("expected 1 spawned pane, got %+v", ctrl.spawned)
	}
	respawnPrompt := ctrl.spawned[0].Prompt
	for _, want := range []string{"## Project Context", "Architecture doc", "## Task Context", "Repro trace", "## Attachments", "/tmp/spec.md", "## Thread History"} {
		if !strings.Contains(respawnPrompt, want) {
			t.Errorf("respawn prompt omitted %q:\n%s", want, respawnPrompt)
		}
	}
}

func TestTaskThreadOpenAndReplyMarkNotesReadAcrossHeaderAndGutter(t *testing.T) {
	store := openTaskThreadStore(t)
	ctrl := &taskThreadPaneControl{status: map[string]PaneLiveInfo{"live": {Live: true, HookState: "idle"}}}
	proto := NewPrototype(store, nil, WithPaneControl(ctrl))

	task := makeThreadRecord(t, proto, data.KindTask, values.Map{"title": "Read state task"})
	pane := makeThreadRecord(t, proto, data.KindPane, values.Map{"id": "live", "title": "Worker", "task": task.Ref(), "runStatus": "idle"})
	meta := serving.CallContext{PaneID: pane.Ref().ID, TaskID: task.Ref().ID}
	mustCallTaskMCP(t, proto, meta, "task.note", values.Map{"body": "Agent update 1", "authorKind": "agent"})
	mustCallTaskMCP(t, proto, meta, "task.note", values.Map{"body": "Agent update 2", "authorKind": "agent"})
	mustCallTaskMCP(t, proto, meta, "task.note", values.Map{"body": "Owner note", "authorKind": "owner"})

	headerText := func(ui *taskThreadUI) string {
		t.Helper()
		proj := proto.UI().Project(ui.screen)
		var out strings.Builder
		for _, n := range proj.Nodes() {
			if strings.Contains(n.ID, "outline-header") {
				if txt, ok := n.Props["text"].(string); ok {
					out.WriteString(txt)
					out.WriteString("\n")
				}
			}
		}
		return out.String()
	}
	unreadGutter := func(ui *taskThreadUI) string {
		t.Helper()
		proj := proto.UI().Project(ui.screen)
		for _, n := range proj.Nodes() {
			if n.Kind != "tree" {
				continue
			}
			type cell struct{ Glyph string }
			type row struct {
				Label   string
				Gutters []cell
			}
			if rows, ok := n.Props["nodes"]; ok {
				for _, r := range decodeTaskThreadProjection[[]row](t, rows) {
					if r.Label == "Read state task" && len(r.Gutters) >= 6 {
						var b strings.Builder
						for _, c := range r.Gutters[2:6] {
							b.WriteString(c.Glyph)
						}
						return b.String()
					}
				}
			}
		}
		return ""
	}

	ui := newTaskThreadUI(t, proto, values.Route{View: "work"})
	if got := headerText(ui); !strings.Contains(got, "Thread (3) · 2 unread") {
		t.Fatalf("header before open = %q, want 'Thread (3) · 2 unread'", got)
	}
	if got := unreadGutter(ui); got != "●↩3" {
		t.Fatalf("gutter before open = %q, want ●↩3", got)
	}

	// Opening the thread via z t marks unread agent notes read and refreshes the live outline on Esc.
	ui.keys(t, "z", "t")
	ui.requireRoute(t, "classic_task_threads", task.Ref())
	ui.keys(t, "esc")
	notes, err := store.TaskNotes(task.Ref().ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range notes {
		if n.Text("authorKind") == "agent" && strings.TrimSpace(n.Text("readAt")) == "" {
			t.Fatalf("agent note %s still missing readAt after task.openThread", n.ID)
		}
	}
	if got := headerText(ui); !strings.Contains(got, "Thread (3)") || strings.Contains(got, "unread") {
		t.Fatalf("header after open = %q, want 'Thread (3)' with no unread", got)
	}
	if got := unreadGutter(ui); got != "↩3" {
		t.Fatalf("gutter after open = %q, want ↩3", got)
	}

	// New unread agent note appears in both header and gutter, then clears on task.replyFollowUp (z r).
	mustCallTaskMCP(t, proto, meta, "task.note", values.Map{"body": "Agent update 3", "authorKind": "agent"})
	ui = newTaskThreadUI(t, proto, values.Route{View: "work"})
	if got := headerText(ui); !strings.Contains(got, "Thread (4) · 1 unread") {
		t.Fatalf("header before reply = %q, want 'Thread (4) · 1 unread'", got)
	}
	if got := unreadGutter(ui); got != "●↩4" {
		t.Fatalf("gutter before reply = %q, want ●↩4", got)
	}
	ui.keys(t, "z", "r", "o", "k", "enter")
	if got := headerText(ui); !strings.Contains(got, "Thread (5)") || strings.Contains(got, "unread") {
		t.Fatalf("header after reply = %q, want 'Thread (5)' with no unread", got)
	}
	if got := unreadGutter(ui); got != "↩5" {
		t.Fatalf("gutter after reply = %q, want ↩5", got)
	}
}

func TestTaskThreadBusyPaneDeliveryModes(t *testing.T) {
	store := openTaskThreadStore(t)
	ctrl := &busyThreadPaneControl{status: map[string]PaneLiveInfo{
		"busy": {Live: true, HookState: "running"},
	}}
	proto := NewPrototype(store, nil, WithPaneControl(ctrl))

	task := makeThreadRecord(t, proto, data.KindTask, values.Map{"title": "Busy pane task"})
	pane := makeThreadRecord(t, proto, data.KindPane, values.Map{"id": "busy", "title": "Busy worker", "task": task.Ref(), "runStatus": "running"})
	meta := serving.CallContext{PaneID: "orch", TaskID: task.Ref().ID}

	// Default follow-up against a busy (running) pane queues via mailbox instead of colliding with active turn.
	res := mustCallTaskMCP(t, proto, meta, "task.replyFollowUp", values.Map{"ref": task.Ref(), "message": "Please also check edge cases."})
	if len(ctrl.sends) != 0 {
		t.Fatalf("busy pane default follow-up called SendPane directly: %+v", ctrl.sends)
	}
	if res["queued"] != true || res["mode"] != "queue" || res["busyReason"] != "running" {
		t.Fatalf("busy pane default result = %+v", res)
	}
	if len(ctrl.notified) != 1 || ctrl.notified[0].ToPane != pane.Ref().ID {
		t.Fatalf("expected mailbox wake notification for busy pane, got %+v", ctrl.notified)
	}

	// Interactive follow-up against a busy pane also queues and surfaces a clear toast.
	ui := newTaskThreadUI(t, proto, values.Route{View: "work"})
	ui.keys(t, "z", "r", "w", "a", "i", "t", "enter")
	if len(ctrl.sends) != 0 {
		t.Fatalf("interactive busy pane follow-up sent directly: %+v", ctrl.sends)
	}
	notices := ui.screen.Notifications()
	if len(notices) == 0 || !strings.Contains(notices[len(notices)-1].Message, "queued follow-up for delivery when idle") {
		t.Fatalf("interactive busy pane toast = %+v, want queued notice", notices)
	}

	// Pending approval also counts as busy.
	ctrl.status["busy"] = PaneLiveInfo{Live: true, HookState: "idle", PendingCount: 1}
	resPending := mustCallTaskMCP(t, proto, meta, "task.replyFollowUp", values.Map{"ref": task.Ref(), "message": "After approval."})
	if len(ctrl.sends) != 0 || resPending["queued"] != true || resPending["busyReason"] != "awaiting approval" {
		t.Fatalf("pending approval result = %+v, sends = %+v", resPending, ctrl.sends)
	}

	// mode: "send" (and force: true) bypasses the busy check and sends immediately.
	ctrl.status["busy"] = PaneLiveInfo{Live: true, HookState: "running"}
	resForce := mustCallTaskMCP(t, proto, meta, "task.replyFollowUp", values.Map{"ref": task.Ref(), "message": "Urgent override.", "mode": "send"})
	if len(ctrl.sends) != 1 || !ctrl.sends[0].enter || resForce["queued"] != false || resForce["mode"] != "send" {
		t.Fatalf("mode=send result = %+v, sends = %+v", resForce, ctrl.sends)
	}

	// mode: "interrupt" sends Ctrl-C (enter=false) before delivering the prompt.
	resInterrupt := mustCallTaskMCP(t, proto, meta, "task.replyFollowUp", values.Map{"ref": task.Ref(), "message": "Stop and pivot.", "mode": "interrupt"})
	if len(ctrl.sends) != 3 || ctrl.sends[1].text != "\x03" || ctrl.sends[1].enter || !ctrl.sends[2].enter || !strings.Contains(ctrl.sends[2].text, "Stop and pivot.") {
		t.Fatalf("mode=interrupt sends = %+v", ctrl.sends)
	}
	if resInterrupt["interrupted"] != true || resInterrupt["mode"] != "interrupt" {
		t.Fatalf("mode=interrupt result = %+v", resInterrupt)
	}

	// Explicit mode: "queue" queues even when the pane is idle.
	ctrl.status["busy"] = PaneLiveInfo{Live: true, HookState: "idle"}
	resExplicitQueue := mustCallTaskMCP(t, proto, meta, "task.replyFollowUp", values.Map{"ref": task.Ref(), "message": "Queue for later.", "mode": "queue"})
	if len(ctrl.sends) != 3 || resExplicitQueue["queued"] != true || resExplicitQueue["mode"] != "queue" {
		t.Fatalf("explicit mode=queue result = %+v, sends = %+v", resExplicitQueue, ctrl.sends)
	}
}

func decodeTaskThreadProjection[T any](t *testing.T, value any) T {
	t.Helper()
	var out T
	if err := decodeJSONValue(value, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestTaskOutlineSpawnUsesDefaultHarnessAndTypedPrompt(t *testing.T) {
	store := openTaskThreadStore(t)
	cfgDir := t.TempDir()
	harnessesJSON := `{"default":"claude-fable","harnesses":{"claude-fable":{"label":"Claude (Fable 5.2)","command":["claude","--model","fable","--dangerously-skip-permissions"],"promptMode":"positional"}}}`
	if err := os.WriteFile(filepath.Join(cfgDir, "harnesses.json"), []byte(harnessesJSON), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.New(cfgDir)
	if err != nil {
		t.Fatal(err)
	}
	ctrl := &taskThreadPaneControl{status: make(map[string]PaneLiveInfo)}
	proto := NewConfiguredPrototype(store, nil, cfg, WithPaneControl(ctrl))
	t.Cleanup(proto.DetachConfig)

	task := makeThreadRecord(t, proto, data.KindTask, values.Map{"title": "Outline bug"})
	ui := newTaskThreadUI(t, proto, values.Route{View: "work"})
	ui.keys(t, "z", "s")
	titles := ui.pickerTitles(t)
	if len(titles) == 0 || !strings.Contains(titles[0], "claude-fable") {
		t.Fatalf("new agent picker label = %q, want resolved default harness claude-fable", titles)
	}
	ui.keys(t, "enter")
	for _, r := range "fix the bug" {
		key := string(r)
		if key == " " {
			key = "space"
		}
		next, _, _, err := proto.Step(ui.screen, values.KeyEvent{Key: key, Text: string(r)}, ui.target)
		if err != nil {
			t.Fatalf("type %q: %v", string(r), err)
		}
		ui.screen = next
	}
	ui.keys(t, "enter")

	if len(ctrl.spawned) != 1 {
		t.Fatalf("expected 1 spawned pane, got %+v", ctrl.spawned)
	}
	launch := ctrl.spawned[0]
	if launch.Harness != "claude-fable" {
		t.Fatalf("spawned harness = %q, want %q (not zsh)", launch.Harness, "claude-fable")
	}
	if !strings.Contains(launch.Prompt, "## New Message From The Owner\nfix the bug") {
		t.Fatalf("spawned prompt omitted typed text:\n%s", launch.Prompt)
	}
	if !strings.Contains(launch.Prompt, "task.note") {
		t.Fatalf("spawned prompt omitted task.note reply instructions:\n%s", launch.Prompt)
	}
	notes, err := store.TaskNotes(task.Ref().ID)
	if err != nil || len(notes) != 2 ||
		notes[0].Text("authorKind") != "owner" || notes[0].Text("body") != "fix the bug" ||
		notes[1].Text("authorKind") != "agent" || notes[1].Text("body") != "Dispatched to Outline bug" || notes[1].Text("readAt") != "" {
		t.Fatalf("thread notes = %+v, err = %v", notes, err)
	}
	cmd, _, delivered, err := daemon.ResolveHarnessLaunchWithModel(store, cfgDir, launch.Harness, launch.Model, "", launch.PaneID, "", launch.Prompt)
	if err != nil {
		t.Fatalf("ResolveHarnessLaunchWithModel: %v", err)
	}
	if !delivered || !strings.HasPrefix(cmd, "claude --model fable") || !strings.Contains(cmd, "fix the bug") {
		t.Fatalf("resolved launch cmd = %q (delivered=%v), want claude --model fable with prompt", cmd, delivered)
	}

	// Opt-out: disabling tasks.autoAgentNotes suppresses the automatic [agent] pickup note while keeping the owner note.
	uxGateSetSetting(t, proto, taskAutoAgentNotesSetting, false)
	quiet := makeThreadRecord(t, proto, data.KindTask, values.Map{"title": "Manual thread"})
	mustCallTaskMCP(t, proto, serving.CallContext{}, "task.sendToAgent", values.Map{
		"task": quiet.Ref().String(), "newPane": true, "prompt": "manual only",
	})
	quietNotes, err := store.TaskNotes(quiet.Ref().ID)
	if err != nil || len(quietNotes) != 1 || quietNotes[0].Text("authorKind") != "owner" || quietNotes[0].Text("body") != "manual only" {
		t.Fatalf("opt-out thread notes = %+v, err = %v", quietNotes, err)
	}
}
