package records

import (
	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/core"
)

// DeriveRecord creates a record with ordered source lineage in one change set.
func (r *Records) DeriveRecord(sources []values.Ref, kind string, inline bool, fields values.Map, actorID string) (values.Map, error) {
	return r.engine.deriveRecord(sources, kind, inline, fields, actorID)
}
func (e *engine) deriveRecord(sources []values.Ref, kind string, inline bool, fields values.Map, actorID string) (values.Map, error) {
	refs := make([]core.Ref, len(sources))
	for i, ref := range sources {
		refs[i] = coreRef(ref)
	}
	rec, cs, err := e.store.DeriveRecord(data.DeriveInput{SourceRefs: refs, TargetKind: kind, Inline: inline, Fields: fields}, actorOf(actorID, e.actor))
	if err != nil {
		return nil, err
	}
	if cs != nil {
		e.invalidateChangeSet(cs)
	}
	return values.Map{"record": rec, "changeSet": cs}, nil
}
