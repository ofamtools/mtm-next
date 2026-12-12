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
	rows, err := p.commandPickerItems(screen.Pop(), values.Args(source))
	if err != nil {
		return screen, err
	}
	route.Params = maps.Clone(route.Params)
	route.Params["items"] = rows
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

// PreviewBinding resolves a single chord using the same evaluator as live input.
// Remove prior identities together so that exchanging two keys works in either order.
func (p *Prototype) PreviewBinding(screen values.Screen, before, after []values.Record, keys []string) (values.BindingRule, bool) {
	fork := p.catalog.Fork()
	apply := func(records []values.Record, change func(values.BindingRule) (values.SaveResult, error)) bool {
		for _, rec := range records {
			rule, err := as[values.BindingRule](rec)
			if err != nil {
				return false
			}
			if _, err := change(rule); err != nil {
				return false
			}
		}
		return true
	}
	if !apply(before, fork.Writer().Unbind) || !apply(after, fork.Writer().Bind) {
		return values.BindingRule{}, false
	}
	actions := p.actions.WithCatalog(fork.Reader())
	var claim *values.LiveBinding
	for i, key := range keys {
		eval := actions.Evaluate(values.KeyEvent{Key: key}, screen)
		if !eval.Pending() && (!eval.Ready() || i != len(keys)-1) {
			return values.BindingRule{}, false
		}
		if _, awaiting := screen.Chord().CharacterCommand(); !awaiting {
			claim = eval.Trace().Winner
		}
		screen = eval.Screen()
	}
	if claim == nil {
		return values.BindingRule{}, false
	}
	return claim.Rule, true
}
