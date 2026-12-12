package mcpui

import (
	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/triage"
	"ofam.dev/ochazuke/core"
)

// Triage tool names. An agent (or a hook) hands Matomeru what happened
// elsewhere as signals; the owner's triage rules sort them.
const (
	ToolTriageIngest   = "triage.ingest"
	ToolTriageEvaluate = "triage.evaluate"
)

// TriageTools serves the triage.* tools over a store.
type TriageTools struct {
	store *data.Store
}

// NewTriageTools returns the triage tools over store.
func NewTriageTools(store *data.Store) *TriageTools { return &TriageTools{store: store} }

// TriageIngestArgs are the arguments of triage.ingest: the fields of the
// signal to record.
type TriageIngestArgs struct {
	Title      string `json:"title,omitempty"`
	Source     string `json:"source,omitempty"`
	EventKind  string `json:"eventKind,omitempty"`
	Author     string `json:"author,omitempty"`
	Container  string `json:"container,omitempty"`
	Body       string `json:"body,omitempty"`
	URL        string `json:"url,omitempty"`
	OccurredAt string `json:"occurredAt,omitempty"`
	Task       string `json:"task,omitempty"`
	By         string `json:"by,omitempty"`
}

// TriageEvaluateArgs are the arguments of triage.evaluate. With a signal,
// that one is evaluated; without, every signal still unreviewed is.
type TriageEvaluateArgs struct {
	Signal string `json:"signal,omitempty"`
	By     string `json:"by,omitempty"`
}

// TriageResult is what both tools return.
type TriageResult struct {
	Signal *data.Record `json:"signal,omitempty"`
	triage.Result
}

// Ingest records a signal and evaluates it.
func (t *TriageTools) Ingest(actor core.Actor, args TriageIngestArgs) (*TriageResult, error) {
	fields := map[string]any{
		"title": args.Title, "source": args.Source, "eventKind": args.EventKind, "author": args.Author,
		"container": args.Container, "body": args.Body, "url": args.URL, "occurredAt": args.OccurredAt,
	}
	if args.Task != "" {
		fields["task"] = core.Ref{Kind: data.KindTask, ID: args.Task}
	}
	rec, res, err := triage.Ingest(t.store, fields, actor)
	if err != nil {
		return nil, err
	}
	return &TriageResult{Signal: rec, Result: res}, nil
}

// Evaluate runs the rules on one signal or on every unreviewed one.
func (t *TriageTools) Evaluate(actor core.Actor, args TriageEvaluateArgs) (*TriageResult, error) {
	if args.Signal == "" {
		res, err := triage.ApplyAll(t.store, actor)
		if err != nil {
			return nil, err
		}
		return &TriageResult{Result: res}, nil
	}
	rec, err := t.store.Get(core.Ref{Kind: data.KindSignal, ID: args.Signal})
	if err != nil {
		return nil, err
	}
	res, err := triage.Evaluate(t.store, *rec, actor)
	if err != nil {
		return nil, err
	}
	if fresh, gerr := t.store.Get(rec.Ref()); gerr == nil {
		rec = fresh
	}
	return &TriageResult{Signal: rec, Result: res}, nil
}
