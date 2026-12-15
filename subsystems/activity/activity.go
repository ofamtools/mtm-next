// Package activity reads what agents did as activity.event records: the
// reasoning, tool calls, steering and reply of each turn from its session
// log, and the destructive changes the store keeps. Nothing here is stored.
package activity

import "ofam.dev/mtm-next/subsystems/values"

// Kind is the noun this package answers.
const Kind = "activity.event"

// Activity is the entry point for activity events and the ledger over them.
type Activity struct {
	engine *engine
}

// New reads turns and panes through reader and destructive changes through
// changes, which may be nil.
func New(reader values.GraphReader, changes ChangeSource) *Activity {
	return &Activity{engine: newEngine(reader, changes)}
}

// Reader answers activity.event records.
func (a *Activity) Reader() values.GraphReader { return a.engine }

// Ledger lists turns and destructive changes together, newest first: those
// around subject, or all of them when subject is empty.
func (a *Activity) Ledger(subject values.Record, options LedgerOptions) (values.RecordSet, error) {
	return a.engine.ledger(subject, options)
}
