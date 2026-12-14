package subsystems

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/actions"
	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/serving"
	"ofam.dev/mtm-next/subsystems/values"
)

func newTaskMCPPhase2Prototype(t *testing.T) (*Prototype, *data.Store) {
	t.Helper()
	store, err := data.OpenTestDB(filepath.Join(t.TempDir(), "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	proto := NewPrototype(store, nil)
	for _, spec := range taskMCPPhase2VerbSpecs() {
		if _, err := proto.catalog.Open().RegisterVerb(spec); err != nil {
			t.Fatalf("RegisterVerb(%s): %v", spec.ID, err)
		}
	}
	steps := proto.globalSteps()
	proto.registerTaskMCPPhase2Steps(steps)
	proto.actions = actions.New(proto.catalog.Reader(), prototypeAppRoot{proto: proto}, steps)
	proto.serving = serving.New(proto.catalog.Reader(), proto.actions, proto.records, proto.registry).
		WithDecks(proto.Decks()).WithChecklists(proto.Checklists(), data.ErrNotFound)
	return proto, store
}

func callTaskMCP(t *testing.T, proto *Prototype, meta serving.CallContext, name string, args values.Map) (values.Map, bool, string) {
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
	if resp.Error != nil {
		return nil, true, resp.Error.Message
	}
	if resp.Result.IsError {
		msg := ""
		if len(resp.Result.Content) > 0 {
			msg = resp.Result.Content[0].Text
		}
		return resp.Result.Structured, true, msg
	}
	return resp.Result.Structured, false, ""
}

func mustCallTaskMCP(t *testing.T, proto *Prototype, meta serving.CallContext, name string, args values.Map) values.Map {
	t.Helper()
	res, isErr, msg := callTaskMCP(t, proto, meta, name, args)
	if isErr {
		t.Fatalf("%s failed unexpectedly: %s", name, msg)
	}
	return res
}

func TestTaskMCPPhase2VerbSpecs(t *testing.T) {
	t.Parallel()
	proto, _ := newTaskMCPPhase2Prototype(t)
	specs := taskMCPPhase2VerbSpecs()
	wantTools := []string{
		"work.idea.mark",
		"work.idea.promote",
		"work.mark_reviewed",
		"task.flag_agent",
		"task.note",
		"task.thread",
		"task.dispatch",
		"task.rewrite",
		"task.split",
		"task.join",
		"triage.ingest",
		"triage.evaluate",
	}
	if len(specs) != len(wantTools) {
		t.Fatalf("taskMCPPhase2VerbSpecs len = %d, want %d", len(specs), len(wantTools))
	}

	payload, _ := json.Marshal(values.Map{"jsonrpc": "2.0", "id": 1, "method": "tools/list"})
	raw := proto.Serving().HandleJSONWithContext(context.Background(), serving.CallContext{}, payload)
	var listResp struct {
		Result struct {
			Tools []struct {
				Name        string     `json:"name"`
				Description string     `json:"description"`
				InputSchema values.Map `json:"inputSchema"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &listResp); err != nil {
		t.Fatalf("tools/list decode: %v", err)
	}
	found := map[string]bool{}
	for _, tool := range listResp.Result.Tools {
		found[tool.Name] = true
	}
	for _, name := range wantTools {
		if !found[name] {
			t.Errorf("tools/list missing %q", name)
		}
	}
}

func TestTaskMCPPhase2WorkIdeasAndReview(t *testing.T) {
	t.Parallel()
	proto, store := newTaskMCPPhase2Prototype(t)
	meta := serving.CallContext{AgentID: "worker-2c"}

	t1, err := proto.Records().Create(data.KindTask, values.Map{"title": "Explore voice capture", "readiness": data.ReadinessRaw})
	if err != nil {
		t.Fatal(err)
	}
	t2, err := proto.Records().Create(data.KindTask, values.Map{"title": "Sketch offline sync", "readiness": data.ReadinessRaw})
	if err != nil {
		t.Fatal(err)
	}

	// work.idea.mark: toggle raw -> idea in one undoable change set.
	marked := mustCallTaskMCP(t, proto, meta, "work.idea.mark", values.Map{
		"ids": []string{t1.Ref().ID, "task:" + t2.Ref().ID},
	})
	if marked["changeSet"] == nil {
		t.Fatalf("work.idea.mark missing changeSet: %+v", marked)
	}
	got1 := loadDataRec(t, store, t1.Ref())
	got2 := loadDataRec(t, store, t2.Ref())
	if data.Readiness(*got1) != data.ReadinessIdea || data.Readiness(*got2) != data.ReadinessIdea {
		t.Fatalf("expected both tasks marked idea, got %q and %q", data.Readiness(*got1), data.Readiness(*got2))
	}

	// work.idea.promote: creates new raw task linked derived_from, keeps source idea.
	promoted := mustCallTaskMCP(t, proto, meta, "work.idea.promote", values.Map{"id": t1.Ref().ID})
	tasksList, _ := promoted["tasks"].([]any)
	if len(tasksList) != 1 {
		t.Fatalf("work.idea.promote tasks = %+v", promoted)
	}
	newTaskID := tasksList[0].(values.Map)["id"].(string)
	if newTaskID == "" || newTaskID == t1.Ref().ID {
		t.Fatalf("expected fresh task ID, got %q", newTaskID)
	}
	srcAfter := loadDataRec(t, store, t1.Ref())
	if data.Readiness(*srcAfter) != data.ReadinessIdea || srcAfter.Text(data.FieldIdeaPromotedAt) == "" {
		t.Fatalf("source idea should stay idea with ideaPromotedAt, got readiness=%q promotedAt=%q",
			data.Readiness(*srcAfter), srcAfter.Text(data.FieldIdeaPromotedAt))
	}
	rels, err := store.Related(data.Record{Kind: data.KindTask, ID: newTaskID}.Ref(), data.RelDerivedFrom, data.Outgoing)
	if err != nil || len(rels) != 1 || rels[0].To.ID != t1.Ref().ID {
		t.Fatalf("promoted task derived_from = %+v err=%v", rels, err)
	}

	// Toggle t2 back from idea -> raw.
	mustCallTaskMCP(t, proto, meta, "work.idea.mark", values.Map{"id": t2.Ref().ID})
	got2After := loadDataRec(t, store, t2.Ref())
	if data.Readiness(*got2After) != data.ReadinessRaw {
		t.Fatalf("expected t2 toggled back to raw, got %q", data.Readiness(*got2After))
	}

	// work.mark_reviewed: stamps ownerReviewedAt on selected tasks.
	rev := mustCallTaskMCP(t, proto, meta, "work.mark_reviewed", values.Map{"ids": []string{newTaskID, t2.Ref().ID}})
	if rev["changeSet"] == nil {
		t.Fatalf("work.mark_reviewed missing changeSet: %+v", rev)
	}
	revRec := loadDataRec(t, store, t2.Ref())
	if revRec.Text(data.FieldOwnerReviewedAt) == "" {
		t.Fatalf("expected ownerReviewedAt set on t2, got %+v", revRec.Fields)
	}

	// Error cases: missing IDs and non-task kind prefix.
	if _, isErr, _ := callTaskMCP(t, proto, meta, "work.idea.mark", values.Map{}); !isErr {
		t.Fatal("expected error when id/ids omitted")
	}
	if _, isErr, _ := callTaskMCP(t, proto, meta, "work.mark_reviewed", values.Map{"id": "note:n1"}); !isErr {
		t.Fatal("expected error for non-task kind prefix")
	}
}

func TestTaskMCPPhase2FlagNoteThreadDispatch(t *testing.T) {
	t.Parallel()
	proto, _ := newTaskMCPPhase2Prototype(t)

	proj, err := proto.Records().Create(data.KindTask, values.Map{"title": "Matomeru Core"})
	if err != nil {
		t.Fatal(err)
	}
	pane, err := proto.Records().Create(data.KindPane, values.Map{"title": "Worker Pane", "task": proj.Ref()})
	if err != nil {
		t.Fatal(err)
	}
	t1, err := proto.Records().Create(data.KindTask, values.Map{
		"title":       "Fix queue dispatch",
		"description": "Deliver queued tasks cleanly",
		"priority":    "P1",
		"parent":      proj.Ref(),
		"attachments": data.EncodeAttachments([]data.Attachment{
			{Kind: "file", Path: "/tmp/spec.md", Label: "spec.md", Source: "picker"},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	t2, err := proto.Records().Create(data.KindTask, values.Map{
		"title":    "Urgent P0 hotfix",
		"priority": "P0",
	})
	if err != nil {
		t.Fatal(err)
	}

	ctxActive, _ := proto.Records().Create(data.KindContext, values.Map{"title": "Design Doc", "value": "https://example.com/design"})
	ctxArchived, _ := proto.Records().Create(data.KindContext, values.Map{"title": "Old Doc", "value": "https://example.com/old"})
	_, _ = proto.Records().RelateEdge(t1.Ref(), data.RelContext, ctxActive.Ref(), "owner")
	_, _ = proto.Records().RelateEdge(t1.Ref(), data.RelContext, ctxArchived.Ref(), "owner")
	if _, err := proto.Records().PatchWithOptions(records.PatchSpec{
		Ref: ctxArchived.Ref(), Fields: values.Map{data.ColArchiveStatus: data.ArchiveArchived}, ActorID: "owner",
	}); err != nil {
		t.Fatal(err)
	}

	meta := serving.CallContext{PaneID: pane.Ref().ID, TaskID: t1.Ref().ID, AgentID: "worker-a"}

	// 1. task.flag_agent: inherits CallContext().TaskID, defaults forAgent=true and status=queued.
	flagged := mustCallTaskMCP(t, proto, meta, "task.flag_agent", values.Map{"assignee": "claude"})
	tf := flagged["task"].(values.Map)["fields"].(values.Map)
	if tf["forAgent"] != true || tf["agentStatus"] != data.AgentStatusQueued || tf["agentAssignee"] != "claude" {
		t.Fatalf("task.flag_agent(t1) = %+v", tf)
	}

	// Alias agentStatus works; conflicting status/agentStatus fails; status=none unflags.
	flagged2 := mustCallTaskMCP(t, proto, meta, "task.flag_agent", values.Map{
		"task": t2.Ref().ID, "agentStatus": data.AgentStatusWorking,
	})
	tf2 := flagged2["task"].(values.Map)["fields"].(values.Map)
	if tf2["forAgent"] != true || tf2["agentStatus"] != data.AgentStatusWorking {
		t.Fatalf("task.flag_agent(t2) = %+v", tf2)
	}
	if _, isErr, _ := callTaskMCP(t, proto, meta, "task.flag_agent", values.Map{
		"task": t2.Ref().ID, "status": "queued", "agentStatus": "working",
	}); !isErr {
		t.Fatal("expected error for conflicting status and agentStatus")
	}
	unflagged := mustCallTaskMCP(t, proto, meta, "task.flag_agent", values.Map{
		"task": proj.Ref().ID, "status": data.AgentStatusNone,
	})
	if uf := unflagged["task"].(values.Map)["fields"].(values.Map); uf["forAgent"] != false || uf["agentStatus"] != data.AgentStatusNone {
		t.Fatalf("task.flag_agent(none) = %+v", uf)
	}

	// 2. task.note: appends note with attachments, defaults task & pane from CallContext.
	n1Res := mustCallTaskMCP(t, proto, meta, "task.note", values.Map{
		"body":        "Picked up the task and checking tests",
		"details":     "## Verification\nInvestigating the failing case.",
		"authorLabel": "worker-a",
		"attachments": []values.Map{
			{"kind": "image", "path": "/tmp/shot.png", "label": "shot.png", "mime": "image/png", "source": "agent"},
			{"kind": "file", "path": "/tmp/spec.md", "label": "spec.md", "source": "picker"},
		},
	})
	n1Fields := n1Res["note"].(values.Map)["fields"].(values.Map)
	if n1Fields["authorKind"] != "agent" || n1Fields["authorLabel"] != "worker-a" ||
		n1Fields["details"] != "## Verification\nInvestigating the failing case." {
		t.Fatalf("task.note fields = %+v", n1Fields)
	}
	if pRef, _ := n1Fields["pane"].(values.Map); pRef["id"] != pane.Ref().ID {
		t.Fatalf("task.note did not inherit CallContext pane: %+v", n1Fields["pane"])
	}

	// Second note with explicit authorKind=owner.
	mustCallTaskMCP(t, proto, meta, "task.note", values.Map{
		"title":      "Follow-up",
		"body":       "Looks great",
		"authorKind": "owner",
	})

	// 3. task.thread: inherits CallContext().TaskID, deduplicates attachments, excludes archived context.
	thread := mustCallTaskMCP(t, proto, meta, "task.thread", values.Map{})
	if thread["task"].(values.Map)["id"] != t1.Ref().ID {
		t.Fatalf("task.thread task = %+v", thread["task"])
	}
	if notes, _ := thread["notes"].([]any); len(notes) != 2 {
		t.Fatalf("task.thread notes = %d, want 2", len(notes))
	}
	if atts, _ := thread["attachments"].([]any); len(atts) != 2 {
		t.Fatalf("task.thread deduplicated attachments = %d, want 2", len(atts))
	}
	if ctxs, _ := thread["context"].([]any); len(ctxs) != 1 {
		t.Fatalf("task.thread active context = %d, want 1", len(ctxs))
	}
	if _, isErr, _ := callTaskMCP(t, proto, serving.CallContext{}, "task.thread", values.Map{}); !isErr {
		t.Fatal("expected error when task omitted without CallContext")
	}

	// 4. task.dispatch: deterministic Markdown prompt, project filter, status filter.
	disp := mustCallTaskMCP(t, proto, meta, "task.dispatch", values.Map{
		"project": proj.Ref().ID,
		"prompt":  "Focus on clean diffs.",
	})
	if disp["count"] != float64(1) {
		t.Fatalf("task.dispatch count = %v, want 1", disp["count"])
	}
	prompt, _ := disp["prompt"].(string)
	for _, want := range []string{
		"# Agent Task Queue",
		"Focus on clean diffs.",
		"Fix queue dispatch",
		"Picked up the task and checking tests",
		"/tmp/shot.png",
		"https://example.com/design",
		"task.note",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("task.dispatch prompt missing %q:\n%s", want, prompt)
		}
	}
	dispOpen := mustCallTaskMCP(t, proto, meta, "task.dispatch", values.Map{"status": "open"})
	if dispOpen["count"] != float64(2) {
		t.Fatalf("task.dispatch(open) count = %v, want 2", dispOpen["count"])
	}
	if _, isErr, _ := callTaskMCP(t, proto, meta, "task.dispatch", values.Map{"status": "bogus"}); !isErr {
		t.Fatal("expected error for invalid dispatch status")
	}
}

func TestTaskMCPPhase2Lineage(t *testing.T) {
	t.Parallel()
	proto, store := newTaskMCPPhase2Prototype(t)

	pane, _ := proto.Records().Create(data.KindPane, values.Map{"title": "Refiner Pane"})
	meta := serving.CallContext{PaneID: pane.Ref().ID, AgentID: "refiner-2c"}

	rawSrc, err := proto.Records().Create(data.KindTask, values.Map{
		"title": "Messy raw note", "readiness": data.ReadinessRaw,
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. task.rewrite: creates rewrite linked derived_from, folds raw source, relates pane.
	rewritten := mustCallTaskMCP(t, proto, meta, "task.rewrite", values.Map{
		"sourceID": rawSrc.Ref().ID,
		"title":    "Crisp rewritten task",
		"body":     "Structured acceptance criteria",
	})
	rwTask := rewritten["task"].(values.Map)
	rwID := rwTask["id"].(string)
	if rwTask["fields"].(values.Map)[data.FieldTaskType] != data.TaskTypeRewrite {
		t.Fatalf("task.rewrite taskType = %+v", rwTask["fields"])
	}
	origAfter := loadDataRec(t, store, rawSrc.Ref())
	if !origAfter.IsArchived() {
		t.Fatalf("expected raw source folded/archived by default, archiveStatus=%q", origAfter.ArchiveStatus)
	}
	rwRels, _ := store.Related(data.Record{Kind: data.KindTask, ID: rwID}.Ref(), data.RelDerivedFrom, data.Outgoing)
	if len(rwRels) != 1 || rwRels[0].To.ID != rawSrc.Ref().ID {
		t.Fatalf("task.rewrite derived_from = %+v", rwRels)
	}

	// 2. task.split: creates multiple tasks linked split_from.
	splitSrc, _ := proto.Records().Create(data.KindTask, values.Map{"title": "Big epic", "readiness": data.ReadinessRefined})
	splitRes := mustCallTaskMCP(t, proto, meta, "task.split", values.Map{
		"sourceID": splitSrc.Ref().ID,
		"parts": []values.Map{
			{"title": "Part 1: Backend", "body": "Implement ops"},
			{"title": "Part 2: Tests", "body": "Verify ops"},
		},
	})
	splitTasks, _ := splitRes["tasks"].([]any)
	if len(splitTasks) != 2 {
		t.Fatalf("task.split len = %d, want 2", len(splitTasks))
	}
	p1ID := splitTasks[0].(values.Map)["id"].(string)
	p2ID := splitTasks[1].(values.Map)["id"].(string)
	splitRels, _ := store.Related(data.Record{Kind: data.KindTask, ID: p1ID}.Ref(), data.RelSplitFrom, data.Outgoing)
	if len(splitRels) != 1 || splitRels[0].To.ID != splitSrc.Ref().ID {
		t.Fatalf("task.split split_from = %+v", splitRels)
	}

	// 3. task.join: joins >=2 sources linked joined_from; rejects <2 distinct sources.
	joinRes := mustCallTaskMCP(t, proto, meta, "task.join", values.Map{
		"sourceIDs": []string{p1ID, p2ID},
		"title":     "Combined delivery",
		"body":      "Merged parts",
	})
	joinID := joinRes["task"].(values.Map)["id"].(string)
	joinRels, _ := store.Related(data.Record{Kind: data.KindTask, ID: joinID}.Ref(), data.RelJoinedFrom, data.Outgoing)
	if len(joinRels) != 2 {
		t.Fatalf("task.join joined_from len = %d, want 2", len(joinRels))
	}
	if _, isErr, _ := callTaskMCP(t, proto, meta, "task.join", values.Map{
		"sourceIDs": []string{p1ID}, "title": "Too few",
	}); !isErr {
		t.Fatal("expected error when joining fewer than 2 tasks")
	}
}

func TestTaskMCPPhase2Triage(t *testing.T) {
	t.Parallel()
	proto, store := newTaskMCPPhase2Prototype(t)
	meta := serving.CallContext{AgentID: "triage-bot"}

	targetTask, _ := proto.Records().Create(data.KindTask, values.Map{"title": "Ship v2"})

	// 1. Ingest with no rules: defaults title/occurredAt, coerces task ref, omits empty body.
	quiet := mustCallTaskMCP(t, proto, meta, "triage.ingest", values.Map{
		"source":    "github",
		"eventKind": "pull_request",
		"author":    "dependabot[bot]",
		"body":      "",
		"task":      targetTask.Ref().ID,
	})
	sigMap := quiet["signal"].(values.Map)
	sigID := sigMap["id"].(string)
	sigFields := sigMap["fields"].(values.Map)
	if sigFields["title"] != "github pull_request" || sigFields["occurredAt"] == "" || quiet["matched"] != float64(0) || quiet["evaluated"] != float64(1) {
		t.Fatalf("triage.ingest quiet = %+v", quiet)
	}
	if _, hasBody := sigFields["body"]; hasBody {
		t.Fatalf("empty body should not be stored: %+v", sigFields)
	}
	if taskField, _ := sigFields["task"].(values.Map); taskField["id"] != targetTask.Ref().ID {
		t.Fatalf("signal task ref = %+v", sigFields["task"])
	}

	// Reject signal with no title, source, or eventKind.
	if _, isErr, _ := callTaskMCP(t, proto, meta, "triage.ingest", values.Map{"body": "nameless"}); !isErr {
		t.Fatal("expected error for signal missing title/source/eventKind")
	}

	// 2. Create triage rules covering all 5 actions + priority + disabled + broken expr + compound ops.
	createRule := func(fields values.Map) {
		t.Helper()
		if _, err := proto.Records().Create(data.KindTriageRule, fields); err != nil {
			t.Fatal(err)
		}
	}
	createRule(values.Map{"title": "tag-gh", "when": `source == "github"`, "action": data.ActionTag, "actionValue": "gh", "priority": 9})
	createRule(values.Map{"title": "bots", "when": `author in ["dependabot[bot]", "renovate[bot]"]`, "action": data.ActionMarkNoise, "priority": 1})
	createRule(values.Map{"title": "reviews", "when": `source == "github" && eventKind == "review_request" && author != "bot"`, "action": data.ActionMarkActionable, "priority": 5})
	createRule(values.Map{"title": "repo-task", "when": `container == "ofam/matomeru" || container == "ofam/mtm-next"`, "action": data.ActionRelateTask, "actionValue": targetTask.Ref().ID})
	createRule(values.Map{"title": "ci-snooze", "when": `source == "ci" && !archived`, "action": data.ActionSnooze, "actionValue": "2h"})
	createRule(values.Map{"title": "disabled", "when": `source == "slack"`, "action": data.ActionMarkNoise, "enabled": false})
	createRule(values.Map{"title": "broken", "when": `source ==`, "action": data.ActionMarkNoise})

	// 3. triage.evaluate on one signal: applies tag-gh (priority 9) then bots (priority 1), reports broken rule in problems.
	evalOne := mustCallTaskMCP(t, proto, meta, "triage.evaluate", values.Map{"signal": sigID})
	if evalOne["matched"] != float64(1) {
		t.Fatalf("triage.evaluate(one) = %+v", evalOne)
	}
	applied, _ := evalOne["applied"].([]any)
	if len(applied) != 2 {
		t.Fatalf("expected 2 applied actions, got %+v", applied)
	}
	if applied[0].(values.Map)["action"] != data.ActionTag || applied[1].(values.Map)["action"] != data.ActionMarkNoise {
		t.Fatalf("priority order mismatch: %+v", applied)
	}
	if probs, _ := evalOne["problems"].([]any); len(probs) != 1 || !strings.Contains(probs[0].(string), "broken") {
		t.Fatalf("expected broken rule in problems, got %+v", evalOne["problems"])
	}
	sigRef := data.Record{Kind: data.KindSignal, ID: sigID}.Ref()
	freshBot, _ := store.Get(sigRef)
	if freshBot.Text("triageState") != data.TriageNoise || !freshBot.IsArchived() {
		t.Fatalf("noise signal state=%q archived=%v", freshBot.Text("triageState"), freshBot.IsArchived())
	}
	if tags, _ := store.Tags(sigRef); !slices.Equal(tags, []string{"gh"}) {
		t.Fatalf("signal tags = %v, want [gh]", tags)
	}

	// Verify writes carry agent actor provenance in history.
	history, err := store.History(&sigRef, 10)
	if err != nil || len(history) == 0 || history[0].Actor.Kind != "agent" {
		t.Fatalf("expected agent actor in signal history, got %+v err=%v", history, err)
	}

	// 4. triage.ingest with review_request + container triggers mark_actionable + relate_task + tag immediately.
	review := mustCallTaskMCP(t, proto, meta, "triage.ingest", values.Map{
		"title":     "Review PR #42",
		"source":    "github",
		"eventKind": "review_request",
		"author":    "kmo",
		"container": "ofam/mtm-next",
	})
	revSig := review["signal"].(values.Map)
	if review["matched"] != float64(1) || revSig["fields"].(values.Map)["triageState"] != data.TriageActionable {
		t.Fatalf("review ingest = %+v", review)
	}
	if revTask, _ := revSig["fields"].(values.Map)["task"].(values.Map); revTask["id"] != targetTask.Ref().ID {
		t.Fatalf("review relate_task failed: %+v", revSig["fields"])
	}

	// 5. triage.ingest with CI failure triggers snooze.
	ci := mustCallTaskMCP(t, proto, meta, "triage.ingest", values.Map{
		"title":  "CI failed",
		"source": "ci",
	})
	if ci["matched"] != float64(1) || ci["signal"].(values.Map)["snoozedUntil"] == nil {
		t.Fatalf("ci snooze ingest = %+v", ci)
	}

	// 6. Create an unreviewed slack signal (disabled rule ignores it) + evaluate all unreviewed signals.
	mustCallTaskMCP(t, proto, meta, "triage.ingest", values.Map{
		"title":  "Slack ping",
		"source": "slack",
		"author": "kmo",
	})
	evalAll := mustCallTaskMCP(t, proto, meta, "triage.evaluate", values.Map{})
	if evalAll["signal"] != nil {
		t.Fatalf("triage.evaluate(all) should omit signal, got %+v", evalAll["signal"])
	}
	// Active unreviewed signals: ci (still unreviewed, snoozed) + slack = 2; review is actionable (skipped), bot is archived (skipped).
	if evalAll["evaluated"] != float64(2) {
		t.Fatalf("triage.evaluate(all) evaluated = %v, want 2", evalAll["evaluated"])
	}

	// Missing signal fails cleanly.
	if _, isErr, _ := callTaskMCP(t, proto, meta, "triage.evaluate", values.Map{"signal": "nonexistent"}); !isErr {
		t.Fatal("expected error for missing signal ID")
	}
}

func loadDataRec(t *testing.T, store *data.Store, ref values.Ref) *data.Record {
	t.Helper()
	rec, err := store.Get(data.Record{Kind: ref.Kind, ID: ref.ID}.Ref())
	if err != nil {
		t.Fatalf("store.Get(%s): %v", ref, err)
	}
	return rec
}
