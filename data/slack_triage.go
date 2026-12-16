package data

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"

	"ofam.dev/ochazuke/core"
)

const (
	TriageOnDetect  = "on_detect"
	TriageOnPromote = "on_promote"

	slackMessageKind = "slack.message"
	slackThreadKind  = "slack.thread"
)

// TriageOutcome reports the matching decision and any resulting artifacts.
// Evaluation returns the decision. A write also returns the artifact refs.
type TriageOutcome struct {
	Skipped       bool       `json:"skipped"`
	MatchedRule   core.Ref   `json:"matchedRule,omitempty"`
	TaskType      string     `json:"taskType,omitempty"`
	Watching      bool       `json:"watching,omitempty"`
	CreateTask    bool       `json:"createTask,omitempty"`
	Task          core.Ref   `json:"task,omitempty"`
	Deliveries    []core.Ref `json:"deliveries,omitempty"`
	Notifications []core.Ref `json:"notifications,omitempty"`
	Problems      []string   `json:"problems,omitempty"`
}

type triageContext struct {
	message     *Record
	thread      *Record
	source      string
	channelName string
	tags        []string
}

// EvaluateTriageRules reads the matching decision without writing records.
// Slack ingestion and promotion evaluate the same plan in their transaction.
func (s *Store) EvaluateTriageRules(trigger string, msg, thread *Record, _ core.Actor) (TriageOutcome, error) {
	tx, err := s.db.BeginTx(context.Background(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return TriageOutcome{}, err
	}
	defer tx.Rollback()
	plan, err := s.planSlackTriage(tx, trigger, triageContext{message: msg, thread: thread})
	return plan.outcome, err
}

func (s *Store) planSlackTriage(q querier, trigger string, target triageContext) (triagePlan, error) {
	subject, err := s.slackTriageSubject(q, target)
	if err != nil {
		return triagePlan{trigger: trigger}, err
	}
	return s.planTriageRules(q, trigger, subject)
}

// slackTriageSubject reads a Slack message and thread as a triage subject:
// the same keys a signal carries (source, channel, author, body, title,
// tags, taskType) plus every stored field of the message.
func (s *Store) slackTriageSubject(q querier, target triageContext) (triageSubject, error) {
	var subject triageSubject
	message, thread := triageRecord(target.message), triageRecord(target.thread)
	subject.env = map[string]any{}
	for _, rec := range []Record{thread, message} {
		for k, v := range rec.MergedFields() {
			subject.env[k] = v
		}
	}
	channelID := cmp.Or(message.Text("channelId"), thread.Text("channelId"))
	channel, err := s.slackRecordByKey(q, "slack.channel", "channelId", channelID)
	if err != nil {
		return subject, err
	}
	author := cmp.Or(message.Text("authorSlackId"), thread.Text("authorSlackId"))
	user, err := s.slackRecordByKey(q, "slack.user", "slackId", author)
	if err != nil {
		return subject, err
	}
	userRecord := triageRecord(user)
	source := cmp.Or(target.source, message.Text("source"), thread.Text("source"), "slack")
	subject.env["source"] = source
	subject.set("source", source)
	subject.set("channel", target.channelName, triageRecord(channel).Text("name"), channelID)
	subject.set("author", message.Text("authorHandle"), userRecord.Text("handle"), author, message.Text("authorEmail"), userRecord.Text("email"))
	threadKey := cmp.Or(thread.Text("threadKey"), message.Text("threadKey"))
	watchStatus := cmp.Or(thread.Text("watchStatus"), "unwatched")
	subject.set("thread", threadKey, watchStatus)
	subject.env["watchStatus"] = watchStatus
	subject.set("taskType", message.Text("taskType"), thread.Text("taskType"))
	subject.env["title"] = cmp.Or(thread.Text("summary"), slackTriageTitle(message.Text("body")))
	if target.message != nil {
		subject.texts = append(subject.texts, message.Text("body"))
	}
	subject.texts = append(subject.texts, thread.Text("summary"))
	tags := slices.Clone(target.tags)
	for _, rec := range []Record{message, thread} {
		if rec.ID == "" {
			continue
		}
		rels, err := relationsOf(q, rec.Ref(), RelTag, Outgoing)
		if err != nil {
			return subject, err
		}
		for _, rel := range rels {
			tag, err := s.loadRecord(q, rel.To)
			if err != nil && !errors.Is(err, ErrNotFound) {
				return subject, err
			}
			tags = append(tags, cmp.Or(triageRecord(tag).Text("name"), rel.To.ID))
		}
	}
	subject.set("tag", tags...)
	subject.env["tags"] = triageAnyList(subject.keys["tag"])
	return subject, nil
}

func triageAnyList(values []string) []any {
	out := make([]any, len(values))
	for i, v := range values {
		out[i] = v
	}
	return out
}

func triageRecord(rec *Record) Record {
	if rec == nil {
		return Record{}
	}
	return *rec
}

func (t *txn) slackThreadOf(message *Record) (*Record, error) {
	if thread, ok := message.RefField("thread"); ok && thread.Kind == slackThreadKind {
		rec, err := t.s.loadRecord(t.tx, thread)
		if !errors.Is(err, ErrNotFound) {
			return rec, err
		}
	}
	rels, err := relationsOf(t.tx, message.Ref(), "thread", Outgoing)
	if err != nil {
		return nil, err
	}
	for _, rel := range rels {
		if rel.To.Kind == slackThreadKind {
			rec, err := t.s.loadRecord(t.tx, rel.To)
			if !errors.Is(err, ErrNotFound) {
				return rec, err
			}
		}
	}
	thread, err := t.slackRecordByKey(slackThreadKind, "threadKey", message.Text("threadKey"))
	if err == nil && thread == nil {
		err = fmt.Errorf("%w: thread for %s", ErrNotFound, RefText(message.Ref()))
	}
	return thread, err
}

func (t *txn) slackThreadSubject(ref core.Ref) (message, thread *Record, err error) {
	switch ref.Kind {
	case slackMessageKind:
		message, err = t.s.loadRecord(t.tx, ref)
		if err == nil {
			thread, err = t.slackThreadOf(message)
		}
	case slackThreadKind:
		thread, err = t.s.loadRecord(t.tx, ref)
	default:
		err = fmt.Errorf("slack: expected a thread or message, got %s", RefText(ref))
	}
	return message, thread, err
}

// DismissSlackMessage marks the message dismissed. Related rollups refresh at
// the common store write boundary.
func (s *Store) DismissSlackMessage(ref core.Ref, actor core.Actor) (*Record, *ChangeSet, error) {
	if ref.Kind != slackMessageKind {
		return nil, nil, fmt.Errorf("slack: expected a message, got %s", RefText(ref))
	}
	cs, err := s.write(actor, "slack.message.dismiss", "dismiss "+RefText(ref), 0, false, func(t *txn) error {
		message, err := s.loadRecord(t.tx, ref)
		if err != nil || message.Text("dismissedAt") != "" {
			return err
		}
		return t.patch(PatchInput{Ref: ref, Fields: map[string]any{"dismissedAt": WriteTime{}}})
	})
	if err != nil {
		return nil, nil, err
	}
	message, err := s.Get(ref)
	return message, cs, err
}

// DismissSlackThread dismisses each unread active message in the same change
// set as the watch status, preserving prior read and dismissal timestamps.
func (s *Store) DismissSlackThread(ref core.Ref, actor core.Actor) (*Record, *ChangeSet, error) {
	if ref.Kind != slackThreadKind {
		return nil, nil, fmt.Errorf("slack: expected a thread, got %s", RefText(ref))
	}
	cs, err := s.write(actor, "slack.thread.dismiss", "dismiss "+RefText(ref), 0, false, func(t *txn) error {
		if err := t.patch(PatchInput{Ref: ref, Fields: map[string]any{"watchStatus": "dismissed"}}); err != nil {
			return err
		}
		messages, err := relationsOf(t.tx, ref, "thread", Incoming)
		if err != nil {
			return err
		}
		for _, link := range messages {
			if link.From.Kind != slackMessageKind {
				continue
			}
			message, err := s.loadRecord(t.tx, link.From)
			if errors.Is(err, ErrNotFound) {
				continue
			}
			if err != nil {
				return err
			}
			if message.ArchiveStatus == ArchiveActive && message.Text("readAt") == "" && message.Text("dismissedAt") == "" {
				if err := t.patch(PatchInput{Ref: message.Ref(), Fields: map[string]any{"dismissedAt": WriteTime{}}}); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	thread, err := s.Get(ref)
	return thread, cs, err
}

// SlackPromoteResult reports the watching thread and its automation artifacts.
type SlackPromoteResult struct {
	Thread    *Record       `json:"thread,omitempty"`
	ChangeSet *ChangeSet    `json:"changeSet,omitempty"`
	Outcome   TriageOutcome `json:"outcome"`
}

// PromoteSlackThread accepts a thread or a message belonging to it.
func (s *Store) PromoteSlackThread(ref core.Ref, createTask bool, taskType string, actor core.Actor) (SlackPromoteResult, error) {
	var result SlackPromoteResult
	var threadRef core.Ref
	cs, err := s.write(actor, "slack.thread.promote", "promote "+RefText(ref), 0, false, func(t *txn) error {
		message, thread, err := t.slackThreadSubject(ref)
		if err != nil {
			return err
		}
		threadRef = thread.Ref()
		if message == nil {
			if root, ok := thread.RefField("rootMessage"); ok && root.Kind == slackMessageKind {
				message, err = s.loadRecord(t.tx, root)
				if err != nil && !errors.Is(err, ErrNotFound) {
					return err
				}
			}
		}
		plan, err := s.planSlackTriage(t.tx, TriageOnPromote, triageContext{message: message, thread: thread})
		if err != nil {
			return err
		}
		result.Outcome = plan.outcome
		result.Outcome.Watching = true
		return t.applyTriagePlan(plan, message, thread, createTask, taskType, &result.Outcome)
	})
	if err != nil {
		return SlackPromoteResult{}, err
	}
	result.ChangeSet = cs
	result.Thread, err = s.Get(threadRef)
	return result, err
}

func (t *txn) applyTriagePlan(plan triagePlan, message, thread *Record, createTask bool, taskType string, out *TriageOutcome) error {
	out.TaskType = cmp.Or(strings.TrimSpace(taskType), out.TaskType)
	out.CreateTask = out.CreateTask || createTask
	if out.CreateTask {
		out.TaskType = cmp.Or(out.TaskType, triageRecord(message).Text("taskType"), thread.Text("taskType"), "follow-up")
	}
	threadFields := map[string]any{}
	if out.TaskType != "" {
		threadFields["taskType"] = out.TaskType
		if message != nil {
			if err := t.patch(PatchInput{Ref: message.Ref(), Fields: map[string]any{"taskType": out.TaskType}}); err != nil {
				return err
			}
		}
	}
	if out.Watching {
		threadFields["watchStatus"] = "watching"
	}
	if len(threadFields) > 0 {
		if err := t.patch(PatchInput{Ref: thread.Ref(), Fields: threadFields}); err != nil {
			return err
		}
	}
	if out.CreateTask {
		task, err := t.ensureSlackTask(message, thread, out.TaskType, plan.trigger == TriageOnPromote)
		if err != nil {
			return err
		}
		out.Task = task
	}
	target := slackTriageTarget(plan.trigger, message, thread)
	if err := t.applyTriageState(plan, target, out); err != nil {
		return err
	}
	return t.applyTriageEffects(plan, target, out)
}

// slackTriageTarget derives detection effects from the message and
// promotion effects from the thread, linking both.
func slackTriageTarget(trigger string, message, thread *Record) triageTarget {
	msg := triageRecord(message)
	target := triageTarget{
		state: thread.Ref(), source: thread.Ref(),
		links: []core.Ref{thread.Ref(), msg.Ref()},
		title: cmp.Or(thread.Text("summary"), thread.Text("threadKey"), "Slack triage"),
		body:  msg.Text("body"),
		env:   thread.MergedFields(),
	}
	for k, v := range msg.MergedFields() {
		target.env[k] = v
	}
	if message != nil {
		target.state = message.Ref()
		if trigger == TriageOnDetect {
			target.source = message.Ref()
		}
	}
	return target
}

func (t *txn) ensureSlackTask(message, thread *Record, category string, reuseThreadTask bool) (core.Ref, error) {
	var task core.Ref
	if message != nil {
		task, _ = message.RefField("task")
		if task.Kind == KindTask {
			if _, err := t.s.loadRecord(t.tx, task); errors.Is(err, ErrNotFound) {
				task = core.Ref{}
			} else if err != nil {
				return core.Ref{}, err
			}
		} else {
			task = core.Ref{}
		}
	}
	if task.ID == "" && (message == nil || reuseThreadTask) {
		rels, err := relationsOf(t.tx, thread.Ref(), RelDerivedFrom, Incoming)
		if err != nil {
			return task, err
		}
		for _, rel := range rels {
			if rel.From.Kind == KindTask {
				candidate, err := t.s.loadRecord(t.tx, rel.From)
				if err != nil && !errors.Is(err, ErrNotFound) {
					return task, err
				}
				if candidate != nil && !candidate.IsArchived() {
					task = candidate.Ref()
					break
				}
			}
		}
	}
	if task.ID == "" {
		msg := triageRecord(message)
		task = core.Ref{Kind: KindTask, ID: newID()}
		title := cmp.Or(thread.Text("summary"), slackTriageTitle(msg.Text("body")), thread.Text("threadKey"), "Slack action item")
		fields := map[string]any{"title": title, "taskType": category, "description": msg.Text("body")}
		if err := t.createRouted(task, CreateInput{Kind: KindTask, Fields: fields}, t.actor); err != nil {
			return core.Ref{}, err
		}
		if err := t.addTag(task, "oncall"); err != nil {
			return core.Ref{}, err
		}
	}
	if message != nil {
		if err := t.patch(PatchInput{Ref: message.Ref(), Fields: map[string]any{"task": task}}); err != nil {
			return core.Ref{}, err
		}
		if err := t.ensureSlackLink(message.Ref(), "task", task); err != nil {
			return core.Ref{}, err
		}
		if err := t.ensureSlackLink(task, RelDerivedFrom, message.Ref()); err != nil {
			return core.Ref{}, err
		}
	}
	if err := t.ensureSlackLink(task, RelDerivedFrom, thread.Ref()); err != nil {
		return core.Ref{}, err
	}
	return task, t.ensureSlackLink(thread.Ref(), "source", task)
}

func (t *txn) ensureSlackLink(from core.Ref, kind string, to core.Ref) error {
	existing, err := findRelation(t.tx, from, kind, to)
	if err != nil || existing != nil {
		return err
	}
	return t.apply(FieldChange{Ref: from, Op: OpRelate, New: Relation{From: from, Kind: kind, To: to}})
}

func slackTriageTitle(text string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	runes := []rune(first)
	if len(runes) > 100 {
		return string(runes[:99]) + "…"
	}
	return first
}
