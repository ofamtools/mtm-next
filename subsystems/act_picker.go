package subsystems

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"

	"ofam.dev/mtm-next/subsystems/values"
)

var (
	actContainerPrefixes = map[string]bool{
		"query": true, "collection": true, "list": true, "region": true,
		"text": true, "picker": true, "input": true, "view": true,
		"record": true, "records": true, "page": true, "screen": true,
		"navigation": true, "registry": true, "bindings": true,
	}
	actGenericPrefixes = map[string]bool{
		"route": true, "ui": true, "app": true,
	}
)

func (p *Prototype) stepCommandsOpenContext(rs values.RunState, args values.Args) values.RunState {
	return p.openCommandPicker(rs, args.String("page", ""), args, true)
}

func (p *Prototype) contextCommandItems(screen values.Screen, args values.Args, prefix string) (values.Map, error) {
	baseChain := p.actions.Evaluate(values.KeyEvent{}, screen).Chain()
	basePath := baseChain.Path()
	active := make(map[values.Ref][]values.LiveBinding, len(basePath))
	for _, responder := range basePath {
		active[responder.Ref()] = nil
	}
	for _, binding := range baseChain.Bindings() {
		ref := basePath[binding.Depth].Ref()
		active[ref] = append(active[ref], binding)
	}
	chain := p.actions.ChainForPath(p.actContextPath(values.ContextPath(basePath)))
	catalog := p.catalog.Open()
	alphabet := badgeAlphabet(args.String("badgeAlphabet", ""), args.Strings("reservedKeys"))
	if len(alphabet) < 2 {
		return nil, fmt.Errorf("context picker needs at least two distinct badge keys")
	}
	groups := args.Strings("focusedGroups")
	var rows []values.Map
	var focusedChoices []values.Map
	var filterChoices []values.Map
	var subjectRef values.Ref
	for depth, responder := range chain.Path() {
		if record, ok := responder.(values.Record); ok && record.Kind() != "noun" {
			subjectRef = record.Ref()
		}
		bindings := p.actions.SubjectBindings(chain, depth)
		live, isLive := active[responder.Ref()]
		if !isLive {
			// Added inspector scopes show their own eligible bindings.
			live = bindings
		}
		choices := scopedCommandChoices(responder, p.actions.SubjectVerbs(chain, depth), bindings, live, catalog, !isLive)
		for _, choice := range choices {
			if spec, ok := catalog.Verb(values.Args(choice).String("verb", "")); ok && spec.Group != "" {
				choice["group"] = spec.Group
				cmd := choice["command"].(values.Command)
				if _, live := active[cmd.Owner]; live && slices.Contains(groups, spec.Group) {
					focusedChoices = append(focusedChoices, choice)
				}
			}
		}
		sortScopedChoices(choices, responder.NounKind())
		title, label, icon := p.contextLabel(responder, subjectRef)
		display := title
		if title != label {
			display = label + " · " + title
		}
		rows = append(rows, values.Map{
			"id":    fmt.Sprintf("%s%d", prefix, len(rows)+1),
			"title": title, "subject": strings.TrimSpace(icon + " " + display),
			"noun": label, "icon": icon, "ref": responder.Ref(), "actions": choices,
		})
		for _, choice := range choices {
			filterChoice := maps.Clone(choice)
			filterChoice["description"] = display + " · " + values.Args(choice).String("description", "")
			filterChoices = append(filterChoices, filterChoice)
		}
	}
	if len(rows) > 0 {
		first := rows[0]["actions"].([]values.Map)
		seen := make(map[string]bool, len(first))
		for _, choice := range first {
			seen[values.Args(choice).String("id", "")] = true
		}
		for _, choice := range focusedChoices {
			id := values.Args(choice).String("id", "")
			if !seen[id] {
				first = append(first, maps.Clone(choice))
				seen[id] = true
			}
		}
		sortScopedChoices(first, chain.Path()[0].NounKind())
		rows[0]["actions"] = first
	}
	assignCommandBadges(filterChoices, alphabet)
	filterRows := make([]values.Record, 0, len(filterChoices))
	for i, choice := range filterChoices {
		ref := values.Ref{Kind: "verb", ID: fmt.Sprintf("%scontext/filter/%d", prefix, i+1)}
		filterRows = append(filterRows, values.NewRecord(ref, values.Schema{}, choice, nil, nil))
	}
	for _, row := range rows {
		assignCommandBadges(row["actions"].([]values.Map), alphabet)
	}
	return values.Map{"items": rows, "filterItems": values.NewRecordSet(filterRows, nil)}, nil
}

func (p *Prototype) actContextPath(base []values.Capable) []values.Capable {
	path := make([]values.Capable, 0, len(base)+1)
	seen := make(map[values.Ref]bool, len(base)+1)
	for _, responder := range base {
		if scope, ok := responder.(values.ContextScope); ok {
			if record, err := p.reader.Load(scope.Ref()); err == nil {
				responder = record.InMode(scope.LocalMode())
			}
		}
		ref := responder.Ref()
		if !ref.IsZero() && seen[ref] {
			continue
		}
		seen[ref] = true
		path = append(path, responder)
		record, ok := responder.(values.Record)
		if !ok || record.Kind() == "" || record.Kind() == "noun" {
			continue
		}
		nounRef := values.Ref{Kind: "noun", ID: record.Kind()}
		if seen[nounRef] {
			continue
		}
		seen[nounRef] = true
		path = append(path, p.nounResponder(record.Kind()))
	}
	return path
}

func (p *Prototype) nounResponder(kind string) values.Record {
	ref := values.Ref{Kind: "noun", ID: kind}
	if rec, err := p.reader.Load(ref); err == nil {
		return rec
	}
	nounSchema, _ := p.reader.Schema("noun")
	if nounSchema.Title == "" {
		nounSchema.Title = "Noun"
	}
	title := kind
	if schema, ok := p.reader.Schema(kind); ok && schema.Title != "" {
		title = schema.Title
	} else {
		title = capitalizeFirst(kind)
	}
	return values.NewRecord(ref, nounSchema, values.Map{"kind": kind, "title": title}, p.reader, nil)
}

func (p *Prototype) contextLabel(responder values.Capable, subjectRef values.Ref) (title, label, icon string) {
	kind := responder.NounKind()
	if subject, ok := responder.(values.Instance); ok {
		title = subject.Title()
	}
	var ref values.Ref
	switch subject := responder.(type) {
	case values.Record:
		title, ref = subject.HumanTitle(), subject.Ref()
		schema := subject.Schema()
		label, icon = schema.Title, schema.Icon
	case values.Region:
		if subject.Kind() != values.RegionTerminal {
			kind = "region"
		}
	case values.Page:
		ref = subject.Record().Ref()
	case values.Screen:
		ref = subject.Top().Page().Record().Ref()
	}
	if schema, ok := p.reader.Schema(kind); ok {
		if label == "" {
			label = schema.Title
		}
		if icon == "" {
			icon = schema.Icon
		}
	}
	if label == "" {
		label = capitalizeFirst(kind)
	}
	if title == "" || title == responder.Ref().ID || title == responder.Ref().String() ||
		title == ref.ID || title == ref.String() || title == subjectRef.ID || title == subjectRef.String() {
		title = label
	}
	return title, label, icon
}

func capitalizeFirst(kind string) string {
	name := []rune(kind)
	if len(name) > 0 {
		name[0] = unicode.ToUpper(name[0])
	}
	return string(name)
}

func scopedCommandChoices(responder values.Capable, verbs []values.Capability, bindings, live []values.LiveBinding, catalog values.Catalog, attachSubject bool) []values.Map {
	type entry struct {
		row  values.Map
		keys []string
	}
	entries := make([]*entry, 0, len(bindings)+len(responder.Capabilities()))
	byKey := make(map[string]*entry, len(bindings))
	coveredVerbs := make(map[string]bool, len(bindings))

	makeRow := func(verb string, owner values.Ref, args values.Args, hint string) values.Map {
		cmdArgs := maps.Clone(args)
		if attachSubject {
			if cmdArgs == nil {
				cmdArgs = values.Args{}
			}
			cmdArgs["subject"] = responder
		}
		cmd := values.Command{Verb: verb, Owner: owner, Args: cmdArgs}
		spec, _ := catalog.Verb(verb)
		row := commandProperties(commandChoiceKey(verb, args), cmd, spec, hint, responder, args)
		row["title"] = row["label"]
		return row
	}

	for _, binding := range bindings {
		verb := binding.Capability.Name
		if verb == "" {
			verb = binding.Rule.Verb
		}
		coveredVerbs[verb] = true
		key := commandChoiceKey(verb, binding.Rule.Args)
		item, exists := byKey[key]
		if !exists {
			hint := binding.Rule.Hint
			if hint == "" {
				hint = binding.Capability.Hint
			}
			item = &entry{row: makeRow(verb, binding.Capability.Owner, binding.Rule.Args, hint)}
			byKey[key] = item
			entries = append(entries, item)
		}
	}

	for _, binding := range live {
		item := byKey[commandChoiceKey(binding.Rule.Verb, binding.Rule.Args)]
		if item == nil || len(binding.Keys) == 0 {
			continue
		}
		chord := strings.Join(binding.Keys, " ")
		if !slices.Contains(item.keys, chord) {
			item.keys = append(item.keys, chord)
		}
	}

	for _, cap := range slices.Concat(responder.Capabilities(), verbs) {
		if coveredVerbs[cap.Name] {
			continue
		}
		coveredVerbs[cap.Name] = true
		entries = append(entries, &entry{row: makeRow(cap.Name, cap.Owner, nil, cap.Hint)})
	}

	rows := make([]values.Map, 0, len(entries))
	for _, item := range entries {
		item.row["keys"] = strings.Join(item.keys, ", ")
		rows = append(rows, item.row)
	}

	return rows
}

func commandChoiceKey(verb string, args values.Args) string {
	if len(args) == 0 {
		return verb
	}
	encoded, err := json.Marshal(args)
	if err != nil {
		return verb
	}
	return verb + ":" + string(encoded)
}

func verbPrefix(verb string) string {
	prefix, _, _ := strings.Cut(verb, ".")
	if prefix == "" {
		return "other"
	}
	return prefix
}

func prefixTier(prefix, nounKind string) int {
	switch {
	case prefix == nounKind:
		return 0
	case actGenericPrefixes[prefix]:
		return 3
	case actContainerPrefixes[prefix]:
		return 2
	default:
		return 1
	}
}

func sortScopedChoices(rows []values.Map, nounKind string) {
	slices.SortStableFunc(rows, func(a, b values.Map) int {
		pa, _ := a["group"].(string)
		pb, _ := b["group"].(string)
		if d := prefixTier(pa, nounKind) - prefixTier(pb, nounKind); d != 0 {
			return d
		}
		if d := cmp.Compare(pa, pb); d != 0 {
			return d
		}
		ka, _ := a["keys"].(string)
		kb, _ := b["keys"].(string)
		if (ka == "") != (kb == "") {
			if ka != "" {
				return -1
			}
			return 1
		}
		va, _ := a["verb"].(string)
		vb, _ := b["verb"].(string)
		if d := cmp.Compare(va, vb); d != 0 {
			return d
		}
		ta, _ := a["title"].(string)
		tb, _ := b["title"].(string)
		return cmp.Compare(ta, tb)
	})
}

func badgeAlphabet(input string, reserved []string) []string {
	var alphabet []string
	for _, char := range input {
		key := string(char)
		if unicode.IsPrint(char) && !unicode.IsSpace(char) && !slices.Contains(reserved, key) && !slices.Contains(alphabet, key) {
			alphabet = append(alphabet, key)
		}
	}
	return alphabet
}

func assignCommandBadges(rows []values.Map, alphabet []string) {
	singles := alphabet
	if len(rows) > len(alphabet) {
		singles = alphabet[:len(alphabet)-1]
	}
	used := make(map[string]bool, len(singles))
	set := func(row values.Map, key string) {
		row["badge"], row["badgeKeys"] = key, []string{key}
		used[key] = true
	}
	for _, row := range rows {
		for _, key := range strings.Split(values.Args(row).String("keys", ""), ", ") {
			if slices.Contains(singles, key) && !used[key] {
				set(row, key)
				break
			}
		}
	}
	unused := slices.DeleteFunc(slices.Clone(singles), func(key string) bool { return used[key] })
	overflow := max(0, len(rows)-len(singles))
	width := 1
	for count := overflow; count > len(alphabet); count = (count-1)/len(alphabet) + 1 {
		width++
	}
	tail := 0
	for _, row := range rows {
		if row["badge"] != nil {
			continue
		}
		if len(unused) != 0 {
			set(row, unused[0])
			unused = unused[1:]
			continue
		}
		keys := make([]string, width+1)
		keys[0] = alphabet[len(alphabet)-1]
		digits := tail
		for i := width; i > 0; i-- {
			keys[i] = alphabet[digits%len(alphabet)]
			digits /= len(alphabet)
		}
		row["badge"], row["badgeKeys"] = strings.Join(keys, ""), keys
		tail++
	}
}
