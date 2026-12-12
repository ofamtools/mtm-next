package records

import (
	"maps"
	"slices"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/core"
)

func (e *engine) withAmbientScope(scope func() values.Scope) *engine {
	next := *e
	next.ambientScope = scope
	return &next
}

func (e *engine) scopeForCreation(noun string, fields values.Map) *engine {
	if e.ambientScope == nil {
		return e
	}
	scope := e.Scope()
	var applied values.Scope
	for kind, ref := range e.ambientScope().All() {
		if _, explicit := scope.Ref(kind); explicit {
			continue
		}
		if _, explicit := fields[kind]; explicit && !e.declaresNonRef(noun, kind) {
			continue
		}
		if _, explicit := e.fieldLink(noun, parentField, kind, fields); explicit {
			continue
		}
		scope = scope.With(kind, ref)
		applied = applied.With(kind, ref)
	}
	if applied.Empty() {
		return e
	}
	next := e.In(scope)
	next.ambient = applied
	return next
}

// withAmbientFields also persists the scope on compatible ref properties,
// so surfaces that read the writable property see the same association.
func (e *engine) withAmbientFields(kind string, fields values.Map) values.Map {
	if e.ambient.Empty() {
		return fields
	}
	schema, _ := e.store.Registry().Get(kind)
	out := make(values.Map, len(fields))
	maps.Copy(out, fields)
	for name, ref := range e.ambient.All() {
		field, declared := schema.Field(name)
		if declared && field.Type == core.ParamRef && (len(field.RefKinds) == 0 || slices.Contains(field.RefKinds, ref.Kind)) {
			out[name] = ref
		}
	}
	return out
}

// linkAmbient retains an inspectable association for nouns whose hierarchy
// has no matching parent or ref. An explicit link of the same kind wins.
func (e *engine) linkAmbient(child values.Ref, direct []values.Ref) ([]values.Ref, []values.DepKey, error) {
	var rels []values.DepKey
	for _, kind := range e.ambient.Kinds() {
		ref, _ := e.ambient.Ref(kind)
		if ref == child || slices.ContainsFunc(direct, func(link values.Ref) bool { return link.Kind == kind }) {
			continue
		}
		if err := e.insertEdge(child, values.EdgeBelongsTo, ref, map[string]any{depthMeta: 0}); err != nil {
			return nil, nil, err
		}
		direct = append(direct, ref)
		rels = append(rels, values.RelationDep(child, values.EdgeBelongsTo), values.RelationDep(ref, values.EdgeBelongsTo))
	}
	return direct, rels, nil
}
