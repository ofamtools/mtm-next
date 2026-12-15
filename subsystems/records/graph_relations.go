package records

import (
	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/core"
)

// VisitGraphRelations visits stored edges and the relations served for refs
// without loading the endpoints.
func (r *Records) VisitGraphRelations(refs []values.Ref, visit func(from, to values.Ref, kind string)) error {
	return r.engine.visitGraphRelations(refs, visit)
}

func (e *engine) visitGraphRelations(refs []values.Ref, visit func(from, to values.Ref, kind string)) error {
	if e.store == nil {
		return nil
	}
	addresses := make([]core.Ref, 0, len(refs))
	for _, ref := range refs {
		addresses = append(addresses, coreRef(ref))
	}
	relations, err := e.store.GraphRelations(addresses)
	if err != nil {
		return err
	}
	for _, relation := range relations {
		visit(valueRef(relation.From), valueRef(relation.To), relation.Kind)
	}
	return nil
}
