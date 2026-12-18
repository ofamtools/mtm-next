package ui

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

// TextCompletionSource returns choices from an application data source.
type TextCompletionSource func(query string) []values.CompletionChoice

type textEditorFactory func(values.ViewInput, textEditorContext) values.TextInput

type textEditorContext struct {
	id, placement string
	reader        values.GraphReader
	settings      values.SettingsReader
	sources       map[string]TextCompletionSource
}

func (r *ViewRegistry) registerTextPrimitives() {
	r.Register(AdapterFunc{Name: "primitive.input", Fn: buildTextPrimitive, textEditor: newPrimitiveEditor})
	r.Register(AdapterFunc{Name: "selector.autocomplete", Fn: buildSelectorPrimitive, textEditor: newSelectorEditor})
}

type textEditorVisitor interface {
	visitTextEditors(values.ViewInput, string, func(string, values.ViewInput, string))
}

func (a *PageAssembler) mountTextEditor(rc values.RegionConfig, spec *values.RegionSpec) {
	views := a.loader.views
	if views == nil {
		return
	}
	in := values.ViewInput{Params: spec.ViewParams, Nav: &spec.Nav}
	if rec, ok := spec.Nav.Selected(); ok {
		in.Record = &rec
	}
	ctx := textEditorContext{id: spec.ID, placement: "/view", reader: a.reader, settings: a.settings, sources: a.loader.textSources}
	target := values.Args(in.Params).String("inputFocus", "")
	var gather func(string, values.ViewInput, string)
	gather = func(key string, leafIn values.ViewInput, placement string) {
		if spec.Input != nil {
			return
		}
		adapter, _ := views.Lookup(key)
		if editor, ok := adapter.(AdapterFunc); ok && editor.textEditor != nil {
			if target == "" || target == placement {
				ctx.placement = placement
				input := editor.textEditor(leafIn, ctx)
				spec.Input = &input
			}
			return
		}
		if provider, ok := adapter.(textEditorVisitor); ok {
			provider.visitTextEditors(leafIn, placement, gather)
		}
	}
	if comp := a.compositions[rc.ID]; comp != nil {
		comp.visitTextEditors(in, ctx.placement, gather)
		return
	}
	gather(spec.ViewKey, in, ctx.placement)
}

func (c *composition) visitTextEditors(in values.ViewInput, placement string, visit func(string, values.ViewInput, string)) {
	root := c.root
	if rec, err := inputRecord(in); err == nil {
		if ref := c.activeTemplate(rec); ref != c.templateRef {
			root = c.templates[ref]
		}
	}
	if !c.hasTextEditor(root) {
		return
	}
	_, _ = c.render(root, placement, in, func(key string, leaf values.ViewInput, _ bool) (ochazukeui.ViewNode, error) {
		visit(key, leaf, values.Args(leaf.Params).String("id", placement))
		return ochazukeui.ViewNode{}, nil
	}, false)
}

func (c *composition) hasTextEditor(p *part) bool {
	if p == nil {
		return false
	}
	if p.TemplateRef != "" {
		return c.hasTextEditor(c.templates[p.TemplateRef])
	}
	if leaf, ok := p.Leaf.(values.Map); ok {
		adapter, _ := c.views.Lookup(values.Args(leaf).String("viewKey", ""))
		if editor, ok := adapter.(AdapterFunc); ok {
			return editor.textEditor != nil
		}
		_, ok := adapter.(textEditorVisitor)
		return ok
	}
	return c.hasTextEditor(p.Body) || c.hasTextEditor(p.Else) ||
		slices.ContainsFunc(p.Stack, c.hasTextEditor) || slices.ContainsFunc(p.Split, c.hasTextEditor)
}

type completionRows struct {
	Query   values.QuerySpec `json:"query"`
	Display string           `json:"display_format"`
	Value   string           `json:"value"`
	Detail  string           `json:"detail_format"`
	Source  string           `json:"source"`
}

func decodeTextConfig[T any](raw any) T {
	var cfg T
	if raw != nil {
		if b, err := json.Marshal(raw); err == nil {
			_ = json.Unmarshal(b, &cfg)
		}
	}
	return cfg
}

func newPrimitiveEditor(in values.ViewInput, ctx textEditorContext) values.TextInput {
	args := values.Args(in.Params)
	label := args.String("label", "")
	submit := editorSubmit(args)
	editor := values.NewTextInput(ctx.id+ctx.placement+"/input", label, args.String("value", ""), "insert", submit, nil).
		WithPlacement(ctx.placement).WithMultiline(args.Bool("allowMultiline", true))
	editor = editor.WithCursor(args.Int("cursor", editor.Cursor()))
	sources := decodeTextConfig[map[string]completionRows](args["prefixSources"])
	if settings, ok := ctx.settings.(interface{ Map(string) values.Map }); sources == nil && ok {
		sources = decodeTextConfig[map[string]completionRows](settings.Map("input.prefixSources"))
	}
	if args.Bool("prefixAutocomplete", true) {
		prefixes := ""
		for prefix := range sources {
			if len([]rune(prefix)) == 1 {
				prefixes += prefix
			}
		}
		editor = editor.WithCompletion(false, prefixes, func(q values.CompletionQuery) []values.CompletionChoice {
			if ctx.settings != nil && !ctx.settings.Bool("input.prefixAutocomplete", true) {
				return nil
			}
			source := sources[q.Prefix]
			return matchingCompletions(source.options(ctx, q.Text), q.Text)
		}).WithAcceptSubmits(args.Bool("submitOnAccept", false))
	}
	editor = editor.Addressable(values.Map(args))
	if in.Record != nil {
		editor = editor.AddressedTo(*in.Record, ctx.reader)
	}
	return applyInputActivation(editor, args, ctx.settings)
}

func applyInputActivation(input values.TextInput, args values.Args, settings values.SettingsReader) values.TextInput {
	input = configureInputActivation(input, args, settings)
	if _, override := args["activationExplicit"]; override {
		mode := args.String("inactiveMode", "")
		if args.Bool("activationExplicit", false) {
			if mode == "" {
				mode = "normal"
			}
			return input.WithActivation(mode, true)
		}
		return input.EnterInsert().WithActivation(mode, false)
	}
	return input
}

// editorSubmit runs the configured verb with $step.input, the text, and
// $step.recipient, the record the draft was mounted for.
func editorSubmit(args values.Args) func(values.RunState, string) values.RunState {
	command := textSubmitCommand(args)
	return func(rs values.RunState, text string) values.RunState {
		recipient, _ := rs.Screen().FocusedRecipient()
		var addressed any
		if !recipient.IsZero() {
			addressed = recipient
		}
		rs = rs.WithValue("recipient", addressed).WithValue("input", text)
		if command.Verb != "" {
			return rs.Invoke(command)
		}
		return rs
	}
}

func textSubmitCommand(args values.Args) values.Command {
	return values.Command{Verb: args.String("submitVerb", ""), Args: decodeTextConfig[values.Args](args["submitArgs"])}
}

func newSelectorEditor(in values.ViewInput, ctx textEditorContext) values.TextInput {
	args := values.Args(in.Params)
	source := completionRows{
		Query:   decodeTextConfig[values.QuerySpec](args["query"]),
		Display: args.String("display_format", ""),
		Value:   args.String("value", "id"),
	}
	initial := selectorItems(in, source)
	editor := values.NewTextInput(ctx.id+ctx.placement+"/input", args.String("label", ""), args.String("filter", ""), "insert", nil, nil).
		WithPlacement(ctx.placement).WithMultiline(args.Bool("allowMultiline", true)).
		WithCompletion(true, "", func(q values.CompletionQuery) []values.CompletionChoice {
			items := initial
			if source.Query.Kind != "" || source.Query.Query != "" {
				items = source.options(ctx, q.Text)
			}
			return matchingCompletions(items, q.Text)
		})
	if command := textSubmitCommand(args); command.Verb != "" {
		editor = editor.WithSelectionAction(command)
	}
	return applyInputActivation(editor, args, ctx.settings)
}

func selectorItems(in values.ViewInput, source completionRows) []values.CompletionChoice {
	if raw, configured := in.Params["values"]; configured {
		var out []values.CompletionChoice
		for _, v := range decodeTextConfig[[]any](raw) {
			if row, ok := v.(map[string]any); ok {
				out = append(out, source.choice(row))
			} else {
				out = append(out, values.CompletionChoice{Value: v, Label: fmt.Sprint(v)})
			}
		}
		return out
	}
	return source.fromRecords(inputSet(in))
}

func (s completionRows) options(ctx textEditorContext, query string) []values.CompletionChoice {
	if s.Source != "" {
		if source := ctx.sources[s.Source]; source != nil {
			return source(query)
		}
		return nil
	}
	if ctx.reader == nil || (s.Query.Kind == "" && s.Query.Query == "") {
		return nil
	}
	rows, err := ctx.reader.Query(s.Query)
	if err != nil {
		return nil
	}
	return s.fromRecords(rows)
}

func (s completionRows) fromRecords(set values.RecordSet) []values.CompletionChoice {
	choices := make([]values.CompletionChoice, 0, set.Len())
	for _, rec := range set.Items() {
		raw := rec.Raw()
		raw["id"] = rec.Ref().ID
		raw["title"] = rec.Title()
		choices = append(choices, s.choice(raw))
	}
	return choices
}

func (s completionRows) choice(raw values.Map) values.CompletionChoice {
	field := s.Value
	if field == "" {
		field = "id"
	}
	value := raw[field]
	label := templateProperties(s.Display, raw)
	if label == "" {
		label = values.Args(raw).String("title", "")
	}
	if label == "" && value != nil {
		label = fmt.Sprint(value)
	}
	return values.CompletionChoice{Value: value, Label: label, Detail: templateProperties(s.Detail, raw)}
}

func templateProperties(format string, raw values.Map) string {
	return tokens.ReplaceAllStringFunc(format, func(token string) string {
		name := strings.TrimSpace(token[2 : len(token)-2])
		if v := raw[name]; v != nil {
			return fmt.Sprint(v)
		}
		return ""
	})
}

func matchingCompletions(items []values.CompletionChoice, query string) []values.CompletionChoice {
	var out []values.CompletionChoice
	query = strings.ToLower(query)
	for _, item := range items {
		if item.Value == nil {
			continue
		}
		match := strings.Contains(strings.ToLower(item.Label), query) ||
			strings.Contains(strings.ToLower(fmt.Sprint(item.Value)), query) ||
			strings.Contains(strings.ToLower(item.Detail), query)
		if match {
			out = append(out, item)
			if len(out) == 12 {
				break
			}
		}
	}
	return out
}

func buildTextPrimitive(in values.ViewInput) (ochazukeui.ViewNode, error) {
	return composeTextPrimitive(in, "primitive.input", "", 3, nil), nil
}

func buildSelectorPrimitive(in values.ViewInput) (ochazukeui.ViewNode, error) {
	args := values.Args(in.Params)
	source := completionRows{Display: args.String("display_format", ""), Value: args.String("value", "id")}
	editor := values.NewTextInput("", "", args.String("filter", ""), "insert", nil, nil)
	choices := matchingCompletions(selectorItems(in, source), editor.Value())
	preview := &completionPreview{editor: editor, choices: choices}
	return composeTextPrimitive(in, "selector.autocomplete", "", 1, preview), nil
}

type completionPreview struct {
	editor  values.TextInput
	choices []values.CompletionChoice
}

func composeTextPrimitive(in values.ViewInput, key, hint string, defaultHeight int, preview *completionPreview) ochazukeui.ViewNode {
	id := nodeID(in, key)
	args := values.Args(in.Params)
	editor := values.NewTextInput(id+"/input", args.String("label", ""), args.String("value", ""), "insert", nil, nil)
	var choices []values.CompletionChoice
	var active int
	if in.Input != nil && in.Input.Placement() != "" && strings.HasSuffix(id, in.Input.Placement()) {
		editor = *in.Input
		choices, active = editor.Completions()
	} else if preview != nil {
		editor, choices = preview.editor, preview.choices
	} else {
		editor = editor.WithCursor(args.Int("cursor", editor.Cursor()))
		if args.Bool("activationExplicit", false) {
			mode := args.String("inactiveMode", "")
			if mode == "" {
				mode = "normal"
			}
			editor = editor.WithActivation(mode, true)
		}
	}
	editor = editor.WithMultiline(args.Bool("allowMultiline", editor.AllowsMultiline()))
	defaultMin := defaultHeight
	if initial := args.Int("initialHeight", 0); initial > 0 {
		defaultMin = min(defaultMin, initial)
	}
	minHeight := max(1, args.Int("minHeight", defaultMin))
	height := max(minHeight, args.Int("initialHeight", minHeight))
	input := textInputNode(id+"/input", editor, args.String("placeholder", ""), height, minHeight)
	showModeBadge := args.Bool("showModeBadge", false)
	input.Border = args.Bool("border", showModeBadge)
	inInsert := editor.Mode() == "insert"
	if showModeBadge && inInsert {
		input.Tone = "focus"
	}
	if limit := args.Int("maxHeight", 0); limit > 0 {
		input.Box.MaxH = limit
		input.Box.MinH = min(input.Box.MinH, limit)
		input.Box.FixedH = min(input.Box.FixedH, limit)
	}
	if editor.Placement() != "" {
		input.Facts["inlineInput"] = true
		input.Facts["selectedValue"] = editor.SelectedValue()
	}
	title := args.String("title", "")
	if title == "" {
		title = editor.Label()
	}
	kids := []ochazukeui.ViewNode{input}
	if label := editor.RecipientLabel(); label != "" && args.Bool("showRecipient", false) {
		kids = append([]ochazukeui.ViewNode{textNode(id+"/recipient", label, args.String("recipientTone", "muted"))}, kids...)
	}
	if showModeBadge {
		headerTitle := title
		if headerTitle == "" {
			headerTitle = "✦ Prompt"
		}
		regionFocused := args.Bool("regionFocused", false) || args.Bool("focused", false) || inInsert
		pageLoading := args.Bool("pageLoading", false)
		kids = append([]ochazukeui.ViewNode{composerModeHeader(id+"/header", headerTitle, inInsert, regionFocused, pageLoading)}, kids...)
	}
	if len(choices) > 0 {
		kids = append(kids, completionList(id, choices, active, args))
	}
	if hint != "" {
		kids = append(kids, textNode(id+"/hint", hint, "muted"))
	}
	return ochazukeui.ViewNode{ID: id, Kind: ochazukeui.KindVStack, Title: title, Children: kids,
		Props: values.Map{"focusTarget": input.ID}}
}

func composerModeHeader(id, title string, inInsert, focused, pageLoading bool) ochazukeui.ViewNode {
	badge := ochazukeui.InlineRun{Kind: "badge", Label: " NORMAL · i/a to type ", Tone: "accent"}
	mode := "normal"
	if inInsert {
		badge = ochazukeui.InlineRun{Kind: "badge", Label: " INSERT · Esc/Ctrl+[ ", Tone: "success"}
		mode = "insert"
	}
	leftRuns := []ochazukeui.InlineRun{{Text: title, Tone: "title"}}
	leftText := title
	if pageLoading {
		loadingPill := " ◌ Filtering… "
		leftRuns = append(leftRuns, ochazukeui.InlineRun{Text: "  "}, ochazukeui.InlineRun{Kind: "badge", Label: loadingPill, Tone: "info"})
		leftText += "  " + loadingPill
	}
	left := ochazukeui.ViewNode{
		ID:    id + "/title",
		Kind:  ochazukeui.KindText,
		Tone:  "title",
		Box:   layout.Constraints{Flex: 1, FixedH: 1},
		Props: map[string]any{"text": leftText, "runs": leftRuns},
		Facts: map[string]any{"loading": pageLoading},
	}
	right := ochazukeui.ViewNode{
		ID:    id + "/mode",
		Kind:  ochazukeui.KindText,
		Tone:  badge.Tone,
		Box:   layout.Constraints{FixedW: displayWidth(badge.Label), FixedH: 1},
		Props: map[string]any{"text": badge.Label, "runs": []ochazukeui.InlineRun{badge}},
		Facts: map[string]any{"mode": mode, "insert": inInsert, "focused": focused},
	}
	return ochazukeui.ViewNode{
		ID:       id,
		Kind:     ochazukeui.KindHStack,
		Gap:      1,
		Box:      layout.Constraints{FixedH: 1},
		Facts:    map[string]any{"composerHeader": true, "mode": mode, "insert": inInsert, "focused": focused},
		Children: []ochazukeui.ViewNode{left, right},
	}
}

func textInputNode(id string, input values.TextInput, placeholder string, height, minHeight int) ochazukeui.ViewNode {
	if input.AllowsMultiline() {
		height = max(height, 1+strings.Count(input.Value(), "\n"))
	}
	return ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindInput, Focusable: true, Scope: input.NounKind(), Ref: coreRef(input.Ref()),
		Box:   layout.Constraints{FixedH: height, MinH: minHeight},
		Props: values.Map{"value": input.Value(), "prefix": input.Label(), "placeholder": placeholder, "cursor": input.Cursor(), "multiline": input.AllowsMultiline()},
		Facts: values.Map{
			"mode":        input.Mode(),
			"empty":       input.Value() == "",
			"atFirstLine": input.AtFirstLine(),
			"atLastLine":  input.AtLastLine(),
		},
	}
}

func completionList(id string, choices []values.CompletionChoice, active int, params values.Args) ochazukeui.ViewNode {
	const maxVisible = 6
	start := 0
	end := len(choices)
	if end > maxVisible {
		start = max(0, active-maxVisible/2)
		if start+maxVisible > end {
			start = end - maxVisible
		}
		end = start + maxVisible
	}
	rows := make([]ochazukeui.ViewNode, 0, end-start)
	for i := start; i < end; i++ {
		c := choices[i]
		tone := params.String("optionTone", "text")
		prefix := "  "
		if i == active {
			tone = params.String("selectedTone", "accent")
			prefix = "▸ "
		}
		label := prefix + c.Label
		if c.Detail != "" {
			label += " · " + c.Detail
		}
		row := textNode(fmt.Sprintf("%s/completions/%d", id, i), label, tone)
		row.Box.FixedH = 1
		row.Facts = values.Map{"value": c.Value, "selected": i == active}
		rows = append(rows, row)
	}
	return ochazukeui.ViewNode{ID: id + "/completions", Kind: ochazukeui.KindVStack,
		Box: layout.Constraints{FixedH: len(rows)}, Children: rows}
}

func textEditorFocus(node ochazukeui.ViewNode, ref values.Ref) string {
	if node.Kind == ochazukeui.KindInput && node.Facts["inlineInput"] == true &&
		node.Ref != nil && *node.Ref == *coreRef(ref) {
		return node.ID
	}
	for _, child := range node.Children {
		if target := textEditorFocus(child, ref); target != "" {
			return target
		}
	}
	return ""
}
