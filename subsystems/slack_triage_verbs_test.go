package subsystems_test

import (
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/serving"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestSlackTriageMCP(t *testing.T) {
	store, proto := openPrototypeStore(t)
	actor := records.DefaultActor
	actor.Kind, actor.ID = "user", "oncall"
	rule, _, err := store.Create(data.CreateInput{Kind: "triage.rule", Fields: map[string]any{
		"title": "Ignore build chatter", "matchPattern": "^build ", "action": "ignore",
	}}, actor)
	if err != nil {
		t.Fatal(err)
	}

	reply := callMCPVerb(t, proto, serving.CallContext{AgentID: "reader"}, "slack.ingest", values.Map{
		"messages": []values.Map{
			{"channelId": "C01", "ts": "1793160000.000100", "body": "build finished"},
			{"channelId": "C02", "ts": "1793160001.000100", "body": "$literal message"},
		},
	})
	if reply["ingested"] != float64(1) || reply["skipped"] != float64(1) {
		t.Fatalf("slack.ingest = %#v", reply)
	}
	items := reply["items"].([]any)
	first := items[0].(map[string]any)
	if first["matchedRule"].(map[string]any)["id"] != rule.ID {
		t.Fatalf("skip result = %#v", first)
	}
	id := items[1].(map[string]any)["ref"].(map[string]any)["id"].(string)
	msg, err := store.Get((data.Record{Kind: "slack.message", ID: id}).Ref())
	if err != nil || msg.Text("body") != "$literal message" {
		t.Fatalf("ingested message = %#v, %v", msg, err)
	}
	promoted := callMCPVerb(t, proto, serving.CallContext{}, "slack.thread.promote", values.Map{
		"ref": msg.Ref(), "createTask": true, "taskType": "incident",
	})
	threadID := promoted["ref"].(map[string]any)["id"].(string)
	threadRef := (data.Record{Kind: "slack.thread", ID: threadID}).Ref()
	thread, err := store.Get(threadRef)
	if err != nil || thread.Text("watchStatus") != "watching" || !thread.Bool("hasUnread") {
		t.Fatalf("promoted thread = %#v, %v", thread, err)
	}
	callMCPVerb(t, proto, serving.CallContext{}, "slack.thread.dismiss", values.Map{"ref": threadRef})
	thread, err = store.Get(threadRef)
	if err != nil || thread.Text("watchStatus") != "dismissed" || thread.Bool("hasUnread") {
		t.Fatalf("dismissed thread = %#v, %v", thread, err)
	}

	fromSignals := callMCPVerb(t, proto, serving.CallContext{}, "slack.ingest", values.Map{
		"signals": `{"signals":[{"key":"C02/1793160002.000100","text":"New reply","url":"https://example.invalid/slack?thread_ts=1793160001.000100"}]}`,
	})
	if fromSignals["ingested"] != float64(1) {
		t.Fatalf("raw o-slack ingest = %#v", fromSignals)
	}
	rawItems := fromSignals["items"].([]any)
	callMCPVerb(t, proto, serving.CallContext{}, "slack.message.dismiss", values.Map{
		"ref": rawItems[0].(map[string]any)["ref"],
	})
	thread, err = store.Get(threadRef)
	if err != nil || thread.Bool("hasUnread") {
		t.Fatalf("thread after reply dismissal = %#v, %v", thread, err)
	}
}

func TestSlackReviewPageReadToggle(t *testing.T) {
	store, proto := openPrototypeStore(t)
	actor := records.DefaultActor
	actor.Kind, actor.ID = "user", "oncall"
	if _, _, err := store.UpsertSlackMessage(data.SlackMessageInput{
		ChannelID: "C01", TS: "1793160000.000100", Body: "Please review",
	}, actor); err != nil {
		t.Fatal(err)
	}
	page, err := proto.UI().Open(values.Route{View: "slack_review"})
	if err != nil {
		t.Fatal(err)
	}
	screen := proto.UI().Mount(page)
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 150, Height: 55}}
	items := func(regionID string) []values.Record {
		t.Helper()
		region, ok := screen.Top().Page().RegionByID("slack_review/" + regionID)
		if !ok {
			var ids []string
			for _, region := range screen.Top().Page().Regions() {
				ids = append(ids, region.ID())
			}
			t.Fatalf("review page %q has no %q region (regions %v)", screen.ActiveRoute().View, regionID, ids)
		}
		return region.Nav().VisibleItems().Items()
	}
	if got := items("threads"); len(got) != 1 {
		t.Fatalf("initial review queue = %v", got)
	}
	checkBinding := func(key, verb string) {
		t.Helper()
		command, ready := proto.Actions().Evaluate(values.KeyEvent{Key: key, Text: key}, screen).Command()
		if !ready || command.Verb != verb {
			t.Fatalf("key %q resolved to %q, want %q", key, command.Verb, verb)
		}
	}
	checkBinding("x", "slack.thread.dismiss")
	checkBinding("w", "slack.thread.promote")
	screen = screen.FocusRegion("slack_review/messages")
	checkBinding("x", "slack.message.dismiss")
	checkBinding("w", "slack.thread.promote")
	if got := items("messages"); len(got) != 1 || got[0].Kind() != "slack.message" {
		t.Fatalf("thread follower = %v", got)
	}

	screen, _, _, err = proto.Step(screen, values.KeyEvent{Key: "m", Text: "m"}, target)
	if err != nil {
		t.Fatal(err)
	}
	if got := items("threads"); len(got) != 0 {
		t.Fatalf("review queue after m = %v", got)
	}
	if _, _, err := store.UpsertSlackMessage(data.SlackMessageInput{
		ChannelID: "C01", TS: "1793160001.000100", ThreadTS: "1793160000.000100", Body: "Another reply",
	}, actor); err != nil {
		t.Fatal(err)
	}
	screen, _, _, err = proto.Step(screen, values.KeyEvent{}, target)
	if err != nil {
		t.Fatal(err)
	}
	if got := items("threads"); len(got) != 1 {
		t.Fatalf("review queue after new reply = %v", got)
	}

	if _, _, err := store.UpsertSlackMessage(data.SlackMessageInput{
		ChannelID: "C02", TS: "1793160001.000101", Body: "More recent by a microsecond",
	}, actor); err != nil {
		t.Fatal(err)
	}
	screen, _, _, err = proto.Step(screen, values.KeyEvent{}, target)
	if err != nil {
		t.Fatal(err)
	}
	if got := items("threads"); len(got) != 2 || got[0].Field("channelId").DisplayText() != "C02" {
		t.Fatalf("review queue should use timestamp order across fractional precision: %v", got)
	}
}

func TestSlackTriagePages(t *testing.T) {
	store, proto := openPrototypeStore(t)
	actor := records.DefaultActor
	for _, category := range []string{"incident", "access", ""} {
		_, _, err := store.Create(data.CreateInput{Kind: "slack.thread", Fields: map[string]any{
			"threadKey": "test:" + category, "taskType": category,
		}}, actor)
		if err != nil {
			t.Fatal(err)
		}
	}
	oncall, err := proto.UI().Open(values.Route{View: "oncall_actions"})
	if err != nil {
		t.Fatal(err)
	}
	actions, found := oncall.RegionByID("oncall_actions/actions")
	if !found {
		var ids []string
		for _, region := range oncall.Regions() {
			ids = append(ids, region.ID())
		}
		t.Fatalf("oncall page %q has no actions region (regions %v)", oncall.Route().View, ids)
	}
	got := make(map[string]int)
	for _, group := range actions.Nav().Groups() {
		got[group.Label] = len(group.Items.Items())
	}
	if len(got) != 2 || got["incident"] != 1 || got["access"] != 1 {
		t.Fatalf("oncall groups = %v", got)
	}

	rules, err := proto.UI().Open(values.Route{View: "triage_rules"})
	if err != nil {
		t.Fatal(err)
	}
	screen := proto.UI().Mount(rules)
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 150, Height: 55}}
	for _, key := range []string{"g", "c"} {
		screen, _, _, err = proto.Step(screen, values.KeyEvent{Key: key, Text: key}, target)
		if err != nil {
			t.Fatal(err)
		}
	}
	query, err := store.Query(data.Query{Kind: "triage.rule"})
	if err != nil {
		t.Fatal(err)
	}
	if len(query.Items) != 1 || query.Items[0].Bool("enabled") {
		t.Fatalf("rule draft = %v", query.Items)
	}
}
