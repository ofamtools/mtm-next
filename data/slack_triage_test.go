package data

import (
	"errors"
	"slices"
	"testing"

	"ofam.dev/ochazuke/core"
)

func TestTriageSkipsBeforeCreatingSlackRecords(t *testing.T) {
	t.Parallel()
	s := openTest(t)
	create(t, s, KindTriageRule, map[string]any{
		"title": "Categorize before veto", "action": "create_task", "taskType": "incident", "priority": 40,
	})
	create(t, s, KindTriageRule, map[string]any{
		"title": "Disabled", "action": "skip", "enabled": false, "priority": 100,
	})
	veto := create(t, s, KindTriageRule, map[string]any{
		"title": "Ignore bot noise", "action": "ignore", "priority": 20,
		"matchSource": "signal", "matchChannel": []string{"COTHER", "#ops"},
		"matchAuthor": "bot@example.com, @quiet", "matchTag": []string{"noise", "routine"},
		"matchTaskType": "follow-up", "matchThread": "unwatched", "matchPattern": "(?i)^routine",
	})
	start := s.LastWrittenRev()
	in := SlackMessageInput{
		ChannelID: "COPS", ChannelName: "ops", TS: "1793160000.000100",
		AuthorHandle: "@quiet", Body: "Routine report", Tags: "#noise, meta",
		BodyPreview: true, TaskType: "follow-up",
	}
	result, err := s.IngestSlackMessage(in, owner)
	if err != nil || !result.Outcome.Skipped || result.Outcome.MatchedRule != veto.Ref() ||
		result.Message != nil || result.ChangeSet != nil || s.LastWrittenRev() != start {
		t.Fatalf("skip result %+v, err %v; revisions %d to %d", result, err, start, s.LastWrittenRev())
	}
	for _, kind := range []string{slackMessageKind, slackThreadKind, "slack.channel", "slack.user", KindTag, KindTask} {
		res, err := s.Query(Query{Kind: kind})
		if err != nil || len(res.Items) != 0 {
			t.Fatalf("skipping left records of %s: %+v, %v", kind, res.Items, err)
		}
	}
	message, change, err := s.UpsertSlackMessage(in, owner)
	if message != nil || change != nil || err != nil {
		t.Fatalf("existing entry point skip = %+v, %+v, %v", message, change, err)
	}
}

func TestTriageCategorizesAndCreatesOneLinkedTask(t *testing.T) {
	t.Parallel()
	s := openTest(t)
	harness := create(t, s, "harness", map[string]any{"name": "review"})
	model := create(t, s, "model", map[string]any{"name": "review-model"})
	prompt := create(t, s, "prompt", map[string]any{"title": "Review incident", "body": "Check the Slack report."})
	winner := create(t, s, KindTriageRule, map[string]any{
		"title": "Urgent", "action": "categorize", "priority": 20, "taskType": "incident",
		"matchPattern": "^incident:",
	})
	create(t, s, KindTriageRule, map[string]any{
		"title": "Lower category", "action": "categorize", "priority": 10, "taskType": "bug",
	})
	create(t, s, KindTriageRule, map[string]any{"title": "Track task", "action": "create_task"})
	create(t, s, KindTriageRule, map[string]any{"title": "Watch thread", "action": "watch"})
	create(t, s, KindTriageRule, map[string]any{
		"title": "Queue review", "action": "run_prompt", "promptRef": prompt.Ref(),
		"harness": harness.Ref(), "model": model.Ref(),
	})
	create(t, s, KindTriageRule, map[string]any{
		"title": "Notify owner", "action": "notify", "actionValue": "New oncall incident",
	})
	create(t, s, KindTriageRule, map[string]any{
		"title": "Old signal rule", "action": ActionMarkNoise, "when": `source == "slack"`,
	})
	create(t, s, KindTriageRule, map[string]any{
		"title": "Bad regex", "action": "ignore", "priority": 100, "matchPattern": "[",
	})
	in := SlackMessageInput{ChannelID: "COPS", TS: "1793160000.000100", Body: "incident: unavailable", Source: "signal"}
	result, err := s.IngestSlackMessage(in, owner)
	if err != nil || result.Message == nil || result.ChangeSet == nil {
		t.Fatalf("ingest = %+v, %v", result, err)
	}
	out := result.Outcome
	if out.MatchedRule != winner.Ref() || out.TaskType != "incident" || !out.Watching ||
		out.Task.Kind != KindTask || len(out.Deliveries) != 1 || len(out.Notifications) != 1 || len(out.Problems) != 1 {
		t.Fatalf("outcome = %+v", out)
	}
	thread := slackLinkedRecord(t, s, result.Message.Ref(), "thread")
	if thread.Text("watchStatus") != "watching" || thread.Text("taskType") != "incident" ||
		result.Message.Text("taskType") != "incident" || result.Message.Text("source") != "signal" {
		t.Fatalf("thread = %+v, message = %+v", thread, result.Message)
	}
	if taskRef, _ := result.Message.RefField("task"); taskRef != out.Task {
		t.Fatalf("message task = %v, want %v", taskRef, out.Task)
	}
	task, err := s.Get(out.Task)
	if err != nil || task.Text("taskType") != "incident" {
		t.Fatalf("task = %+v, %v", task, err)
	}
	assertSlackTriageLinks(t, s, task.Ref(), result.Message.Ref(), thread.Ref())
	tags, err := s.Related(task.Ref(), RelTag, Outgoing)
	if err != nil || len(tags) != 1 || tags[0].To.ID != "oncall" {
		t.Fatalf("task tags = %+v, %v", tags, err)
	}
	delivery, err := s.Get(out.Deliveries[0])
	if err != nil || delivery.Text("deliveryStatus") != "queued" || delivery.Text("text") != prompt.Text("body") {
		t.Fatalf("delivery = %+v, %v", delivery, err)
	}
	for field, expected := range map[string]core.Ref{"prompt": prompt.Ref(), "harness": harness.Ref(), "model": model.Ref()} {
		if ref, _ := delivery.RefField(field); ref != expected {
			t.Fatalf("delivery.%s = %v, want %v", field, ref, expected)
		}
	}
	assertSlackTriageLinks(t, s, delivery.Ref(), result.Message.Ref(), thread.Ref())
	notification, err := s.Get(out.Notifications[0])
	if err != nil || notification.Text("body") != "New oncall incident" {
		t.Fatalf("notification = %+v, %v", notification, err)
	}
	again, err := s.IngestSlackMessage(in, owner)
	if err != nil || again.ChangeSet != nil || again.Outcome.Task != out.Task ||
		!slices.Equal(again.Outcome.Deliveries, out.Deliveries) ||
		!slices.Equal(again.Outcome.Notifications, out.Notifications) {
		t.Fatalf("retry = %+v, %v", again, err)
	}
}

func TestSlackPromoteDismissAndReply(t *testing.T) {
	t.Parallel()
	s := openTest(t)
	rule := create(t, s, KindTriageRule, map[string]any{
		"title": "Promote a signal thread", "trigger": TriageOnPromote, "matchSource": "signal",
		"matchThread": "unwatched", "action": "create_task", "taskType": "access",
	})
	prompt := create(t, s, "prompt", map[string]any{"title": "Review access", "body": "Review this request."})
	create(t, s, KindTriageRule, map[string]any{
		"title": "Review on promotion", "trigger": TriageOnPromote, "action": "run_prompt", "promptRef": prompt.Ref(),
	})
	in := SlackMessageInput{ChannelID: "COPS", TS: "1793160000.000100", Body: "Can I get access?", BodyPreview: true}
	root, _, err := s.UpsertSlackMessage(in, owner)
	if err != nil {
		t.Fatal(err)
	}
	thread := slackLinkedRecord(t, s, root.Ref(), "thread")
	start := s.LastWrittenRev()
	decision, err := s.EvaluateTriageRules(TriageOnPromote, root, &thread, owner)
	if err != nil || decision.MatchedRule != rule.Ref() || decision.TaskType != "access" ||
		!decision.CreateTask || decision.Task.ID != "" || s.LastWrittenRev() != start {
		t.Fatalf("pure decision = %+v, %v", decision, err)
	}
	promoted, err := s.PromoteSlackThread(root.Ref(), false, "", owner)
	if err != nil || promoted.Thread == nil || promoted.Thread.Ref() != thread.Ref() ||
		promoted.Thread.Text("watchStatus") != "watching" || promoted.Outcome.Task.Kind != KindTask ||
		len(promoted.Outcome.Deliveries) != 1 {
		t.Fatalf("promotion = %+v, %v", promoted, err)
	}
	assertSlackTriageLinks(t, s, promoted.Outcome.Deliveries[0], root.Ref(), thread.Ref())
	dismissed, _, err := s.DismissSlackMessage(root.Ref(), owner)
	if err != nil || dismissed.Text("dismissedAt") == "" {
		t.Fatalf("dismiss message = %+v, %v", dismissed, err)
	}
	if got, err := s.Get(thread.Ref()); err != nil || got.Bool("hasUnread") {
		t.Fatalf("thread after dismiss = %+v, %v", got, err)
	}
	reply := SlackMessageInput{ChannelID: in.ChannelID, TS: "1793163600.000200", ThreadTS: in.TS, Body: "I can help."}
	replyRecord, _, err := s.UpsertSlackMessage(reply, owner)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := s.Get(thread.Ref()); err != nil || !got.Bool("hasUnread") || got.Text("unreadCount") != "1" {
		t.Fatalf("thread after reply = %+v, %v", got, err)
	}
	closed, change, err := s.DismissSlackThread(thread.Ref(), owner)
	if err != nil || change == nil || closed.Bool("hasUnread") || closed.Text("unreadCount") != "0" ||
		closed.Text("watchStatus") != "dismissed" {
		t.Fatalf("dismiss thread = %+v, %v, %v", closed, change, err)
	}
	got, err := s.Get(replyRecord.Ref())
	if err != nil || got.Time("dismissedAt").IsZero() || !got.Time("dismissedAt").Equal(change.CreatedAt) {
		t.Fatalf("reply after dismiss = %+v, %v", got, err)
	}
	if _, _, err := s.DismissSlackMessage(core.Ref{Kind: slackMessageKind, ID: "missing"}, owner); !errors.Is(err, ErrNotFound) {
		t.Fatalf("dismiss missing message = %v", err)
	}
}

func assertSlackTriageLinks(t *testing.T, s *Store, from core.Ref, expected ...core.Ref) {
	t.Helper()
	rels, err := s.Related(from, RelDerivedFrom, Outgoing)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range expected {
		if !slices.ContainsFunc(rels, func(rel Relation) bool { return rel.To == want }) {
			t.Fatalf("%s has links %+v; missing %s", RefText(from), rels, RefText(want))
		}
	}
}
