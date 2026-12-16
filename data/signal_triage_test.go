package data

import (
	"strings"
	"testing"
)

func ingestSignal(t *testing.T, s *Store, fields map[string]any) SignalTriageResult {
	t.Helper()
	res, err := s.IngestSignal(fields, owner)
	if err != nil || res.Signal == nil {
		t.Fatalf("IngestSignal(%v) = %+v, %v", fields, res, err)
	}
	return res
}

func TestSignalStatusChangeNotifiesWithExactDiff(t *testing.T) {
	t.Parallel()
	s := openTest(t)
	rule := create(t, s, KindTriageRule, map[string]any{
		"title": "PR status", "action": ActionNotify,
		"when": `source == "github" && eventKind == "pr.status_changed"`,
	})
	res := ingestSignal(t, s, map[string]any{
		"source": "github", "eventKind": "pr.status_changed", "title": "ofam/mtm-next#42 status changed",
		"repo": "ofam/mtm-next", "status": "changes_requested", "previousStatus": "approved",
		"changeSummary": "review: approved -> changes_requested", "url": "https://github.invalid/pr/42",
		"externalId": "pr-42-status-7",
	})
	if res.Outcome.MatchedRule != rule.Ref() || len(res.Outcome.Notifications) != 1 || len(res.Applied) != 1 {
		t.Fatalf("outcome = %+v, applied %+v", res.Outcome, res.Applied)
	}
	note, err := s.Get(res.Outcome.Notifications[0])
	if err != nil || note.Text("subject") != "ofam/mtm-next#42 status changed" ||
		!strings.HasPrefix(note.Text("body"), "review: approved -> changes_requested") ||
		!strings.Contains(note.Text("body"), "https://github.invalid/pr/42") {
		t.Fatalf("notification = %+v, %v", note, err)
	}
	again := ingestSignal(t, s, map[string]any{"source": "github", "eventKind": "pr.status_changed", "externalId": "pr-42-status-7"})
	if !again.Duplicate || again.Signal.ID != res.Signal.ID || again.ChangeSet != nil {
		t.Fatalf("duplicate = %+v", again)
	}
}

func TestSignalDirectReviewRequestQueuesPrompt(t *testing.T) {
	t.Parallel()
	s := openTest(t)
	harness := create(t, s, "harness", map[string]any{"name": "review"})
	prompt := create(t, s, "prompt", map[string]any{"title": "Review PR", "body": "Review {{repo}} PR {{url}} for {{author}}."})
	create(t, s, KindTriageRule, map[string]any{
		"title": "Direct review", "action": ActionRunPrompt, "promptRef": prompt.Ref(), "harness": harness.Ref(),
		"when": `source == "github" && eventKind == "pr.review_requested" && directReviewRequested`,
	})
	direct := ingestSignal(t, s, map[string]any{
		"source": "github", "eventKind": "pr.review_requested", "repo": "ofam/mtm-next",
		"author": "kmo", "url": "https://github.invalid/pr/7", "directReviewRequested": true,
	})
	if len(direct.Outcome.Deliveries) != 1 {
		t.Fatalf("direct outcome = %+v", direct.Outcome)
	}
	delivery, err := s.Get(direct.Outcome.Deliveries[0])
	if err != nil || delivery.Text("deliveryStatus") != "queued" ||
		delivery.Text("text") != "Review ofam/mtm-next PR https://github.invalid/pr/7 for kmo." {
		t.Fatalf("delivery = %+v, %v", delivery, err)
	}
	if ref, _ := delivery.RefField("harness"); ref != harness.Ref() {
		t.Fatalf("delivery harness = %v", ref)
	}
	team := ingestSignal(t, s, map[string]any{
		"source": "github", "eventKind": "pr.review_requested", "repo": "ofam/mtm-next", "directReviewRequested": false,
	})
	if len(team.Outcome.Deliveries) != 0 || len(team.Applied) != 0 {
		t.Fatalf("team-only review outcome = %+v", team.Outcome)
	}
}

func TestSignalSlackUnaddressedAndNoise(t *testing.T) {
	t.Parallel()
	s := openTest(t)
	create(t, s, KindTriageRule, map[string]any{
		"title": "Unaddressed", "action": ActionCategorize, "taskType": "question", "priority": 10,
		"when": `source == "slack" && unaddressed`,
	})
	create(t, s, KindTriageRule, map[string]any{
		"title": "Tell me", "action": ActionNotify, "actionValue": "Unanswered in #{{channel}}: {{body}}",
		"matchSource": "slack", "when": "unaddressed",
	})
	create(t, s, KindTriageRule, map[string]any{
		"title": "Addressed", "action": ActionMarkNoise, "when": `source == "slack" && !unaddressed`,
	})
	create(t, s, KindTriageRule, map[string]any{
		"title": "Bots", "action": ActionSkip, "priority": 50, "matchAuthor": "@deploybot",
	})
	open := ingestSignal(t, s, map[string]any{
		"source": "slack", "channel": "ops", "author": "kmo", "body": "is prod down?", "unaddressed": true,
	})
	if open.Outcome.TaskType != "question" || len(open.Outcome.Notifications) != 1 || open.Outcome.Skipped ||
		open.Signal.Text("taskType") != "question" || open.Signal.IsArchived() {
		t.Fatalf("unaddressed = %+v, signal %+v", open.Outcome, open.Signal)
	}
	if note, _ := s.Get(open.Outcome.Notifications[0]); note.Text("body") != "Unanswered in #ops: is prod down?" {
		t.Fatalf("notification = %+v", note)
	}
	for _, fields := range []map[string]any{
		{"source": "slack", "channel": "ops", "author": "kmo", "body": "thanks, fixed", "unaddressed": false},
		{"source": "slack", "channel": "ops", "author": "deploybot", "body": "deployed", "unaddressed": true},
	} {
		res := ingestSignal(t, s, fields)
		if !res.Outcome.Skipped || res.Signal.Text("triageState") != TriageNoise || !res.Signal.IsArchived() ||
			len(res.Outcome.Notifications) != 0 {
			t.Fatalf("%v resolved = %+v, signal %+v", fields["body"], res.Outcome, res.Signal)
		}
	}
}

func TestSignalLinearUsesSameRules(t *testing.T) {
	t.Parallel()
	s := openTest(t)
	create(t, s, KindTriageRule, map[string]any{
		"title": "Linear bugs", "action": ActionCreateTask, "taskType": "bug",
		"when": `source == "linear" && "bug" in tags && priority <= 2`,
	})
	create(t, s, KindTriageRule, map[string]any{"title": "Follow", "action": ActionWatch, "matchTag": "#bug"})
	res := ingestSignal(t, s, map[string]any{
		"source": "linear", "eventKind": "issue.created", "title": "ENG-12 crash on save",
		"tags": []string{"bug", "p1"}, "priority": 1, "body": "Stack trace attached",
	})
	if res.Outcome.Task.Kind != KindTask || !res.Outcome.Watching || res.Signal.Text("triageState") != TriageActionable ||
		res.Signal.Text("watchStatus") != "watching" {
		t.Fatalf("linear outcome = %+v, signal %+v", res.Outcome, res.Signal)
	}
	task, err := s.Get(res.Outcome.Task)
	if err != nil || task.Text("title") != "ENG-12 crash on save" || task.Text("taskType") != "bug" {
		t.Fatalf("task = %+v, %v", task, err)
	}
	if ref, _ := res.Signal.RefField("task"); ref != task.Ref() {
		t.Fatalf("signal task = %v", ref)
	}
}

func TestSlackIngestHonorsSignalWhenRules(t *testing.T) {
	t.Parallel()
	s := openTest(t)
	create(t, s, KindTriageRule, map[string]any{
		"title": "Standup noise", "action": ActionMarkNoise, "when": `source == "slack" && channel == "standup"`,
	})
	create(t, s, KindTriageRule, map[string]any{"title": "GitHub only", "action": ActionWatch, "when": `source == "github"`})
	skipped, err := s.IngestSlackMessage(SlackMessageInput{ChannelID: "CSTAND", ChannelName: "standup", TS: "1793160000.000100", Body: "yesterday"}, owner)
	if err != nil || !skipped.Outcome.Skipped || skipped.Message != nil {
		t.Fatalf("standup = %+v, %v", skipped, err)
	}
	kept, err := s.IngestSlackMessage(SlackMessageInput{ChannelID: "COPS", ChannelName: "ops", TS: "1793160001.000100", Body: "help"}, owner)
	if err != nil || kept.Outcome.Skipped || kept.Outcome.Watching || kept.Message == nil {
		t.Fatalf("ops = %+v, %v", kept, err)
	}
}
