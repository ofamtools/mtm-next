package records

import (
	"slices"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/values"
)

// Relations projects every immediate edge without loading its other endpoint.
func (e *engine) Relations(ref values.Ref) ([]values.RelativeRelation, error) {
	at := coreRef(e.canonical(ref))
	edges, err := e.store.Related(at, "", data.Both)
	if err != nil {
		return nil, err
	}
	relations := make([]values.RelativeRelation, 0, len(edges))
	for _, edge := range edges {
		direction := "incoming"
		if edge.From == at {
			direction = "outgoing"
		}
		relations = append(relations, values.RelativeRelation{
			Direction: direction, Kind: edge.Kind, Target: valueRef(edge.Other(at)),
			Position: edge.Position, Meta: edge.Meta,
		})
	}
	return relations, nil
}

// SchemaKinds lists kinds declared in the live store registry.
func (r *Records) SchemaKinds() []string { return r.engine.SchemaKinds() }

// SchemaKinds lists kinds declared in the live store registry.
func (e *engine) SchemaKinds() []string {
	schemas := e.store.Registry().List()
	kinds := make([]string, 0, len(schemas))
	for _, schema := range schemas {
		kinds = append(kinds, schema.Kind)
	}
	for _, kind := range e.served.kinds() {
		if !slices.Contains(kinds, kind) {
			kinds = append(kinds, kind)
		}
	}
	return kinds
}
