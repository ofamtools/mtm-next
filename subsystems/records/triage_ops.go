package records

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/core"
)

// TriageApplied records one action a triage rule applied to a signal.
type TriageApplied = data.TriageApplied

// TriageResult reports the outcome of signal ingestion or rule evaluation.
type TriageResult struct {
	Signal    *data.Record        `json:"signal,omitempty"`
	Evaluated int                 `json:"evaluated"`
	Matched   int                 `json:"matched"`
	Applied   []TriageApplied     `json:"applied"`
	Problems  []string            `json:"problems,omitempty"`
	Duplicate bool                `json:"duplicate,omitempty"`
	Outcome   *data.TriageOutcome `json:"outcome,omitempty"`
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

func triageResultOf(res data.SignalTriageResult) TriageResult {
	out := TriageResult{Signal: res.Signal, Applied: res.Applied, Problems: res.Outcome.Problems, Duplicate: res.Duplicate}
	if out.Applied == nil {
		out.Applied = []TriageApplied{}
	}
	if !res.Duplicate {
		out.Evaluated = 1
		outcome := res.Outcome
		out.Outcome = &outcome
	}
	if len(res.Applied) > 0 {
		out.Matched = 1
	}
	return out
}

// IngestSignal records a new signal from any source and runs every enabled
// triage rule on it in the store's one triage engine.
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
	res, err := e.store.IngestSignal(coerceSchemaFields(schema, rawFields, false), actorOf(actorID, e.actor))
	e.SyncLocalWrites()
	if err != nil {
		return TriageResult{}, err
	}
	return triageResultOf(res), nil
}

func (e *engine) EvaluateSignal(signalID, actorID string) (TriageResult, error) {
	id := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(signalID), data.KindSignal+":"))
	if id == "" {
		return TriageResult{}, errors.New("signal is required")
	}
	ref := core.Ref{Kind: data.KindSignal, ID: id}
	if _, err := e.store.Get(ref); err != nil {
		return TriageResult{}, err
	}
	res, err := e.store.EvaluateSignal(ref, actorOf(actorID, e.actor))
	e.SyncLocalWrites()
	if err != nil {
		return TriageResult{}, err
	}
	return triageResultOf(res), nil
}

func (e *engine) EvaluateAllSignals(actorID string) (TriageResult, error) {
	sigs, err := e.store.Query(data.Query{Kind: data.KindSignal})
	if err != nil {
		return TriageResult{}, err
	}
	actor := actorOf(actorID, e.actor)
	total := TriageResult{Applied: []TriageApplied{}}
	for _, sig := range sigs.Items {
		if state := sig.Text("triageState"); state != "" && state != data.TriageUnreviewed {
			continue
		}
		res, err := e.store.EvaluateSignal(sig.Ref(), actor)
		if err != nil {
			e.SyncLocalWrites()
			return total, fmt.Errorf("triage %s: %w", data.RefText(sig.Ref()), err)
		}
		total.add(triageResultOf(res))
	}
	e.SyncLocalWrites()
	return total, nil
}
