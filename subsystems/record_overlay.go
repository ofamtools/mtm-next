package subsystems

import (
	"fmt"
	"slices"

	"ofam.dev/mtm-next/subsystems/values"
)

// overlayEdge names one relation between two records.
type overlayEdge struct {
	from, to values.Ref
	kind     string
}

// edgeDetail is what a relation carries beside its ends.
type edgeDetail struct {
	position int
	meta     values.Map
}

// recordOverlay is a GraphReader that lays changed rows and relations over
// another reader. Lists and relations are selected again from the changed
// rows, so a row enters or leaves a query as its properties say.
type recordOverlay struct {
	base values.GraphReader
	// rows holds each changed record under its identity in base; nil means
	// the record does not exist here. A record whose ID changed answers to
	// both identities.
	rows map[values.Ref]*values.Record
	// edges holds each changed relation; nil means it does not exist here.
	edges map[overlayEdge]*edgeDetail
}

func (o recordOverlay) empty() bool { return len(o.rows) == 0 && len(o.edges) == 0 }

// origin returns the identity base knows ref by.
func (o recordOverlay) origin(ref values.Ref) values.Ref {
	if _, changed := o.rows[ref]; changed {
		return ref
	}
	for origin, row := range o.rows {
		if row != nil && row.Ref() == ref {
			return origin
		}
	}
	return ref
}

func (o recordOverlay) changed(ref values.Ref) bool {
	_, ok := o.rows[o.origin(ref)]
	return ok
}

func (o recordOverlay) load(ref values.Ref, reader values.GraphReader) (values.Record, error) {
	if row, ok := o.rows[o.origin(ref)]; ok {
		if row == nil {
			return values.Record{}, fmt.Errorf("no %s at this revision", ref)
		}
		return row.Sample(reader), nil
	}
	rec, err := o.base.Load(ref)
	if err != nil {
		return values.Record{}, err
	}
	return rec.Sample(reader), nil
}

func (o recordOverlay) query(spec values.QuerySpec, reader values.GraphReader) (values.RecordSet, error) {
	sample := func(r values.Record) values.Record { return r.Sample(reader) }
	if o.empty() {
		set, err := o.base.Query(spec)
		return set.Project(reader, sample), err
	}
	set, err := o.base.Query(values.QuerySpec{Kind: spec.Kind, IncludeArchived: true})
	if err != nil {
		return values.RecordSet{}, err
	}
	placed := map[values.Ref]bool{}
	var rows []values.Record
	for _, rec := range set.Items() {
		row, changed := o.rows[rec.Ref()]
		placed[rec.Ref()] = true
		switch {
		case !changed:
			rows = append(rows, sample(rec))
		case row != nil:
			rows = append(rows, sample(*row))
		}
	}
	for _, origin := range o.origins() {
		if row := o.rows[origin]; row != nil && !placed[origin] {
			rows = append(rows, sample(*row))
		}
	}
	return spec.SelectRecords(rows, reader), nil
}

// origins lists the changed rows in a fixed order.
func (o recordOverlay) origins() []values.Ref {
	out := make([]values.Ref, 0, len(o.rows))
	for ref := range o.rows {
		out = append(out, ref)
	}
	slices.SortFunc(out, func(a, b values.Ref) int { return slices.Compare([]string{a.Kind, a.ID}, []string{b.Kind, b.ID}) })
	return out
}

// related walks the edges records.Related walks: relations both ways, the
// record's own references, then references that point at it.
func (o recordOverlay) related(from values.Ref, hop string, reader values.GraphReader) ([]values.Record, error) {
	at := o.origin(from)
	base, err := o.base.Related(at, hop)
	if err != nil {
		return nil, err
	}
	if o.empty() {
		out := make([]values.Record, len(base))
		for i, rec := range base {
			out[i] = rec.Sample(reader)
		}
		return out, nil
	}
	edges, err := o.relations(at)
	if err != nil {
		return nil, err
	}
	linked := map[values.Ref]bool{}
	var order []values.Ref
	add := func(ref values.Ref) {
		ref = o.origin(ref)
		if !ref.IsZero() && ref != at && !linked[ref] {
			linked[ref] = true
			order = append(order, ref)
		}
	}
	for _, edge := range edges {
		if edge.Target.Kind == hop || edge.Kind == hop {
			add(edge.Target)
		}
	}
	own, _ := o.load(at, nil)
	for _, field := range own.Fields() {
		if target, ok := field.AsRef(); ok && (target.Kind == hop || field.Name == hop) {
			add(target)
		}
	}
	settled := !o.changed(at) && !o.edgeChanged(at)
	for _, rec := range base {
		if row, changed := o.rows[rec.Ref()]; changed && row != nil {
			rec = *row
		}
		if settled && !o.changed(rec.Ref()) || o.pointsAt(rec, at, hop) {
			add(rec.Ref())
		}
	}
	for _, origin := range o.origins() {
		if row := o.rows[origin]; row != nil && o.pointsAt(*row, at, hop) {
			add(origin)
		}
	}
	out := make([]values.Record, 0, len(order))
	for _, ref := range order {
		if rec, err := o.load(ref, reader); err == nil {
			out = append(out, rec)
		}
	}
	return out, nil
}

// pointsAt reports whether a hop record holds a reference to at.
func (o recordOverlay) pointsAt(rec values.Record, at values.Ref, hop string) bool {
	return rec.Kind() == hop && slices.ContainsFunc(rec.Fields(), func(field values.Field) bool {
		target, ok := field.AsRef()
		return ok && field.Kind == values.FieldRef && o.origin(target) == at
	})
}

func (o recordOverlay) edgeChanged(ref values.Ref) bool {
	for edge := range o.edges {
		if edge.from == ref || edge.to == ref {
			return true
		}
	}
	return false
}

func (o recordOverlay) relations(ref values.Ref) ([]values.RelativeRelation, error) {
	at := o.origin(ref)
	var out []values.RelativeRelation
	if edges, ok := o.base.(interface {
		Relations(values.Ref) ([]values.RelativeRelation, error)
	}); ok {
		live, err := edges.Relations(at)
		if err != nil {
			return nil, err
		}
		for _, edge := range live {
			key := overlayEdge{from: at, to: edge.Target, kind: edge.Kind}
			if edge.Direction == "incoming" {
				key.from, key.to = key.to, key.from
			}
			if _, changed := o.edges[key]; !changed {
				out = append(out, edge)
			}
		}
	}
	for key, detail := range o.edges {
		if detail == nil || key.from != at && key.to != at {
			continue
		}
		edge := values.RelativeRelation{Direction: "outgoing", Kind: key.kind, Target: key.to, Position: detail.position, Meta: detail.meta}
		if key.from != at {
			edge.Direction, edge.Target = "incoming", key.from
		}
		out = append(out, edge)
	}
	slices.SortStableFunc(out, func(a, b values.RelativeRelation) int { return a.Position - b.Position })
	return out, nil
}

// schemaKinds and bindingFacts forward what a base reader may also know.
func schemaKinds(base values.GraphReader) []string {
	if known, ok := base.(interface{ SchemaKinds() []string }); ok {
		return known.SchemaKinds()
	}
	return nil
}

func bindingFacts(base values.GraphReader, record values.Record) values.Map {
	if known, ok := base.(interface {
		RecordBindingFacts(values.Record) values.Map
	}); ok {
		return known.RecordBindingFacts(record)
	}
	return nil
}
