package subsystems

import (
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
		kind = "region"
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
	rows := make([]values.Map, 0, len(choices))
	for _, choice := range choices {
		raw := choice.Raw()
		cmd, _ := raw["command"].(values.Command)
		spec, _ := catalog.Verb(cmd.Verb)
		description := spec.Description
		if description == "" {
			description = cmd.Verb
		}
		label, _ := raw["label"].(string)
		if label == "" {
			label = description
		}
		raw["title"], raw["description"], raw["verb"] = label, description, cmd.Verb
		rows = append(rows, raw)
	}
	assignCommandBadges(rows, alphabet)
	return rows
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
