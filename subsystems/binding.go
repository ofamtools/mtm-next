package subsystems

import (
	"encoding/json"
	"fmt"
	"maps"
	"strings"

	"ofam.dev/mtm-next/subsystems/catalog"
	"ofam.dev/mtm-next/subsystems/values"
)

func (p *Prototype) stepBindingSet(rs values.RunState, args values.Args) values.RunState {
	rule := values.BindingRule{
		Verb: strings.TrimSpace(args.String("verb", "")), NounKind: strings.TrimSpace(args.String("nounKind", "")),
		Mode: args.String("mode", ""), Hint: args.String("hint", ""),
		Keys: strings.Fields(args.String("keys", "")),
	}
	if rule.Verb == "" || rule.NounKind == "" || len(rule.Keys) == 0 {
		return rs.Fail(fmt.Errorf("binding.set requires a verb, nounKind, and keys"))
	}
	switch raw := args["args"].(type) {
	case values.Args:
		rule.Args = raw
	case values.Map:
		rule.Args = values.Args(raw)
	case string:
		if err := json.Unmarshal([]byte(raw), &rule.Args); err != nil {
			return rs.Fail(fmt.Errorf("binding.set arguments: %w", err))
		}
	}
	ref := values.Ref{Kind: "binding", ID: catalog.RuleID(rule)}
	fields := values.Map{
		"id": ref.ID, "nounKind": rule.NounKind, "mode": rule.Mode, "keys": rule.Keys,
		"verb": rule.Verb, "hint": rule.Hint, "args": values.Map(rule.Args), "unbind": false,
	}
	// Config change notifications synchronize the persisted rule through Catalog.Bind.
	record, err := p.config.Load(ref)
	if err != nil {
		record, err = p.config.Create(ref.Kind, fields)
	} else {
		var saved values.SaveResult
		saved, err = record.Patch(fields)
		record = saved.Record()
	}
	if err != nil {
		return rs.Fail(err)
	}
	screen, err := p.refreshCommandPicker(rs.Screen())
	return rs.WithValue("", record).WithScreen(screen).Fail(err)
}

func (p *Prototype) refreshCommandPicker(screen values.Screen) (values.Screen, error) {
	route := screen.Top().Page().Route()
	source, ok := route.Params["commandSource"].(values.Map)
	if !ok {
		return screen, nil
	}
	focus, _ := screen.Top().Page().FocusedRegion()
	selected, _ := focus.Selected()
	id := selected.Field("id").DisplayText()
	params, err := p.commandPickerItems(screen.Pop(), values.Args(source))
	if err != nil {
		return screen, err
	}
	route.Params = maps.Clone(route.Params)
	maps.Copy(route.Params, params)
	screen, err = screen.ReloadTopRoute(route)
	if err != nil || id == "" {
		return screen, err
	}
	return screen.UpdateFocusedRegion(func(region values.Region) values.Region {
		var fallback values.Ref
		for _, row := range region.Nav().VisibleItems().Items() {
			if row.Field("id").DisplayText() != id || row.Field("nounKind").DisplayText() != selected.Field("nounKind").DisplayText() {
				continue
			}
			if row.Ref() == selected.Ref() {
				return region.FocusChoice(row.Ref())
			}
			if fallback.IsZero() {
				fallback = row.Ref()
			}
		}
		if !fallback.IsZero() {
			return region.FocusChoice(fallback)
		}
		return region
	}), nil
}

// rebind copies base with before's binding records replaced by after's.
// Prior identities go together so that exchanging two keys works in either order.
func rebind(base *catalog.Catalog, before, after []values.Record) (*catalog.Catalog, error) {
	fork := base.Fork()
	apply := func(records []values.Record, change func(values.BindingRule) (values.SaveResult, error)) error {
		for _, rec := range records {
			rule, err := as[values.BindingRule](rec)
			if err != nil {
				return err
			}
			if _, err := change(rule); err != nil {
				return err
			}
		}
		return nil
	}
	if err := apply(before, fork.Writer().Unbind); err != nil {
		return nil, err
	}
	return fork, apply(after, fork.Writer().Bind)
}

// KeyProbe is what a sequence of keys resolves to, without running it.
type KeyProbe struct {
	claim   *values.LiveBinding
	command values.Command
}

// Command returns the resolved action with the arguments it would run with,
// a captured character included.
func (k KeyProbe) Command() (values.Command, bool) { return k.command, k.claim != nil }

// Rule returns the binding that claimed the keys.
func (k KeyProbe) Rule() (values.BindingRule, bool) {
	if k.claim == nil {
		return values.BindingRule{}, false
	}
	return k.claim.Rule, true
}

func (k KeyProbe) String() string {
	if k.claim == nil {
		return "unbound"
	}
	if char := k.command.Args.String("char", ""); char != "" {
		return k.command.Verb + " " + char
	}
	return k.command.Verb
}

// probeKeys resolves one chord using the same evaluator as live input.
func (p *Prototype) probeKeys(bindings *catalog.Catalog, screen values.Screen, keys []string) KeyProbe {
	actions := p.actions.WithCatalog(bindings.Reader())
	var probe KeyProbe
	for i, key := range keys {
		eval := actions.Evaluate(values.KeyEvent{Key: key}, screen)
		if !eval.Pending() && (!eval.Ready() || i != len(keys)-1) {
			return KeyProbe{}
		}
		if _, awaiting := screen.Chord().CharacterCommand(); !awaiting {
			probe.claim = eval.Trace().Winner
		}
		if command, ok := eval.Command(); ok {
			probe.command = command
		} else if probe.claim != nil {
			probe.command = values.Command{Verb: probe.claim.Rule.Verb, Args: probe.claim.Rule.Args}
		}
		screen = eval.Screen()
	}
	return probe
}

// PreviewBinding resolves keys on screen with before's binding records
// replaced by after's.
func (p *Prototype) PreviewBinding(screen values.Screen, before, after []values.Record, keys []string) (values.BindingRule, bool) {
	bindings, err := rebind(p.catalog, before, after)
	if err != nil {
		return values.BindingRule{}, false
	}
	return p.probeKeys(bindings, screen, keys).Rule()
}

func (p *Prototype) stepBindingsActive(rs values.RunState, _ values.Args) values.RunState {
	eval := p.Actions().Evaluate(values.KeyEvent{}, rs.Screen())
	path := eval.Chain().Path()
	bindings := eval.Help()
	rows := make([]values.Record, 0, len(bindings))
	catalog := p.Catalog().Open()
	for _, binding := range bindings {
		verb, _ := catalog.Verb(binding.Rule.Verb)
		rows = append(rows, bindingRecord(path[binding.Depth].NounKind(), binding, verb.Params))
	}
	return rs.WithValue("", rows)
}

func bindingRecord(scope string, binding values.LiveBinding, params []values.ParamSpec) values.Record {
	key := binding.Class
	if len(binding.Keys) > 0 {
		key = strings.Join(binding.Keys, " ")
	}
	hint := binding.Rule.Hint
	if hint == "" {
		hint = binding.Capability.Hint
	}
	command := values.Command{Verb: binding.Rule.Verb, Owner: binding.Capability.Owner, Args: maps.Clone(binding.Rule.Args)}
	ref := values.Ref{Kind: "binding", ID: fmt.Sprintf("%d/%s", binding.Depth, key)}
	return values.NewRecord(ref, values.Schema{}, values.Map{
		"scope": scope, "key": key, "verb": command.Verb, "owner": command.Owner, "hint": hint,
		"command": command, "params": params,
	}, nil, nil)
}
