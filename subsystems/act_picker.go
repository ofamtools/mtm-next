package subsystems

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"ofam.dev/mtm-next/subsystems/values"
)

func (p *Prototype) stepCommandsOpenContext(rs values.RunState, args values.Args) values.RunState {
	screen := rs.Screen()
	chain := p.actions.Evaluate(values.KeyEvent{}, screen).Chain()
	catalog := p.catalog.Open()
	alphabet := badgeAlphabet(args.String("badgeAlphabet", ""), args.Strings("reservedKeys"))
	if len(alphabet) < 2 {
		return rs.Fail(fmt.Errorf("context picker needs at least two distinct badge keys"))
	}
	var rows []values.Map
	var subjectRef values.Ref
	for depth, responder := range chain.Path() {
		if record, ok := responder.(values.Record); ok {
			subjectRef = record.Ref()
		}
		bindings := p.actions.SubjectBindings(chain, depth)
		choices := scopedCommandChoices(responder, bindings, catalog, alphabet)
		title, label, icon := p.contextLabel(responder, subjectRef)
		display := title
		if title != label {
			display = label + " · " + title
		}
		rows = append(rows, values.Map{
			"title": title, "subject": strings.TrimSpace(icon + " " + display),
			"noun": label, "icon": icon, "ref": responder.Ref(), "actions": choices,
		})
	}
	page, err := p.ui.Open(values.Route{View: args.String("page", ""), Params: values.Map{"items": rows}})
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithScreen(screen.Push(page))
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
		if kind == "" {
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
		name := []rune(kind)
		if len(name) > 0 {
			name[0] = unicode.ToUpper(name[0])
		}
		label = string(name)
	}
	if title == "" || title == responder.Ref().ID || title == responder.Ref().String() ||
		title == ref.ID || title == ref.String() || title == subjectRef.ID || title == subjectRef.String() {
		title = label
	}
	return title, label, icon
}

func scopedCommandChoices(responder values.Capable, bindings []values.LiveBinding, catalog values.Catalog, alphabet []string) []values.Map {
	choices := responderChoices(catalog, 0, responder, bindings, make(map[string]bool))
	hintsByVerb := bindingHintsByVerb(bindings)
	rows := make([]values.Map, 0, len(choices))
	for _, choice := range choices {
		raw := choice.Raw()
		cmd, _ := raw["command"].(values.Command)
		spec, _ := catalog.Verb(cmd.Verb)
		description := strings.TrimSpace(spec.Description)
		rawLabel, _ := raw["label"].(string)
		label := actionLabel(rawLabel, hintsByVerb[cmd.Verb], description, cmd.Verb)
		if sameActionText(label, description) {
			description = ""
		}
		raw["title"], raw["description"], raw["verb"] = label, description, cmd.Verb
		rows = append(rows, raw)
	}
	rows = dedupeCommandChoices(responder.NounKind(), rows)
	assignCommandBadges(rows, alphabet)
	return rows
}

func bindingHintsByVerb(bindings []values.LiveBinding) map[string]string {
	out := make(map[string]string, len(bindings))
	for _, binding := range bindings {
		hint := strings.TrimSpace(binding.Rule.Hint)
		if hint == "" {
			continue
		}
		for _, name := range []string{binding.Capability.Name, binding.Rule.Verb} {
			if name != "" && out[name] == "" {
				out[name] = hint
			}
		}
	}
	return out
}

func actionLabel(capHint, bindingHint, description, verb string) string {
	capHint = strings.TrimSpace(capHint)
	bindingHint = strings.TrimSpace(bindingHint)
	if bindingHint != "" && !sameActionText(bindingHint, description) {
		return bindingHint
	}
	if capHint != "" && !sameActionText(capHint, description) {
		return capHint
	}
	if bindingHint != "" {
		return bindingHint
	}
	if capHint != "" {
		return capHint
	}
	if description != "" {
		return description
	}
	return verb
}

func sameActionText(a, b string) bool {
	na := normalizeActionText(a)
	return na != "" && na == normalizeActionText(b)
}

func normalizeActionText(s string) string {
	return strings.ToLower(strings.TrimRight(strings.TrimSpace(s), "."))
}

func dedupeCommandChoices(kind string, rows []values.Map) []values.Map {
	out := make([]values.Map, 0, len(rows))
	byAlias := make(map[string]int, len(rows))
	byDisplay := make(map[string]int, len(rows))
	for _, row := range rows {
		cmd, _ := row["command"].(values.Command)
		argSig := commandArgsSignature(cmd.Args)
		alias := canonicalActionVerb(kind, cmd.Verb, len(cmd.Args) == 0)
		aliasKey := ""
		if alias != "" {
			aliasKey = alias + "|" + argSig
		}
		title := strings.ToLower(strings.TrimSpace(values.Args(row).String("title", "")))
		desc := strings.ToLower(strings.TrimSpace(values.Args(row).String("description", "")))
		displayKey := title + "|" + desc + "|" + argSig

		existing := -1
		if aliasKey != "" {
			if idx, ok := byAlias[aliasKey]; ok {
				existing = idx
			}
		}
		if existing < 0 && (title != "" || desc != "") {
			if idx, ok := byDisplay[displayKey]; ok {
				existing = idx
			}
		}
		if existing >= 0 {
			prev := out[existing]
			mergedKeys := mergeCommandKeys(values.Args(prev).String("keys", ""), values.Args(row).String("keys", ""))
			if preferCommandRow(alias, prev, row) {
				if mergedKeys != "" {
					row["keys"] = mergedKeys
				}
				out[existing] = row
			} else if mergedKeys != "" {
				prev["keys"] = mergedKeys
			}
			continue
		}
		idx := len(out)
		out = append(out, row)
		if aliasKey != "" {
			byAlias[aliasKey] = idx
		}
		if title != "" || desc != "" {
			byDisplay[displayKey] = idx
		}
	}
	return out
}

func canonicalActionVerb(kind, verb string, noArgs bool) string {
	if !noArgs {
		return ""
	}
	switch verb {
	case "record.archive", kind + ".archive":
		return "record.archive"
	case "record.set", "record.prop.set":
		return "record.set"
	case "record.cycle", "record.prop.cycle":
		return "record.cycle"
	default:
		return ""
	}
}

func preferCommandRow(canonical string, prev, candidate values.Map) bool {
	prevVerb := values.Args(prev).String("verb", "")
	candVerb := values.Args(candidate).String("verb", "")
	if canonical != "" && candVerb == canonical && prevVerb != canonical {
		return true
	}
	if canonical != "" && prevVerb == canonical && candVerb != canonical {
		return false
	}
	prevKeys := strings.TrimSpace(values.Args(prev).String("keys", ""))
	candKeys := strings.TrimSpace(values.Args(candidate).String("keys", ""))
	return prevKeys == "" && candKeys != ""
}

func mergeCommandKeys(a, b string) string {
	var keys []string
	for _, raw := range []string{a, b} {
		for _, part := range strings.Split(raw, ", ") {
			part = strings.TrimSpace(part)
			if part != "" && !slices.Contains(keys, part) {
				keys = append(keys, part)
			}
		}
	}
	return strings.Join(keys, ", ")
}

func commandArgsSignature(args values.Args) string {
	if len(args) == 0 {
		return ""
	}
	b, err := json.Marshal(args)
	if err != nil {
		return fmt.Sprint(args)
	}
	return string(b)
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
