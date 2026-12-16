package subsystems

import (
	"errors"
	"strings"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/values"
)

// inlineChat opens a task list beside a composer that follows its selection.
// The page has no record of its own, so a send reaches a task only through
// the draft's recipient.
func inlineChat(t *testing.T, w conversationWorld) *taskThreadUI {
	t.Helper()
	cfg := values.PageConfig{ID: "inline-chat", Focus: "chat", Regions: []values.RegionConfig{
		{ID: "tasks", Title: "Tasks", Kind: values.RegionList, ViewKey: "list", Source: values.SourceConfig{From: values.SourceQuery, Kind: data.KindTask}},
		{ID: "chat", Title: "Chat", Kind: values.RegionDetail, ViewKey: "composer", Follows: "tasks", Source: values.SourceConfig{From: values.SourceRecord},
			ViewParams: values.Map{
				"submitVerb":          "conversation.reply",
				"submitArgs":          values.Map{"message": "$step.input", "ref": "$step.recipient"},
				"showRecipient":       true,
				"recipientAgentField": "agentDispatchedPane",
			}},
	}}
	page, err := w.proto.UI().Preview(w.proto.reader, cfg, values.Route{View: "inline-chat"})
	if err != nil {
		t.Fatal(err)
	}
	ui := &taskThreadUI{proto: w.proto, screen: w.proto.UI().Mount(page), target: values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 120, Height: 30}}}
	ui.frame(t)
	return ui
}

func (ui *taskThreadUI) selectTask(t *testing.T, task values.Ref) string {
	t.Helper()
	id := ui.screen.Top().Page().Route().Key() + "/tasks"
	ui.screen = ui.screen.UpdateRegion(id, func(r values.Region) values.Region {
		r = r.Move(values.Motion{Direction: values.DirTop, Unit: values.UnitEdge})
		for range r.Nav().Items().Len() {
			if rec, _ := r.Selected(); rec.Ref() == task {
				break
			}
			r = r.Move(values.Motion{Direction: values.DirDown, Unit: values.UnitItem})
		}
		return r
	})
	return ui.frame(t)
}

func (ui *taskThreadUI) draft(t *testing.T) values.TextInput {
	t.Helper()
	input, ok := ui.region(t, "chat").Input()
	if !ok {
		t.Fatal("the composer has no input")
	}
	return input
}

func TestInlineComposerWritesToTheFollowedTask(t *testing.T) {
	w := newConversationWorld(t)
	w.ctrl.status[w.pane.Ref().ID] = PaneLiveInfo{Live: true, HookState: "idle"}
	if _, err := w.task.Set("agentDispatchedPane", w.pane.Ref()); err != nil {
		t.Fatal(err)
	}
	other := makeThreadRecord(t, w.proto, data.KindTask, values.Map{"title": "Parser task"})
	ui := inlineChat(t, w)

	requireFrame(t, ui.selectTask(t, w.task.Ref()), []string{"To Retry pane on Retry task"}, nil)
	ui.keys(t, strings.Split("for retry", "")...)
	requireFrame(t, ui.selectTask(t, other.Ref()), []string{"To a new agent on Parser task"}, []string{"for retry"})
	if d := ui.draft(t); d.Value() != "" || d.Recipient() != other.Ref() {
		t.Fatalf("the parser task shows %q written to %s", d.Value(), d.Recipient())
	}

	ui.keys(t, strings.Split("for parser", "")...)
	w.ctrl.spawnErr = errors.New("no room for an agent")
	ui.keys(t, "enter")
	if d := ui.draft(t); d.Value() != "for parser" {
		t.Fatalf("a failed send left %q, want the text kept", d.Value())
	}

	w.ctrl.spawnErr = nil
	ui.keys(t, "enter")
	if len(w.ctrl.spawned) != 1 || !strings.Contains(w.ctrl.spawned[0].Prompt, "for parser") || w.ctrl.spawned[0].TaskID != other.Ref().ID {
		t.Fatalf("spawned %+v, want one agent on the parser task", w.ctrl.spawned)
	}
	if d := ui.draft(t); d.Value() != "" {
		t.Fatalf("a sent draft left %q", d.Value())
	}

	ui.selectTask(t, w.task.Ref())
	if d := ui.draft(t); d.Value() != "for retry" || d.Recipient() != w.task.Ref() {
		t.Fatalf("returning to the retry task shows %q written to %s", d.Value(), d.Recipient())
	}
	ui.keys(t, "enter")
	if len(w.ctrl.sends) != 1 || w.ctrl.sends[0].pane != w.pane.Ref().ID || !strings.Contains(w.ctrl.sends[0].prompt, "for retry") {
		t.Fatalf("sent %+v, want the retry text in the retry pane", w.ctrl.sends)
	}
	for _, note := range ui.screen.Notifications() {
		if leaked := rawRef.FindString(note.Message); leaked != "" || strings.Contains(note.Message, w.pane.Ref().ID) {
			t.Errorf("notice %q shows a raw reference", note.Message)
		}
	}
}
