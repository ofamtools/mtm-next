package records

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/core"
)

// DefaultTriageSnooze is how long a snooze rule hides a signal when its
// actionValue names no duration.
const DefaultTriageSnooze = 24 * time.Hour

// TriageApplied records one action a triage rule applied to a signal.
type TriageApplied struct {
	Signal core.Ref `json:"signal"`
	Rule   core.Ref `json:"rule"`
	Action string   `json:"action"`
	Value  string   `json:"value,omitempty"`
}

// TriageResult reports the outcome of signal ingestion or rule evaluation.
type TriageResult struct {
	Signal    *data.Record    `json:"signal,omitempty"`
	Evaluated int             `json:"evaluated"`
	Matched   int             `json:"matched"`
	Applied   []TriageApplied `json:"applied"`
	Problems  []string        `json:"problems,omitempty"`
}

func (r *TriageResult) add(other TriageResult) {
	r.Evaluated += other.Evaluated
	r.Matched += other.Matched
	r.Applied = append(r.Applied, other.Applied...)
	for _, p := range other.Problems {
		if !slices.Contains(r.Problems, p) {
			r.Problems = append(r.Problems, p)
		}
	}
}

type compiledTriageRule struct {
	record data.Record
	when   triageExpr
}

// IngestSignal records a new signal (validating against the signal schema) and
// runs all enabled triage rules on it immediately.
func (r *Records) IngestSignal(rawFields values.Map, actorID string) (TriageResult, error) {
	return r.engine.IngestSignal(rawFields, actorID)
}

// EvaluateSignal runs every enabled triage rule against one signal by ID.
func (r *Records) EvaluateSignal(signalID, actorID string) (TriageResult, error) {
	return r.engine.EvaluateSignal(signalID, actorID)
}

// EvaluateAllSignals runs every enabled triage rule against every active
// unreviewed signal.
func (r *Records) EvaluateAllSignals(actorID string) (TriageResult, error) {
	return r.engine.EvaluateAllSignals(actorID)
}

func (e *engine) IngestSignal(rawFields values.Map, actorID string) (TriageResult, error) {
	schema, ok := e.store.Registry().Get(data.KindSignal)
	if !ok {
		return TriageResult{}, errors.New("signal schema missing")
	}
	coerced := coerceSchemaFields(schema, rawFields, false)
	in := make(map[string]any, len(coerced)+2)
	for k, v := range coerced {
		if _, known := schema.Field(k); !known {
			return TriageResult{}, fmt.Errorf("invalid arguments: unknown field %q", k)
		}
		if s, isStr := v.(string); v != nil && !(isStr && s == "") {
			in[k] = v
		}
	}
	if _, has := in["occurredAt"]; !has {
		in["occurredAt"] = time.Now().UTC().Format(time.RFC3339)
	}
	if _, has := in["title"]; !has {
		in["title"] = strings.TrimSpace(data.Text(in["source"]) + " " + data.Text(in["eventKind"]))
	}
	if strings.TrimSpace(data.Text(in["title"])) == "" {
		return TriageResult{}, errors.New("triage: a signal needs a title, a source or an eventKind")
	}
	actor := actorOf(actorID, e.actor)
	rec, _, err := e.store.Create(data.CreateInput{Kind: data.KindSignal, Fields: in}, actor)
	if err != nil {
		return TriageResult{}, err
	}
	res, err := e.evaluateSignalRecord(*rec, actor)
	if err != nil {
		e.SyncLocalWrites()
		return res, err
	}
	if fresh, gerr := e.store.Get(rec.Ref()); gerr == nil {
		rec = fresh
	}
	e.SyncLocalWrites()
	res.Signal = rec
	return res, nil
}

func (e *engine) EvaluateSignal(signalID, actorID string) (TriageResult, error) {
	id := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(signalID), data.KindSignal+":"))
	if id == "" {
		return TriageResult{}, errors.New("signal is required")
	}
	rec, err := e.store.Get(core.Ref{Kind: data.KindSignal, ID: id})
	if err != nil {
		return TriageResult{}, err
	}
	actor := actorOf(actorID, e.actor)
	res, err := e.evaluateSignalRecord(*rec, actor)
	if err != nil {
		e.SyncLocalWrites()
		return res, err
	}
	if fresh, gerr := e.store.Get(rec.Ref()); gerr == nil {
		rec = fresh
	}
	e.SyncLocalWrites()
	res.Signal = rec
	return res, nil
}

func (e *engine) EvaluateAllSignals(actorID string) (TriageResult, error) {
	rules, problems, err := e.loadTriageRules()
	if err != nil {
		return TriageResult{}, err
	}
	sigs, err := e.store.Query(data.Query{Kind: data.KindSignal})
	if err != nil {
		return TriageResult{}, err
	}
	actor := actorOf(actorID, e.actor)
	total := TriageResult{Applied: []TriageApplied{}, Problems: problems}
	for _, sig := range sigs.Items {
		if state := sig.Text("triageState"); state != "" && state != data.TriageUnreviewed {
			continue
		}
		total.add(e.applyTriageRules(rules, sig, actor))
	}
	e.SyncLocalWrites()
	return total, nil
}

func (e *engine) evaluateSignalRecord(sig data.Record, actor core.Actor) (TriageResult, error) {
	if sig.Kind != data.KindSignal {
		return TriageResult{}, fmt.Errorf("triage: %s is not a signal", data.RefText(sig.Ref()))
	}
	rules, problems, err := e.loadTriageRules()
	if err != nil {
		return TriageResult{}, err
	}
	res := e.applyTriageRules(rules, sig, actor)
	res.Problems = append(problems, res.Problems...)
	return res, nil
}

func (e *engine) loadTriageRules() ([]compiledTriageRule, []string, error) {
	res, err := e.store.Query(data.Query{Kind: data.KindTriageRule})
	if err != nil {
		return nil, nil, err
	}
	recs := slices.DeleteFunc(res.Items, func(rec data.Record) bool {
		v, has := rec.Value("enabled")
		return has && v != nil && !rec.Bool("enabled")
	})
	slices.SortStableFunc(recs, func(a, b data.Record) int {
		pa, _ := a.Value("priority")
		pb, _ := b.Value("priority")
		return triageIntOf(pb) - triageIntOf(pa)
	})
	var rules []compiledTriageRule
	var problems []string
	for _, rec := range recs {
		src := strings.TrimSpace(rec.Text("when"))
		if src == "" {
			problems = append(problems, fmt.Sprintf("rule %q has no when expression", rec.Text("title")))
			continue
		}
		when, err := parseTriageExpr(src)
		if err != nil {
			problems = append(problems, fmt.Sprintf("rule %q: %v", rec.Text("title"), err))
			continue
		}
		rules = append(rules, compiledTriageRule{record: rec, when: when})
	}
	return rules, problems, nil
}

func (e *engine) applyTriageRules(rules []compiledTriageRule, sig data.Record, actor core.Actor) TriageResult {
	res := TriageResult{Evaluated: 1, Applied: []TriageApplied{}}
	env := triageSignalEnv(sig)
	for _, rule := range rules {
		if !rule.when.eval(env) {
			continue
		}
		done, err := e.applyTriageAction(sig, rule.record, actor)
		if err != nil {
			res.Problems = append(res.Problems, fmt.Sprintf("rule %q on %s: %v", rule.record.Text("title"), data.RefText(sig.Ref()), err))
			continue
		}
		res.Applied = append(res.Applied, done)
	}
	if len(res.Applied) > 0 {
		res.Matched = 1
	}
	return res
}

func (e *engine) applyTriageAction(sig, rule data.Record, actor core.Actor) (TriageApplied, error) {
	ref := sig.Ref()
	action, value := rule.Text("action"), strings.TrimSpace(rule.Text("actionValue"))
	if action == "" {
		action = data.ActionMarkNoise
	}
	done := TriageApplied{Signal: ref, Rule: rule.Ref(), Action: action, Value: value}
	setState := func(to string) error {
		_, _, err := e.store.Patch(data.PatchInput{
			Ref:     ref,
			Fields:  map[string]any{"triageState": to},
			Summary: fmt.Sprintf("triage: %s by rule %q", to, rule.Text("title")),
		}, actor)
		return err
	}
	var err error
	switch action {
	case data.ActionMarkNoise:
		if err = setState(data.TriageNoise); err == nil {
			_, _, err = e.store.Archive(ref, actor)
		}
	case data.ActionMarkActionable:
		err = setState(data.TriageActionable)
	case data.ActionSnooze:
		d := DefaultTriageSnooze
		if value != "" {
			if d, err = time.ParseDuration(value); err != nil {
				return done, fmt.Errorf("snooze %q is not a duration (24h, 90m)", value)
			}
		}
		_, _, err = e.store.Snooze(ref, time.Now().Add(d), actor)
	case data.ActionTag:
		if value == "" {
			return done, errors.New("the tag action needs an actionValue: the tag")
		}
		_, err = e.store.Tag(ref, value, actor)
	case data.ActionRelateTask:
		if value == "" {
			return done, errors.New("the relate_task action needs an actionValue: the task's ID")
		}
		id := strings.TrimPrefix(value, data.KindTask+":")
		_, _, err = e.store.Patch(data.PatchInput{
			Ref:     ref,
			Fields:  map[string]any{"task": core.Ref{Kind: data.KindTask, ID: id}},
			Summary: fmt.Sprintf("triage: task %s by rule %q", id, rule.Text("title")),
		}, actor)
	default:
		return done, fmt.Errorf("unknown action %q", action)
	}
	return done, err
}

func triageSignalEnv(sig data.Record) map[string]any {
	env := sig.MergedFields()
	env["id"], env["kind"] = sig.ID, sig.Kind
	env[data.ColStarStatus], env[data.ColArchiveStatus] = sig.StarStatus, sig.ArchiveStatus
	if ref, ok := sig.RefField("task"); ok {
		env["task"] = ref.ID
	}
	return env
}

func triageIntOf(v any) int {
	switch x := v.(type) {
	case int:
		return x
	case int64:
		return int(x)
	case float64:
		return int(x)
	case string:
		n, _ := strconv.Atoi(x)
		return n
	}
	return 0
}
