package data

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"ofam.dev/ochazuke/core"
)

// DefaultTriageSnooze is how long a snooze rule hides a subject when its
// actionValue names no duration.
const DefaultTriageSnooze = 24 * time.Hour

// triageTarget is the record a plan acts on and the text its notify and
// run_prompt effects carry. Slack and signal subjects fill the same shape.
type triageTarget struct {
	// state is the record mark_noise, mark_actionable, snooze, tag and
	// relate_task change.
	state core.Ref
	// source is the record each effect derives from; links are further
	// derived-from sources.
	source core.Ref
	links  []core.Ref
	title  string
	body   string
	// payload is appended to a run_prompt text that has no {{placeholder}}.
	payload string
	env     map[string]any
}

// applyTriageState applies the plan's rules that change the subject record.
func (t *txn) applyTriageState(plan triagePlan, target triageTarget, out *TriageOutcome) error {
	for _, rule := range plan.state {
		value := strings.TrimSpace(rule.Text("actionValue"))
		var err error
		switch triageAction(rule) {
		case ActionMarkNoise:
			err = t.patch(PatchInput{Ref: target.state, Fields: map[string]any{"triageState": TriageNoise, ColArchiveStatus: ArchiveArchived}})
		case ActionMarkActionable:
			err = t.patch(PatchInput{Ref: target.state, Fields: map[string]any{"triageState": TriageActionable}})
		case ActionSnooze:
			d := DefaultTriageSnooze
			if value != "" {
				if d, err = time.ParseDuration(value); err != nil {
					out.Problems = append(out.Problems, fmt.Sprintf("rule %q: snooze %q is not a duration (24h, 90m)", rule.Text("title"), value))
					continue
				}
			}
			err = t.patch(PatchInput{Ref: target.state, Fields: map[string]any{ColSnoozedUntil: time.Now().Add(d).UTC().Format(TimeFormat)}})
		case ActionTag:
			if value == "" {
				out.Problems = append(out.Problems, fmt.Sprintf("rule %q: the tag action needs an actionValue: the tag", rule.Text("title")))
				continue
			}
			err = t.addTag(target.state, value)
		case ActionRelateTask:
			if value == "" {
				out.Problems = append(out.Problems, fmt.Sprintf("rule %q: the relate_task action needs an actionValue: the task's ID", rule.Text("title")))
				continue
			}
			task := core.Ref{Kind: KindTask, ID: strings.TrimPrefix(value, KindTask+":")}
			err = t.patch(PatchInput{Ref: target.state, Fields: map[string]any{"task": task}})
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// applyTriageEffects creates one notification message per notify rule and
// one queued delivery per run_prompt rule. Each has a stable identity, so a
// retried ingestion never doubles them.
func (t *txn) applyTriageEffects(plan triagePlan, target triageTarget, out *TriageOutcome) error {
	for _, rule := range plan.effects {
		kind := "message"
		var fields map[string]any
		if triageAction(rule) == ActionRunPrompt {
			kind = "delivery"
			var problem string
			var err error
			fields, problem, err = t.triageDeliveryFields(rule, target)
			if err != nil {
				return err
			}
			if problem != "" {
				out.Problems = append(out.Problems, fmt.Sprintf("rule %s: %s", RefText(rule.Ref()), problem))
				continue
			}
		} else {
			body := triageInterpolate(rule.Text("actionValue"), target.env)
			fields = map[string]any{
				"subject":   target.title,
				"body":      cmp.Or(body, target.body, target.title),
				"msgKind":   "note",
				"artifacts": []string{RefText(target.source)},
			}
		}
		artifact, err := t.ensureTriageEffect(target, rule.Ref(), plan.trigger, kind, fields)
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

func (t *txn) triageDeliveryFields(rule Record, target triageTarget) (map[string]any, string, error) {
	promptRef := triageTypedRef(rule, "promptRef", "prompt")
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
	text := prompt.Text("body")
	if interpolated := triageInterpolate(text, target.env); interpolated != text {
		text = interpolated
	} else if target.payload != "" {
		text = strings.TrimSpace(text + "\n\n" + target.payload)
	}
	fields := map[string]any{
		"prompt": promptRef, "deliveryStatus": "queued", "text": text, "actor": t.actor.ID,
	}
	for _, name := range []string{"harness", "model"} {
		ref := triageTypedRef(rule, name, name)
		if ref.ID == "" {
			ref = triageTypedRef(*prompt, name, name)
		}
		if ref.ID != "" {
			fields[name] = ref
		}
	}
	return fields, "", nil
}

func triageTypedRef(rec Record, field, kind string) core.Ref {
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

func (t *txn) ensureTriageEffect(target triageTarget, rule core.Ref, trigger, kind string, fields map[string]any) (core.Ref, error) {
	// A stable identity makes retry safe even when the caller missed the
	// response from the committed transaction.
	ref := core.Ref{Kind: kind, ID: triageEffectID(target.source, rule, trigger)}
	if _, err := t.s.loadRecord(t.tx, ref); err == nil {
		return ref, nil
	} else if !errors.Is(err, ErrNotFound) {
		return core.Ref{}, err
	}
	if err := t.createRouted(ref, CreateInput{Kind: kind, Fields: fields}, t.actor); err != nil {
		return core.Ref{}, err
	}
	refs := []core.Ref{target.source, rule}
	for _, link := range target.links {
		if link.ID != "" && !slices.Contains(refs, link) {
			refs = append(refs, link)
		}
	}
	return ref, t.relateDerivedFrom(ref, refs)
}

func triageEffectID(source, rule core.Ref, trigger string) string {
	digest := sha256.Sum256([]byte(RefText(source) + "\x00" + RefText(rule) + "\x00" + trigger))
	return hex.EncodeToString(digest[:12])
}

var triagePlaceholder = regexp.MustCompile(`\{\{\s*([A-Za-z0-9_.]+)\s*\}\}`)

// triageInterpolate fills {{field}} placeholders from the subject's fields.
// A list or map is written as JSON; a missing field becomes empty.
func triageInterpolate(text string, env map[string]any) string {
	return triagePlaceholder.ReplaceAllStringFunc(text, func(m string) string {
		name := triagePlaceholder.FindStringSubmatch(m)[1]
		v := tIdentNode{path: strings.Split(name, ".")}.eval(env)
		switch v.(type) {
		case nil:
			return ""
		case []any, []string, map[string]any:
			raw, _ := json.Marshal(v)
			return string(raw)
		}
		return Text(v)
	})
}
