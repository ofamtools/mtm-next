package subsystems

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
)

const (
	nounExplorerSubjectKind    = "nounExplorer.subject"
	nounExplorerConnectionKind = "nounExplorer.connection"
	nounExplorerInsightKind    = "nounExplorer.insight"
	nounExplorerPathKind       = "nounExplorer.path"
)

func (p *Prototype) registerNounExplorerSteps(steps map[string]func(values.RunState, values.Args) values.RunState) {
	steps["nounExplorer.open"] = p.stepNounExplorerOpen
	steps["nounExplorer.toggleMode"] = p.stepNounExplorerToggleMode
	steps["nounExplorer.pickScope"] = p.stepNounExplorerPickScope
	steps["nounExplorer.openTarget"] = p.stepNounExplorerOpenTarget
	steps["nounExplorer.compare"] = p.stepNounExplorerCompare
	steps["nounExplorer.overrideBehavior"] = p.stepNounBehaviorOverride
	steps["nounExplorer.toggleBehavior"] = p.stepNounBehaviorToggle
	steps["nounGraph.subjects"] = p.stepNounGraphSubjects
	steps["nounGraph.connections"] = p.stepNounGraphConnections
	steps["nounGraph.findPaths"] = p.stepNounShortestPath
}

func (p *Prototype) stepNounGraphSubjects(rs values.RunState, args values.Args) values.RunState {
	rows, err := p.nounExplorerSubjects(values.Route{Params: values.Map(args)}, values.Record{})
	return rs.WithValue("", rows).Fail(err)
}

func (p *Prototype) stepNounGraphConnections(rs values.RunState, args values.Args) values.RunState {
	rows, err := p.nounExplorerConnections(values.Route{Params: values.Map(args)}, values.Record{})
	return rs.WithValue("", rows).Fail(err)
}

func (p *Prototype) nounExplorerSubjects(route values.Route, _ values.Record) (values.RecordSet, error) {
	graph, err := p.captureNounGraph()
	if err != nil {
		return values.RecordSet{}, err
	}
	args := values.Args(route.Params)
	selected, _ := args.Ref("subjectRef")
	rows := graph.subjects(args.Bool("schema", true))
	if index := slices.IndexFunc(rows, func(row values.Map) bool {
		ref, _ := values.Args(row).Ref("targetRef")
		return ref == selected
	}); index > 0 {
		rows = slices.Clone(rows)
		chosen := rows[index]
		copy(rows[1:index+1], rows[:index])
		rows[0] = chosen
	}
	return p.nounExplorerRows(nounExplorerSubjectKind, rows), nil
}

func (p *Prototype) nounExplorerConnections(route values.Route, picked values.Record) (values.RecordSet, error) {
	args := values.Args(route.Params)
	schema := args.Bool("schema", true)
	subject := nounExplorerTarget(picked)
	scope := args.String("scope", "")
	if subject.IsZero() {
		subject, _ = args.Ref("subjectRef")
	}
	if scope == "behaviors" && !subject.IsZero() {
		return p.nounBehaviorRows(subject, schema)
	}
	graph, err := p.captureNounGraph()
	if err != nil {
		return values.RecordSet{}, err
	}
	switch scope {
	case "insights":
		return p.nounExplorerRows(nounExplorerInsightKind, graph.insights()), nil
	case "paths":
		to, _ := args.Ref("pathTarget")
		if subject.IsZero() || to.IsZero() {
			return values.RecordSet{}, nil
		}
		rows := graph.shortestPaths(subject, to, schema)
		if len(rows) == 0 {
			rows = []values.Map{{
				"id": "unreachable", "title": "No path", "text": fmt.Sprintf("No path from %s to %s", subject, to),
				"fromRef": subject, "targetRef": to,
			}}
		}
		return p.nounExplorerRows(nounExplorerPathKind, rows), nil
	}
	if subject.IsZero() {
		return values.RecordSet{}, nil
	}
	connections := p.nounExplorerRows(nounExplorerConnectionKind, graph.xray(subject, schema))
	behaviors, err := p.nounBehaviorRows(subject, schema)
	if err != nil {
		return values.RecordSet{}, err
	}
	return values.NewRecordSet(append(connections.Items(), behaviors.Items()...), nil), nil
}

func (p *Prototype) nounExplorerRows(kind string, fields []values.Map) values.RecordSet {
	schema, _ := p.reader.Schema(kind)
	rows := make([]values.Record, 0, len(fields))
	for i, item := range fields {
		id := values.Args(item).String("id", fmt.Sprint(i+1))
		if kind == nounExplorerSubjectKind {
			if ref, ok := values.Args(item).Ref("targetRef"); ok {
				id = ref.String()
				item = maps.Clone(item)
				item["noun"] = ref.Kind
			}
		}
		rows = append(rows, values.NewRecord(values.Ref{Kind: kind, ID: id}, schema, item, nil, nil))
	}
	return values.NewRecordSet(rows, nil)
}

func nounExplorerTarget(row values.Record) values.Ref {
	target, ok := values.Args{"ref": row.Field("targetRef").Value}.Ref("ref")
	if ok {
		return target
	}
	return row.Ref()
}

func (p *Prototype) stepNounExplorerOpen(rs values.RunState, args values.Args) values.RunState {
	view := args.String("view", "")
	if view == "" {
		return rs.Fail(fmt.Errorf("noun Explorer requires a page"))
	}
	var subject values.Ref
	if args.Bool("focused", false) {
		_, origin := rs.Screen().Top().Page().FocusedLeaf()
		selected, _ := origin.Selected()
		subject = nounExplorerTarget(selected)
	}
	if ref, ok := args.Ref("subject"); ok {
		subject = ref
	}
	schema := args.Bool("schema", subject.IsZero() || subject.Kind == "noun")
	if schema && subject.Kind != "" && subject.Kind != "noun" {
		subject = values.Ref{Kind: "noun", ID: subject.Kind}
	}
	params := values.Map{"schema": schema}
	if !subject.IsZero() {
		params["subjectRef"] = subject.String()
	}
	return rs.Invoke(values.Command{Verb: "route.open", Args: values.Args{"view": view, "params": params}})
}

func nounExplorerSelection(rs values.RunState, args values.Args) (values.Page, values.Region, values.Ref) {
	page, region := rs.Screen().Top().Page().FocusedLeaf()
	if ref, ok := args.Ref("subject"); ok {
		return page, region, ref
	}
	for _, candidate := range page.Regions() {
		if row, ok := candidate.Selected(); ok && row.Kind() == nounExplorerSubjectKind {
			return page, region, nounExplorerTarget(row)
		}
	}
	ref, _ := values.Args(page.Route().Params).Ref("subjectRef")
	return page, region, ref
}

func (p *Prototype) stepNounExplorerToggleMode(rs values.RunState, args values.Args) values.RunState {
	page, region, subject := nounExplorerSelection(rs, args)
	route := page.Route()
	if !values.Args(route.Params).Bool("schema", true) {
		noun := values.Ref{Kind: "noun", ID: subject.Kind}
		route = nounExplorerRoute(route, values.Map{"schema": true, "subjectRef": noun.String(), "pathTarget": nil})
		return p.reloadNounExplorer(rs, region, route)
	}
	graph, err := p.captureNounGraph()
	if err != nil {
		return rs.Fail(err)
	}
	all := p.nounExplorerRows(nounExplorerSubjectKind, graph.subjects(false))
	items := values.NewRecordSet(slices.DeleteFunc(all.Items(), func(row values.Record) bool {
		return nounExplorerTarget(row).Kind != subject.ID
	}), nil)
	if items.Empty() {
		items = all
	}
	return p.openRecordPicker(rs, args.String("picker", "modal.picker"), values.Map{
		"title": "Choose an instance", "items": items,
	}, func(state values.RunState, picked values.Record) values.RunState {
		route := nounExplorerRoute(route, values.Map{"schema": false, "subjectRef": nounExplorerTarget(picked).String(), "pathTarget": nil})
		return p.reloadNounExplorer(state.WithScreen(state.Screen().Pop()), region, route)
	})
}

func (p *Prototype) stepNounExplorerPickScope(rs values.RunState, args values.Args) values.RunState {
	page, region, subject := nounExplorerSelection(rs, args)
	route := page.Route()
	choices, _ := route.Params["scopeChoices"].([]any)
	rows := make([]values.Map, 0, len(choices))
	for _, raw := range choices {
		if choice, ok := raw.(map[string]any); ok {
			rows = append(rows, choice)
		}
	}
	return p.openRecordPicker(rs, args.String("picker", "modal.picker"), values.Map{
		"title": "Choose connections view", "items": rows,
	}, func(state values.RunState, picked values.Record) values.RunState {
		route := nounExplorerRoute(route, values.Map{"scope": picked.Field("scope").DisplayText(), "subjectRef": subject.String()})
		return p.reloadNounExplorer(state.WithScreen(state.Screen().Pop()), region, route)
	})
}

func (p *Prototype) stepNounExplorerOpenTarget(rs values.RunState, args values.Args) values.RunState {
	page, region := rs.Screen().Top().Page().FocusedLeaf()
	ref, explicit := args.Ref("ref")
	if !explicit {
		row, ok := region.Selected()
		if !ok {
			return rs
		}
		ref = nounExplorerTarget(row)
	}
	rec, err := p.reader.Load(ref)
	if err != nil && !explicit {
		graph, graphErr := p.captureNounGraph()
		if graphErr != nil {
			return rs.Fail(graphErr)
		}
		var found bool
		if rec, found = graph.subjectRecord(ref, values.Args(page.Route().Params).Bool("schema", true)); !found {
			return rs.Invoke(values.Command{Verb: "page.focusFollower"})
		}
		return p.stepRouteOpen(rs.WithSubject(rec), values.Args{"subject": rec})
	} else if err != nil {
		return rs.Fail(err)
	}
	return p.stepRouteOpen(rs.WithSubject(rec), values.Args{"subject": rec, "behaviorSlot": "open"})
}

func (p *Prototype) stepNounExplorerCompare(rs values.RunState, args values.Args) values.RunState {
	page, region := rs.Screen().Top().Page().FocusedLeaf()
	picked, ok := region.Selected()
	if !ok {
		return rs.Fail(fmt.Errorf("select a row to compare"))
	}
	graph, err := p.captureNounGraph()
	if err != nil {
		return rs.Fail(err)
	}
	left := picked
	leftSchema := picked.Kind() == nounExplorerSubjectKind && values.Args(page.Route().Params).Bool("schema", true)
	if picked.Kind() == nounExplorerSubjectKind {
		if record, ok := graph.subjectRecord(nounExplorerTarget(picked), leftSchema); ok {
			left = record
		}
	}
	var choices []values.Record
	for _, candidate := range page.Regions() {
		if candidate.Kind() != values.RegionList {
			continue
		}
		for _, row := range candidate.Nav().Items().Items() {
			if row.Kind() != nounExplorerSubjectKind {
				choices = append(choices, row)
			}
		}
	}
	for _, schema := range []bool{true, false} {
		subjects := p.nounExplorerRows(nounExplorerSubjectKind, graph.subjects(schema))
		for _, row := range subjects.Items() {
			ref, props := row.Ref(), row.Raw()
			props["schema"] = schema
			props["description"] = nounExplorerTarget(row).String()
			if schema {
				ref.ID = "schema/" + ref.ID
				props["description"] = "Schema · " + nounExplorerTarget(row).String()
			}
			choices = append(choices, values.NewRecord(ref, row.Schema(), props, nil, nil))
		}
	}
	return p.openRecordPicker(rs, args.String("picker", "modal.picker"), values.Map{
		"title": "Compare " + left.HumanTitle() + " with", "items": values.NewRecordSet(choices, nil),
	}, func(state values.RunState, other values.Record) values.RunState {
		right, rightSchema := other, false
		if other.Kind() == nounExplorerSubjectKind {
			rightSchema = values.Args(other.Raw()).Bool("schema", false)
			if record, ok := graph.subjectRecord(nounExplorerTarget(other), rightSchema); ok {
				right = record
			}
		}
		return state.Invoke(values.Command{Verb: "crossref.open", Args: values.Args{
			"a": left, "b": right, "schemas": leftSchema && rightSchema, "view": args.String("compareView", "crossref"), "replacePicker": true,
		}})
	})
}

func (p *Prototype) stepNounShortestPath(rs values.RunState, args values.Args) values.RunState {
	page, region, from := nounExplorerSelection(rs, args)
	route := page.Route()
	if supplied, ok := args.Ref("from"); ok {
		from = supplied
	} else if from.IsZero() {
		if focused, ok := region.Selected(); ok {
			from = nounExplorerTarget(focused)
		} else {
			from = page.Record().Ref()
		}
	}
	schema := args.Bool("schema", values.Args(route.Params).Bool("schema", from.IsZero() || from.Kind == "noun"))
	if from.IsZero() {
		graph, err := p.captureNounGraph()
		if err != nil {
			return rs.Fail(err)
		}
		return p.openRecordPicker(rs, args.String("picker", "modal.picker"), values.Map{
			"title": "Choose a path source",
			"items": p.nounExplorerRows(nounExplorerSubjectKind, graph.subjects(schema)),
		}, func(state values.RunState, picked values.Record) values.RunState {
			params := make(values.Args, len(args)+2)
			maps.Copy(params, args)
			params["from"] = nounExplorerTarget(picked)
			params["schema"] = schema
			return state.WithScreen(state.Screen().Pop()).Invoke(values.Command{Verb: "nounGraph.findPaths", Args: params})
		})
	}
	if schema && from.Kind != "noun" {
		from = values.Ref{Kind: "noun", ID: from.Kind}
	}
	pathView := args.String("view", "")
	show := func(state values.RunState, to values.Ref) values.RunState {
		route := nounExplorerRoute(route, values.Map{"subjectRef": from.String(), "pathTarget": to.String(), "schema": schema, "scope": "paths"})
		if pathView != "" && route.View != pathView {
			return state.Invoke(values.Command{Verb: "route.open", Args: values.Args{"view": pathView, "params": route.Params}})
		}
		return p.reloadNounExplorer(state, region, route)
	}
	if to, ok := args.Ref("to"); ok {
		return show(rs, to)
	}
	graph, err := p.captureNounGraph()
	if err != nil {
		return rs.Fail(err)
	}
	return p.openRecordPicker(rs, args.String("picker", "modal.picker"), values.Map{
		"title": "Find shortest paths from " + from.String(),
		"items": p.nounExplorerRows(nounExplorerSubjectKind, graph.subjects(schema)),
	}, func(state values.RunState, picked values.Record) values.RunState {
		return show(state.WithScreen(state.Screen().Pop()), nounExplorerTarget(picked))
	})
}

func nounExplorerRoute(route values.Route, changes values.Map) values.Route {
	params := make(values.Map, len(route.Params)+len(changes))
	maps.Copy(params, route.Params)
	maps.Copy(params, changes)
	route.Params = params
	return route
}

func (p *Prototype) reloadNounExplorer(rs values.RunState, region values.Region, route values.Route) values.RunState {
	screen, err := rs.Screen().ReloadRegionRoute(region.ID(), route)
	if err != nil {
		return rs.Fail(err)
	}
	_, id, _ := strings.Cut(region.ID(), "/")
	return rs.WithScreen(screen.FocusRegion(route.Key() + "/" + id))
}
