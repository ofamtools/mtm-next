package subsystems

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"ofam.dev/mtm-next/subsystems/catalog"
	"ofam.dev/mtm-next/subsystems/values"
)

// bindingMatrixState is a screen-local projection recipe, retained in route
// params so every refresh derives the same workbench from ordinary data.
type bindingMatrixState struct {
	NounKind     string               `json:"nounKind"`
	Mode         string               `json:"mode"`
	View         string               `json:"view"`
	Prefix       []string             `json:"prefix"`
	Key          string               `json:"key"`
	Alternative  int                  `json:"alternative"`
	Probe        bool                 `json:"probe"`
	Modifiers    []string             `json:"modifiers"`
	Declarations []values.BindingRule `json:"declarations"`
	Rules        []values.BindingRule `json:"rules"`
	Verbs        []values.Map         `json:"verbs"`
}

func (p *Prototype) stepBindingMatrixOpen(rs values.RunState, args values.Args) values.RunState {
	origin := rs.Screen()
	if prior, ok := origin.Top().Page().Route().Params["matrixOrigin"].(values.Screen); ok {
		origin = prior
	}
	context, err := p.bindingMatrixContext(origin, args)
	if err != nil {
		return rs.Fail(err)
	}
	state := bindingMatrixState{NounKind: context.NounKind, Mode: context.Mode, Rules: context.Rules, Declarations: context.Declarations, Verbs: context.Verbs, View: args.String("view", p.settings.String("bindingMatrix.mode", "free-prefix")), Key: "a"}
	route := values.Route{View: args.String("page", "binding_keyboard"), Params: values.Map{"matrix": state, "matrixOrigin": origin, "matrixContext": maps.Clone(values.Map(args))}}
	return p.openBindingMatrix(rs, route, state, true)
}

func matrixState(page values.Page) (bindingMatrixState, error) {
	if state, ok := page.Route().Params["matrix"].(bindingMatrixState); ok {
		return state, nil
	}
	var state bindingMatrixState
	raw, err := json.Marshal(page.Route().Params["matrix"])
	if err == nil {
		err = json.Unmarshal(raw, &state)
	}
	return state, err
}

func (p *Prototype) stepBindingMatrixChange(rs values.RunState, args values.Args) values.RunState {
	route := rs.Screen().Top().Page().Route()
	state, err := matrixState(rs.Screen().Top().Page())
	if err != nil {
		return rs.Fail(err)
	}
	if modifier := args.String("modifier", ""); modifier != "" {
		layout, _, err := p.bindingMatrixLayout()
		if err != nil {
			return rs.Fail(err)
		}
		physical := catalog.StrokeKeys(state.Key, layout)
		base := physical[len(physical)-1]
		state.Modifiers = slices.Clone(state.Modifiers)
		if index := slices.Index(state.Modifiers, modifier); index >= 0 {
			state.Modifiers = slices.Delete(state.Modifiers, index, index+1)
		} else {
			state.Modifiers = append(state.Modifiers, modifier)
		}
		projection := matrixProjection{state: state, layout: layout}
		for _, row := range layout.Rows {
			for _, key := range row.Keys {
				if key.Key == base {
					state.Key = projection.stroke(key)
				}
			}
		}
		state.Probe = false
	}
	if key := args.String("key", ""); key != "" {
		state.Key = key
	}
	if view := args.String("view", ""); view != "" {
		state.View = view
		state.Probe = false
	}
	if args.Bool("flip", false) {
		if state.View == "used" {
			state.View = "free-prefix"
		} else {
			state.View = "used"
		}
		state.Probe = false
	}
	state.Alternative += args.Int("cycle", 0)
	if args.Bool("probe", false) {
		state.Probe = true
	}
	if args.Bool("back", false) && len(state.Prefix) > 0 {
		state.Prefix = slices.Clone(state.Prefix[:len(state.Prefix)-1])
		state.Probe = false
	}
	if args.Bool("prefix", false) {
		state.Prefix = append(slices.Clone(state.Prefix), state.Key)
		state.Probe = false
	}
	if delta := args.Int("move", 0); delta != 0 {
		layout, _, err := p.bindingMatrixLayout()
		if err != nil {
			return rs.Fail(err)
		}
		var keys []string
		for _, row := range layout.Rows {
			for _, key := range row.Keys {
				keys = append(keys, (matrixProjection{state: state, layout: layout}).stroke(key))
			}
		}
		if len(keys) > 0 {
			index := slices.Index(keys, state.Key)
			state.Key = keys[((max(index, 0)+delta)%len(keys)+len(keys))%len(keys)]
		}
	}
	next := p.openBindingMatrix(rs, route, state, false)
	if focus := args.String("focus", ""); focus != "" {
		next = next.WithScreen(next.Screen().FocusRegion(next.Screen().Top().Page().Route().Key() + "/" + focus))
	}
	return next
}

func (p *Prototype) stepBindingMatrixEnter(rs values.RunState, args values.Args) values.RunState {
	state, err := matrixState(rs.Screen().Top().Page())
	if err != nil {
		return rs.Fail(err)
	}
	key := args.String("key", state.Key)
	for _, slot := range catalog.NewKeyMatrix(state.Rules).Layer(state.Prefix) {
		if slot.Key == key && len(slot.Children) > 0 {
			return p.stepBindingMatrixChange(rs, values.Args{"key": key, "prefix": true})
		}
	}
	if matrixKeyOccupied(state, key) {
		return p.stepBindingMatrixChange(rs, values.Args{"key": key, "probe": true})
	}
	return p.stepBindingMatrixCreate(rs, values.Args{"key": key, "page": args.String("page", "binding_create")})
}

func (p *Prototype) stepBindingMatrixCreate(rs values.RunState, args values.Args) values.RunState {
	state, err := matrixState(rs.Screen().Top().Page())
	if err != nil {
		return rs.Fail(err)
	}
	schema, ok := p.reader.Schema("binding")
	if !ok {
		return rs.Fail(fmt.Errorf("binding schema unavailable"))
	}
	keys := append(slices.Clone(state.Prefix), args.String("key", state.Key))
	rule := values.BindingRule{Keys: keys, NounKind: state.NounKind, Mode: state.Mode}
	ref := values.Ref{Kind: "binding", ID: catalog.RuleID(rule)}
	fields := values.Map{"id": ref.ID, "keys": keys, "nounKind": state.NounKind, "mode": state.Mode}
	draft := values.NewDraftRecord(ref, schema, fields, p.reader)
	page, err := p.ui.Open(values.Route{View: args.String("page", "binding_create"), Params: values.Map{"items": draft.AsSet()}})
	if err != nil {
		return rs.Fail(err)
	}
	page = page.UpdateRegion(page.FocusID(), func(region values.Region) values.Region {
		return region.WithSelection(func(next values.RunState, updated values.Record) values.RunState {
			rec, err := p.config.Create("binding", updated.Raw())
			if err != nil {
				return next.Fail(err)
			}
			next = next.WithValue("", rec).WithScreen(next.Screen().Pop())
			return p.stepBindingMatrixChange(next, values.Args{})
		})
	})
	return rs.WithScreen(rs.Screen().Push(page))
}

func (p *Prototype) bindingMatrixLayout() (values.KeyboardSpec, values.Map, error) {
	name := p.settings.String("bindingMatrix.layout", "qwerty")
	rec, err := p.config.Load(values.Ref{Kind: "template", ID: "keyboard." + name})
	if err != nil {
		return values.KeyboardSpec{}, nil, err
	}
	root, _ := rec.Raw()["root"].(values.Map)
	leaf, _ := root["leaf"].(values.Map)
	params, _ := leaf["viewParams"].(values.Map)
	layout, err := values.DecodeKeyboard(params["keyboard"])
	return layout, params, err
}

func (p *Prototype) openBindingMatrix(rs values.RunState, route values.Route, state bindingMatrixState, open bool) values.RunState {
	if origin, ok := route.Params["matrixOrigin"].(values.Screen); ok {
		contextArgs, _ := route.Params["matrixContext"].(values.Map)
		context, err := p.bindingMatrixContext(origin, values.Args(contextArgs))
		if err != nil {
			return rs.Fail(err)
		}
		state.Rules, state.Declarations, state.Verbs = context.Rules, context.Declarations, context.Verbs
	}
	layout, params, err := p.bindingMatrixLayout()
	if err != nil {
		return rs.Fail(err)
	}
	records := p.bindingMatrixRows(state, layout, params)
	route.Params = maps.Clone(route.Params)
	if route.Params == nil {
		route.Params = values.Map{}
	}
	route.Params["matrix"], route.Params["items"] = state, records
	route.Params["keyboardMode"], route.Params["actionsMode"] = "binding-matrix", "binding-matrix-actions"
	if state.Probe {
		route.Params["keyboardMode"], route.Params["actionsMode"] = "binding-matrix-probe", "binding-matrix-probe"
	}
	route.Params["title"] = fmt.Sprintf("Keyboard · %s / %s · %s · Chord: %s …", state.NounKind, state.Mode, state.View, strings.Join(state.Prefix, " "))
	if open {
		page, err := p.ui.Open(route)
		return rs.WithScreen(p.bindMatrixSelection(rs.Screen().Push(page), route)).Fail(err)
	}
	prior := rs.Screen().Top().Page()
	selected := values.Ref{}
	if region, ok := prior.RegionByID(prior.Route().Key() + "/actions"); ok {
		if rec, ok := region.Selected(); ok {
			selected = rec.Ref()
		}
	}
	focus := strings.TrimPrefix(prior.FocusID(), prior.Route().Key()+"/")
	screen, err := rs.Screen().ReloadTopRoute(route)
	screen = screen.FocusRegion(route.Key() + "/" + focus)
	if !selected.IsZero() {
		screen = screen.UpdateRegion(route.Key()+"/actions", func(r values.Region) values.Region { return r.FocusChoice(selected) })
	}
	return rs.WithScreen(p.bindMatrixSelection(screen, route)).Fail(err)
}

func (p *Prototype) bindingMatrixRows(state bindingMatrixState, layout values.KeyboardSpec, params values.Map) []values.Record {
	matrix := catalog.NewKeyMatrix(state.Declarations)
	entries := slices.Clone(state.Verbs)
	if state.Probe {
		entries = nil
		for i, rule := range matrixCombos(matrix, state.Key, layout) {
			entries = append(entries, matrixRuleFields(rule, strconv.Itoa(i)))
		}
	}
	seen := map[string]bool{}
	if !state.Probe {
		for _, entry := range entries {
			seen[values.Args(entry).String("verb", "")] = true
		}
		for _, rule := range state.Declarations {
			if !seen[rule.Verb] {
				entries = append(entries, matrixRuleFields(rule, rule.Verb))
				seen[rule.Verb] = true
			}
		}
	}
	if len(entries) == 0 {
		entries = []values.Map{{"id": "empty", "description": "No matching declarations; every key remains inspectable"}}
	}
	var rows []values.Record
	for index, entry := range entries {
		fields := maps.Clone(entry)
		verb := values.Args(fields).String("verb", "")
		alternatives := matrix.Alternatives(verb)
		var chosen values.BindingRule
		if len(alternatives) > 0 {
			i := (state.Alternative%len(alternatives) + len(alternatives)) % len(alternatives)
			chosen = alternatives[i]
			if !state.Probe {
				maps.Copy(fields, matrixRuleFields(chosen, verb))
				fields["alternative"] = fmt.Sprintf("%d/%d", i+1, len(alternatives))
			}
		}
		fields["keyboard"] = p.projectBindingKeyboard(state, catalog.NewKeyMatrix(state.Rules), layout, params, chosen)
		fields["chord"] = slices.Clone(state.Prefix)
		fields["selectedKey"] = state.Key
		fields["contextNoun"], fields["contextMode"] = state.NounKind, state.Mode
		ref := values.Ref{Kind: "keyboard.entry", ID: fmt.Sprintf("matrix/%d/%s", index, verb)}
		schema, _ := p.reader.Schema("keyboard.entry")
		rows = append(rows, values.NewDraftRecord(ref, schema, fields, p.reader))
	}
	return rows
}

func matrixRuleFields(rule values.BindingRule, id string) values.Map {
	raw, _ := json.Marshal(rule)
	fields := values.Map{}
	_ = json.Unmarshal(raw, &fields)
	fields["id"] = id
	return fields
}

func (p *Prototype) stepBindingMatrixContext(rs values.RunState, args values.Args) values.RunState {
	verb := args.String("verb", "bindingMatrix.open")
	spec, ok := p.catalog.Open().Verb(verb)
	if !ok {
		return rs.Fail(fmt.Errorf("unknown action %s", verb))
	}
	state, err := matrixState(rs.Screen().Top().Page())
	if err != nil {
		return rs.Fail(err)
	}
	command := values.Command{Verb: verb, Args: values.Args{"nounKind": state.NounKind, "mode": state.Mode}}
	page, err := p.commandArguments(command, spec.Params, "", true)
	return rs.WithScreen(rs.Screen().Push(page)).Fail(err)
}

func (p *Prototype) bindMatrixSelection(screen values.Screen, route values.Route) values.Screen {
	return screen.UpdateRegion(route.Key()+"/actions", func(region values.Region) values.Region {
		return region.WithSelection(func(rs values.RunState, _ values.Record) values.RunState {
			return p.stepBindingMatrixChange(rs, values.Args{"view": "actions", "focus": "actions"})
		})
	})
}
