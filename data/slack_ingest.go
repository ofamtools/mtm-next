package data

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"ofam.dev/ochazuke/core"
)

// SlackMessageInput is a Slack message or the message details carried by a
// signal. Empty optional values leave existing properties alone.
type SlackMessageInput struct {
	ChannelID     string
	TS            string
	ThreadTS      string
	AuthorSlackID string
	AuthorHandle  string
	AuthorEmail   string
	Body          string
	BodyPreview   bool // A clipped or trimmed signal body fills only an empty body.
	URL           string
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

// UpsertSlackMessage stores one message by messageKey. Its noun's linkFrom
// rules derive the edges and create their targets. The message and the
// thread's changes share one change set.
func (s *Store) UpsertSlackMessage(in SlackMessageInput, actor core.Actor) (*Record, *ChangeSet, error) {
	at, err := in.messageTime()
	if err != nil {
		return nil, nil, err
	}
	const kind = "slack.message"
	key := in.ChannelID + ":" + in.TS
	fields := map[string]any{"messageKey": key, "channelId": in.ChannelID, "ts": in.TS}
	var ref core.Ref
	cs, err := s.write(actor, "slack.message.upsert", "upsert Slack message "+key, 0, false, func(t *txn) error {
		existing, err := t.slackRecordByKey(kind, "messageKey", key)
		if err != nil {
			return err
		}
		threadTS := in.ThreadTS
		if threadTS == "" && existing != nil {
			threadTS = existing.Text("threadTs")
		}
		if threadTS == "" {
			threadTS = in.TS
		}
		threadKey := in.ChannelID + ":" + threadTS
		fields["threadTs"], fields["threadKey"] = threadTS, threadKey
		for name, value := range map[string]string{
			"authorSlackId": in.AuthorSlackID,
			"authorHandle":  in.AuthorHandle,
			"authorEmail":   in.AuthorEmail,
			"url":           in.URL,
		} {
			if value != "" {
				fields[name] = value
			}
		}
		if in.Body != "" && (!in.BodyPreview || existing == nil || existing.Text("body") == "") {
			fields["body"] = in.Body
		}
		if existing == nil {
			ref = core.Ref{Kind: kind, ID: newID()}
			if err := t.createRouted(ref, CreateInput{Kind: kind, Fields: fields}, actor); err != nil {
				return err
			}
		} else {
			ref = existing.Ref()
			if err := t.patch(PatchInput{Ref: ref, Fields: fields}); err != nil {
				return err
			}
		}
		author := in.AuthorSlackID
		if author == "" && existing != nil {
			author = existing.Text("authorSlackId")
		}
		return t.updateSlackThread(threadKey, ref, in.TS == threadTS, author, at)
	})
	if err != nil {
		return nil, nil, err
	}
	rec, err := s.Get(ref)
	return rec, cs, err
}

// slackRecordByKey uses the store's natural key lookup and archive preference
// inside the transaction. An absent target is returned as nil.
func (t *txn) slackRecordByKey(kind, field, key string) (*Record, error) {
	matches, err := byField(t.tx, kind, field, key, "", nil)
	if err != nil || len(matches) == 0 {
		return nil, err
	}
	return t.s.finish(t.tx, matches, key)
}

func (t *txn) updateSlackThread(key string, message core.Ref, root bool, author string, at time.Time) error {
	thread, err := t.slackRecordByKey("slack.thread", "threadKey", key)
	if err != nil || thread == nil {
		return err
	}
	fields := map[string]any{}
	if at.After(thread.Time("lastMessageAt")) {
		fields["lastMessageAt"] = at.Format(TimeFormat)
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
