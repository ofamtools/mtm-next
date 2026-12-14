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

	"ofam.dev/mtm-next/data"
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
	ctrl := &taskThreadPaneControl{status: map[string]PaneLiveInfo{"live": {Live: true}}}
	proto := NewPrototype(store, nil, WithPaneControl(ctrl))
	pane, err := proto.records.Create(data.KindPane, values.Map{"id": "live", "title": "Live worker"})
	if err != nil {
		t.Fatal(err)
	}
	task, err := proto.records.Create(data.KindTask, values.Map{
		"title": "Picker task", "defaultDir": "/work", "defaultHarness": "agent", "agentDispatchedPane": pane.Ref(),
	})
	if err != nil {
		t.Fatal(err)
	}
	page, err := proto.UI().Open(task.Route("show"))
	if err != nil {
		t.Fatal(err)
	}
	size := values.Size{Width: 120, Height: 35}
	screen := values.NewScreen(page, "", size)
	key := func(k string) {
		t.Helper()
		var err error
		screen, _, _, err = proto.Step(screen, values.KeyEvent{Key: k, Text: k}, values.RenderTarget{Surface: values.SurfaceText, Size: size})
		if err != nil {
			t.Fatal(err)
		}
	}
	pickerTitles := func(want ...string) {
		t.Helper()
		top := screen.Top().Page()
		region, _ := top.FocusedRegion()
		var found []string
		for _, row := range region.Nav().Items().Items() {
			found = append(found, row.Title())
		}
		if top.Route().View != "modal.picker" || !slices.Equal(found, want) {
			t.Fatalf("picker view %q rows = %q, want %q", top.Route().View, found, want)
		}
	}
	key("z")
	key("s")
	pickerTitles("+ New agent pane (agent · /work)", "Live worker · current pane")
	key("esc")

	key("z")
	key("r")
	key("x")
	key("enter")
	pickerTitles("Reply in existing pane (Live worker)", "Send to new pane (agent · /work)")
	key("enter")
	if len(ctrl.sends) != 1 || ctrl.sends[0].pane != "live" || !strings.Contains(ctrl.sends[0].prompt, "## New Message From The Owner\nx") {
		t.Fatalf("picker did not submit the follow-up: %+v", ctrl.sends)
	}
}
