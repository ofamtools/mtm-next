package subsystems

import (
	"fmt"
	"slices"
	"strings"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/clipboard"
	"ofam.dev/mtm-next/subsystems/values"
)

// pasteSourceKind is the noun of one row in the paste picker's source list.
const pasteSourceKind = "paste_source"

// stepPasteSources lists what can be pasted: the system clipboard, every
// register that holds something and the newest shared clips. Each row carries
// the configured paste actions as commands bound to that source.
func (p *Prototype) stepPasteSources(rs values.RunState, args values.Args) values.RunState {
	var rows []values.Record
	add := func(title, label string, value clipboard.Value, from values.Ref) {
		rows = append(rows, values.NewRecord(values.Ref{Kind: pasteSourceKind, ID: from.String()}, values.Schema{Kind: pasteSourceKind, Title: "Paste source"}, values.Map{
			"id": from.String(), "title": title, "source": label, "shape": pasteShape(value),
			"preview": clipboard.Preview(value.Text(), 60), "text": value.Text(), "from": from,
			"actions": p.pasteActions(args, from),
		}, nil, nil))
	}
	registers, err := p.reader.Query(values.QuerySpec{Kind: registerKind, SortBy: "name"})
	if err != nil {
		return rs.Fail(err)
	}
	for _, rec := range registers.Items() {
		name := rec.Field("name").DisplayText()
		value, err := p.storedRegister(name)
		if err != nil {
			return rs.Fail(err)
		}
		if name != registerClipboard && !value.Empty() {
			title := "Register \"" + name
			if name == registerUnnamed {
				title = "Last yank"
			}
			add(title, `"`+name, p.typed(value), rec.Ref())
		}
	}
	system, systemErr := p.register(registerClipboard)
	if systemErr == nil && !system.Empty() {
		add("System clipboard", `"`+registerClipboard, p.typed(system), registerRef(registerClipboard))
	}
	clips, err := p.reader.Query(values.QuerySpec{Kind: data.KindClip, SortBy: "createdAt", Desc: true, Limit: args.Int("clips", 20)})
	if err != nil {
		return rs.Fail(err)
	}
	for _, clip := range clips.Items() {
		add(clip.HumanTitle(), clip.Field("authorKind").DisplayText()+" clip", p.clipValue(clip), clip.Ref())
	}
	if systemErr != nil {
		rs = notify(rs, "System clipboard: "+systemErr.Error(), "warning")
	}
	if len(rows) == 0 {
		return rs.Fail(fmt.Errorf("nothing to paste: yank something first"))
	}
	return rs.WithValue("", rows)
}

// pasteActions binds each configured action to the source named by from.
func (p *Prototype) pasteActions(args values.Args, from values.Ref) []values.Map {
	configured, _ := args["actions"].([]any)
	catalog := p.catalog.Open()
	rows := make([]values.Map, 0, len(configured))
	for _, raw := range configured {
		action, _ := argumentMap(raw)
		fields := values.Args(action)
		cmd := values.Command{Verb: fields.String("verb", ""), Args: values.Args{}}
		given, _ := argumentMap(action["args"])
		for name, value := range given {
			cmd.Args[name] = value
		}
		cmd.Args["from"] = from
		spec, _ := catalog.Verb(cmd.Verb)
		rows = append(rows, values.Map{
			"id": fields.String("id", cmd.Verb), "title": fields.String("title", spec.Description), "keys": "",
			"description": fields.String("description", spec.Description), "group": fields.String("group", ""),
			"verb": cmd.Verb, "command": cmd,
		})
	}
	assignCommandBadges(rows, badgeAlphabet(args.String("badgeAlphabet", ""), args.Strings("reservedKeys")))
	return rows
}

// stepRecordRelateMany relates from to every record in to. A paste with no
// focused record has nothing to relate to, so a zero ref writes no edge.
func (p *Prototype) stepRecordRelateMany(rs values.RunState, args values.Args) values.RunState {
	targets := refList(args["to"])
	if len(targets) == 0 {
		return rs.Fail(fmt.Errorf("no records to relate: the pasted text names none"))
	}
	ref, _ := args.Ref("from")
	targets = slices.DeleteFunc(slices.Clone(targets), values.Ref.IsZero)
	if ref.IsZero() || len(targets) == 0 {
		return rs
	}
	from, err := p.reader.Load(ref)
	if err != nil {
		return rs.Fail(err)
	}
	relation := args.String("relation", defaultRelationKind)
	for _, target := range targets {
		if target == ref {
			return rs.Fail(fmt.Errorf("cannot relate %s to itself", ref))
		}
		if _, err := from.Relate(relation, target); err != nil {
			return rs.Fail(err)
		}
	}
	return rs
}

// stepRecordAppendText adds text as the last paragraph of a text property.
func (p *Prototype) stepRecordAppendText(rs values.RunState, args values.Args) values.RunState {
	rec, err := p.readStepRecord(args, "record")
	if err != nil {
		return rs.Fail(err)
	}
	field := args.String("field", "")
	if field == "" {
		return rs.Fail(fmt.Errorf("record.appendText: name a field"))
	}
	text := strings.TrimRight(rec.Field(field).DisplayText(), "\n")
	if text != "" {
		text += "\n\n"
	}
	_, err = rec.Patch(values.Map{field: text + args.String("text", "")})
	return rs.Fail(err)
}

// stepUIRun runs verb against what is focused when it runs, so a composed verb
// can use a capability that only some targets have. closeOverlay closes the
// overlay on top first.
func (p *Prototype) stepUIRun(rs values.RunState, args values.Args) values.RunState {
	verb := args.String("verb", "")
	if verb == "" {
		return rs.Fail(fmt.Errorf("ui.run: name a verb"))
	}
	if screen := rs.Screen(); args.Bool("closeOverlay", false) && screen.Top().Z() > 0 {
		rs = rs.WithScreen(screen.Pop())
	}
	given, _ := argumentMap(args["args"])
	return rs.Invoke(values.Command{Verb: verb, Args: values.Args(given)})
}
