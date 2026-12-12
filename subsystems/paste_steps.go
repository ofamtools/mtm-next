package subsystems

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/clipboard"
	"ofam.dev/mtm-next/subsystems/values"
)

// What a paste lands on. The rules of paste.at choose an action from it.
const (
	pasteRoleInput    = "input"    // a focused text input
	pasteRoleTerminal = "terminal" // a live pane
	pasteRoleOutline  = "outline"  // a list whose rows nest
	pasteRoleRecord   = "record"   // any other focused record
	pasteRoleNone     = "none"
)

// typed gives text that is nothing but known references its records.
func (p *Prototype) typed(value clipboard.Value) clipboard.Value {
	if len(value.Refs()) > 0 {
		return value
	}
	var refs []values.Ref
	for _, line := range value.Lines() {
		ref, ok := values.ParseRef(line)
		if !ok {
			return value
		}
		rec, err := p.reader.Load(ref)
		if err != nil || rec.Ref() != ref {
			return value
		}
		refs = append(refs, ref)
	}
	if len(refs) == 0 {
		return value
	}
	return clipboard.NewValue(clipboard.ValueSpec{Text: value.Text(), Field: value.Field(), Refs: refs})
}

// pasteSource reads the value to paste: from (a register or clip record),
// text, or register reg (the unnamed one by default, then the system
// clipboard while nothing was yanked).
func (p *Prototype) pasteSource(args values.Args) (clipboard.Value, string, error) {
	if text := args.String("text", ""); text != "" {
		return p.typed(clipboard.NewValue(clipboard.ValueSpec{Text: text})), "", nil
	}
	name := args.String("reg", "")
	if from, ok := args.Ref("from"); ok {
		rec, err := p.readStepRecord(args, "from")
		if err != nil || from.Kind != registerKind {
			return p.clipValue(rec), "", err
		}
		name = rec.Field("name").DisplayText()
	}
	explicit := name != ""
	if !explicit {
		name = registerUnnamed
	}
	value, err := p.register(name)
	if err == nil && value.Empty() && !explicit {
		name = registerClipboard
		value, err = p.register(name)
	}
	if err == nil && value.Empty() {
		err = fmt.Errorf("register %s is empty: yank something first", name)
	}
	return p.typed(value), name, err
}

// pasteShape names what a value is, for the rules of paste.at.
func pasteShape(value clipboard.Value) string {
	if len(value.Refs()) > 0 {
		return clipboard.RefsKind
	}
	return clipKindOf(value)
}

func (p *Prototype) stepClipboardRead(rs values.RunState, args values.Args) values.RunState {
	value, name, err := p.pasteSource(args)
	if err != nil {
		return rs.Fail(err)
	}
	if args.Bool("raw", false) {
		value = value.Plain()
	}
	lines, refs := value.Lines(), value.Refs()
	count, title := len(lines), ""
	if count > 0 {
		title = clipboard.Preview(lines[0], 120)
	}
	if len(refs) > 0 {
		count = len(refs)
	}
	// A single line is all in the title; a body would repeat it.
	body := ""
	if len(lines) > 1 {
		body = value.Text()
	}
	return rs.WithValue("", values.Map{
		"body": body, "contextKind": data.ContextKindAsGiven(value.Text(), ""),
		"text": value.Text(), "plain": p.plainText(value), "title": title, "refs": refs, "shape": pasteShape(value),
		"cut": value.Cut(), "register": name, "count": count, "lines": lines,
	})
}

// plainText is value as an input or a terminal reads it: a yanked reference
// to a record with a file becomes that file's path.
func (p *Prototype) plainText(value clipboard.Value) string {
	if !value.NamesRefs() || !p.settings.Bool("paste.contextual", true) {
		return value.Text()
	}
	parts := make([]string, 0, len(value.Refs()))
	for _, ref := range value.Refs() {
		text := ref.String()
		if rec, err := p.reader.Load(ref); err == nil {
			if path := rec.Field("filePath").DisplayText(); path != "" {
				text = path
			}
		}
		parts = append(parts, text)
	}
	return strings.Join(parts, " ")
}

// pasteTarget is where a paste lands: its role and the focused record.
func pasteTarget(rs values.RunState) (role string, kind string, target values.Ref) {
	page, region := rs.Screen().Top().Page().FocusedLeaf()
	subject, _ := rs.Value("$subject")
	if rec, ok := subject.(values.Record); ok {
		target = rec.Ref()
	} else if ref, ok := (values.Args{"subject": subject}).Ref("subject"); ok && ref != region.Ref() {
		target = ref
	}
	if target.IsZero() || target == region.Ref() {
		target = page.Record().Ref()
	}
	if _, ok := region.Input(); ok {
		return pasteRoleInput, target.Kind, target
	}
	if region.Kind() == values.RegionTerminal {
		return pasteRoleTerminal, target.Kind, target
	}
	if outline, ok := region.Nav().Outline(); ok && outline.ParentField() != "" {
		row, _ := region.Selected()
		if target = row.Ref(); target.IsZero() {
			return pasteRoleOutline, values.Args(page.Route().Params).String("kind", ""), target
		}
		return pasteRoleOutline, target.Kind, target
	}
	if target.IsZero() {
		return pasteRoleNone, "", target
	}
	return pasteRoleRecord, target.Kind, target
}

// stepPastePlan picks the first rule that fits the source, the target and the
// placement, and returns it with the target. A caller that names an action in
// do gets that action: its rule that fits, else its last one.
func (p *Prototype) stepPastePlan(rs values.RunState, args values.Args) values.RunState {
	source, _ := argumentMap(args["source"])
	role, kind, target := pasteTarget(rs)
	from := values.Args(source)
	refs := refList(source["refs"])
	facts := values.Map{
		"role": role, "kind": kind, "shape": from.String("shape", ""), "placement": args.String("placement", "after"),
		"cut":      from.Bool("cut", false),
		"sameKind": kind == "" || slices.ContainsFunc(refs, func(ref values.Ref) bool { return ref.Kind == kind }),
	}
	rules, err := pasteRules(args["rules"], args.String("do", ""))
	if err != nil {
		return rs.Fail(err)
	}
	i := slices.IndexFunc(rules, func(rule values.Args) bool {
		when, _ := argumentMap(rule["when"])
		return p.pasteRuleFits(when, facts)
	})
	if i < 0 && args.String("do", "") != "" {
		i = len(rules) - 1
	}
	if i < 0 {
		return rs.Fail(fmt.Errorf("nothing here accepts this paste"))
	}
	plan := values.CopyJSONMap(values.Map(rules[i]))
	plan["target"], plan["role"], plan["kind"] = target, role, kind
	plan["say"] = p.pasteMessage(rules[i].String("say", ""), from.Int("count", 0), target)
	return rs.WithValue("", plan)
}

// pasteRules reads the rules in order, only those for action do when it is set.
func pasteRules(raw any, do string) ([]values.Args, error) {
	list, _ := raw.([]any)
	rules := make([]values.Args, 0, len(list))
	for _, item := range list {
		rule, ok := argumentMap(item)
		if !ok {
			return nil, fmt.Errorf("paste.plan: a rule must be an object")
		}
		if do == "" || values.Args(rule).String("do", "") == do {
			rules = append(rules, values.Args(rule))
		}
	}
	return rules, nil
}

func (p *Prototype) pasteRuleFits(when, facts values.Map) bool {
	for name, want := range when {
		if name == "setting" {
			key, inverse := strings.CutPrefix(fmt.Sprint(want), "!")
			if p.settings.Bool(key, true) == inverse {
				return false
			}
			continue
		}
		choices, ok := want.([]any)
		if !ok {
			choices = []any{want}
		}
		if !slices.Contains(choices, facts[name]) {
			return false
		}
	}
	return true
}

func (p *Prototype) pasteMessage(say string, count int, target values.Ref) string {
	title := "the top level"
	if !target.IsZero() {
		title = target.String()
		if rec, err := p.reader.Load(target); err == nil {
			title = rec.HumanTitle()
		}
	}
	items := "1 item"
	if count != 1 {
		items = strconv.Itoa(count) + " items"
	}
	return strings.NewReplacer("{items}", items, "{target}", clipboard.Preview(title, 40)).Replace(say)
}
