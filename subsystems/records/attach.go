package records

import (
	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/core"
)

// Attach makes an attachment record, tags it and relates each target to it, as
// one undoable change.
func (r *Records) Attach(in data.AttachInput, targets []values.Ref, actorID string) (values.Record, error) {
	return r.engine.attach(in, targets, actorID)
}

// Retag adds and removes tags on every one of refs, as one undoable change.
func (r *Records) Retag(refs []values.Ref, add, remove []string, actorID string) error {
	return r.engine.retag(refs, add, remove, actorID)
}

func (e *engine) attach(in data.AttachInput, targets []values.Ref, actorID string) (values.Record, error) {
	in.Targets = e.coreRefs(targets)
	rec, _, err := e.store.Attach(in, actorOf(actorID, e.actor))
	if err != nil {
		return values.Record{}, err
	}
	e.SyncLocalWrites()
	return e.Load(valueRef(rec.Ref()))
}

func (e *engine) retag(refs []values.Ref, add, remove []string, actorID string) error {
	_, err := e.store.Retag(e.coreRefs(refs), add, remove, actorOf(actorID, e.actor))
	e.SyncLocalWrites()
	return err
}

func (e *engine) coreRefs(refs []values.Ref) []core.Ref {
	out := make([]core.Ref, len(refs))
	for i, ref := range refs {
		out[i] = coreRef(e.canonical(ref))
	}
	return out
}
