package subsystems

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"sort"

	"ofam.dev/mtm-next/subsystems/values"
)

func (p *Prototype) stepDataExtract(rs values.RunState, args values.Args) values.RunState {
	req := ContextExtractRequest{ContentAdapter: true, Target: args.String("target", ""), Pane: callPaneID(rs, args, "pane"), Task: callTaskID(rs, args, "task"), Project: args.String("project", ""), Depth: args.Int("depth", 2), DryRun: args.Bool("dryRun", true), ForceHydrate: args.Bool("forceHydrate", false), TagContext: args.Bool("tagContext", false), ActorID: callActorID(rs, args)}
	if raw, ok := args["selectedKeys"]; ok && raw != nil {
		req.SelectedKeys = args.Strings("selectedKeys")
		if req.SelectedKeys == nil {
			req.SelectedKeys = []string{}
		}
	}
	if raw, ok := args["preview"]; ok && raw != nil {
		body, err := json.Marshal(raw)
		if err != nil {
			return rs.Fail(err)
		}
		if err = json.Unmarshal(body, &req.Preview); err != nil {
			return rs.Fail(err)
		}
	}
	req.Task = p.inheritPaneTask(req.Pane, req.Task)
	result, err := p.extractContent(req)
	return rs.WithValue("", toValuesMap(result)).Fail(err)
}

func (p *Prototype) extractContent(req ContextExtractRequest) (ContextExtractResult, error) {
	bridge := p.contextBridge()
	if bridge == nil {
		return ContextExtractResult{}, errors.New("content extraction host bridge is unavailable")
	}
	return bridge.ExtractContext(context.Background(), req)
}

func (p *Prototype) stepExtractContext(rs values.RunState, args values.Args) values.RunState {
	ref, ok := args.Ref("ref")
	if !ok {
		_, region := rs.Screen().Top().Page().FocusedLeaf()
		if rec, selected := region.Selected(); selected {
			ref, ok = rec.Ref(), true
		}
	}
	if !ok {
		if active := rs.Screen().ActiveRoute().Ref; active != nil {
			ref, ok = *active, true
		}
	}
	if !ok || ref.ID == "" {
		return rs.Fail(errors.New("select a record to extract"))
	}
	req := ContextExtractRequest{ContentAdapter: true, Target: ref.String(), Depth: 2, DryRun: true, Pane: callPaneID(rs, args, "pane"), Task: callTaskID(rs, args, "task"), Project: args.String("project", ""), ActorID: callActorID(rs, args)}
	scope := rs.Screen().Top().Page().WorkspaceScope()
	if scope.Kind == "task" && req.Task == "" {
		req.Task = scope.ID
	}
	if scope.Kind == "project" && req.Project == "" {
		req.Project = scope.ID
	}
	return p.openExtractPreview(rs, req, nil, false)
}

func (p *Prototype) openExtractPreview(rs values.RunState, req ContextExtractRequest, selected values.Map, replace bool) values.RunState {
	result, err := p.extractContent(req)
	if err != nil {
		return rs.Fail(err)
	}
	rows := extractCandidateRows(result.Adapter, 0, "")
	if selected == nil {
		selected = values.Map{}
	} else {
		selected = maps.Clone(selected)
	}
	for _, row := range rows {
		key := values.Args(row).String("key", "")
		if _, ok := selected[key]; !ok {
			selected[key] = true
		}
	}
	params := values.Map{"items": rows}
	page, err := p.openPageForScreen(values.Route{View: "extract_context", Params: params})
	if err != nil {
		return rs.Fail(err)
	}
	state := values.Map{"extractRequest": toValuesMap(req), "extractPreview": result.Adapter, "extractSelected": selected, "extractRows": rows}
	_, candidateRegion := page.FocusedLeaf()
	page = page.UpdateRegion(candidateRegion.ID(), func(region values.Region) values.Region { return region.WithViewParams(state) })
	screen := rs.Screen()
	if replace {
		screen = screen.Pop()
	}
	return rs.WithScreen(screen.Push(page))
}

func extractCandidateRows(preview values.Map, depth int, prefix string) []values.Map {
	var rows []values.Map
	props := extractMap(preview["props"])
	keys := make([]string, 0, len(props))
	for key := range props {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, name := range keys {
		rows = append(rows, values.Map{"key": prefix + "prop:" + name, "title": "Props · " + name, "value": props[name], "depth": depth})
	}
	for _, raw := range extractList(preview["relations"]) {
		rel := extractMap(raw)
		key := values.Args(rel).String("key", "")
		rows = append(rows, values.Map{"key": key, "title": "Relations · " + values.Args(rel).String("relation", "") + " → " + values.Args(rel).String("targetKind", ""), "value": rel["props"], "depth": depth})
		output := maps.Clone(extractMap(rel["output"]))
		if output == nil {
			output = values.Map{}
		}
		childProps := maps.Clone(extractMap(rel["props"]))
		if childProps == nil {
			childProps = values.Map{}
		}
		maps.Copy(childProps, extractMap(output["props"]))
		output["props"] = childProps
		rows = append(rows, extractCandidateRows(output, depth+1, key+"/")...)
	}
	return rows
}
func extractMap(raw any) values.Map {
	switch v := raw.(type) {
	case values.Map:
		return v
	}
	return nil
}
func extractList(raw any) []any {
	switch v := raw.(type) {
	case []any:
		return v
	case []values.Map:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = item
		}
		return out
	}
	return nil
}

func extractState(rs values.RunState) (values.Region, values.Map, ContextExtractRequest, error) {
	_, region := rs.Screen().Top().Page().FocusedLeaf()
	params := region.ViewParams()
	raw, err := json.Marshal(params["extractRequest"])
	var req ContextExtractRequest
	if err == nil {
		err = json.Unmarshal(raw, &req)
	}
	if err == nil && req.Target == "" {
		err = errors.New("no extraction preview is open")
	}
	return region, params, req, err
}
func (p *Prototype) stepExtractContextToggleItem(rs values.RunState, args values.Args) values.RunState {
	region, params, _, err := extractState(rs)
	if err != nil {
		return rs.Fail(err)
	}
	key := args.String("key", "")
	if key == "" {
		if rec, ok := region.Selected(); ok {
			key = rec.Field("key").DisplayText()
		}
	}
	selected := maps.Clone(extractMap(params["extractSelected"]))
	if _, ok := selected[key]; !ok {
		return rs.Fail(fmt.Errorf("unknown candidate %q", key))
	}
	selected[key] = !values.Args(selected).Bool(key, false)
	return rs.WithScreen(rs.Screen().UpdateFocusedRegion(func(r values.Region) values.Region { return r.WithViewParams(values.Map{"extractSelected": selected}) }))
}
func (p *Prototype) stepExtractContextToggleDepth(rs values.RunState, _ values.Args) values.RunState {
	_, params, req, err := extractState(rs)
	if err != nil {
		return rs.Fail(err)
	}
	if req.Depth == 1 {
		req.Depth = 2
	} else {
		req.Depth = 1
	}
	req.Preview = nil
	req.ForceHydrate = false
	return p.openExtractPreview(rs, req, extractMap(params["extractSelected"]), true)
}
func (p *Prototype) stepExtractContextToggleTag(rs values.RunState, _ values.Args) values.RunState {
	_, _, req, err := extractState(rs)
	if err != nil {
		return rs.Fail(err)
	}
	req.TagContext = !req.TagContext
	return rs.WithScreen(rs.Screen().UpdateFocusedRegion(func(r values.Region) values.Region {
		return r.WithViewParams(values.Map{"extractRequest": toValuesMap(req)})
	}))
}
func (p *Prototype) stepExtractContextRefresh(rs values.RunState, _ values.Args) values.RunState {
	_, params, req, err := extractState(rs)
	if err != nil {
		return rs.Fail(err)
	}
	req.Preview = nil
	req.ForceHydrate = true
	return p.openExtractPreview(rs, req, extractMap(params["extractSelected"]), true)
}
func (p *Prototype) stepExtractContextApply(rs values.RunState, _ values.Args) values.RunState {
	_, params, req, err := extractState(rs)
	if err != nil {
		return rs.Fail(err)
	}
	req.DryRun = false
	req.ForceHydrate = false
	req.Preview = extractMap(params["extractPreview"])
	req.SelectedKeys = []string{}
	for key, on := range extractMap(params["extractSelected"]) {
		if enabled, ok := on.(bool); ok && enabled {
			req.SelectedKeys = append(req.SelectedKeys, key)
		}
	}
	sort.Strings(req.SelectedKeys)
	result, err := p.extractContent(req)
	if err != nil {
		return rs.Fail(err)
	}
	return notify(rs.WithScreen(rs.Screen().Pop()).WithValue("", toValuesMap(result)), "Applied selected context candidates", "success")
}
