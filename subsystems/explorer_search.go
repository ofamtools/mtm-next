package subsystems

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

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
		title := args.String("title", "")
		current := route.Params[field]
		if selected := values.Args(route.Params).Strings(field); len(selected) > 0 {
			title = fmt.Sprintf("%s (%d) · %s", args.String("selectedTitle", title), len(selected), strings.Join(selected, ", "))
		} else if text, ok := current.(string); ok {
			if text != "" {
				title = text
			}
			choices, _ := args["choices"].([]any)
			for _, raw := range choices {
				if choice, ok := raw.(map[string]any); ok && values.Args(choice).String("value", "") == text {
					title = values.Args(choice).String("title", text)
				}
			}
		}
		fields["title"] = title + args.String("suffix", "")
		rows = append(rows, values.NewRecord(values.Ref{Kind: values.Args(route.Params).String("controlsKind", ""), ID: args.String("id", field)}, values.Schema{}, fields, nil, nil))
	}
	return values.NewRecordSet(rows, nil), nil
}

func (p *Prototype) stepQueryParameter(rs values.RunState, args values.Args) values.RunState {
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
	return p.stepQueryPicker(rs, args)
}

func (p *Prototype) stepQueryPicker(rs values.RunState, args values.Args) values.RunState {
	page, _ := rs.Screen().Top().Page().FocusedLeaf()
	parameter := args.String("parameter", "")
	var choices []values.Map
	raw, _ := json.Marshal(args["choices"])
	_ = json.Unmarshal(raw, &choices)
	if query, ok := args["query"]; ok {
		var spec values.QuerySpec
		raw, _ := json.Marshal(query)
		if err := json.Unmarshal(raw, &spec); err != nil {
			return rs.Fail(err)
		}
		rows, err := p.reader.Query(spec)
		if err != nil {
			return rs.Fail(err)
		}
		for _, row := range rows.Items() {
			value := row.Field(args.String("valueField", "id")).DisplayText()
			choices = append(choices, values.Map{"id": value, "title": value, "value": value})
		}
	}
	if args.Bool("multiple", false) {
		selected := values.Args(page.Route().Params).Strings(parameter)
		for _, choice := range choices {
			choice["selected"] = slices.Contains(selected, values.Args(choice).String("value", ""))
		}
		next := values.OpenMultiPicker(rs, args.String("picker", ""), args.String("title", ""), choices, "", func(next values.RunState, picked []values.Record, _ string) values.RunState {
			selected := []string{}
			for _, row := range picked {
				selected = append(selected, row.Field("value").DisplayText())
			}
			return p.stepQueryParameter(next.WithScreen(next.Screen().Pop()), values.Args{"parameter": parameter, "value": selected})
		})
		if next.Err() != nil {
			return next
		}
		return next.Invoke(values.Command{Verb: "list.setMode", Args: values.Args{"mode": args.String("pickerMode", "")}})
	}
	return p.openRecordPicker(rs, args.String("picker", ""), values.Map{"title": args.String("title", ""), "items": choices}, func(next values.RunState, row values.Record) values.RunState {
		return p.stepQueryParameter(next.WithScreen(next.Screen().Pop()), values.Args{"parameter": parameter, "value": row.Field("value").Value})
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
