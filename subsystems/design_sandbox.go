package subsystems

import (
	"cmp"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
)

// A designEdit retains its input so replay need never issue a command to a live writer.
type designEdit struct {
	before values.Record
	patch  values.PropertyPatch
}

// designSandbox lays drafts over the reader it is bound to: the live graph,
// or the graph of one Frame. Drafts are keyed by the identity that reader
// knows a record by, so an edited ID keeps its record, links and history.
type designSandbox struct {
	values.GraphReader
	history []designEdit
	applied int
	drafts  map[values.Ref]values.Record
}

func (s designSandbox) overlay() recordOverlay {
	rows := make(map[values.Ref]*values.Record, len(s.drafts))
	for origin, draft := range s.drafts {
		rows[origin] = &draft
	}
	return recordOverlay{base: s.GraphReader, rows: rows}
}

func (s designSandbox) origin(ref values.Ref) values.Ref { return s.overlay().origin(ref) }

func (s designSandbox) project(r values.Record) values.Record {
	if draft, ok := s.drafts[s.origin(r.Ref())]; ok {
		r = draft
	}
	return r.Sample(s)
}

func (s designSandbox) Load(ref values.Ref) (values.Record, error) { return s.overlay().load(ref, s) }

func (s designSandbox) Query(spec values.QuerySpec) (values.RecordSet, error) {
	return s.overlay().query(spec, s)
}

func (s designSandbox) Related(ref values.Ref, hop string) ([]values.Record, error) {
	return s.overlay().related(ref, hop, s)
}

func (s designSandbox) Relations(ref values.Ref) ([]values.RelativeRelation, error) {
	return s.overlay().relations(ref)
}

func (s designSandbox) SchemaKinds() []string { return schemaKinds(s.GraphReader) }

func (s designSandbox) RecordBindingFacts(record values.Record) values.Map {
	return bindingFacts(s.GraphReader, record)
}

func (s designSandbox) edit(r values.Record, fields values.Map) designSandbox {
	patch := values.NewPropertyPatch(s.origin(r.Ref()), values.CopyJSONMap(fields))
	s.history = append(s.history[:s.applied:s.applied], designEdit{r.Sample(nil), patch})
	return s.replay(len(s.history))
}

func (s designSandbox) replay(count int) designSandbox {
	s.applied = max(0, min(count, len(s.history)))
	s.drafts = map[values.Ref]values.Record{}
	for _, edit := range s.history[:s.applied] {
		raw := edit.before.Raw()
		maps.Copy(raw, edit.patch.Fields())
		s.drafts[edit.patch.Ref()] = values.NewRecord(draftRef(edit.before.Ref(), raw), edit.before.Schema(), raw, nil, nil)
	}
	return s
}

// draftRef is the identity a draft with properties raw has, starting from
// ref. Where the record's own field takes a universal property's plain name,
// the property is under its full name.
func draftRef(ref values.Ref, raw values.Map) values.Ref {
	universal := func(name, current string) string {
		if _, full := raw["*."+name]; full {
			name = "*." + name
		}
		return cmp.Or(values.Args(raw).String(name, ""), current)
	}
	return values.Ref{Kind: universal("recordKind", ref.Kind), ID: universal("id", ref.ID)}
}

func (s designSandbox) original(ref values.Ref) values.Record {
	origin := s.origin(ref)
	for _, e := range s.history[:s.applied] {
		if e.patch.Ref() == origin {
			return e.before
		}
	}
	return values.Record{}
}

func (s designSandbox) changed(ref values.Ref) values.Map {
	initial := s.original(ref).Raw()
	patch := values.Map{}
	for key, v := range s.drafts[s.origin(ref)].Raw() {
		if old, ok := initial[key]; !ok || !reflect.DeepEqual(old, v) {
			patch[key] = v
		}
	}
	return patch
}

func (s designSandbox) diff() string {
	var lines []string
	for ref := range s.drafts {
		orig := s.original(ref)
		for key, val := range s.changed(ref) {
			lines = append(lines, fmt.Sprintf("%s · %s\n− %v\n+ %v", ref, key, orig.Raw()[key], val))
		}
	}
	if len(lines) == 0 {
		return "No changes"
	}
	slices.Sort(lines)
	return strings.Join(lines, "\n")
}

func (s designSandbox) forget(ref values.Ref) designSandbox {
	origin := s.origin(ref)
	history := slices.DeleteFunc(slices.Clone(s.history[:s.applied]), func(e designEdit) bool { return e.patch.Ref() == origin })
	s.history = history
	return s.replay(len(history))
}

func (s designSandbox) bindings() ([]values.Record, []values.Record) {
	var before, after []values.Record
	refs := make([]values.Ref, 0)
	for _, e := range s.history[:s.applied] {
		if ref := e.patch.Ref(); ref.Kind == "binding" && !slices.Contains(refs, ref) {
			refs = append(refs, ref)
			before = append(before, e.before)
			after = append(after, s.drafts[ref])
		}
	}
	return before, after
}
