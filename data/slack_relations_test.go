package data

import (
	"testing"
	"time"

	"ofam.dev/ochazuke/core"
)

func TestSlackMessageDerivesRelations(t *testing.T) {
	t.Parallel()
	s := openTest(t)
	msg := create(t, s, "slack.message", map[string]any{
		"messageKey":    "C0123ABCD:1793163600.000200",
		"channelId":     "C0123ABCD",
		"threadKey":     "C0123ABCD:1793160000.000100",
		"threadTs":      "1793160000.000100",
		"authorSlackId": "U000AUTHOR",
		"authorHandle":  "@author",
		"authorEmail":   "author@example.com",
		"body":          "Ping <@U00MENTION> and <@U000AUTHOR> (again <@U00MENTION>). U0BARE <https://example.com/incident|details>",
	})

	channel := slackLinkedRecord(t, s, msg.Ref(), "channel")
	if channel.Kind != "slack.channel" || channel.Text("channelId") != "C0123ABCD" {
		t.Fatalf("channel = %+v", channel)
	}
	thread := slackLinkedRecord(t, s, msg.Ref(), "thread")
	if thread.Kind != "slack.thread" || thread.Text("threadKey") != "C0123ABCD:1793160000.000100" ||
		thread.Text("channelId") != "C0123ABCD" || thread.Text("threadTs") != "1793160000.000100" {
		t.Fatalf("thread = %+v", thread)
	}
	if got := slackLinkedRecord(t, s, thread.Ref(), "channel"); got.Ref() != channel.Ref() {
		t.Fatalf("thread channel = %s, want %s", RefText(got.Ref()), RefText(channel.Ref()))
	}
	author := slackLinkedRecord(t, s, msg.Ref(), "author")
	if author.Kind != "slack.user" || author.Text("slackId") != "U000AUTHOR" ||
		author.Text("handle") != "@author" || author.Text("email") != "author@example.com" {
		t.Fatalf("author = %+v", author)
	}
	mentions, err := s.RelatedRecords(msg.Ref(), "mention", Outgoing)
	if err != nil {
		t.Fatal(err)
	}
	mentioned := map[string]core.Ref{}
	for _, rec := range mentions {
		mentioned[rec.Text("slackId")] = rec.Ref()
	}
	if len(mentions) != 2 || mentioned["U000AUTHOR"] != author.Ref() || mentioned["U00MENTION"].Kind != "slack.user" {
		t.Fatalf("mentions = %+v, want the author and U00MENTION", mentions)
	}
	context := slackLinkedRecord(t, s, msg.Ref(), "context")
	if context.Kind != "context" || context.Text("value") != "https://example.com/incident" {
		t.Fatalf("context = %+v", context)
	}
}

func TestSlackAuthorUsesFirstResolvedIdentity(t *testing.T) {
	t.Parallel()
	s := openTest(t)
	handle := create(t, s, "slack.user", map[string]any{"handle": "@first"})
	email := create(t, s, "slack.user", map[string]any{"email": "second@example.com"})
	msg := create(t, s, "slack.message", map[string]any{
		"authorHandle": "@missing",
		"authorEmail":  "second@example.com",
	})
	if got := slackLinkedRecord(t, s, msg.Ref(), "author"); got.Ref() != email.Ref() {
		t.Fatalf("fallback author = %s, want %s", RefText(got.Ref()), RefText(email.Ref()))
	}

	if _, _, err := s.Patch(PatchInput{Ref: msg.Ref(), Fields: map[string]any{"authorHandle": "@first"}}, owner); err != nil {
		t.Fatal(err)
	}
	if got := slackLinkedRecord(t, s, msg.Ref(), "author"); got.Ref() != handle.Ref() {
		t.Fatalf("first fallback author = %s, want %s", RefText(got.Ref()), RefText(handle.Ref()))
	}

	if _, _, err := s.Patch(PatchInput{Ref: msg.Ref(), Fields: map[string]any{"authorSlackId": "U0CANONICAL"}}, owner); err != nil {
		t.Fatal(err)
	}
	canonical := slackLinkedRecord(t, s, msg.Ref(), "author")
	if canonical.Text("slackId") != "U0CANONICAL" || canonical.Ref() == handle.Ref() || canonical.Ref() == email.Ref() {
		t.Fatalf("canonical author = %+v", canonical)
	}

	if _, _, err := s.Patch(PatchInput{Ref: msg.Ref(), Fields: map[string]any{"authorSlackId": nil}}, owner); err != nil {
		t.Fatal(err)
	}
	if got := slackLinkedRecord(t, s, msg.Ref(), "author"); got.Ref() != handle.Ref() {
		t.Fatalf("author after clearing Slack ID = %s, want %s", RefText(got.Ref()), RefText(handle.Ref()))
	}
}

func TestSlackMessageUpsertKeepsThreadActivity(t *testing.T) {
	t.Parallel()
	s := openTest(t)
	reply := SlackMessageInput{
		ChannelID:     "C0123ABCD",
		TS:            "1793163600.000200",
		ThreadTS:      "1793160000.000100",
		AuthorSlackID: "U000REPLY",
		Body:          "Reply",
	}
	type result struct {
		record *Record
		change *ChangeSet
		err    error
	}
	// Race the writes to the same new natural key.
	start, results := make(chan struct{}), make(chan result, 2)
	for range 2 {
		go func() {
			<-start
			rec, cs, err := s.UpsertSlackMessage(reply, owner)
			results <- result{record: rec, change: cs, err: err}
		}()
	}
	close(start)
	a, b := <-results, <-results
	if a.err != nil || b.err != nil {
		t.Fatalf("concurrent upsert errors: %v, %v", a.err, b.err)
	}
	if a.record.Ref() != b.record.Ref() || (a.change == nil) == (b.change == nil) {
		t.Fatalf("concurrent upserts = %+v, %+v; want one write and one no-op", a, b)
	}
	msg := a.record
	const messageKey = "C0123ABCD:1793163600.000200"
	if msg.Text("messageKey") != messageKey || msg.Text("threadKey") != "C0123ABCD:1793160000.000100" {
		t.Fatalf("reply key fields = %+v", msg)
	}

	if record, err := s.GetByField("slack.message", "messageKey", messageKey); err != nil || record.Ref() != msg.Ref() {
		t.Fatalf("lookup by messageKey = %+v, %v", record, err)
	}

	root, _, err := s.UpsertSlackMessage(SlackMessageInput{
		ChannelID: reply.ChannelID, TS: reply.ThreadTS, AuthorSlackID: "U000ROOT",
	}, owner)
	if err != nil {
		t.Fatal(err)
	}
	thread := slackLinkedRecord(t, s, root.Ref(), "thread")
	if ref, ok := thread.RefField("rootMessage"); !ok || ref != root.Ref() {
		t.Fatalf("rootMessage = %+v, want %+v", ref, root.Ref())
	}
	if got := slackLinkedRecord(t, s, thread.Ref(), "author"); got.Text("slackId") != "U000ROOT" {
		t.Fatalf("thread author = %+v", got)
	}
	if last := thread.Time("lastMessageAt"); !last.Equal(time.Unix(1793163600, 200000)) {
		t.Fatalf("lastMessageAt = %v, want the newer reply's timestamp", last)
	}

	if _, _, err := s.Archive(msg.Ref(), owner); err != nil {
		t.Fatal(err)
	}
	again, cs, err := s.UpsertSlackMessage(SlackMessageInput{
		ChannelID: reply.ChannelID, TS: reply.TS, Body: "Rep…", BodyPreview: true,
	}, owner)
	if err != nil || cs != nil || again.Ref() != msg.Ref() || !again.IsArchived() ||
		again.Text("threadTs") != reply.ThreadTS || again.Text("body") != reply.Body ||
		again.Text("authorSlackId") != reply.AuthorSlackID {
		t.Fatalf("sparse replay = %+v, change = %+v, err = %v", again, cs, err)
	}
}

func TestParseSlackSignals(t *testing.T) {
	t.Parallel()
	raw := []byte(`{"dry_run":true,"signals":[
		{"kind":"thread","key":"C0123ABCD/1793163600.000200","title":"Thread reply: someone",
		"text":"Reply <@U0123ABCD>","channel":"C0123ABCD","ts":"1793163600.000200",
		"url":"https://example.slack.com/archives/C0123ABCD/p1793163600000200?thread_ts=1793160000.000100&cid=C0123ABCD"},
		{"kind":"channel","key":"C0123ABCD/1793160000.000100","text":"Root"}
	]}`)
	messages, err := ParseSlackSignals(raw)
	if err != nil || len(messages) != 2 {
		t.Fatalf("ParseSlackSignals = %+v, %v", messages, err)
	}
	want := SlackMessageInput{
		ChannelID: "C0123ABCD", TS: "1793163600.000200", ThreadTS: "1793160000.000100", Body: "Reply <@U0123ABCD>", BodyPreview: true,
		URL: "https://example.slack.com/archives/C0123ABCD/p1793163600000200?thread_ts=1793160000.000100&cid=C0123ABCD",
	}
	if messages[0] != want {
		t.Fatalf("reply = %+v, want %+v", messages[0], want)
	}
	if want := (SlackMessageInput{ChannelID: "C0123ABCD", TS: "1793160000.000100", Body: "Root", BodyPreview: true}); messages[1] != want {
		t.Fatalf("root = %+v, want %+v", messages[1], want)
	}
	if messages, err := ParseSlackSignals([]byte(`{"first":true,"signals":null}`)); err != nil || len(messages) != 0 {
		t.Fatalf("baseline = %+v, %v", messages, err)
	}
	if _, err := ParseSlackSignals([]byte(`{"signals":[{"key":"h/301607e015659125"}]}`)); err == nil {
		t.Fatal("expected an error for a signal without a Slack message identity")
	}
}

func slackLinkedRecord(t *testing.T, s *Store, from core.Ref, relation string) Record {
	t.Helper()
	records, err := s.RelatedRecords(from, relation, Outgoing)
	if err != nil || len(records) != 1 {
		t.Fatalf("%s %s relations = %+v, %v; want one target", RefText(from), relation, records, err)
	}
	return records[0]
}
