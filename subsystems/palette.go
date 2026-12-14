package subsystems

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
)

func (p *Prototype) stepCommandsOpen(rs values.RunState, args values.Args) values.RunState {
	return p.openCommandPicker(rs, args.String("page", "palette"), args, false)
}

func (p *Prototype) openCommandPicker(rs values.RunState, view string, args values.Args, byContext bool) values.RunState {
	source := maps.Clone(values.Map(args))
	if source == nil {
		source = values.Map{}
	}
	source["byContext"] = byContext
	params, err := p.commandPickerItems(rs.Screen(), values.Args(source))
	if err != nil {
		return rs.Fail(err)
	}
	params["commandSource"] = source
	page, err := p.ui.Open(values.Route{View: view, Params: params})
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithScreen(rs.Screen().Push(page))
}

func (p *Prototype) commandPickerItems(screen values.Screen, args values.Args) (values.Map, error) {
	if args.Bool("byContext", false) {
		return p.contextCommandItems(screen, args)
	}
	chain := p.actions.Evaluate(values.KeyEvent{}, screen).Chain()
	return values.Map{"items": p.commandChoices(chain, args.Bool("liveOnly", false))}, nil
}

func (p *Prototype) commandChoices(chain values.ResponderChain, liveOnly bool) []values.Record {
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
			id := fmt.Sprintf("%d/%s", depth, values.Args(fields).String("id", verb))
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
	if (args.Bool("editArgs", false) && len(params) > 0) || len(missingArguments(cmd.Args, params)) > 0 {
		closePicker := args.Bool("closeForArgs", false)
		page, err := p.commandArguments(cmd, params, args.String("argumentsPage", "arguments"), !closePicker)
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

// commandArguments opens the arguments page (a JSON page config) with the
// verb's parameters as its Markdown and a regular text input in its focused
// region, so it uses the same overlay and text editing actions as the
// chooser. JSON preserves typed verb arguments.
func (p *Prototype) commandArguments(cmd values.Command, params []values.ParamSpec, view string, popPicker bool) (values.Page, error) {
	lines := []string{"## " + cmd.Verb, ""}
	for _, param := range params {
		lines = append(lines, fmt.Sprintf("- **%s** (%s): %s", param.Name, param.Type, param.Description))
	}
	lines = append(lines, "", "Enter arguments as a JSON object.")
	page, err := p.ui.Open(values.Route{View: view, Params: values.Map{"markdown": strings.Join(lines, "\n")}})
	if err != nil {
		return values.Page{}, err
	}
	editor := values.NewTextInput(page.FocusID()+"/input", "Arguments", "", "insert",
		p.submitCommandArguments(cmd, params, popPicker),
		func(rs values.RunState) values.RunState { return rs.WithScreen(rs.Screen().Pop()) },
	)
	return page.UpdateRegion(page.FocusID(), func(r values.Region) values.Region { return r.WithInput(editor) }), nil
}

func (p *Prototype) submitCommandArguments(cmd values.Command, params []values.ParamSpec, popPicker bool) func(values.RunState, string) values.RunState {
	return func(rs values.RunState, text string) values.RunState {
		args := make(values.Args)
		maps.Copy(args, cmd.Args)
		if err := json.Unmarshal([]byte(text), &args); err != nil || args == nil {
			return rs.Fail(fmt.Errorf("enter command arguments as a JSON object"))
		}
		if missing := missingArguments(args, params); len(missing) > 0 {
			return rs.Fail(fmt.Errorf("missing arguments: %s", strings.Join(missing, ", ")))
		}
		next := cmd
		next.Args = args
		screen := rs.Screen().Pop()
		if popPicker {
			screen = screen.Pop()
		}
		return rs.WithScreen(screen).Invoke(next)
	}
}
