package records

import (
	"slices"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/values"
)

// BookkeepingInput describes an observation of a stored record.
type BookkeepingInput struct {
	Ref     values.Ref
	Initial values.Map
	Update  func(values.Map) values.Map
}

// RecordBookkeeping applies observations without reloading unrelated readers.
func (r *Records) RecordBookkeeping(at time.Time, inputs []BookkeepingInput) error {
	return r.engine.recordBookkeeping(at, inputs)
}

func (e *engine) recordBookkeeping(at time.Time, inputs []BookkeepingInput) error {
	writes := make([]data.BookkeepingInput, 0, len(inputs))
	refs := make([]values.Ref, 0, len(inputs))
	var kinds []string
	for _, input := range inputs {
		ref := e.canonical(input.Ref)
		refs = append(refs, ref)
		if !slices.Contains(kinds, ref.Kind) {
			kinds = append(kinds, ref.Kind)
		}
		writes = append(writes, data.BookkeepingInput{
			Ref: coreRef(ref), Initial: e.storedFields(ref.Kind, input.Initial), Update: input.Update,
		})
	}
	if err := e.store.RecordBookkeeping(at, writes); err != nil {
		return err
	}
	for _, ref := range refs {
		e.entities.Delete(ref)
	}
	e.queryCache.invalidateKinds(kinds)
	e.invalidateWithDerived(refs, kinds, nil)
	return nil
}

func (c *refinedQueryCache) invalidateKinds(kinds []string) {
	if c == nil || len(kinds) == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries = slices.DeleteFunc(c.entries, func(entry refinedCacheEntry) bool {
		return entry.kinds == nil || slices.ContainsFunc(kinds, func(kind string) bool {
			return slices.Contains(entry.kinds, kind)
		})
	})
}
