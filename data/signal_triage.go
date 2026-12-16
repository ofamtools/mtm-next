package data

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"ofam.dev/ochazuke/core"
)

// SignalTriageResult reports one signal and what the triage rules did to it.
// A signal whose externalId is already stored is a duplicate: it is returned
// as stored and no rule runs again.
type SignalTriageResult struct {
	Signal    *Record         `json:"signal,omitempty"`
	ChangeSet *ChangeSet      `json:"changeSet,omitempty"`
	Duplicate bool            `json:"duplicate,omitempty"`
	Outcome   TriageOutcome   `json:"outcome"`
	Applied   []TriageApplied `json:"applied"`
}

// IngestSignal records a signal from any source (slack, github, linear or
// any aggregator) and runs every enabled triage rule on it in the same
// change set. Fields the signal schema does not declare are kept as the
// record's own fields, so a rule can match on them.
func (s *Store) IngestSignal(fields map[string]any, actor core.Actor) (SignalTriageResult, error) {
	in := make(map[string]any, len(fields)+2)
	for k, v := range fields {
		if text, isText := v.(string); v == nil || (isText && strings.TrimSpace(text) == "") {
			continue
		}
		in[k] = v
	}
	if _, has := in["occurredAt"]; !has {
		in["occurredAt"] = time.Now().UTC().Format(time.RFC3339)
	}
	if _, has := in["title"]; !has {
		in["title"] = strings.TrimSpace(Text(in["source"]) + " " + Text(in["eventKind"]))
	}
	if strings.TrimSpace(Text(in["title"])) == "" {
		return SignalTriageResult{}, errors.New("triage: a signal needs a title, a source or an eventKind")
	}
	var result SignalTriageResult
	var ref core.Ref
	key := strings.TrimSpace(Text(in["externalId"]))
	cs, err := s.write(actor, "signal.ingest", "ingest signal "+Text(in["title"]), 0, false, func(t *txn) error {
		existing, err := t.signalByExternalID(Text(in["source"]), key)
		if err != nil {
			return err
		}
		if existing != nil {
			ref, result.Duplicate = existing.Ref(), true
			return nil
		}
		ref = core.Ref{Kind: KindSignal, ID: newID()}
		if err := t.createRouted(ref, CreateInput{Kind: KindSignal, Fields: in}, t.actor); err != nil {
			return err
		}
		return t.triageSignal(ref, &result)
	})
	if err != nil {
		return SignalTriageResult{}, err
	}
	result.ChangeSet = cs
	result.Signal, err = s.Get(ref)
	return result, err
}

// EvaluateSignal runs every enabled triage rule on a stored signal again.
// Effects keep stable identities, so a second run adds no duplicates.
func (s *Store) EvaluateSignal(ref core.Ref, actor core.Actor) (SignalTriageResult, error) {
	if ref.Kind != KindSignal {
		return SignalTriageResult{}, fmt.Errorf("triage: %s is not a signal", RefText(ref))
	}
	var result SignalTriageResult
	cs, err := s.write(actor, "signal.triage", "triage "+RefText(ref), 0, false, func(t *txn) error {
		return t.triageSignal(ref, &result)
	})
	if err != nil {
		return SignalTriageResult{}, err
	}
	result.ChangeSet = cs
	result.Signal, err = s.Get(ref)
	return result, err
}

func (t *txn) signalByExternalID(source, key string) (*Record, error) {
	if key == "" {
		return nil, nil
	}
	matches, err := byField(t.tx, KindSignal, "externalId", key, "", nil)
	if err != nil {
		return nil, err
	}
	for _, row := range matches {
		rec, err := t.s.loadRecord(t.tx, row.Ref())
		if err != nil {
			return nil, err
		}
		if strings.EqualFold(rec.Text("source"), source) {
			return rec, nil
		}
	}
	return nil, nil
}

func (t *txn) triageSignal(ref core.Ref, result *SignalTriageResult) error {
	signal, err := t.s.loadRecord(t.tx, ref)
	if err != nil {
		return err
	}
	subject, err := t.s.signalTriageSubject(t.tx, *signal)
	if err != nil {
		return err
	}
	plan, err := t.s.planTriageRules(t.tx, TriageOnDetect, subject)
	if err != nil {
		return err
	}
	result.Outcome = plan.outcome
	result.Applied = make([]TriageApplied, 0, len(plan.applied))
	for _, done := range plan.applied {
		done.Signal = ref
		result.Applied = append(result.Applied, done)
	}
	return t.applySignalPlan(plan, *signal, subject.env, &result.Outcome)
}

// signalTriageSubject reads a signal's own fields for the when expression
// and fills the shared match keys: a repo or container is its channel.
func (s *Store) signalTriageSubject(q querier, signal Record) (triageSubject, error) {
	subject := triageSubject{env: signal.MergedFields()}
	subject.env["id"], subject.env["kind"] = signal.ID, signal.Kind
	subject.env[ColStarStatus], subject.env[ColArchiveStatus] = signal.StarStatus, signal.ArchiveStatus
	if task, ok := signal.RefField("task"); ok {
		subject.env["task"] = task.ID
	}
	subject.set("source", signal.Text("source"))
	subject.set("channel", signal.Text("channel"), signal.Text("repo"), signal.Text("container"))
	subject.set("author", signal.Text("author"))
	subject.set("taskType", signal.Text("taskType"))
	subject.set("thread", signal.Text("threadKey"), signal.Text("container"), cmp.Or(signal.Text("watchStatus"), "unwatched"))
	rawTags, _ := signal.Value("tags")
	tags := triageListText(rawTags)
	rels, err := relationsOf(q, signal.Ref(), RelTag, Outgoing)
	if err != nil {
		return subject, err
	}
	for _, rel := range rels {
		tags = append(tags, rel.To.ID)
	}
	subject.set("tag", tags...)
	subject.env["tags"] = triageAnyList(subject.keys["tag"])
	subject.texts = []string{signal.Text("body"), signal.Text("title"), signal.Text("changeSummary")}
	return subject, nil
}

func triageListText(v any) []string {
	switch list := v.(type) {
	case []string:
		return slices.Clone(list)
	case []any:
		out := make([]string, 0, len(list))
		for _, item := range list {
			out = append(out, Text(item))
		}
		return out
	case string:
		return SplitTagNames(list)
	}
	return nil
}

func (t *txn) applySignalPlan(plan triagePlan, signal Record, env map[string]any, out *TriageOutcome) error {
	target := signalTriageTarget(signal, env)
	if out.Skipped && len(plan.state) == 0 {
		// ignore or skip: the signal is kept, resolved as noise.
		return t.patch(PatchInput{Ref: signal.Ref(), Fields: map[string]any{"triageState": TriageNoise, ColArchiveStatus: ArchiveArchived}})
	}
	if out.CreateTask {
		out.TaskType = cmp.Or(out.TaskType, signal.Text("taskType"), "follow-up")
	}
	fields := map[string]any{}
	if out.TaskType != "" {
		fields["taskType"] = out.TaskType
	}
	if out.Watching {
		fields["watchStatus"] = "watching"
	}
	if (out.Watching || out.CreateTask) && !out.Skipped {
		fields["triageState"] = TriageActionable
	}
	if len(fields) > 0 {
		if err := t.patch(PatchInput{Ref: signal.Ref(), Fields: fields}); err != nil {
			return err
		}
	}
	if out.CreateTask {
		task, err := t.ensureSignalTask(signal, out.TaskType)
		if err != nil {
			return err
		}
		out.Task = task
	}
	if err := t.applyTriageState(plan, target, out); err != nil {
		return err
	}
	return t.applyTriageEffects(plan, target, out)
}

// signalTriageTarget writes notifications with the signal's exact change
// summary and link, and gives prompts the signal's fields as their payload.
func signalTriageTarget(signal Record, env map[string]any) triageTarget {
	var body []string
	for _, name := range []string{"changeSummary", "body", "url"} {
		if text := strings.TrimSpace(signal.Text(name)); text != "" {
			body = append(body, text)
		}
	}
	names := slices.Sorted(maps.Keys(signal.MergedFields()))
	payload := []string{"Signal " + RefText(signal.Ref()) + ":"}
	for _, name := range names {
		if text := strings.TrimSpace(signal.Text(name)); text != "" {
			payload = append(payload, fmt.Sprintf("- %s: %s", name, text))
		}
	}
	return triageTarget{
		state: signal.Ref(), source: signal.Ref(),
		title:   signal.Text("title"),
		body:    strings.Join(body, "\n\n"),
		payload: strings.Join(payload, "\n"),
		env:     env,
	}
}

// ensureSignalTask reuses the signal's task or creates one tagged oncall.
func (t *txn) ensureSignalTask(signal Record, taskType string) (core.Ref, error) {
	if task, ok := signal.RefField("task"); ok && task.Kind == KindTask {
		if _, err := t.s.loadRecord(t.tx, task); err == nil {
			return task, t.ensureSlackLink(task, RelDerivedFrom, signal.Ref())
		} else if !errors.Is(err, ErrNotFound) {
			return core.Ref{}, err
		}
	}
	task := core.Ref{Kind: KindTask, ID: newID()}
	fields := map[string]any{"title": signal.Text("title"), "taskType": taskType, "description": signalTriageTarget(signal, nil).body}
	if err := t.createRouted(task, CreateInput{Kind: KindTask, Fields: fields}, t.actor); err != nil {
		return core.Ref{}, err
	}
	if err := t.addTag(task, "oncall"); err != nil {
		return core.Ref{}, err
	}
	if err := t.patch(PatchInput{Ref: signal.Ref(), Fields: map[string]any{"task": task}}); err != nil {
		return core.Ref{}, err
	}
	return task, t.ensureSlackLink(task, RelDerivedFrom, signal.Ref())
}
