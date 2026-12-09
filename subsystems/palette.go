package subsystems

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"ofam.dev/mtm-next/subsystems/values"
)

func (p *Prototype) stepCommandsOpen(rs values.RunState, args values.Args) values.RunState {
	screen := rs.Screen()
	chain := p.actions.Evaluate(values.KeyEvent{}, screen).Chain()
	specs := p.catalog.Open()
	rows := commandChoices(chain, specs)
	page, err := p.ui.Open(values.Route{View: args.String("page", "palette"), Params: values.Map{"items": rows}})
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithScreen(screen.Push(page))
}

func commandChoices(chain values.ResponderChain, catalog values.Catalog) []values.Record {
	var rows []values.Record
	seen := map[string]bool{}
	bindings := chain.Help()
	for depth, responder := range chain.Path() {
		end := 0
		for end < len(bindings) && bindings[end].Depth == depth {
			end++
		}
		rows = append(rows, responderChoices(catalog, depth, responder, bindings[:end], seen)...)
		bindings = bindings[end:]
	}
	verbs := catalog.AllVerbs()
	slices.SortFunc(verbs, func(a, b values.VerbSpec) int { return cmp.Compare(a.ID, b.ID) })
	for _, verb := range verbs {
		if !seen[verb.ID] {
			rows = append(rows, commandChoice(verb.ID, values.Command{Verb: verb.ID}, verb, "", "", ""))
		}
	}
	return rows
}

func responderChoices(catalog values.Catalog, depth int, responder values.Capable, bindings []values.LiveBinding, seen map[string]bool) []values.Record {
	var rows []values.Record
	atDepth := map[string]bool{}
	keysByVerb := bindingKeysByVerb(bindings)
	hintsByVerb := bindingHintsByVerb(bindings)
	add := func(cap values.Capability, args values.Args) {
		if atDepth[cap.Name] {
			return
		}
		atDepth[cap.Name] = true
		verb, _ := catalog.Verb(cap.Name)
		if verb.Description == "" {
			verb.Description = cap.Hint
		}
		command := values.Command{Verb: cap.Name, Owner: cap.Owner, Args: args}
		rows = append(rows, commandChoice(fmt.Sprintf("%d/%s", depth, cap.Name), command, verb, keysByVerb[cap.Name], cap.Hint, hintsByVerb[cap.Name]))
	}
	for _, cap := range responder.Capabilities() {
		i := slices.IndexFunc(bindings, func(binding values.LiveBinding) bool { return binding.Capability.Name == cap.Name })
		var args values.Args
		if i >= 0 {
			args = maps.Clone(bindings[i].Rule.Args)
		}
		add(cap, args)
	}
	for _, binding := range bindings {
		add(binding.Capability, maps.Clone(binding.Rule.Args))
	}
	rows = dedupeResponderChoices(responder.NounKind(), rows)
	orderResponderChoices(rows)
	for _, row := range rows {
		seen[commandChoiceVerb(row)] = true
	}
	return rows
}

func dedupeResponderChoices(kind string, rows []values.Record) []values.Record {
	out := make([]values.Record, 0, len(rows))
	byAlias := make(map[string]int, len(rows))
	for _, row := range rows {
		raw := row.Raw()
		cmd, _ := raw["command"].(values.Command)
		canonical := canonicalActionVerb(kind, cmd.Verb, len(cmd.Args) == 0)
		if canonical == "" {
			out = append(out, row)
			continue
		}
		key := canonical + "|" + commandArgsSignature(cmd.Args)
		existing, dup := byAlias[key]
		if !dup {
			byAlias[key] = len(out)
			out = append(out, row)
			continue
		}
		prev := out[existing]
		prevKeys := values.Args(prev.Raw()).String("keys", "")
		candKeys := values.Args(raw).String("keys", "")
		mergedKeys := mergeCommandKeys(prevKeys, candKeys)
		prevCmd, _ := prev.Raw()["command"].(values.Command)
		switch {
		case cmd.Verb == canonical && prevCmd.Verb != canonical:
			out[existing] = withCommandChoiceKeys(row, mergedKeys)
		case prevCmd.Verb == canonical && cmd.Verb != canonical:
			if mergedKeys != prevKeys {
				out[existing] = withCommandChoiceKeys(prev, mergedKeys)
			}
		case strings.TrimSpace(prevKeys) == "" && strings.TrimSpace(candKeys) != "":
			out[existing] = withCommandChoiceKeys(row, mergedKeys)
		case mergedKeys != prevKeys:
			out[existing] = withCommandChoiceKeys(prev, mergedKeys)
		}
	}
	return out
}

func withCommandChoiceKeys(row values.Record, keys string) values.Record {
	props := maps.Clone(row.Raw())
	props["keys"] = keys
	return values.NewRecord(row.Ref(), row.Schema(), props, nil, nil)
}

func orderResponderChoices(rows []values.Record) {
	slices.SortStableFunc(rows, func(a, b values.Record) int {
		return cmp.Compare(commandChoiceRank(commandChoiceVerb(a)), commandChoiceRank(commandChoiceVerb(b)))
	})
}

func commandChoiceVerb(row values.Record) string {
	if verb := row.Field("verb").DisplayText(); verb != "" {
		return verb
	}
	if cmd, ok := row.Raw()["command"].(values.Command); ok && cmd.Verb != "" {
		return cmd.Verb
	}
	return row.Title()
}

func commandChoiceRank(verb string) int {
	switch verb {
	case "route.open", "file.open":
		return 0
	case "ui.openDetails", "route.push":
		return 1
	case "record.star", "record.pin", "record.set", "record.cycle", "record.prop.toggle":
		return 2
	}
	if isDestructiveVerb(verb) {
		return 4
	}
	return 3
}

func isDestructiveVerb(verb string) bool {
	for _, seg := range strings.Split(strings.ToLower(verb), ".") {
		switch seg {
		case "archive", "delete", "remove", "purge", "destroy", "drop", "kill":
			return true
		}
		if strings.HasPrefix(seg, "delete") || strings.HasPrefix(seg, "remove") || strings.HasPrefix(seg, "archive") {
			return true
		}
	}
	return false
}

func bindingKeysByVerb(bindings []values.LiveBinding) map[string]string {
	grouped := make(map[string][]string)
	for _, binding := range bindings {
		if len(binding.Keys) == 0 {
			continue
		}
		key := strings.Join(binding.Keys, " ")
		for _, name := range []string{binding.Capability.Name, binding.Rule.Verb} {
			if name == "" || slices.Contains(grouped[name], key) {
				continue
			}
			grouped[name] = append(grouped[name], key)
		}
	}
	out := make(map[string]string, len(grouped))
	for name, keys := range grouped {
		out[name] = strings.Join(keys, ", ")
	}
	return out
}

func commandChoice(id string, command values.Command, verb values.VerbSpec, keys, label, bindingHint string) values.Record {
	title := humanCommandTitle(label, bindingHint, command.Verb)
	verbDesc := strings.TrimSpace(verb.Description)
	detail := command.Verb
	if verbDesc != "" && !sameActionText(title, verbDesc) && !sameActionText(command.Verb, verbDesc) {
		detail = command.Verb + " — " + verbDesc
	}
	inContext := !command.Owner.IsZero()
	description := detail
	if inContext {
		if scope := humanScopeLabel(command.Owner.Kind); scope != "" {
			if detail != "" {
				description = scope + " · " + detail
			} else {
				description = scope
			}
		}
	} else if detail != "" {
		description = "Other scope · " + detail
	} else {
		description = "Other scope"
	}
	props := values.Map{
		"title": title, "verb": command.Verb, "description": description, "keys": keys, "command": command, "params": verb.Params, "inContext": inContext,
	}
	if inContext {
		props["owner"] = command.Owner
	}
	if label != "" {
		props["label"] = label
	}
	return values.NewRecord(values.Ref{Kind: "verb", ID: id}, values.Schema{Kind: "verb"}, props, nil, nil)
}

func humanCommandTitle(capHint, bindingHint, verbID string) string {
	capHint = strings.TrimSpace(capHint)
	bindingHint = strings.TrimSpace(bindingHint)
	switch {
	case bindingHint != "":
		return sentenceCaseLabel(bindingHint)
	case capHint != "" && len(capHint) <= 36:
		return sentenceCaseLabel(capHint)
	default:
		return humanizeVerbID(verbID)
	}
}

func sentenceCaseLabel(s string) string {
	runes := []rune(strings.TrimSpace(s))
	if len(runes) == 0 {
		return ""
	}
	runes[0] = unicode.ToUpper(runes[0])
	return string(runes)
}

func humanizeVerbID(verbID string) string {
	verbID = strings.TrimSpace(verbID)
	if verbID == "" {
		return ""
	}
	domain, rest, hasDot := strings.Cut(verbID, ".")
	var words []string
	if !hasDot || rest == "" {
		words = splitVerbWords(verbID)
	} else {
		domainWords := splitVerbWords(domain)
		restWords := splitVerbWords(rest)
		switch {
		case len(restWords) == 1 && len(domainWords) > 0:
			words = append(restWords, domainWords...)
		case strings.Contains(rest, ".") && len(domainWords) > 0:
			words = append(domainWords, restWords...)
		default:
			words = restWords
		}
	}
	if len(words) == 0 {
		return verbID
	}
	return sentenceCaseLabel(strings.Join(words, " "))
}

func splitVerbWords(s string) []string {
	var words []string
	var cur []rune
	flush := func() {
		if len(cur) == 0 {
			return
		}
		word := string(cur)
		lower := strings.ToLower(word)
		switch lower {
		case "ai", "id", "ui", "api", "cli", "pr", "url", "mcp":
			words = append(words, strings.ToUpper(lower))
		default:
			words = append(words, lower)
		}
		cur = cur[:0]
	}
	runes := []rune(s)
	for i, r := range runes {
		if r == '.' || r == '_' || r == '-' || unicode.IsSpace(r) {
			flush()
			continue
		}
		if unicode.IsUpper(r) && len(cur) > 0 {
			prev := cur[len(cur)-1]
			nextLower := i+1 < len(runes) && unicode.IsLower(runes[i+1])
			if unicode.IsLower(prev) || unicode.IsDigit(prev) || (unicode.IsUpper(prev) && nextLower) {
				flush()
			}
		}
		cur = append(cur, r)
	}
	flush()
	return words
}

func humanScopeLabel(kind string) string {
	kind = strings.TrimSpace(kind)
	if kind == "" {
		return ""
	}
	if idx := strings.LastIndex(kind, "."); idx >= 0 && idx+1 < len(kind) {
		kind = kind[idx+1:]
	}
	parts := strings.FieldsFunc(kind, func(r rune) bool { return r == '_' || r == '-' })
	for i, part := range parts {
		lower := strings.ToLower(part)
		switch lower {
		case "ai", "id", "ui", "api", "cli", "pr":
			parts[i] = strings.ToUpper(lower)
		default:
			runes := []rune(lower)
			runes[0] = unicode.ToUpper(runes[0])
			parts[i] = string(runes)
		}
	}
	return strings.Join(parts, " ")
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

// commandArguments opens the universal arguments overlay as a typed form when
// palette.structuredArgs is enabled (default true), or as a direct key=value /
// JSON prompt when disabled. Both paths preserve the raw JSON escape hatch.
func (p *Prototype) commandArguments(cmd values.Command, params []values.ParamSpec, view string, popPicker bool) (values.Page, error) {
	markdown := formatCommandArgumentsMarkdown(cmd, params)
	paramRec := values.SynthesizeParamRecordWithReader(cmd.Verb, params, cmd.Args, p.reader)
	page, err := p.ui.Open(values.Route{
		View: view,
		Params: values.Map{
			"title":    "Arguments · " + cmd.Verb,
			"items":    []values.Record{paramRec},
			"markdown": markdown,
		},
	})
	if err != nil {
		return values.Page{}, err
	}
	structured := p.settings == nil || p.settings.Bool("palette.structuredArgs", true)
	focusID := page.FocusID()
	if !structured {
		editor := p.rawArgumentsInput(focusID, cmd, params, "", popPicker, func(rs values.RunState) values.RunState {
			return rs.WithScreen(rs.Screen().Pop())
		})
		return page.UpdateRegion(focusID, func(r values.Region) values.Region {
			return r.WithSelection(p.submitStructuredArguments(cmd, params, popPicker)).WithInput(editor)
		}), nil
	}
	initialField := firstMissingParamIndex(cmd.Args, params)
	return page.UpdateRegion(focusID, func(r values.Region) values.Region {
		return r.
			WithFormField(initialField).
			WithSelection(p.submitStructuredArguments(cmd, params, popPicker)).
			WithCommit(p.openRawCommandArguments(cmd, params, popPicker))
	}), nil
}

func firstMissingParamIndex(existing values.Args, params []values.ParamSpec) int {
	for i, param := range params {
		if _, present := existing[param.Name]; param.Required && !present {
			return i
		}
	}
	return 0
}

func (p *Prototype) rawArgumentsInput(regionID string, cmd values.Command, params []values.ParamSpec, initial string, popPicker bool, onCancel func(values.RunState) values.RunState) values.TextInput {
	label := "Arguments (key=value or JSON)"
	if single, ok := singleTargetParam(cmd.Args, params); ok {
		label = single.Name
	}
	return values.NewTextInput(regionID+"/input", label, initial, "insert",
		p.submitCommandArguments(cmd, params, popPicker),
		onCancel,
	)
}

func (p *Prototype) openRawCommandArguments(cmd values.Command, params []values.ParamSpec, popPicker bool) func(values.RunState, []values.Record, string) values.RunState {
	return func(rs values.RunState, records []values.Record, _ string) values.RunState {
		initial := ""
		if len(records) > 0 {
			if current, err := values.ExtractParamArgs(records[0], params, nil); err == nil && len(current) > 0 {
				if encoded, err := json.Marshal(current); err == nil {
					initial = string(encoded)
				}
			}
		}
		region, ok := rs.Screen().Top().Page().FocusedRegion()
		if !ok {
			return rs
		}
		id := region.ID()
		editor := p.rawArgumentsInput(id, cmd, params, initial, popPicker, func(st values.RunState) values.RunState {
			return st.WithScreen(st.Screen().UpdateRegion(id, values.Region.CloseInput))
		})
		return rs.WithScreen(rs.Screen().UpdateRegion(id, func(cur values.Region) values.Region {
			return cur.WithInput(editor)
		}))
	}
}

func (p *Prototype) submitStructuredArguments(cmd values.Command, params []values.ParamSpec, popPicker bool) func(values.RunState, values.Record) values.RunState {
	return func(rs values.RunState, rec values.Record) values.RunState {
		args, err := values.ExtractParamArgs(rec, params, cmd.Args)
		if err != nil {
			return rs.Fail(err)
		}
		if missing := missingArguments(args, params); len(missing) > 0 {
			return rs.Fail(fmt.Errorf("missing required arguments: %s", strings.Join(missing, ", ")))
		}
		if err := validateParamEnums(args, params); err != nil {
			return rs.Fail(err)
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

func (p *Prototype) submitCommandArguments(cmd values.Command, params []values.ParamSpec, popPicker bool) func(values.RunState, string) values.RunState {
	return func(rs values.RunState, text string) values.RunState {
		args, err := parseCommandArguments(text, params, cmd.Args)
		if err != nil {
			return rs.Fail(err)
		}
		if missing := missingArguments(args, params); len(missing) > 0 {
			return rs.Fail(fmt.Errorf("missing required arguments: %s", strings.Join(missing, ", ")))
		}
		if err := validateParamEnums(args, params); err != nil {
			return rs.Fail(err)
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

func formatCommandArgumentsMarkdown(cmd values.Command, params []values.ParamSpec) string {
	lines := []string{"## " + cmd.Verb, ""}
	for _, param := range params {
		lines = append(lines, formatParamLine(param, cmd.Args))
	}
	lines = append(lines, "")
	if single, ok := singleTargetParam(cmd.Args, params); ok {
		lines = append(lines, fmt.Sprintf("Enter a value for `%s`, or `%s=value` (JSON object also accepted).", single.Name, single.Name))
	} else {
		lines = append(lines, fmt.Sprintf("Enter `key=value` fields (e.g. `%s`), quote values with spaces, or paste JSON.", exampleCommandArgs(params)))
	}
	return strings.Join(lines, "\n")
}

func formatParamLine(param values.ParamSpec, current values.Args) string {
	kind := param.Type
	if kind == "" {
		kind = "string"
	}
	req := "optional"
	if param.Required {
		req = "required"
	}
	line := fmt.Sprintf("- **%s** (`%s`, %s)", param.Name, kind, req)
	if param.Description != "" {
		line += ": " + param.Description
	}
	if len(param.Enum) > 0 {
		line += " · choices: " + strings.Join(param.Enum, ", ")
	}
	if val, ok := current[param.Name]; ok && val != nil {
		line += fmt.Sprintf(" · current: `%v`", val)
	}
	return line
}

func singleTargetParam(existing values.Args, params []values.ParamSpec) (values.ParamSpec, bool) {
	var missing []values.ParamSpec
	for _, param := range params {
		if _, present := existing[param.Name]; param.Required && !present {
			missing = append(missing, param)
		}
	}
	if len(missing) == 1 {
		return missing[0], true
	}
	if len(missing) == 0 && len(params) == 1 {
		return params[0], true
	}
	return values.ParamSpec{}, false
}

func exampleCommandArgs(params []values.ParamSpec) string {
	var parts []string
	for _, param := range params {
		if !param.Required && len(parts) >= 2 {
			continue
		}
		sample := "value"
		switch {
		case len(param.Enum) > 0:
			sample = param.Enum[0]
		case param.Type == "bool":
			sample = "true"
		case param.Type == "int":
			sample = "1"
		case param.Type == "ref":
			sample = "task:id"
		case param.Name == "field":
			sample = "title"
		}
		parts = append(parts, param.Name+"="+sample)
		if len(parts) >= 2 {
			break
		}
	}
	if len(parts) == 0 {
		return "name=value"
	}
	return strings.Join(parts, " ")
}

func parseCommandArguments(text string, params []values.ParamSpec, base values.Args) (values.Args, error) {
	args := make(values.Args, len(base)+len(params))
	maps.Copy(args, base)
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return args, nil
	}
	if strings.HasPrefix(trimmed, "{") {
		var parsed values.Args
		if err := json.Unmarshal([]byte(trimmed), &parsed); err != nil || parsed == nil {
			return nil, fmt.Errorf("invalid JSON object; use key=value fields or valid JSON")
		}
		maps.Copy(args, parsed)
		return args, nil
	}
	byName := make(map[string]values.ParamSpec, len(params))
	for _, param := range params {
		byName[param.Name] = param
	}
	tokens, err := splitArgTokens(trimmed)
	if err != nil {
		return nil, err
	}
	hasPairs := len(tokens) > 0 && slices.ContainsFunc(tokens, func(tok string) bool { return strings.Contains(tok, "=") })
	if !hasPairs {
		if target, ok := singleTargetParam(args, params); ok {
			val, convErr := coerceParamValue(target, unquoteArg(trimmed))
			if convErr != nil {
				return nil, convErr
			}
			args[target.Name] = val
			return args, nil
		}
		return nil, fmt.Errorf("enter arguments as key=value pairs (e.g. %s) or a JSON object", exampleCommandArgs(params))
	}
	for _, tok := range tokens {
		key, raw, ok := strings.Cut(tok, "=")
		key = strings.TrimSpace(key)
		if !ok || key == "" {
			return nil, fmt.Errorf("expected key=value pair near %q (quote values with spaces)", tok)
		}
		spec, known := byName[key]
		if !known {
			spec = values.ParamSpec{Name: key, Type: "any"}
		}
		val, convErr := coerceParamValue(spec, raw)
		if convErr != nil {
			return nil, convErr
		}
		args[key] = val
	}
	return args, nil
}

func splitArgTokens(input string) ([]string, error) {
	var tokens []string
	var cur strings.Builder
	var quote rune
	inToken := false
	escaped := false
	runes := []rune(input)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if escaped {
			cur.WriteRune(r)
			escaped = false
			inToken = true
			continue
		}
		if quote != 0 {
			if r == '\\' && quote == '"' {
				escaped = true
				continue
			}
			if r == quote {
				quote = 0
				continue
			}
			cur.WriteRune(r)
			continue
		}
		if r == '"' || r == '\'' {
			quote = r
			inToken = true
			continue
		}
		if unicode.IsSpace(r) || (r == ',' && cur.Len() > 0 && !strings.HasSuffix(cur.String(), "=")) {
			if r == ',' && i+1 < len(runes) && !unicode.IsSpace(runes[i+1]) {
				// Keep inline commas inside comma-separated list values (e.g. hops=task,lane).
				cur.WriteRune(r)
				inToken = true
				continue
			}
			if inToken {
				tokens = append(tokens, cur.String())
				cur.Reset()
				inToken = false
			}
			continue
		}
		cur.WriteRune(r)
		inToken = true
	}
	if quote != 0 {
		return nil, fmt.Errorf("unterminated quote in command arguments")
	}
	if inToken {
		tokens = append(tokens, cur.String())
	}
	return tokens, nil
}

func unquoteArg(s string) string {
	if len(s) >= 2 && ((s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'')) {
		return s[1 : len(s)-1]
	}
	return s
}

func coerceParamValue(param values.ParamSpec, raw string) (any, error) {
	switch param.Type {
	case "bool":
		b, err := strconv.ParseBool(strings.ToLower(strings.TrimSpace(raw)))
		if err != nil {
			return nil, fmt.Errorf("invalid bool for %s: %q (use true or false)", param.Name, raw)
		}
		return b, nil
	case "int":
		n, err := strconv.Atoi(strings.TrimSpace(raw))
		if err != nil {
			return nil, fmt.Errorf("invalid int for %s: %q", param.Name, raw)
		}
		return n, nil
	case "ref":
		ref, ok := values.ParseRef(raw)
		if !ok {
			return nil, fmt.Errorf("invalid ref for %s: %q (expected kind:id)", param.Name, raw)
		}
		return ref, nil
	case "list":
		trimmed := strings.TrimSpace(raw)
		if strings.HasPrefix(trimmed, "[") {
			var list []any
			if err := json.Unmarshal([]byte(trimmed), &list); err != nil {
				return nil, fmt.Errorf("invalid list for %s: %v", param.Name, err)
			}
			return list, nil
		}
		if trimmed == "" {
			return []string{}, nil
		}
		parts := strings.Split(trimmed, ",")
		for i := range parts {
			parts[i] = strings.TrimSpace(parts[i])
		}
		return parts, nil
	case "object":
		var obj values.Map
		if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), &obj); err != nil || obj == nil {
			return nil, fmt.Errorf("invalid object for %s: expected JSON object", param.Name)
		}
		return obj, nil
	case "any":
		return inferAnyValue(raw), nil
	default:
		return raw, nil
	}
}

func inferAnyValue(raw string) any {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "true" {
		return true
	}
	if trimmed == "false" {
		return false
	}
	if n, err := strconv.Atoi(trimmed); err == nil {
		return n
	}
	if strings.HasPrefix(trimmed, "[") || strings.HasPrefix(trimmed, "{") {
		var parsed any
		if err := json.Unmarshal([]byte(trimmed), &parsed); err == nil {
			return parsed
		}
	}
	return raw
}

func validateParamEnums(args values.Args, params []values.ParamSpec) error {
	for _, param := range params {
		if len(param.Enum) == 0 {
			continue
		}
		val, present := args[param.Name]
		if !present || val == nil {
			continue
		}
		text := fmt.Sprint(val)
		if !slices.Contains(param.Enum, text) {
			return fmt.Errorf("invalid value %q for %s (choose: %s)", text, param.Name, strings.Join(param.Enum, ", "))
		}
	}
	return nil
}
