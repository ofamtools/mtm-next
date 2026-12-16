package subsystems

import (
	"strings"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/serving"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestQuestionAskRecordsAndDispatches(t *testing.T) {
	store := openTaskThreadStore(t)
	ctrl := &taskThreadPaneControl{status: map[string]PaneLiveInfo{"live": {Live: true}}}
	proto := NewPrototype(store, nil, WithPaneControl(ctrl))
	task := makeThreadRecord(t, proto, data.KindTask, values.Map{"title": "Question task"})
	pane := makeThreadRecord(t, proto, data.KindPane, values.Map{"id": "live", "title": "Live worker", "task": task.Ref()})
	lane := makeThreadRecord(t, proto, data.KindLane, values.Map{"title": "Question lane"})
	meta := serving.CallContext{}

	sent := mustCallTaskMCP(t, proto, meta, "question.ask", values.Map{
		"task": task.Ref(), "pane": pane.Ref(), "lane": lane.Ref(), "prompt": "Why is the parser slow?",
	})
	if len(ctrl.sends) != 1 || ctrl.sends[0].pane != pane.Ref().ID || !strings.Contains(ctrl.sends[0].prompt, "Why is the parser slow?") {
		t.Fatalf("question.ask sent %+v", ctrl.sends)
	}
	question := values.Args(sent["question"].(values.Map))
	saved, err := store.Get((data.Record{Kind: data.KindQuestion, ID: question.String("id", "")}).Ref())
	if err != nil {
		t.Fatal(err)
	}
	if saved.Text("prompt") != "Why is the parser slow?" || saved.Text("status") != "open" {
		t.Fatalf("question = %+v", saved.Fields)
	}
	if ref, _ := saved.RefField("task"); ref.ID != task.Ref().ID {
		t.Fatalf("question task = %v", ref)
	}
	if ref, _ := saved.RefField("pane"); ref.ID != pane.Ref().ID {
		t.Fatalf("question pane = %v", ref)
	}
	created, err := store.RelatedRecords((data.Record{Kind: lane.Ref().Kind, ID: lane.Ref().ID}).Ref(), data.RelCreated, data.Outgoing)
	if err != nil || len(created) != 1 || created[0].ID != saved.ID {
		t.Fatalf("lane did not link the question: %v %v", created, err)
	}
	if decisions, _ := store.Query(data.Query{Kind: data.KindDecision}); len(decisions.Items) != 0 {
		t.Fatalf("question.ask created decisions: %+v", decisions.Items)
	}

	kept := mustCallTaskMCP(t, proto, meta, "question.ask", values.Map{"prompt": "Only record this", "dispatch": false})
	if len(ctrl.sends) != 1 || kept["dispatched"] != false {
		t.Fatalf("dispatch=false sent %+v: %+v", ctrl.sends, kept)
	}
}

func TestTurnSaveAsQuestionIsIdempotent(t *testing.T) {
	store := openTaskThreadStore(t)
	proto := NewPrototype(store, nil)
	task := makeThreadRecord(t, proto, data.KindTask, values.Map{"title": "Turn task"})
	pane := makeThreadRecord(t, proto, data.KindPane, values.Map{"title": "Agent", "task": task.Ref()})
	turn := makeThreadRecord(t, proto, data.KindTurn, values.Map{
		"title": "How does sync work?", "prompt": "How does sync work?", "response": "It copies changed rows.",
		"pane": pane.Ref(), "task": task.Ref(),
	})
	meta := serving.CallContext{}
	first := mustCallTaskMCP(t, proto, meta, "turn.saveAsQuestion", values.Map{"turn": turn.Ref()})
	second := mustCallTaskMCP(t, proto, meta, "turn.saveAsQuestion", values.Map{"turn": turn.Ref()})
	if first["created"] != true || second["created"] != false {
		t.Fatalf("created flags = %v, %v", first["created"], second["created"])
	}
	firstID := values.Args(first["question"].(values.Map)).String("id", "")
	if secondID := values.Args(second["question"].(values.Map)).String("id", ""); firstID == "" || firstID != secondID {
		t.Fatalf("saving twice made two questions: %q, %q", firstID, secondID)
	}
	questions, err := store.Query(data.Query{Kind: data.KindQuestion})
	if err != nil || len(questions.Items) != 1 {
		t.Fatalf("questions = %d, %v", len(questions.Items), err)
	}
	q := questions.Items[0]
	if q.Text("prompt") != "How does sync work?" || q.Text("answer") != "It copies changed rows." || q.Text("status") != "answered" {
		t.Fatalf("saved question = %+v", q.Fields)
	}
	if ref, _ := q.RefField("turn"); ref.ID != turn.Ref().ID {
		t.Fatalf("question turn = %v", ref)
	}
	if ref, _ := q.RefField("task"); ref.ID != task.Ref().ID {
		t.Fatalf("question task = %v", ref)
	}
}

func TestDecisionSubmitAnswersAndMailsPane(t *testing.T) {
	store := openTaskThreadStore(t)
	proto := NewPrototype(store, nil)
	pane := makeThreadRecord(t, proto, data.KindPane, values.Map{"title": "Asking agent"})
	decision := makeThreadRecord(t, proto, data.KindDecision, values.Map{"prompt": "Ship now?", "pane": pane.Ref()})
	meta := serving.CallContext{}
	mustCallTaskMCP(t, proto, meta, "decision.submit", values.Map{"decision": decision.Ref(), "answer": "ship"})
	saved, err := proto.records.Load(decision.Ref())
	if err != nil || saved.Field("answer").DisplayText() != "ship" || saved.Field("status").DisplayText() != "answered" {
		t.Fatalf("decision = %+v, %v", saved.Raw(), err)
	}
	inbox, err := proto.Messaging().Inbox(pane.Ref().ID, true)
	if err != nil || inbox.Len() != 1 {
		t.Fatalf("inbox = %d, %v", inbox.Len(), err)
	}
	question := makeThreadRecord(t, proto, data.KindQuestion, values.Map{"prompt": "Mine", "pane": pane.Ref()})
	if _, isErr, _ := callTaskMCP(t, proto, meta, "decision.submit", values.Map{"decision": question.Ref(), "answer": "x"}); !isErr {
		t.Fatal("decision.submit accepted a question")
	}
}
