package subsystems_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/serving"
	"ofam.dev/mtm-next/subsystems/values"
)

type fakePaneControl struct {
	spawned  []subsystems.PaneSpawnRequest
	sent     []string
	closed   []string
	notified []subsystems.MailNoticeData
}

func (f *fakePaneControl) SpawnPane(_ context.Context, req subsystems.PaneSpawnRequest) (subsystems.PaneSpawnOutcome, error) {
	f.spawned = append(f.spawned, req)
	return subsystems.PaneSpawnOutcome{
		Command:          "zsh",
		Prompt:           req.Prompt,
		OnDoneRegistered: !req.OnDone.Empty(),
	}, nil
}

func (f *fakePaneControl) SnapshotPane(_ context.Context, paneID string, lines int) (subsystems.PaneSnapshotData, error) {
	out := []string{"line-1", "line-2", "line-3"}
	if lines > 0 && len(out) > lines {
		out = out[len(out)-lines:]
	}
	return subsystems.PaneSnapshotData{Found: true, Lines: out, Cols: 120, Rows: 36}, nil
}

func (f *fakePaneControl) SendPane(_ context.Context, paneID, text string, enter bool) (int, error) {
	f.sent = append(f.sent, paneID+":"+text)
	if enter {
		return len(text) + 1, nil
	}
	return len(text), nil
}

func (f *fakePaneControl) PaneStatus(_ context.Context, paneID string) (subsystems.PaneLiveInfo, error) {
	return subsystems.PaneLiveInfo{Live: true, Cols: 120, Rows: 36, HookState: "idle"}, nil
}

func (f *fakePaneControl) ClosePane(_ context.Context, paneID string) error {
	f.closed = append(f.closed, paneID)
	return nil
}

func (f *fakePaneControl) NotifyMail(_ context.Context, notice subsystems.MailNoticeData) error {
	f.notified = append(f.notified, notice)
	return nil
}

func callMCPVerb(t *testing.T, proto *subsystems.Prototype, meta serving.CallContext, name string, args values.Map) values.Map {
	t.Helper()
	payload, err := json.Marshal(values.Map{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": values.Map{"name": name, "arguments": args},
	})
	if err != nil {
		t.Fatal(err)
	}
	raw := proto.Serving().HandleJSONWithContext(context.Background(), meta, payload)
	var resp struct {
		Result struct {
			Structured values.Map `json:"structuredContent"`
			IsError    bool       `json:"isError"`
			Content    []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
		Error *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatalf("%s decode: %v (%s)", name, err, raw)
	}
	if resp.Error != nil || resp.Result.IsError {
		t.Fatalf("%s failed: rpcErr=%+v result=%+v", name, resp.Error, resp.Result)
	}
	return resp.Result.Structured
}

func TestBucketADataAndLaneAndPaneVerbs(t *testing.T) {
	t.Parallel()
	store, err := data.OpenTestDB(filepath.Join(t.TempDir(), "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	ctrl := &fakePaneControl{}
	proto := subsystems.NewPrototype(store, nil, subsystems.WithPaneControl(ctrl))

	// data.schemas
	schemas := callMCPVerb(t, proto, serving.CallContext{}, "data.schemas", values.Map{"kind": "task"})
	if list, _ := schemas["schemas"].([]any); len(list) != 1 {
		t.Fatalf("data.schemas(task) = %+v", schemas)
	}

	// data.create + data.get + data.query + data.update + data.prop.*
	created := callMCPVerb(t, proto, serving.CallContext{}, "data.create", values.Map{
		"kind": "task", "fields": values.Map{"title": "Ship Wave 7", "workStatus": "open"},
	})
	taskID, _ := created["id"].(string)
	if taskID == "" {
		t.Fatalf("data.create missing top-level id: %+v", created)
	}

	got := callMCPVerb(t, proto, serving.CallContext{}, "data.get", values.Map{"kind": "task", "id": taskID})
	if got["title"] != "Ship Wave 7" {
		t.Fatalf("data.get = %+v", got)
	}

	queried := callMCPVerb(t, proto, serving.CallContext{}, "data.query", values.Map{"kind": "task", "q": "Wave 7"})
	if items, _ := queried["items"].([]any); len(items) != 1 {
		t.Fatalf("data.query = %+v", queried)
	}

	updated := callMCPVerb(t, proto, serving.CallContext{}, "data.update", values.Map{
		"kind": "task", "id": taskID, "fields": values.Map{"title": "Ship Wave 7 Phase 1"},
	})
	if updated["title"] != "Ship Wave 7 Phase 1" {
		t.Fatalf("data.update = %+v", updated)
	}

	toggled := callMCPVerb(t, proto, serving.CallContext{}, "data.prop.toggle", values.Map{
		"kind": "task", "id": taskID, "prop": "starStatus",
	})
	if rec, _ := toggled["record"].(values.Map); rec["starStatus"] != "starred" {
		t.Fatalf("data.prop.toggle = %+v", toggled)
	}

	setRes := callMCPVerb(t, proto, serving.CallContext{}, "data.prop.set", values.Map{
		"kind": "task", "id": taskID, "prop": "priority", "value": "P1",
	})
	if setRes["changeSet"] == nil {
		t.Fatalf("data.prop.set missing changeSet: %+v", setRes)
	}

	cycled := callMCPVerb(t, proto, serving.CallContext{}, "data.prop.cycle", values.Map{
		"kind": "task", "id": taskID, "prop": "priority", "values": []string{"P1", "P2", "P3"},
	})
	if rec, _ := cycled["record"].(values.Map); rec["fields"].(values.Map)["priority"] != "P2" {
		t.Fatalf("data.prop.cycle = %+v", cycled)
	}

	// data.undo
	csNum := int(setRes["changeSet"].(values.Map)["number"].(float64))
	undone := callMCPVerb(t, proto, serving.CallContext{}, "data.undo", values.Map{"changeSet": csNum})
	if results, _ := undone["results"].([]any); len(results) != 1 {
		t.Fatalf("data.undo = %+v", undone)
	}

	// lane.start + lane.update + lane.log + lane.attach + data.relate/related/unrelate + data.suggest_command
	pane, err := proto.Records().Create("pane", values.Map{"title": "Orchestrator", "task": values.Ref{Kind: "task", ID: taskID}})
	if err != nil {
		t.Fatal(err)
	}
	meta := serving.CallContext{PaneID: pane.Ref().ID, TaskID: taskID}

	laneRes := callMCPVerb(t, proto, meta, "lane.start", values.Map{"title": "Transport parity", "status": "running"})
	laneID := laneRes["lane"].(values.Map)["id"].(string)
	if laneRes["claim"] == nil {
		t.Fatalf("lane.start did not auto-claim pane: %+v", laneRes)
	}

	updLane := callMCPVerb(t, proto, meta, "lane.update", values.Map{"lane": laneID, "status": "review", "summary": "Ready"})
	if updLane["lane"].(values.Map)["fields"].(values.Map)["laneStatus"] != "review" {
		t.Fatalf("lane.update = %+v", updLane)
	}

	logRes := callMCPVerb(t, proto, meta, "lane.log", values.Map{"lane": laneID, "text": "Tests green"})
	if logRes["note"] == nil || logRes["relation"] == nil {
		t.Fatalf("lane.log = %+v", logRes)
	}

	doc, err := proto.Records().Create("document", values.Map{"title": "Design doc"})
	if err != nil {
		t.Fatal(err)
	}
	att := callMCPVerb(t, proto, meta, "lane.attach", values.Map{"lane": laneID, "kind": "document", "id": doc.Ref().ID})
	if att["relation"] == nil {
		t.Fatalf("lane.attach = %+v", att)
	}

	callMCPVerb(t, proto, meta, "data.relate", values.Map{"from": "lane:" + laneID, "relation": "track", "to": "task:" + taskID})
	related := callMCPVerb(t, proto, meta, "data.related", values.Map{"kind": "lane", "id": laneID, "relation": "track", "direction": "out"})
	if rels, _ := related["relations"].([]any); len(rels) != 1 {
		t.Fatalf("data.related = %+v", related)
	}
	callMCPVerb(t, proto, meta, "data.unrelate", values.Map{"from": "lane:" + laneID, "relation": "track", "to": "task:" + taskID})

	cmdRes := callMCPVerb(t, proto, meta, "data.suggest_command", values.Map{"title": "Run tests", "command": "go test ./..."})
	if cmdRes["command"].(values.Map)["fields"].(values.Map)["status"] != "pending" {
		t.Fatalf("data.suggest_command = %+v", cmdRes)
	}

	// pane.deprecate + pane.undeprecate + pane.close
	dep := callMCPVerb(t, proto, meta, "pane.deprecate", values.Map{"pane": pane.Ref().ID})
	if dep["pane"].(values.Map)["fields"].(values.Map)["paneState"] != "deprecated" {
		t.Fatalf("pane.deprecate = %+v", dep)
	}
	undep := callMCPVerb(t, proto, meta, "pane.undeprecate", values.Map{"pane": pane.Ref().ID})
	if undep["pane"].(values.Map)["fields"].(values.Map)["paneState"] != "" {
		t.Fatalf("pane.undeprecate = %+v", undep)
	}
	closed := callMCPVerb(t, proto, meta, "pane.close", values.Map{"pane": pane.Ref().ID})
	if closed["closed"] != true || len(ctrl.closed) != 1 {
		t.Fatalf("pane.close = %+v closed=%v", closed, ctrl.closed)
	}
}

func TestBucketBMessagingPanesRefinerConfigQueue(t *testing.T) {
	t.Parallel()
	store, err := data.OpenTestDB(filepath.Join(t.TempDir(), "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	ctrl := &fakePaneControl{}
	proto := subsystems.NewPrototype(store, nil, subsystems.WithPaneControl(ctrl))

	// Messaging: agent.send -> agent.inbox -> agent.reply -> agent.ack
	pA, _ := proto.Records().Create("pane", values.Map{"title": "Pane A"})
	pB, _ := proto.Records().Create("pane", values.Map{"title": "Pane B"})
	metaA := serving.CallContext{PaneID: pA.Ref().ID}
	metaB := serving.CallContext{PaneID: pB.Ref().ID}

	sent := callMCPVerb(t, proto, metaA, "agent.send", values.Map{
		"to": pB.Ref().ID, "msgKind": "request", "body": "Please review",
	})
	if sent["notified"] != true || len(ctrl.notified) != 1 {
		t.Fatalf("agent.send = %+v notified=%v", sent, ctrl.notified)
	}
	msgID := sent["message"].(values.Map)["id"].(string)

	inbox := callMCPVerb(t, proto, metaB, "agent.inbox", values.Map{})
	if msgs, _ := inbox["messages"].([]any); len(msgs) != 1 {
		t.Fatalf("agent.inbox = %+v", inbox)
	}

	reply := callMCPVerb(t, proto, metaB, "agent.reply", values.Map{"id": msgID, "body": "Approved"})
	if reply["notified"] != true {
		t.Fatalf("agent.reply = %+v", reply)
	}

	acked := callMCPVerb(t, proto, metaB, "agent.ack", values.Map{"id": msgID})
	if list, _ := acked["acked"].([]any); len(list) != 1 {
		t.Fatalf("agent.ack = %+v", acked)
	}

	// Panes: pane.spawn, pane.snapshot, pane.send, pane.status
	spawned := callMCPVerb(t, proto, metaA, "pane.spawn", values.Map{
		"title":   "Worker",
		"harness": "zsh",
		"prompt":  "hello",
		"onDone":  values.Map{"notifyPane": pA.Ref().ID},
	})
	if spawned["spawned"] != true || spawned["onDoneRegistered"] != true {
		t.Fatalf("pane.spawn = %+v", spawned)
	}
	workerID := spawned["pane"].(values.Map)["id"].(string)

	snap := callMCPVerb(t, proto, metaA, "pane.snapshot", values.Map{"pane": workerID, "lines": 2})
	if lines, _ := snap["lines"].([]any); len(lines) != 2 {
		t.Fatalf("pane.snapshot = %+v", snap)
	}
	sendRes := callMCPVerb(t, proto, metaA, "pane.send", values.Map{"pane": workerID, "text": "ls"})
	if sendRes["sent"] != float64(3) {
		t.Fatalf("pane.send = %+v", sendRes)
	}
	statusRes := callMCPVerb(t, proto, metaA, "pane.status", values.Map{"pane": workerID})
	if rt, _ := statusRes["runtime"].(values.Map); rt["live"] != true {
		t.Fatalf("pane.status = %+v", statusRes)
	}

	// Config: config.defaults, config.sources
	defs := callMCPVerb(t, proto, metaA, "config.defaults", values.Map{"kind": "settings"})
	if items, _ := defs["items"].([]any); len(items) == 0 {
		t.Fatalf("config.defaults(settings) = %+v", defs)
	}
	sources := callMCPVerb(t, proto, metaA, "config.sources", nil)
	if list, _ := sources["sources"].([]any); len(list) == 0 {
		t.Fatalf("config.sources = %+v", sources)
	}

	// Queue: task.queue
	qTask, err := proto.Records().Create("task", values.Map{
		"title": "Queued work", "forAgent": true, "agentStatus": "queued",
	})
	if err != nil {
		t.Fatal(err)
	}
	queueRes := callMCPVerb(t, proto, metaA, "task.queue", values.Map{"status": "queued"})
	if queueRes["count"] != float64(1) {
		t.Fatalf("task.queue = %+v (task=%s)", queueRes, qTask.Ref())
	}

	// Refiner: refiner.run (subtree dispatch via subsystems/refiner) + refiner.propose + refiner.approve_queue
	rawTask, err := proto.Records().Create("task", values.Map{"title": "Rough idea"})
	if err != nil {
		t.Fatal(err)
	}
	dispatched := callMCPVerb(t, proto, metaA, "refiner.run", values.Map{
		"roots":      []string{rawTask.Ref().String()},
		"prompt":     "Refine into crisp task",
		"targetPane": pB.Ref().ID,
	})
	propRef, _ := dispatched["ref"].(values.Map)
	if propRef["kind"] != "refinement" {
		t.Fatalf("refiner.run = %+v", dispatched)
	}
	propRefStr := propRef["kind"].(string) + ":" + propRef["id"].(string)

	proposed := callMCPVerb(t, proto, metaB, "refiner.propose", values.Map{
		"proposal": propRefStr,
		"rewrites": []values.Map{{
			"originals": []string{rawTask.Ref().String()},
			"fields":    values.Map{"title": "Crisp refined task"},
		}},
	})
	if proposed["status"] != "pending_review" {
		t.Fatalf("refiner.propose = %+v", proposed)
	}

	approved := callMCPVerb(t, proto, metaA, "refiner.approve_queue", values.Map{"proposal": propRefStr})
	if approved["status"] != "approved" || approved["queued"] == nil {
		t.Fatalf("refiner.approve_queue = %+v", approved)
	}

	// Refiner deny & leave_raw
	rawTask2, _ := proto.Records().Create("task", values.Map{"title": "Keep raw", "readiness": "raw"})
	callMCPVerb(t, proto, metaA, "refiner.leave_raw", values.Map{"sources": []string{rawTask2.Ref().ID}})

	dispatched2 := callMCPVerb(t, proto, metaA, "refiner.run", values.Map{
		"roots": []string{rawTask2.Ref().String()}, "prompt": "Test deny", "targetPane": pB.Ref().ID,
	})
	p2Ref := dispatched2["ref"].(values.Map)
	denied := callMCPVerb(t, proto, metaA, "refiner.deny", values.Map{
		"proposal": p2Ref["kind"].(string) + ":" + p2Ref["id"].(string),
		"reason":   "not needed",
	})
	if denied["status"] != "rejected" {
		t.Fatalf("refiner.deny = %+v", denied)
	}
}
