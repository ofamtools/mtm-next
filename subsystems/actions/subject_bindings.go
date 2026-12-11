package actions

import (
	"maps"
	"slices"
	"strings"

	"ofam.dev/mtm-next/subsystems/capabilities"
	"ofam.dev/mtm-next/subsystems/values"
)

func (t BindingTable) subjectBindings(chain values.ResponderChain, depth int) []values.LiveBinding {
	path := chain.Path()
	if depth < 0 || depth >= len(path) {
		return nil
	}
	subject := path[depth]
	available, owned, global := t.subjectAvailability(path, subject)
	var bindings []values.LiveBinding
	for _, binding := range slices.Concat(chain.Bindings(), chain.Shadowed()) {
		if binding.Depth != depth {
			continue
		}
		verb, args := binding.Rule.Verb, binding.Rule.Args
		if _, ok := owned[verb]; ok || global(verb, args) {
			bindings = append(bindings, copySubjectBinding(binding))
		} else if spec, ok := t.catalog.Verb(verb); ok && spec.IsComposed() &&
			t.composedAvailable(spec, args, available, global, map[string]bool{}) {
			bindings = append(bindings, copySubjectBinding(binding))
		}
	}
	return bindings
}

func (t BindingTable) subjectVerbs(chain values.ResponderChain, depth int) []values.Capability {
	path := chain.Path()
	if depth < 0 || depth >= len(path) {
		return nil
	}
	subject := path[depth]
	available, _, global := t.subjectAvailability(path, subject)
	var verbs []values.Capability
	for _, spec := range t.catalog.Noun(subject.NounKind()).Verbs() {
		if spec.IsComposed() && t.composedAvailable(spec, nil, available, global, map[string]bool{}) {
			verbs = append(verbs, values.Capability{Name: spec.ID, Owner: subject.Ref()})
		}
	}
	return verbs
}

func (t BindingTable) subjectAvailability(path []values.Capable, subject values.Capable) (available, owned map[string]values.Capability, global func(string, values.Args) bool) {
	available = capabilities.Mapping(path)
	owned = capabilities.Mapping([]values.Capable{subject})
	maps.Copy(available, owned)
	global = func(verb string, args values.Args) bool {
		if t.globals[verb] == nil {
			return false
		}
		spec, _ := t.catalog.Verb(verb)
		if spec.SubjectParam == "" || available[verb].Name != "" {
			return true
		}
		target := args[spec.SubjectParam]
		return target != nil && target != "" && target != "$subject" && target != "$subject.ref"
	}
	if _, record := subject.(values.Record); record {
		otherRecords := make(map[values.Ref]bool)
		for _, responder := range path {
			if rec, ok := responder.(values.Record); ok && rec.Ref() != subject.Ref() {
				otherRecords[rec.Ref()] = true
			}
		}
		for name, cap := range available {
			if otherRecords[cap.Owner] {
				delete(available, name)
				continue
			}
			spec, _ := t.catalog.Verb(name)
			if spec.SubjectParam != "" && owned[name].Name == "" {
				delete(available, name)
			}
		}
	}
	return available, owned, global
}

func copySubjectBinding(binding values.LiveBinding) values.LiveBinding {
	binding.Keys = slices.Clone(binding.Keys)
	binding.Rule.Keys = slices.Clone(binding.Rule.Keys)
	binding.Rule.Args = maps.Clone(binding.Rule.Args)
	binding.Rule.ExceptModes = slices.Clone(binding.Rule.ExceptModes)
	if binding.ShadowedBy != nil {
		owner := *binding.ShadowedBy
		binding.ShadowedBy = &owner
	}
	return binding
}

func collectionBindings(obj values.Capable, rule values.BindingRule, capability values.Capability, depth int, settings values.SettingsReader) []values.LiveBinding {
	region, ok := obj.(values.Region)
	if !ok {
		return nil
	}
	rows := region.WithPickerHints(settings).Nav().VisibleItems().Items()
	out := make([]values.LiveBinding, 0, len(rows))
	for _, row := range rows {
		value := row.Field(rule.KeysFrom).Value
		keys := (values.Args{"keys": value}).Strings("keys")
		if key, ok := value.(string); ok {
			keys = strings.Fields(key)
		}
		if len(keys) == 0 {
			continue
		}
		resolved := rule
		resolved.KeysFrom, resolved.Keys = "", keys
		resolved.Args = make(values.Args, len(rule.Args)+1)
		maps.Copy(resolved.Args, rule.Args)
		resolved.Args["choice"] = row.Ref()
		out = append(out, values.LiveBinding{Keys: keys, Rule: resolved, Capability: capability, Depth: depth, Capture: rule.Capture})
	}
	return out
}
