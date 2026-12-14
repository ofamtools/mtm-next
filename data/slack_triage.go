package data

import (
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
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
// Evaluation returns the decision. A Slack write also returns the artifact refs.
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

type triagePlan struct {
	trigger string
	outcome TriageOutcome
	effects []Record
}

// EvaluateTriageRules reads the matching decision without writing records.
// Slack ingestion and promotion evaluate the same plan in their transaction.
func (s *Store) EvaluateTriageRules(trigger string, msg, thread *Record, _ core.Actor) (TriageOutcome, error) {
	tx, err := s.db.BeginTx(context.Background(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return TriageOutcome{}, err
	}
	defer tx.Rollback()
	plan, err := s.planTriageRules(tx, trigger, triageContext{message: msg, thread: thread})
	return plan.outcome, err
}

func (s *Store) planTriageRules(q querier, trigger string, target triageContext) (triagePlan, error) {
	plan := triagePlan{trigger: trigger}
	if trigger != TriageOnDetect && trigger != TriageOnPromote {
		return plan, fmt.Errorf("triage: unknown trigger %q", trigger)
	}
	rules, err := recordsOfKind(q, KindTriageRule)
	if err != nil {
		return plan, err
	}
	var eligible []Record
	for _, row := range rules {
		if row.IsArchived() {
			continue
		}
		rule, err := s.loadRecord(q, row.Ref())
		if err != nil {
			return plan, err
		}
		if enabled, ok := rule.Value("enabled"); ok && enabled != nil && !rule.Bool("enabled") {
			continue
		}
		if cmp.Or(rule.Text("trigger"), TriageOnDetect) != trigger ||
			!slackRuleAction(trigger, rule.Text("action")) {
			continue
		}
		eligible = append(eligible, *rule)
	}
	if len(eligible) == 0 {
		return plan, nil
	}
	slices.SortStableFunc(eligible, func(a, b Record) int {
		pa, _ := strconv.ParseInt(a.Text("priority"), 10, 64)
		pb, _ := strconv.ParseInt(b.Text("priority"), 10, 64)
		return cmp.Compare(pb, pa)
	})
	keys, err := s.triageKeys(q, target)
	if err != nil {
		return plan, err
	}
	for _, rule := range eligible {
		matched, err := keys.matches(rule)
		if err != nil {
			plan.outcome.Problems = append(plan.outcome.Problems, fmt.Sprintf("rule %s: %v", RefText(rule.Ref()), err))
			continue
		}
		if matched && plan.add(rule) {
			break
		}
	}
	return plan, nil
}

func slackRuleAction(trigger, action string) bool {
	switch action {
	case "ignore", "skip":
		return trigger == TriageOnDetect
	case "categorize", "watch", "create_task", "run_prompt", "notify":
		return true
	default:
		return false
	}
}

// add records actionable matches in priority order. A detection veto
// cancels every planned write, including actions from earlier rules.
func (p *triagePlan) add(rule Record) bool {
	action := rule.Text("action")
	if action == "ignore" || action == "skip" {
		p.outcome = TriageOutcome{Skipped: true, MatchedRule: rule.Ref(), Problems: p.outcome.Problems}
		p.effects = nil
		return true
	}
	if p.outcome.MatchedRule.ID == "" {
		p.outcome.MatchedRule = rule.Ref()
	}
	switch action {
	case "categorize", "create_task":
		p.outcome.TaskType = cmp.Or(p.outcome.TaskType, strings.TrimSpace(rule.Text("taskType")))
		p.outcome.CreateTask = p.outcome.CreateTask || action == "create_task"
	case "watch":
		p.outcome.Watching = true
	case "run_prompt", "notify":
		p.effects = append(p.effects, rule)
	}
	return false
}

type slackTriageKeys struct {
	channels, authors, tags, taskTypes []string
	threadKey, watchStatus, source     string
	body, summary                      string
	hasMessage                         bool
}

func (s *Store) triageKeys(q querier, target triageContext) (slackTriageKeys, error) {
	var keys slackTriageKeys
	message, thread := triageRecord(target.message), triageRecord(target.thread)
	channelID := cmp.Or(message.Text("channelId"), thread.Text("channelId"))
	channel, err := s.slackRecordByKey(q, "slack.channel", "channelId", channelID)
	if err != nil {
		return keys, err
	}
	keys.channels = []string{channelID, target.channelName, triageRecord(channel).Text("name")}
	author := cmp.Or(message.Text("authorSlackId"), thread.Text("authorSlackId"))
	user, err := s.slackRecordByKey(q, "slack.user", "slackId", author)
	if err != nil {
		return keys, err
	}
	userRecord := triageRecord(user)
	keys.authors = []string{author, message.Text("authorHandle"), message.Text("authorEmail"), userRecord.Text("handle"), userRecord.Text("email")}
	keys.threadKey = cmp.Or(thread.Text("threadKey"), message.Text("threadKey"))
	keys.watchStatus = cmp.Or(thread.Text("watchStatus"), "unwatched")
	keys.source = cmp.Or(target.source, message.Text("source"), thread.Text("source"), "slack")
	keys.taskTypes = []string{message.Text("taskType"), thread.Text("taskType")}
	keys.body, keys.summary = message.Text("body"), thread.Text("summary")
	keys.hasMessage = target.message != nil
	keys.tags = slices.Clone(target.tags)
	for _, rec := range []Record{message, thread} {
		if rec.ID == "" {
			continue
		}
		rels, err := relationsOf(q, rec.Ref(), RelTag, Outgoing)
		if err != nil {
			return keys, err
		}
		for _, rel := range rels {
			tag, err := s.loadRecord(q, rel.To)
			if err != nil && !errors.Is(err, ErrNotFound) {
				return keys, err
			}
			keys.tags = append(keys.tags, cmp.Or(triageRecord(tag).Text("name"), rel.To.ID))
		}
	}
	return keys, nil
}

func triageRecord(rec *Record) Record {
	if rec == nil {
		return Record{}
	}
	return *rec
}

func (k slackTriageKeys) matches(rule Record) (bool, error) {
	if !matchesTriageValues(rule.Text("matchChannel"), k.channels, "#") ||
		!matchesTriageValues(rule.Text("matchAuthor"), k.authors, "@") ||
		!matchesTriageValues(rule.Text("matchTag"), k.tags, "#") ||
		!matchesTriageValues(rule.Text("matchTaskType"), k.taskTypes, "") ||
		!matchesTriageValues(rule.Text("matchThread"), []string{k.threadKey, k.watchStatus}, "") ||
		!matchesTriageValues(rule.Text("matchSource"), []string{k.source}, "") {
		return false, nil
	}
	pattern := rule.Text("matchPattern")
	if pattern == "" {
		return true, nil
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return false, fmt.Errorf("matchPattern: %w", err)
	}
	return (k.hasMessage && re.MatchString(k.body)) || (k.summary != "" && re.MatchString(k.summary)), nil
}

// matchesTriageValues accepts strings and lists. Record.Text joins stored
// lists with commas, the same delimiter accepted for string input.
func matchesTriageValues(wanted string, actual []string, prefix string) bool {
	for _, val := range strings.Split(wanted, ",") {
		val = strings.TrimPrefix(strings.TrimSpace(val), prefix)
		if val == "" {
			continue
		}
		if val == "*" {
			return true
		}
		for _, candidate := range actual {
			if strings.EqualFold(val, strings.TrimPrefix(strings.TrimSpace(candidate), prefix)) {
				return true
			}
		}
	}
	return strings.TrimSpace(wanted) == ""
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
		plan, err := s.planTriageRules(t.tx, TriageOnPromote, triageContext{message: message, thread: thread})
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
	return t.applyTriageEffects(plan, message, thread, out)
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

func (t *txn) applyTriageEffects(plan triagePlan, message, thread *Record, out *TriageOutcome) error {
	source := thread.Ref()
	if message != nil && plan.trigger == TriageOnDetect {
		source = message.Ref()
	}
	for _, rule := range plan.effects {
		kind := "message"
		var fields map[string]any
		if rule.Text("action") == "run_prompt" {
			kind = "delivery"
			var problem string
			var err error
			fields, problem, err = t.slackDeliveryFields(rule)
			if err != nil {
				return err
			}
			if problem != "" {
				out.Problems = append(out.Problems, fmt.Sprintf("rule %s: %s", RefText(rule.Ref()), problem))
				continue
			}
		} else {
			title := cmp.Or(thread.Text("summary"), thread.Text("threadKey"), "Slack triage")
			fields = map[string]any{
				"subject":   title,
				"body":      cmp.Or(rule.Text("actionValue"), triageRecord(message).Text("body"), title),
				"msgKind":   "note",
				"artifacts": []string{RefText(source)},
			}
		}
		artifact, err := t.ensureSlackEffect(source, thread.Ref(), triageRecord(message).Ref(), rule.Ref(), plan.trigger, kind, fields)
		if err != nil {
			return err
		}
		if kind == "delivery" {
			out.Deliveries = append(out.Deliveries, artifact)
		} else {
			out.Notifications = append(out.Notifications, artifact)
		}
	}
	return nil
}

func (t *txn) slackDeliveryFields(rule Record) (map[string]any, string, error) {
	promptRef := slackTypedRef(rule, "promptRef", "prompt")
	if promptRef.ID == "" {
		return nil, "run_prompt needs a promptRef", nil
	}
	prompt, err := t.s.loadRecord(t.tx, promptRef)
	if errors.Is(err, ErrNotFound) {
		return nil, fmt.Sprintf("prompt %s was not found", RefText(promptRef)), nil
	}
	if err != nil {
		return nil, "", err
	}
	fields := map[string]any{
		"prompt": promptRef, "deliveryStatus": "queued", "text": prompt.Text("body"), "actor": t.actor.ID,
	}
	for _, name := range []string{"harness", "model"} {
		ref := slackTypedRef(rule, name, name)
		if ref.ID == "" {
			ref = slackTypedRef(*prompt, name, name)
		}
		if ref.ID != "" {
			fields[name] = ref
		}
	}
	return fields, "", nil
}

func slackTypedRef(rec Record, field, kind string) core.Ref {
	if ref, ok := rec.RefField(field); ok {
		if ref.Kind == kind {
			return ref
		}
		return core.Ref{}
	}
	text := strings.TrimSpace(rec.Text(field))
	if prefix, id, ok := strings.Cut(text, ":"); ok && prefix == kind {
		return core.Ref{Kind: kind, ID: id}
	} else if !ok && text != "" {
		return core.Ref{Kind: kind, ID: text}
	}
	return core.Ref{}
}

func (t *txn) ensureSlackEffect(source, thread, message, rule core.Ref, trigger, kind string, fields map[string]any) (core.Ref, error) {
	// A stable identity makes retry safe even when the caller missed the
	// response from the committed transaction.
	ref := core.Ref{Kind: kind, ID: slackEffectID(source, rule, trigger)}
	if _, err := t.s.loadRecord(t.tx, ref); err == nil {
		return ref, nil
	} else if !errors.Is(err, ErrNotFound) {
		return core.Ref{}, err
	}
	if err := t.createRouted(ref, CreateInput{Kind: kind, Fields: fields}, t.actor); err != nil {
		return core.Ref{}, err
	}
	refs := []core.Ref{source, rule}
	if thread != source {
		refs = append(refs, thread)
	}
	if message.ID != "" && message != source {
		refs = append(refs, message)
	}
	return ref, t.relateDerivedFrom(ref, refs)
}

func slackEffectID(source, rule core.Ref, trigger string) string {
	digest := sha256.Sum256([]byte(RefText(source) + "\x00" + RefText(rule) + "\x00" + trigger))
	return hex.EncodeToString(digest[:12])
}

func slackTriageTitle(text string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	runes := []rune(first)
	if len(runes) > 100 {
		return string(runes[:99]) + "…"
	}
	return first
}
