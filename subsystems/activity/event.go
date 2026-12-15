package activity

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"ofam.dev/mtm-next/ext/transcripts"
	"ofam.dev/mtm-next/panesearch"
	"ofam.dev/mtm-next/subsystems/values"
)

// Event types.
const (
	Reason   = "reason"
	Tool     = "tool"
	Steer    = "steer"
	Reply    = "reply"
	Destruct = "destruct"
)

const maxTitle = 240 // runes of an event's one-line title

// Event is one thing that happened on a turn, or one destructive change.
type Event struct {
	id, kind, tool, text, action string
	turn, record                 values.Ref
	at                           time.Time
}

// Record is the event as an activity.event record, with secrets masked.
func (e Event) Record() values.Record {
	text := panesearch.MaskSecrets(e.text)
	title := oneLine(text)
	if e.tool != "" {
		title = strings.TrimSuffix(e.tool+": "+title, ": ")
	}
	fields := values.Map{"title": title, "eventType": e.kind, "text": text, "at": stamp(e.at)}
	if e.tool != "" {
		fields["tool"] = e.tool
	}
	if e.action != "" {
		fields["action"] = e.action
	}
	if !e.turn.IsZero() {
		fields["turn"] = e.turn
	}
	if !e.record.IsZero() {
		fields["record"] = e.record
	}
	return values.NewRecord(values.Ref{Kind: Kind, ID: e.id}, values.Schema{Kind: Kind}, fields, nil, nil)
}

func stamp(at time.Time) string {
	if at.IsZero() {
		return ""
	}
	return at.UTC().Format(time.RFC3339Nano)
}

func oneLine(text string) string {
	runes := []rune(strings.Join(strings.Fields(text), " "))
	if len(runes) > maxTitle {
		return string(runes[:maxTitle-1]) + "…"
	}
	return string(runes)
}

// turnSpan is the part of a turn its events are told from.
type turnSpan struct {
	ref              values.Ref
	prompt, response string
	start, end       time.Time // end is zero while the turn runs
}

func newTurnSpan(turn values.Record) turnSpan {
	return turnSpan{
		ref: turn.Ref(), prompt: turn.Field("prompt").DisplayText(), response: turn.Field("response").DisplayText(),
		start: parseTime(turn, "startedAt", "createdAt"), end: parseTime(turn, "endedAt"),
	}
}

func parseTime(rec values.Record, fields ...string) time.Time {
	for _, field := range fields {
		if at, err := time.Parse(time.RFC3339Nano, rec.Field(field).DisplayText()); err == nil {
			return at
		}
	}
	return time.Time{}
}

// clockSlack covers the time between a harness writing a prompt to its log
// and the hook that records the turn.
const clockSlack = 5 * time.Second

// window is the stretch of the log to look for the turn's events in. Turn
// times are whole seconds, so the end takes in the second it names.
func (t turnSpan) window() (start, end time.Time) {
	if !t.end.IsZero() {
		end = t.end.Add(time.Second)
	}
	return t.start.Add(-clockSlack), end
}

// Events tells the turn from the log entries of its window. Text the agent
// wrote before its last message was said on the way there, so it counts as
// reasoning; the last message is the reply once the turn has ended.
func (t turnSpan) Events(entries []transcripts.Entry) []Event {
	entries = t.own(entries)
	last := -1
	if !t.end.IsZero() || t.response != "" {
		for i, entry := range entries {
			if entry.Kind == transcripts.Message {
				last = i
			}
		}
	}
	reply := Event{id: t.ref.ID + "/reply", kind: Reply, text: t.response, turn: t.ref, at: t.end}
	var out []Event
	for i, entry := range entries {
		event := Event{id: fmt.Sprintf("%s/%d", t.ref.ID, i), text: entry.Text, tool: entry.Tool, turn: t.ref, at: entry.At}
		switch entry.Kind {
		case transcripts.Prompt:
			event.kind = Steer
		case transcripts.Tool:
			event.kind = Tool
		case transcripts.Reasoning:
			event.kind = Reason
		case transcripts.Message:
			if i == last {
				reply.text, reply.at = cmp.Or(t.response, entry.Text), entry.At
				continue
			}
			event.kind = Reason
		}
		out = append(out, event)
	}
	if reply.text != "" {
		out = append(out, reply)
	}
	return out
}

// own drops the entries of the turn before and the turn's own prompt, which
// the turn's row already shows.
func (t turnSpan) own(entries []transcripts.Entry) []transcripts.Entry {
	prompt := oneLine(t.prompt)
	if prompt != "" {
		at := slices.IndexFunc(entries, func(entry transcripts.Entry) bool {
			text := oneLine(entry.Text)
			return entry.Kind == transcripts.Prompt && text != "" && (strings.HasPrefix(prompt, text) || strings.HasPrefix(text, strings.TrimSuffix(prompt, "…")))
		})
		if at >= 0 {
			return entries[at+1:]
		}
	}
	return slices.DeleteFunc(slices.Clone(entries), func(entry transcripts.Entry) bool { return entry.At.Before(t.start) })
}
