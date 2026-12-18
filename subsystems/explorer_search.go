package subsystems

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"ofam.dev/mtm-next/harness"
	"ofam.dev/mtm-next/subsystems/values"
)

// Query projections and controls consume authored route data and can be used by
// any page. Layouts, labels, choices, action names and target pages remain data.
func (p *Prototype) registerSearchSteps(steps map[string]func(values.RunState, values.Args) values.RunState) {
	steps["query.setParameter"] = p.stepQueryParameter
	steps["query.pickParameter"] = p.stepQueryPicker
	steps["query.activateControl"] = p.stepQueryControl
	steps["noun.focusedKind"] = p.stepFocusedNounKind
	steps["query.kinds"] = func(rs values.RunState, _ values.Args) values.RunState { return rs.WithValue("", p.queryKinds()) }
}

// queryUnion lists records across any set of nouns. Text is matched by the same
// query language as every other search, one store read for all stored nouns and
// one per noun a peer answers.
func (p *Prototype) queryUnion(route values.Route, _ values.Record) (values.RecordSet, error) {
	args := values.Args(route.Params)
	query := strings.TrimSpace(args.String("query", ""))
	kinds := slices.Compact(slices.Sorted(slices.Values(args.Strings("queryKinds"))))
	if args.Bool("emptyUntilActive", false) && query == "" && len(kinds) == 0 {
		return values.NewRecordSet(nil, p.reader), nil
	}
	if len(kinds) == 0 {
		kinds = p.unionKinds(query)
	}
	archive := args.String("archive", "active")
	var rows []values.Record
	seen := map[values.Ref]bool{}
	for _, kind := range kinds {
		var reader values.GraphReader = p.reader
		if kind == "" {
			// Every stored noun at once, without the mounted screen's own
			// nodes: their ids hold the query, so they would match any text.
			// Picking a noun by name still reads its mounted nodes.
			reader = p.records.Reader()
		}
		set, err := reader.Query(values.QuerySpec{Kind: kind, Query: query, IncludeArchived: archive != "active"})
		if err != nil {
			return values.RecordSet{}, err
		}
		for _, row := range set.Items() {
			if seen[row.Ref()] || archive == "archived" && row.Field("archiveStatus").DisplayText() != "archived" {
				continue
			}
			seen[row.Ref()] = true
			rows = append(rows, row)
		}
	}
	set := values.NewRecordSet(rows, p.reader)
	if order := strings.Fields(args.String("sort", "")); len(order) > 0 {
		set = set.SortBy(order[0], len(order) > 1 && order[1] == "desc")
	}
	return set, nil
}

// unionKinds covers every noun. A text search reads all stored nouns at once
// through the empty kind, leaving only the nouns peers answer.
func (p *Prototype) unionKinds(query string) []string {
	peers, ok := p.reader.(interface{ PeerKinds() []string })
	if query == "" || !ok {
		return p.queryKinds()
	}
	return append(peers.PeerKinds(), "")
}

func (p *Prototype) queryControls(route values.Route, _ values.Record) (values.RecordSet, error) {
	var definitions []values.Map
	raw, err := json.Marshal(route.Params["controls"])
	if err != nil {
		return values.RecordSet{}, err
	}
	if err = json.Unmarshal(raw, &definitions); err != nil {
		return values.RecordSet{}, err
	}
	rows := make([]values.Record, 0, len(definitions))
	for _, def := range definitions {
		fields := maps.Clone(def)
		args := values.Args(fields)
		field := args.String("parameter", "")
		baseTitle := args.String("title", "")
		if _, has := fields["controlTitle"]; !has {
			fields["controlTitle"] = baseTitle
		}
		title := baseTitle
		isActive := false
		if clearParams := args.Strings("clearParameters"); len(clearParams) > 0 {
			activeCount := countActiveRouteParams(route.Params, clearParams)
			if activeCount == 0 && args.Bool("onlyWhenActive", false) {
				continue
			}
			isActive = activeCount > 0
			fields["active"] = isActive
			if isActive {
				if activeTone := strings.TrimSpace(args.String("activeTone", "")); activeTone != "" {
					fields["tone"] = activeTone
				}
			}
			if isActive {
				if label := args.String("selectedTitle", title); label != "" {
					title = fmt.Sprintf("%s (%d)", label, activeCount)
				}
				if fields["tone"] == nil {
					fields["tone"] = "warning"
				}
			} else if fields["tone"] == nil {
				fields["tone"] = "muted"
			}
		} else if displayParams := args.Strings("displayParams"); len(displayParams) > 0 {
			var parts []string
			for _, param := range displayParams {
				rawVal := route.Params[param]
				if text, ok := scalarRouteParam(rawVal); ok {
					if formatted := p.formatDisplayParam(param, text); formatted != "" {
						parts = append(parts, formatted)
					}
				} else if ref, ok := rawVal.(values.Ref); ok && !ref.IsZero() {
					if formatted := p.formatDisplayParam(param, ref.ID); formatted != "" {
						parts = append(parts, formatted)
					}
				} else if vals := values.Args(route.Params).Strings(param); len(vals) > 0 {
					for _, v := range vals {
						if formatted := p.formatDisplayParam(param, v); formatted != "" {
							parts = append(parts, formatted)
						}
					}
				}
			}
			if len(parts) > 0 {
				isActive = true
				title = fmt.Sprintf("%s · %s", args.String("selectedTitle", baseTitle), strings.Join(parts, " / "))
				fields["active"] = true
				if activeTone := strings.TrimSpace(args.String("activeTone", "")); activeTone != "" {
					fields["tone"] = activeTone
				}
			} else {
				isActive = false
				fields["active"] = false
			}
		} else {
			current := route.Params[field]
			settingDefault := ""
			if settingKey := strings.TrimSpace(args.String("defaultSetting", "")); settingKey != "" && p.settings != nil {
				settingDefault = strings.TrimSpace(p.settings.String(settingKey, ""))
			}
			if selected := values.Args(route.Params).Strings(field); len(selected) > 0 {
				isActive = true
				labels := p.resolveControlLabels(route, args, selected)
				title = fmt.Sprintf("%s (%d) · %s", args.String("selectedTitle", title), len(selected), strings.Join(labels, ", "))
			} else {
				text, ok := scalarRouteParam(current)
				if (!ok || strings.TrimSpace(text) == "") && settingDefault != "" {
					text, ok = settingDefault, true
				}
				if ok {
					trimmed := strings.TrimSpace(text)
					if settingDefault != "" {
						isActive = trimmed != "" && !strings.EqualFold(trimmed, settingDefault)
					} else if defaultVal, hasDefault := controlDefaultValue(args); hasDefault {
						isActive = trimmed != "" && !strings.EqualFold(trimmed, strings.TrimSpace(defaultVal))
					} else {
						isActive = trimmed != ""
					}
					display := p.resolveControlScalarLabel(route, args, text)
					if selectedTitle := args.String("selectedTitle", ""); selectedTitle != "" && text != "" {
						title = fmt.Sprintf("%s · %s", selectedTitle, display)
					} else if display != "" {
						title = display
					}
				}
			}
			fields["active"] = isActive
			if isActive {
				if activeTone := strings.TrimSpace(args.String("activeTone", "")); activeTone != "" {
					fields["tone"] = activeTone
				}
			}
		}
		if icon := strings.TrimSpace(args.String("icon", "")); icon != "" && !strings.HasPrefix(title, icon) {
			title = icon + " " + title
		}
		fields["title"] = title + args.String("suffix", "")
		rows = append(rows, values.NewRecord(values.Ref{Kind: values.Args(route.Params).String("controlsKind", ""), ID: args.String("id", field)}, values.Schema{}, fields, nil, nil))
	}
	return values.NewRecordSet(rows, nil), nil
}

func controlDefaultValue(args values.Args) (string, bool) {
	for _, key := range []string{"defaultValue", "default"} {
		if raw, ok := args[key]; ok && raw != nil {
			if text, ok := scalarRouteParam(raw); ok {
				return text, true
			}
		}
	}
	if args.Bool("multiple", false) {
		return "", false
	}
	if rawChoices, ok := args["choices"]; ok && rawChoices != nil {
		raw, err := json.Marshal(rawChoices)
		if err == nil {
			var choices []values.Map
			if err := json.Unmarshal(raw, &choices); err == nil && len(choices) > 0 {
				if text, ok := scalarRouteParam(choices[0]["value"]); ok && strings.TrimSpace(text) != "" {
					return text, true
				}
			}
		}
	}
	return "", false
}

func scalarRouteParam(raw any) (string, bool) {
	switch v := raw.(type) {
	case string:
		return v, true
	case int, int64, float64, bool:
		return fmt.Sprint(v), true
	default:
		return "", false
	}
}

func countActiveRouteParams(params values.Map, names []string) int {
	count := 0
	args := values.Args(params)
	for _, name := range names {
		if len(args.Strings(name)) > 0 {
			count++
			continue
		}
		switch v := params[name].(type) {
		case string:
			if strings.TrimSpace(v) != "" {
				count++
			}
		case bool:
			if v {
				count++
			}
		}
	}
	return count
}

func (p *Prototype) formatDisplayParam(param, val string) string {
	val = strings.TrimSpace(val)
	if val == "" {
		return ""
	}
	switch param {
	case "harness":
		id := strings.TrimPrefix(val, "harness:")
		if p.reader != nil {
			if rec, err := p.reader.Load(values.Ref{Kind: "harness", ID: id}); err == nil && !rec.Ref().IsZero() {
				if label := strings.TrimSpace(rec.Field("label").DisplayText()); label != "" {
					return label
				}
				if ht := strings.TrimSpace(rec.HumanTitle()); ht != "" {
					return ht
				}
			}
		}
		if entry, ok := harness.ResolveEntry(id, harness.FileConfig{}); ok && strings.TrimSpace(entry.Label) != "" {
			return strings.TrimSpace(entry.Label)
		}
		return val
	case "model":
		if p.reader != nil {
			if rec, err := p.reader.Load(values.Ref{Kind: "model", ID: strings.TrimPrefix(val, "model:")}); err == nil && !rec.Ref().IsZero() {
				if name := strings.TrimSpace(rec.Field("name").DisplayText()); name != "" {
					return name
				}
				if ht := strings.TrimSpace(rec.HumanTitle()); ht != "" {
					return ht
				}
			}
		}
		return val
	default:
		return val
	}
}

func (p *Prototype) controlChoiceLabels(route values.Route, args values.Args) map[string]string {
	if args["choices"] == nil && strings.TrimSpace(args.String("projection", "")) == "" && (args["query"] == nil || args.String("labelField", "") == "") {
		return nil
	}
	choices, err := p.queryControlChoices(route, args)
	if err != nil || len(choices) == 0 {
		return nil
	}
	labels := make(map[string]string, len(choices))
	for _, choice := range choices {
		ca := values.Args(choice)
		key, ok := scalarRouteParam(choice["value"])
		if !ok {
			key = ca.String("value", "")
		}
		if label := ca.String("title", ""); label != "" {
			labels[key] = label
		}
	}
	return labels
}

func (p *Prototype) resolveControlLabels(route values.Route, args values.Args, selected []string) []string {
	labels := p.controlChoiceLabels(route, args)
	if len(labels) == 0 {
		return selected
	}
	out := make([]string, len(selected))
	for i, val := range selected {
		if label := labels[val]; label != "" {
			out[i] = label
		} else {
			out[i] = val
		}
	}
	return out
}

func (p *Prototype) resolveControlScalarLabel(route values.Route, args values.Args, text string) string {
	if labels := p.controlChoiceLabels(route, args); len(labels) > 0 {
		if label, ok := labels[text]; ok {
			return label
		}
	}
	return text
}

func (p *Prototype) queryControlChoices(route values.Route, args values.Args) ([]values.Map, error) {
	var choices []values.Map
	if rawChoices, ok := args["choices"]; ok && rawChoices != nil {
		raw, err := json.Marshal(rawChoices)
		if err == nil {
			_ = json.Unmarshal(raw, &choices)
		}
	}
	if projName := strings.TrimSpace(args.String("projection", "")); projName != "" && p.ui != nil {
		if proj, ok := p.ui.CollectionProjection(projName); ok {
			rows, err := proj(route, values.Record{})
			if err != nil {
				return nil, err
			}
			valueField := args.String("valueField", "id")
			labelField := args.String("labelField", "title")
			for _, row := range rows.Items() {
				value := row.Field(valueField).DisplayText()
				if value == "" && valueField == "id" {
					value = row.Ref().ID
				}
				label := strings.TrimSpace(row.Field(labelField).DisplayText())
				if label == "" {
					label = strings.TrimSpace(row.Title())
				}
				if label == "" {
					label = value
				}
				choices = append(choices, values.Map{"id": value, "title": label, "value": value})
			}
			return choices, nil
		}
	}
	query, ok := args["query"]
	if !ok || query == nil {
		return choices, nil
	}
	var spec values.QuerySpec
	raw, err := json.Marshal(query)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &spec); err != nil {
		return nil, err
	}
	if p.reader == nil {
		return choices, nil
	}
	rows, err := p.reader.Query(spec)
	if err != nil {
		return nil, err
	}
	if distinctField := args.String("distinctField", ""); distinctField != "" {
		seen := make(map[string]bool, len(choices))
		for _, choice := range choices {
			if key, ok := scalarRouteParam(choice["value"]); ok {
				seen[key] = true
			}
		}
		var distinct []string
		for _, row := range rows.Items() {
			val := strings.TrimSpace(row.Field(distinctField).DisplayText())
			if val == "" || seen[val] {
				continue
			}
			seen[val] = true
			distinct = append(distinct, val)
		}
		slices.Sort(distinct)
		for _, val := range distinct {
			choices = append(choices, values.Map{"id": val, "title": val, "value": val})
		}
		return choices, nil
	}
	valueField := args.String("valueField", "id")
	labelField := args.String("labelField", "")
	for _, row := range rows.Items() {
		value := row.Field(valueField).DisplayText()
		if value == "" && valueField == "id" {
			value = row.Ref().ID
		}
		label := value
		if labelField != "" {
			label = strings.TrimSpace(row.Field(labelField).DisplayText())
			if label == "" {
				label = strings.TrimSpace(row.Title())
			}
			if label == "" {
				label = value
			}
		}
		choices = append(choices, values.Map{"id": value, "title": label, "value": value})
	}
	return choices, nil
}

func (p *Prototype) stepQueryParameter(rs values.RunState, args values.Args) values.RunState {
	if clearParams := args.Strings("clearParameters"); len(clearParams) > 0 {
		return p.stepQueryClearParameters(rs, args, clearParams)
	}
	page, region := rs.Screen().Top().Page().FocusedLeaf()
	parameter := args.String("parameter", "")
	if parameter == "" {
		return rs.Fail(fmt.Errorf("query.setParameter requires parameter"))
	}
	route := page.Route()
	route.Params = maps.Clone(route.Params)
	if route.Params == nil {
		route.Params = values.Map{}
	}
	value, focus := args["value"], args.String("focus", "")
	// toggle sets the value back to off (empty by default) when the
	// parameter already holds it, and focuses nothing while turning it off.
	if args.Bool("toggle", false) && fmt.Sprint(route.Params[parameter]) == fmt.Sprint(value) {
		value, focus = args["off"], ""
		if value == nil {
			value = ""
		}
	}
	route.Params[parameter] = value
	if parameter != "page" && args.Bool("resetPage", true) {
		if _, hasPage := route.Params["page"]; hasPage {
			route.Params["page"] = 1
		}
	}
	return p.applyQueryRoute(rs, region, route, args, focus)
}

func (p *Prototype) stepQueryClearParameters(rs values.RunState, args values.Args, params []string) values.RunState {
	page, region := rs.Screen().Top().Page().FocusedLeaf()
	route := page.Route()
	route.Params = maps.Clone(route.Params)
	if route.Params == nil {
		route.Params = values.Map{}
	}
	for _, name := range params {
		switch route.Params[name].(type) {
		case []string, []any:
			route.Params[name] = []string{}
		case bool:
			route.Params[name] = false
		default:
			route.Params[name] = ""
		}
	}
	if args.Bool("resetPage", true) {
		if _, hasPage := route.Params["page"]; hasPage {
			route.Params["page"] = 1
		}
	}
	return p.applyQueryRoute(rs, region, route, args, args.String("focus", ""))
}

func (p *Prototype) applyQueryRoute(rs values.RunState, region values.Region, route values.Route, args values.Args, focus string) values.RunState {
	if activity := values.Args(route.Params).String("activityParameter", ""); activity != "" {
		active := false
		for _, field := range values.Args(route.Params).Strings("activityFields") {
			active = active || values.Args(route.Params).String(field, "") != "" || len(values.Args(route.Params).Strings(field)) > 0
		}
		route.Params[activity] = active
	}
	next, err := p.openPageForScreen(route)
	if err != nil {
		return rs.Fail(err)
	}
	route = next.Route()
	screen := rs.Screen().AdoptRegionPage(region.ID(), next)
	if args.Bool("finish", false) {
		screen = screen.UpdateFocusedText(values.TextInput.EnterNormal)
	}
	if focus != "" {
		screen = screen.FocusRegion(route.Key() + "/" + focus)
	}
	return rs.WithScreen(screen)
}

func (p *Prototype) stepQueryControl(rs values.RunState, _ values.Args) values.RunState {
	_, region := rs.Screen().Top().Page().FocusedLeaf()
	record, ok := region.Selected()
	if !ok {
		return rs
	}
	args := values.Args(record.Raw())
	if verb := args.String("verb", ""); verb != "" {
		var payload values.Args
		raw, _ := json.Marshal(args["args"])
		_ = json.Unmarshal(raw, &payload)
		return rs.Invoke(values.Command{Verb: verb, Args: payload})
	}
	if clearParams := args.Strings("clearParameters"); len(clearParams) > 0 {
		return p.stepQueryClearParameters(rs, args, clearParams)
	}
	if inputType := args.String("inputType", ""); inputType == "text" || inputType == "date" {
		return p.stepQueryTextPrompt(rs, args, inputType)
	}
	return p.stepQueryPicker(rs, args)
}

func (p *Prototype) stepQueryTextPrompt(rs values.RunState, args values.Args, inputType string) values.RunState {
	page, _ := rs.Screen().Top().Page().FocusedLeaf()
	parameter := args.String("parameter", "")
	if parameter == "" {
		return rs.Fail(fmt.Errorf("query control text prompt requires parameter"))
	}
	current, _ := scalarRouteParam(page.Route().Params[parameter])
	title := args.String("promptTitle", args.String("controlTitle", args.String("title", parameter)))
	hint := args.String("hint", args.String("placeholder", ""))
	if hint == "" && inputType == "date" {
		hint = "YYYY-MM-DD, today, -7d"
	}
	return p.openTextPrompt(rs, args.String("promptView", "arguments"), title, hint, current, func(next values.RunState, text string) values.RunState {
		paramArgs := values.Args{"parameter": parameter, "value": strings.TrimSpace(text)}
		if reset, ok := args["resetPage"]; ok {
			paramArgs["resetPage"] = reset
		}
		return p.stepQueryParameter(next, paramArgs)
	})
}

func (p *Prototype) openTextPrompt(rs values.RunState, view, title, hint, initial string, submit func(values.RunState, string) values.RunState) values.RunState {
	if view == "" {
		view = "arguments"
	}
	var lines []string
	if title != "" {
		lines = append(lines, "## "+title)
	}
	if hint != "" {
		lines = append(lines, "", hint)
	}
	lines = append(lines, "", "Press Enter to apply, or submit empty to clear.")
	overlay, err := p.ui.Open(values.Route{View: view, Params: values.Map{
		"title":    title,
		"markdown": strings.Join(lines, "\n"),
	}})
	if err != nil {
		return rs.Fail(err)
	}
	closeOverlay := func(state values.RunState) values.RunState { return state.WithScreen(state.Screen().Pop()) }
	input := values.NewTextInput(overlay.FocusID()+"/input", title, initial, "insert",
		func(state values.RunState, text string) values.RunState {
			return submit(closeOverlay(state), text)
		},
		closeOverlay,
	).WithMultiline(false)
	if hint != "" {
		input = input.WithActionHint(hint)
	}
	overlay = overlay.UpdateRegion(overlay.FocusID(), func(region values.Region) values.Region { return region.WithInput(input) })
	return rs.WithScreen(rs.Screen().Push(overlay))
}

func (p *Prototype) stepQueryPicker(rs values.RunState, args values.Args) values.RunState {
	page, _ := rs.Screen().Top().Page().FocusedLeaf()
	parameter := args.String("parameter", "")
	choices, err := p.queryControlChoices(page.Route(), args)
	if err != nil {
		return rs.Fail(err)
	}
	pickerTitle := args.String("promptTitle", args.String("controlTitle", args.String("title", "")))
	if args.Bool("multiple", false) {
		selected := values.Args(page.Route().Params).Strings(parameter)
		for _, choice := range choices {
			choice["selected"] = slices.Contains(selected, values.Args(choice).String("value", ""))
		}
		next := values.OpenMultiPicker(rs, args.String("picker", "multi_picker"), pickerTitle, choices, "", func(next values.RunState, picked []values.Record, _ string) values.RunState {
			selected := []string{}
			for _, row := range picked {
				selected = append(selected, row.Field("value").DisplayText())
			}
			paramArgs := values.Args{"parameter": parameter, "value": selected}
			if reset, ok := args["resetPage"]; ok {
				paramArgs["resetPage"] = reset
			}
			return p.stepQueryParameter(next.WithScreen(next.Screen().Pop()), paramArgs)
		})
		if next.Err() != nil {
			return next
		}
		if mode := args.String("pickerMode", ""); mode != "" {
			return next.Invoke(values.Command{Verb: "list.setMode", Args: values.Args{"mode": mode}})
		}
		return next
	}
	return p.openRecordPicker(rs, args.String("picker", "modal.picker"), values.Map{"title": pickerTitle, "items": choices}, func(next values.RunState, row values.Record) values.RunState {
		paramArgs := values.Args{"parameter": parameter, "value": row.Field("value").Value}
		if reset, ok := args["resetPage"]; ok {
			paramArgs["resetPage"] = reset
		}
		return p.stepQueryParameter(next.WithScreen(next.Screen().Pop()), paramArgs)
	})
}

func (p *Prototype) stepFocusedNounKind(rs values.RunState, args values.Args) values.RunState {
	page, region := rs.Screen().Top().Page().FocusedLeaf()
	kind := args.String("kind", "")
	if field := args.String("kindParameter", ""); field != "" {
		kinds := values.Args(page.Route().Params).Strings(field)
		if len(kinds) > 0 {
			kind = kinds[0]
		}
		return rs.WithValue("", kind)
	}
	if kind == "" {
		if selected, ok := region.Selected(); ok {
			kind = selected.Kind()
		} else {
			kind = region.SourceKind(page.Route())
		}
	}
	return rs.WithValue("", kind)
}

func (p *Prototype) queryKinds() []string {
	kinds := p.explorerKinds()
	if catalog, ok := p.reader.(interface{ SchemaKinds() []string }); ok {
		kinds = append(kinds, catalog.SchemaKinds()...)
	}
	slices.Sort(kinds)
	return slices.Compact(kinds)
}
