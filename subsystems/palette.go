package subsystems

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
)

func (p *Prototype) stepCommandsOpen(rs values.RunState, args values.Args) values.RunState {
	return p.openCommandPicker(rs, args.String("page", "palette"), args, false)
}

func (p *Prototype) openCommandPicker(rs values.RunState, view string, args values.Args, byContext bool) values.RunState {
	screen := rs.Screen()
	if args.Bool("toggle", false) && screen.Top().Z() > 0 && screen.ActiveRoute().View == view {
		return rs.WithScreen(screen.Pop())
	}
	source := maps.Clone(values.Map(args))
	if source == nil {
		source = values.Map{}
	}
	source["byContext"] = byContext
	params, err := p.commandPickerItems(screen, values.Args(source))
	if err != nil {
		return rs.Fail(err)
	}
	params["commandSource"] = source
	page, err := p.ui.Open(values.Route{View: view, Params: params})
	if err != nil {
		return rs.Fail(err)
	}
	if args.Bool("natural", false) {
		page = page.UpdateRegion(page.FocusID(), func(region values.Region) values.Region {
			return region.WithFilterChoiceResolver(func(query string) (values.Record, bool) {
				return p.naturalCommandChoice(query, region)
			})
		})
	}
	return rs.WithScreen(screen.Push(page))
}

func (p *Prototype) commandPickerItems(screen values.Screen, args values.Args) (values.Map, error) {
	prefix := values.LayerNodePrefix(screen.Top().Z() + 1)
	if args.Bool("byContext", false) {
		return p.contextCommandItems(screen, args, prefix)
	}
	chain := p.actions.Evaluate(values.KeyEvent{}, screen).Chain()
	return values.Map{"items": p.commandChoices(chain, args.Bool("liveOnly", false), prefix)}, nil
}

func (p *Prototype) commandChoices(chain values.ResponderChain, liveOnly bool, prefix string) []values.Record {
	catalog := p.catalog.Open()
	var rows []values.Record
	seen := map[string]bool{}
	bindings := chain.Help()
	path := chain.Path()
	for depth, responder := range path {
		end := 0
		for end < len(bindings) && bindings[end].Depth == depth {
			end++
		}
		for _, fields := range scopedCommandChoices(responder, p.actions.SubjectVerbs(chain, depth), bindings[:end], bindings[:end], catalog, false) {
			verb := values.Args(fields).String("verb", "")
			id := fmt.Sprintf("%s%d/%s", prefix, depth, values.Args(fields).String("id", verb))
			fields["title"] = verb
			fields["description"] = responder.Ref().String() + " · " + values.Args(fields).String("description", "")
			rows = append(rows, values.NewRecord(values.Ref{Kind: "verb", ID: id}, values.Schema{Kind: "verb"}, fields, nil, nil))
			seen[verb] = true
		}
		bindings = bindings[end:]
	}
	if liveOnly || len(path) == 0 {
		return rows
	}
	verbs := catalog.AllVerbs()
	slices.SortFunc(verbs, func(a, b values.VerbSpec) int { return cmp.Compare(a.ID, b.ID) })
	for _, verb := range verbs {
		if !seen[verb.ID] {
			fields := commandProperties(verb.ID, values.Command{Verb: verb.ID}, verb, "", path[0], nil)
			rows = append(rows, values.NewRecord(values.Ref{Kind: "verb", ID: verb.ID}, values.Schema{Kind: "verb"}, fields, nil, nil))
		}
	}
	return rows
}

func commandProperties(id string, cmd values.Command, spec values.VerbSpec, label string, scope values.Capable, bindingArgs values.Args) values.Map {
	if label == "" {
		method := cmd.Verb
		if _, name, ok := strings.Cut(method, "."); ok {
			method = name
		}
		label = values.HumanizeLabel(method)
	}
	description := spec.Description
	if description == "" {
		description = label
	}
	// Store the rule template before an inline command resolves references
	// against its own subject instead of the future key's subject.
	encodedArgs, _ := json.Marshal(bindingArgs)
	return values.Map{
		"id": id, "title": cmd.Verb, "keys": "", "verb": cmd.Verb, "label": label, "description": description,
		"group": verbPrefix(cmd.Verb), "command": cmd, "params": spec.Params,
		"nounKind": scope.NounKind(), "mode": scope.LocalMode(), "bindingArgs": string(encodedArgs),
	}
}

func (p *Prototype) stepCommandsChoose(rs values.RunState, args values.Args) values.RunState {
	region, _ := rs.Screen().Top().Page().FocusedRegion()
	choice, ok := region.Selected()
	if ref, explicit := args.Ref("choice"); explicit {
		rows := region.Nav().VisibleItems().Items()
		index := slices.IndexFunc(rows, func(row values.Record) bool { return row.Ref() == ref })
		ok = index >= 0
		if ok {
			choice = rows[index]
		}
	}
	if !ok {
		return rs
	}
	raw := choice.Raw()
	cmd, ok := raw["command"].(values.Command)
	if !ok {
		cmd.Verb, _ = raw["command"].(string)
	}
	if cmd.Verb == "" {
		return rs.Fail(fmt.Errorf("%s does not contain a command", choice.Ref()))
	}
	params, _ := raw["params"].([]values.ParamSpec)
	cmd.Args = commandArgumentDefaults(cmd.Args, params)
	if (args.Bool("editArgs", false) && len(params) > 0) || len(missingArguments(cmd.Args, params)) > 0 {
		closePicker := args.Bool("closeForArgs", false)
		page, err := p.commandArguments(cmd, params, args.String("argumentsPage", ""), !closePicker)
		if err != nil {
			return rs.Fail(err)
		}
		screen := rs.Screen()
		if closePicker {
			screen = screen.Pop()
		}
		return rs.WithScreen(screen.Push(page))
	}
	if !args.Bool("keepOpen", false) {
		rs = rs.WithScreen(rs.Screen().Pop())
	}
	return rs.Invoke(cmd)
}

func missingArguments(args values.Args, params []values.ParamSpec) []string {
	var missing []string
	for _, param := range params {
		if _, present := args[param.Name]; param.Required && !present {
			missing = append(missing, param.Name)
		}
	}
	return missing
}

func (p *Prototype) commandArguments(cmd values.Command, params []values.ParamSpec, view string, popPicker bool) (values.Page, error) {
	if !p.settings.Bool("palette.typedArgForms", true) {
		page, err := p.ui.Open(values.Route{View: cmp.Or(view, "arguments"), Params: values.Map{"markdown": argumentHelp(cmd, params)}})
		if err != nil {
			return values.Page{}, err
		}
		return jsonCommandArguments(page, cmd, params, popPicker), nil
	}
	fields := make([]values.Field, 0, len(params))
	for _, param := range params {
		fields = append(fields, param.Field())
	}
	ref := values.Ref{Kind: "arguments", ID: cmd.Verb}
	schema := values.Schema{Kind: ref.Kind, Title: cmd.Verb, Fields: fields}
	draft := values.NewDraftRecord(ref, schema, values.Map(cmd.Args), p.reader)
	payload := values.Map{"title": cmd.Verb, "items": draft.AsSet()}
	if view != "" {
		payload["markdown"] = argumentHelp(cmd, params)
	}
	page, err := p.ui.Open(values.Route{View: cmp.Or(view, "typed_arguments"), Params: payload})
	if err != nil {
		return values.Page{}, err
	}
	if region, ok := page.FocusedRegion(); ok && region.Kind() == values.RegionMarkdown {
		return jsonCommandArguments(page, cmd, params, popPicker), nil
	}
	return page.UpdateRegion(page.FocusID(), func(region values.Region) values.Region {
		return region.WithSelection(func(rs values.RunState, updated values.Record) values.RunState {
			args := values.Args(updated.Raw())
			for _, spec := range params {
				f := updated.Field(spec.Name)
				if f.Kind == values.FieldRef && f.Value == nil {
					delete(args, spec.Name)
				}
			}
			return invokeWithCommandArguments(rs, cmd, params, args, popPicker)
		})
	}), nil
}

// commandArgumentDefaults preserves binding values over catalog defaults.
func commandArgumentDefaults(bound values.Args, params []values.ParamSpec) values.Args {
	args := make(values.Args, len(bound))
	maps.Copy(args, bound)
	for _, param := range params {
		value, exists := args[param.Name]
		if !exists && param.Default != nil {
			value = param.Default
			exists = true
		}
		if !exists {
			continue
		}
		f := param.Field()
		f.Value = value
		switch f.Kind {
		case values.FieldInt:
			if n, ok := value.(float64); ok {
				if integer, err := f.ParseText(strconv.FormatFloat(n, 'f', -1, 64)); err == nil {
					value = integer
				}
			}
		case values.FieldRef:
			if ref, ok := f.AsRef(); ok {
				value = ref
			}
		}
		args[param.Name] = value
	}
	return args
}

func argumentHelp(cmd values.Command, params []values.ParamSpec) string {
	lines := []string{"## " + cmd.Verb, ""}
	for _, param := range params {
		lines = append(lines, fmt.Sprintf("- **%s** (%s) — %s", param.Name, param.Type, param.Description))
	}
	lines = append(lines, "", "Enter arguments as a JSON object.")
	return strings.Join(lines, "\n")
}

func jsonCommandArguments(page values.Page, cmd values.Command, params []values.ParamSpec, popPicker bool) values.Page {
	var initial []byte
	if len(cmd.Args) > 0 {
		initial, _ = json.Marshal(cmd.Args)
	}
	editor := values.NewTextInput(page.FocusID()+"/input", "Arguments", string(initial), "insert",
		func(rs values.RunState, text string) values.RunState {
			args := make(values.Args)
			maps.Copy(args, cmd.Args)
			if err := json.Unmarshal([]byte(text), &args); err != nil || args == nil {
				return rs.Fail(fmt.Errorf("enter command arguments as a JSON object"))
			}
			return invokeWithCommandArguments(rs, cmd, params, args, popPicker)
		},
		func(rs values.RunState) values.RunState { return rs.WithScreen(rs.Screen().Pop()) },
	)
	return page.UpdateRegion(page.FocusID(), func(r values.Region) values.Region { return r.WithInput(editor) })
}

func invokeWithCommandArguments(rs values.RunState, cmd values.Command, params []values.ParamSpec, args values.Args, popPicker bool) values.RunState {
	if missing := missingArguments(args, params); len(missing) > 0 {
		return rs.Fail(fmt.Errorf("missing arguments: %s", strings.Join(missing, ", ")))
	}
	cmd.Args = args
	screen := rs.Screen().Pop()
	if popPicker {
		screen = screen.Pop()
	}
	return rs.WithScreen(screen).Invoke(cmd)
}
