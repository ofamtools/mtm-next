package subsystems

import (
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

type designSandbox struct {
	values.GraphReader
	history []designEdit
	applied int
	drafts  map[values.Ref]values.Record
}

func (s designSandbox) project(r values.Record) values.Record {
	if draft, ok := s.drafts[r.Ref()]; ok {
		r = draft
	}
	return r.Sample(s)
}

func (s designSandbox) Load(ref values.Ref) (values.Record, error) {
	if draft, ok := s.drafts[ref]; ok {
		return draft.Sample(s), nil
	}
	r, err := s.GraphReader.Load(ref)
	if err != nil {
		return values.Record{}, err
	}
	return r.Sample(s), nil
}

func (s designSandbox) Query(spec values.QuerySpec) (values.RecordSet, error) {
	rs, err := s.GraphReader.Query(spec)
	if err != nil {
		return values.RecordSet{}, err
	}
	return rs.Project(s, s.project), nil
}

func (s designSandbox) Related(ref values.Ref, kind string) ([]values.Record, error) {
	items, err := s.GraphReader.Related(ref, kind)
	if err != nil {
		return nil, err
	}
	out := make([]values.Record, len(items))
	for i, r := range items {
		out[i] = s.project(r)
	}
	return out, nil
}

func (s designSandbox) edit(r values.Record, fields values.Map) designSandbox {
	patch := values.NewPropertyPatch(r.Ref(), values.CopyJSONMap(fields))
	s.history = append(s.history[:s.applied:s.applied], designEdit{r.Sample(nil), patch})
	return s.replay(len(s.history))
}

func (s designSandbox) replay(count int) designSandbox {
	s.applied = max(0, min(count, len(s.history)))
	s.drafts = map[values.Ref]values.Record{}
	for _, edit := range s.history[:s.applied] {
		raw := edit.before.Raw()
		maps.Copy(raw, edit.patch.Fields())
		ref := edit.patch.Ref()
		s.drafts[ref] = values.NewRecord(ref, edit.before.Schema(), raw, nil, nil)
	}
	return s
}

func (s designSandbox) original(ref values.Ref) values.Record {
	for _, e := range s.history[:s.applied] {
		if e.patch.Ref() == ref {
			return e.before
		}
	}
	return values.Record{}
}

func (s designSandbox) changed(ref values.Ref) values.Map {
	initial := s.original(ref).Raw()
	patch := values.Map{}
	for key, v := range s.drafts[ref].Raw() {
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
	history := slices.DeleteFunc(slices.Clone(s.history[:s.applied]), func(e designEdit) bool { return e.patch.Ref() == ref })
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
