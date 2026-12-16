package subsystems

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/values"
)

// rawRef matches a record reference printed where a title belongs.
var rawRef = regexp.MustCompile(`\b(task|topic|turn|lane|pane|project|pipeline\.\w+|checklist|context|document|note|question|concept|pr|branch|worktree|agent\.profile|activity\.event|change):?/?[0-9a-f]{8,}\b`)

type conversationWorld struct {
	store             *data.Store
	proto             *Prototype
	ctrl              *taskThreadPaneControl
	task, pane, topic values.Record
	turns             []values.Record
}

// newConversationWorld seeds a task whose pane took two turns on one topic,
// the last of them with a session log.
func newConversationWorld(t *testing.T) conversationWorld {
	t.Helper()
	store := openTaskThreadStore(t)
	ctrl := &taskThreadPaneControl{status: make(map[string]PaneLiveInfo)}
	w := conversationWorld{store: store, ctrl: ctrl, proto: NewPrototype(store, nil, WithPaneControl(ctrl))}
	log := filepath.Join(t.TempDir(), "s1.jsonl")
	start := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	at := func(seconds int) string {
		return start.Add(time.Duration(seconds) * time.Second).Format(time.RFC3339Nano)
	}
	lines := []string{
		fmt.Sprintf(`{"type":"user","timestamp":%q,"message":{"role":"user","content":"Rework the retry loop"}}`, at(60)),
		fmt.Sprintf(`{"type":"assistant","timestamp":%q,"message":{"role":"assistant","content":[{"type":"thinking","thinking":"The loop never backs off"}]}}`, at(61)),
		fmt.Sprintf(`{"type":"assistant","timestamp":%q,"message":{"role":"assistant","content":[{"type":"tool_use","name":"Bash","input":{"command":"go test ./retry"}}]}}`, at(62)),
		fmt.Sprintf(`{"type":"attachment","timestamp":%q,"attachment":{"type":"queued_command","prompt":"Keep the jitter"}}`, at(63)),
		fmt.Sprintf(`{"type":"assistant","timestamp":%q,"message":{"role":"assistant","content":[{"type":"text","text":"Backoff is in place"}]}}`, at(64)),
	}
	if err := os.WriteFile(log, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	w.task = makeThreadRecord(t, w.proto, data.KindTask, values.Map{"title": "Retry task"})
	w.pane = makeThreadRecord(t, w.proto, data.KindPane, values.Map{"title": "Retry pane", "task": w.task.Ref(), "transcriptPath": log, "sessionId": "s1", "harness": "claude-opus", "cwd": "/work/retry"})
	for i, turn := range []values.Map{
		{"prompt": "Find the retry bug", "response": "It is the loop", "startedAt": at(0), "endedAt": at(5), "sessionId": "s0"},
		{"prompt": "Rework the retry loop", "response": "Backoff is in place", "startedAt": at(60), "endedAt": at(64), "sessionId": "s1"},
	} {
		turn["title"], turn["pane"], turn["topic"] = fmt.Sprintf("Turn %d", i+1), w.pane.Ref(), "Retry backoff"
		w.turns = append(w.turns, makeThreadRecord(t, w.proto, data.KindTurn, turn))
	}
	topics, err := w.proto.reader.Query(values.QuerySpec{Kind: "topic"})
	if err != nil || topics.Len() != 1 {
		t.Fatalf("two turns with one topic label made %d topics: %v", topics.Len(), err)
	}
	w.topic, _ = topics.First()
	return w
}

func (w conversationWorld) turnOff(t *testing.T, setting string) {
	t.Helper()
	rec, err := w.proto.config.Load(values.Ref{Kind: "setting", ID: setting})
	if err == nil {
		_, err = rec.Set("value", false)
	}
	if err != nil {
		t.Fatal(err)
	}
}

func (w conversationWorld) open(t *testing.T, route values.Route) *taskThreadUI {
	t.Helper()
	ui := newTaskThreadUI(t, w.proto, route)
	ui.target.Size = values.Size{Width: 140, Height: 42}
	return ui
}

func (ui *taskThreadUI) frame(t *testing.T) string {
	t.Helper()
	next, frame, _, err := ui.proto.Step(ui.screen, values.LayoutEvent{}, ui.target)
	if err != nil {
		t.Fatal(err)
	}
	ui.screen = next
	text := frame.String()
	if leaked := rawRef.FindString(text); leaked != "" {
		t.Errorf("the page shows the raw reference %q:\n%s", leaked, text)
	}
	return text
}

func requireFrame(t *testing.T, frame string, present, absent []string) {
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

func TestActivityLedger(t *testing.T) {
	w := newConversationWorld(t)
	gone := makeThreadRecord(t, w.proto, data.KindTask, values.Map{"title": "Old spike"})
	if _, err := gone.Archive(); err != nil {
		t.Fatal(err)
	}
	ui := w.open(t, values.Route{View: "activity_ledger"})
	closed := ui.frame(t)
	requireFrame(t, closed, []string{"[PROMPT]", "Rework the retry loop", "Find the retry bug", "[DESTRUCT]", "Old spike"}, []string{"[REASON]", "[TOOL]", "[REPLY]"})

	for ui.region(t, "ledger"); ; ui.keys(t, "j") {
		if rec, _ := ui.region(t, "ledger").Selected(); rec.Ref() == w.turns[1].Ref() {
			break
		}
	}
	ui.keys(t, "t")
	opened := ui.frame(t)
	requireFrame(t, opened, []string{"[REASON]", "The loop never backs off", "[TOOL]", "Bash: go test ./retry", "[STEER]", "Keep the jitter", "[REPLY]", "Backoff is in place"}, nil)
	order := []string{"[REASON]", "[TOOL]", "[STEER]", "[REPLY]"}
	for i := 1; i < len(order); i++ {
		if strings.Index(opened, order[i-1]) > strings.Index(opened, order[i]) {
			t.Errorf("%s comes after %s:\n%s", order[i-1], order[i], opened)
		}
	}

	for setting, badge := range map[string]string{"activity.showReasoning": "[REASON]", "activity.showTools": "[TOOL]", "activity.showSteering": "[STEER]", "activity.showDestructive": "[DESTRUCT]"} {
		w.turnOff(t, setting)
		off := w.open(t, values.Route{View: "activity_ledger", Ref: nil})
		for range 5 {
			if rec, _ := off.region(t, "ledger").Selected(); rec.Ref() == w.turns[1].Ref() {
				break
			}
			off.keys(t, "j")
		}
		off.keys(t, "t")
		requireFrame(t, off.frame(t), []string{"[PROMPT]", "[REPLY]"}, []string{badge})
	}
}

func TestTopicsPage(t *testing.T) {
	w := newConversationWorld(t)
	blank := conversationWorld{proto: NewPrototype(openTaskThreadStore(t), nil)}
	requireFrame(t, blank.open(t, values.Route{View: "topics"}).frame(t), []string{"No topics yet"}, nil)

	ui := w.open(t, values.Route{View: "topics"})
	requireFrame(t, ui.frame(t), []string{"Retry backoff (2)"}, []string{"Find the retry bug"})

	ui.keys(t, "z", "o")
	requireFrame(t, ui.frame(t), []string{"Retry pane (2)", "Find the retry bug", "Rework the retry loop"}, nil)

	ui.keys(t, "space")
	ui.pick(t, "○ Parked")
	w.requireTopicStatus(t, "parked")
	ui.keys(t, "X")
	w.requireTopicStatus(t, "dead")
	ui.keys(t, "x")
	w.requireTopicStatus(t, "resolved")
	if turns, err := w.proto.reader.Related(w.topic.Ref(), "turn"); err != nil || len(turns) != 2 {
		t.Fatalf("a resolved topic kept %d turns: %v", len(turns), err)
	}
}

func (w conversationWorld) requireTopicStatus(t *testing.T, want string) {
	t.Helper()
	rec, err := w.proto.reader.Load(w.topic.Ref())
	if err != nil {
		t.Fatal(err)
	}
	if got := rec.Field("topicStatus").DisplayText(); got != want {
		t.Fatalf("topicStatus = %q, want %q", got, want)
	}
}

func TestTaskDrawer(t *testing.T) {
	w := newConversationWorld(t)
	makeThreadRecord(t, w.proto, data.KindLane, values.Map{"title": "Retry lane", "task": w.task.Ref()})
	if _, _, err := w.proto.records.AppendTaskNote(data.AppendTaskNoteInput{TaskID: w.task.Ref().ID, Body: "Check the jitter", AuthorKind: "owner"}, "test"); err != nil {
		t.Fatal(err)
	}
	rows := []string{"Lanes", "[LANE]", "Retry lane", "Notes", "[NOTE]", "Check the jitter", "Activity", "[PROMPT]", "Find the retry bug"}
	for _, view := range []string{"outline", "work"} {
		t.Run(view, func(t *testing.T) {
			ui := w.open(t, values.Route{View: view, Params: values.Map{"kind": "task"}})
			before := ui.frame(t)
			requireFrame(t, before, []string{"Retry task"}, []string{"[NOTE]"})
			ui.keys(t, "t")
			requireFrame(t, ui.frame(t), rows, nil)
			ui.keys(t, "j")
			if rec, _ := ui.region(t, "tasks").Selected(); rec.Kind() == data.KindTask {
				t.Fatalf("j did not move into the drawer: %v", rec.Ref())
			}
			ui.keys(t, "t")
			requireFrame(t, ui.frame(t), []string{"Retry task"}, []string{"[NOTE]"})
		})
	}
	guarded := w.open(t, values.Route{View: "outline", Params: values.Map{"kind": "task"}})
	guarded.keys(t, "t")
	var row values.Record
	for range 6 {
		guarded.keys(t, "j")
		row, _ = guarded.region(t, "tasks").Selected()
		if row.Kind() != data.KindTask && row.Kind() != "group" {
			break
		}
	}
	before, err := w.proto.reader.Load(row.Ref())
	if err != nil || row.Kind() == data.KindTask || row.Kind() == "group" {
		t.Fatalf("selected %v, want a drawer row: %v", row.Ref(), err)
	}
	guarded.keys(t, "x", "K", "J", ">", "<", "D")
	after, err := w.proto.reader.Load(row.Ref())
	if err != nil || fmt.Sprint(after.Field("updatedAt").Value) != fmt.Sprint(before.Field("updatedAt").Value) {
		t.Fatalf("outline keys changed the linked %s: %v", row.Kind(), err)
	}

	// Opt-out tasks.drawer.grouped=false removes section headers while keeping drawer records.
	w.turnOff(t, "tasks.drawer.grouped")
	flatUI := w.open(t, values.Route{View: "outline", Params: values.Map{"kind": "task"}})
	flatUI.keys(t, "t")
	requireFrame(t, flatUI.frame(t), []string{"[LANE]", "Retry lane", "[NOTE]", "Check the jitter"}, []string{"Lanes", "Activity"})

	w.turnOff(t, "tasks.inlineNoteThreads")
	ui := w.open(t, values.Route{View: "outline", Params: values.Map{"kind": "task"}})
	ui.keys(t, "t")
	requireFrame(t, ui.frame(t), []string{"Retry task"}, []string{"[NOTE]"})
}

func TestConversationPortal(t *testing.T) {
	w := newConversationWorld(t)
	for _, subject := range []values.Record{w.task, w.topic, w.turns[1]} {
		t.Run(subject.Kind(), func(t *testing.T) {
			ui := w.open(t, values.Route{View: "conversation_portal", Ref: new(subject.Ref())})
			requireFrame(t, ui.frame(t), []string{"Rework the retry loop", "[REPLY]", "Backoff is in place", "Write to the agent", "Retry pane", "◇ Retry backoff"}, nil)
		})
	}
}

func TestConversationArtifacts(t *testing.T) {
	w := newConversationWorld(t)
	doc := makeThreadRecord(t, w.proto, "document", values.Map{"title": "Backoff notes"})
	if _, err := doc.Relate("spawnedBy", w.turns[1].Ref()); err != nil {
		t.Fatal(err)
	}
	route := values.Route{View: "conversation_portal", Ref: new(w.turns[1].Ref())}
	requireFrame(t, w.open(t, route).frame(t), []string{"[DOC]", "Backoff notes"}, nil)
	w.turnOff(t, "activity.showArtifacts")
	requireFrame(t, w.open(t, route).frame(t), []string{"[REPLY]"}, []string{"[DOC]"})
}

func TestConversationSendToLivePane(t *testing.T) {
	for _, tt := range []struct {
		name, state, toast string
		sends              int
	}{{"idle", "idle", "Sent to Retry pane", 1}, {"busy", "working", "Queued for Retry pane", 0}} {
		t.Run(tt.name, func(t *testing.T) {
			w := newConversationWorld(t)
			w.ctrl.status[w.pane.Ref().ID] = PaneLiveInfo{Live: true, HookState: tt.state}
			ui := w.open(t, values.Route{View: "conversation_portal", Ref: new(w.topic.Ref())})
			ui.keys(t, "r", "o", "k", "enter")
			if len(w.ctrl.spawned) != 0 || len(w.ctrl.sends) != tt.sends {
				t.Fatalf("spawned %d and sent %d, want 0 and %d: %+v", len(w.ctrl.spawned), len(w.ctrl.sends), tt.sends, ui.screen.Notifications())
			}
			if tt.sends == 1 && !strings.Contains(w.ctrl.sends[0].prompt, "ok") {
				t.Errorf("sent %q", w.ctrl.sends[0].prompt)
			}
			if notes := ui.screen.Notifications(); len(notes) == 0 || notes[len(notes)-1].Message != tt.toast {
				t.Errorf("notices = %+v, want %q", notes, tt.toast)
			}
		})
	}
}

func TestConversationSend(t *testing.T) {
	w := newConversationWorld(t)
	for _, subject := range []values.Record{w.topic, w.turns[1]} {
		t.Run("new agent for "+subject.Kind(), func(t *testing.T) {
			ui := w.open(t, values.Route{View: "conversation_portal", Ref: new(subject.Ref())})
			ui.keys(t, "r")
			ui.keys(t, strings.Split("go on", "")...)
			ui.keys(t, "enter")
			if len(w.ctrl.spawned) == 0 {
				t.Fatalf("nothing was spawned: %+v", ui.screen.Notifications())
			}
			spawned := w.ctrl.spawned[len(w.ctrl.spawned)-1]
			requireFrame(t, spawned.Prompt, []string{"Rework the retry loop", "Backoff is in place", "go on"}, nil)
			if spawned.Harness != "claude-opus" {
				t.Errorf("spawned %q, want the harness of the last pane", spawned.Harness)
			}
			if input, ok := ui.region(t, "prompt").Input(); !ok || input.Value() != "" {
				t.Errorf("the prompt box was not cleared")
			}
		})
	}
}
