package values

import "maps"

// BindingFactNames advertises a reader's possible facts for lazy guard reads.
// Unknown readers keep the existing full-fact evaluation behavior.
func (r Record) BindingFactNames() ([]string, bool) {
	if source, ok := r.reader.(interface{ RecordBindingFactNames(Record) []string }); ok {
		names := source.RecordBindingFactNames(r)
		out := make([]string, 0, len(names)+1)
		out = append(out, "hasVariants")
		out = append(out, names...)
		return out, true
	}
	return nil, false
}

// BindingFacts exposes runtime facts independently of editable properties.
func (r Record) BindingFacts() Map {
	facts := Map{"hasVariants": r.VariantCount() > 1}
	if source, ok := r.reader.(interface{ RecordBindingFacts(Record) Map }); ok {
		maps.Copy(facts, source.RecordBindingFacts(r))
	}
	return facts
}
