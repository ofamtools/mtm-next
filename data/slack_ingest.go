package data

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"strconv"
	"strings"
	"time"

	"ofam.dev/ochazuke/core"
)

// SlackMessageInput is a Slack message or the message details carried by a
// signal. Empty optional values leave existing properties alone.
type SlackMessageInput struct {
	ChannelID     string `json:"channelId"`
	ChannelName   string `json:"channelName,omitempty"`
	TS            string `json:"ts"`
	ThreadTS      string `json:"threadTs,omitempty"`
	AuthorSlackID string `json:"authorSlackId,omitempty"`
	AuthorHandle  string `json:"authorHandle,omitempty"`
	AuthorEmail   string `json:"authorEmail,omitempty"`
	Body          string `json:"body,omitempty"`
	BodyPreview   bool   `json:"bodyPreview,omitempty"` // A clipped body fills only an empty body.
	URL           string `json:"url,omitempty"`
	Source        string `json:"source,omitempty"`
	Tags          string `json:"tags,omitempty"`
	TaskType      string `json:"taskType,omitempty"`
}

// ParseSlackSignals reads the SignalRun JSON printed by o-slack. Signals
// carry message text and identity, with a reply's thread timestamp in its
// permalink when available. Author identity comes from full message input.
func ParseSlackSignals(raw []byte) ([]SlackMessageInput, error) {
	var run struct {
		Signals json.RawMessage `json:"signals"`
	}
	if err := json.Unmarshal(raw, &run); err != nil {
		return nil, fmt.Errorf("decode o-slack signal run: %w", err)
	}
	if run.Signals == nil {
		return nil, fmt.Errorf("decode o-slack signal run: missing signals")
	}
	var signals []struct {
		Key     string `json:"key"`
		Channel string `json:"channel"`
		TS      string `json:"ts"`
		Text    string `json:"text"`
		URL     string `json:"url"`
	}
	if err := json.Unmarshal(run.Signals, &signals); err != nil {
		return nil, fmt.Errorf("decode o-slack signals: %w", err)
	}
	messages := make([]SlackMessageInput, 0, len(signals))
	for i, sig := range signals {
		in := SlackMessageInput{ChannelID: sig.Channel, TS: sig.TS, Body: sig.Text, BodyPreview: true, URL: sig.URL}
		// o-slack uses CHANNEL/TS as its message key whenever both are known.
		if ch, ts, ok := strings.Cut(sig.Key, "/"); ok && ch != "h" {
			if in.ChannelID == "" {
				in.ChannelID = ch
			}
			if in.TS == "" {
				in.TS = ts
			}
		}
		if permalink, err := url.Parse(in.URL); err == nil {
			in.ThreadTS = permalink.Query().Get("thread_ts")
		}
		if _, err := in.messageTime(); err != nil {
			return nil, fmt.Errorf("o-slack signal %d: %w", i+1, err)
		}
		messages = append(messages, in)
	}
	return messages, nil
}

// SlackIngestResult records the data write or the rule that skipped it.
type SlackIngestResult struct {
	Message   *Record       `json:"message,omitempty"`
	ChangeSet *ChangeSet    `json:"changeSet,omitempty"`
	Outcome   TriageOutcome `json:"outcome"`
}

// UpsertSlackMessage keeps the record API for existing callers. A skipped
// input returns nil, nil, nil. IngestSlackMessage includes the rule decision.
func (s *Store) UpsertSlackMessage(in SlackMessageInput, actor core.Actor) (*Record, *ChangeSet, error) {
	result, err := s.IngestSlackMessage(in, actor)
	return result.Message, result.ChangeSet, err
}

// IngestSlackMessage applies detection rules before creating any records. All
// accepted writes, links and actions share one change set.
func (s *Store) IngestSlackMessage(in SlackMessageInput, actor core.Actor) (SlackIngestResult, error) {
	at, err := in.messageTime()
	if err != nil {
		return SlackIngestResult{}, err
	}
	var result SlackIngestResult
	key := in.ChannelID + ":" + in.TS
	var ref core.Ref
	result.ChangeSet, err = s.write(actor, "slack.message.upsert", "upsert Slack message "+key, 0, false, func(t *txn) error {
		message, thread, fields, err := t.slackIngestRecords(in, key)
		if err != nil {
			return err
		}
		context := triageContext{
			message: message, thread: thread, source: in.source(),
			channelName: in.ChannelName, tags: SplitTagNames(in.Tags),
		}
		plan, err := s.planSlackTriage(t.tx, TriageOnDetect, context)
		if err != nil {
			return err
		}
		result.Outcome = plan.outcome
		if result.Outcome.Skipped {
			return nil
		}
		ref, err = t.saveSlackMessage(message, fields, in, at)
		if err != nil || result.Outcome.MatchedRule.ID == "" {
			return err
		}
		message, err = s.loadRecord(t.tx, ref)
		if err != nil {
			return err
		}
		thread, err = t.slackThreadOf(message)
		if err != nil {
			return err
		}
		return t.applyTriagePlan(plan, message, thread, false, "", &result.Outcome)
	})
	if err != nil {
		return SlackIngestResult{}, err
	}
	if !result.Outcome.Skipped {
		result.Message, err = s.Get(ref)
	}
	return result, err
}

// slackIngestRecords overlays the incoming fields on the stored message for
// rule matching, with a prospective thread if the link has no target yet.
func (t *txn) slackIngestRecords(in SlackMessageInput, key string) (message, thread *Record, fields map[string]any, err error) {
	existing, err := t.slackRecordByKey(slackMessageKind, "messageKey", key)
	if err != nil {
		return nil, nil, nil, err
	}
	message = &Record{Kind: slackMessageKind, ArchiveStatus: ArchiveActive}
	if existing != nil {
		*message = *existing
	}
	threadTS := in.ThreadTS
	if threadTS == "" {
		threadTS = message.Text("threadTs")
	}
	if threadTS == "" {
		threadTS = in.TS
	}
	threadKey := in.ChannelID + ":" + threadTS
	fields = map[string]any{
		"messageKey": key, "channelId": in.ChannelID, "ts": in.TS,
		"threadTs": threadTS, "threadKey": threadKey,
		"source": cmp.Or(message.Text("source"), in.source()),
	}
	for name, value := range map[string]string{
		"authorSlackId": in.AuthorSlackID, "authorHandle": in.AuthorHandle,
		"authorEmail": in.AuthorEmail, "url": in.URL, "taskType": in.TaskType,
	} {
		if value != "" {
			fields[name] = value
		}
	}
	if in.Body != "" && (!in.BodyPreview || message.Text("body") == "") {
		fields["body"] = in.Body
	}
	message.Fields = message.MergedFields()
	message.Local = nil
	maps.Copy(message.Fields, fields)
	thread, err = t.slackRecordByKey(slackThreadKind, "threadKey", threadKey)
	if err == nil && thread == nil {
		thread = &Record{
			Kind: slackThreadKind, ArchiveStatus: ArchiveActive,
			Fields: map[string]any{"threadKey": threadKey, "channelId": in.ChannelID, "watchStatus": "unwatched"},
		}
	}
	return message, thread, fields, err
}

func (t *txn) saveSlackMessage(message *Record, fields map[string]any, in SlackMessageInput, at time.Time) (core.Ref, error) {
	ref := message.Ref()
	if ref.ID == "" {
		ref.ID = newID()
		if err := t.createRouted(ref, CreateInput{Kind: ref.Kind, Fields: fields}, t.actor); err != nil {
			return ref, err
		}
	} else if err := t.patch(PatchInput{Ref: ref, Fields: fields}); err != nil {
		return ref, err
	}
	for _, name := range SplitTagNames(in.Tags) {
		if err := t.addTag(ref, name); err != nil {
			return ref, err
		}
	}
	if in.ChannelName != "" {
		channel, err := t.slackRecordByKey("slack.channel", "channelId", in.ChannelID)
		if err != nil {
			return ref, err
		}
		if channel != nil && channel.Text("name") != in.ChannelName {
			if err := t.patch(PatchInput{Ref: channel.Ref(), Fields: map[string]any{"name": in.ChannelName}}); err != nil {
				return ref, err
			}
		}
	}
	return ref, t.updateSlackThread(message.Text("threadKey"), ref,
		in.TS == message.Text("threadTs"), message.Text("authorSlackId"), at, message.Text("body"))
}

// slackRecordByKey uses the store's natural key lookup and archive preference.
func (t *txn) slackRecordByKey(kind, field, key string) (*Record, error) {
	return t.s.slackRecordByKey(t.tx, kind, field, key)
}

func (s *Store) slackRecordByKey(q querier, kind, field, key string) (*Record, error) {
	if key == "" {
		return nil, nil
	}
	matches, err := byField(q, kind, field, key, "", nil)
	if err != nil || len(matches) == 0 {
		return nil, err
	}
	return s.finish(q, matches, key)
}

func (t *txn) updateSlackThread(key string, message core.Ref, root bool, author string, at time.Time, body string) error {
	thread, err := t.slackRecordByKey(slackThreadKind, "threadKey", key)
	if err != nil || thread == nil {
		return err
	}
	fields := map[string]any{}
	if at.After(thread.Time("lastMessageAt")) {
		fields["lastMessageAt"] = at.Format(TimeFormat)
	}
	if thread.Text("summary") == "" && body != "" {
		fields["summary"] = slackTriageTitle(body)
	}
	if root {
		if current, _ := thread.RefField("rootMessage"); current != message {
			fields["rootMessage"] = message
		}
		if author != "" && author != thread.Text("authorSlackId") {
			fields["authorSlackId"] = author
		}
	}
	if len(fields) == 0 {
		return nil
	}
	return t.patch(PatchInput{Ref: thread.Ref(), Fields: fields})
}

func (in SlackMessageInput) source() string {
	if source := strings.TrimSpace(in.Source); source != "" {
		return source
	}
	if in.BodyPreview {
		return "signal"
	}
	return "slack"
}

// Validate checks the Slack identity before a caller starts a batch.
func (in SlackMessageInput) Validate() error {
	_, err := in.messageTime()
	return err
}

func (in SlackMessageInput) messageTime() (time.Time, error) {
	if strings.TrimSpace(in.ChannelID) == "" {
		return time.Time{}, fmt.Errorf("Slack message needs a channel ID")
	}
	at, err := slackTimestamp(in.TS)
	if err != nil {
		return time.Time{}, err
	}
	if in.ThreadTS != "" {
		if _, err := slackTimestamp(in.ThreadTS); err != nil {
			return time.Time{}, fmt.Errorf("thread timestamp: %w", err)
		}
	}
	return at, nil
}

// slackTimestamp converts Slack's decimal seconds without a floating-point
// round trip that could discard the original fractional precision.
func slackTimestamp(ts string) (time.Time, error) {
	seconds, fraction, hasFraction := strings.Cut(ts, ".")
	sec, err := strconv.ParseUint(seconds, 10, 63)
	if err != nil || sec == 0 {
		return time.Time{}, fmt.Errorf("invalid Slack timestamp %q", ts)
	}
	var ns uint64
	if hasFraction {
		if len(fraction) == 0 || len(fraction) > 9 {
			return time.Time{}, fmt.Errorf("invalid Slack timestamp %q", ts)
		}
		ns, err = strconv.ParseUint(fraction+strings.Repeat("0", 9-len(fraction)), 10, 32)
		if err != nil {
			return time.Time{}, fmt.Errorf("invalid Slack timestamp %q", ts)
		}
	}
	return time.Unix(int64(sec), int64(ns)).UTC(), nil
}
