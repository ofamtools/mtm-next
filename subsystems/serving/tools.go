package serving

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
)

type tool struct {
	Name        string     `json:"name"`
	Description string     `json:"description"`
	InputSchema values.Map `json:"inputSchema"`
}

const contextArg = "contextRef"

type overResolver interface {
	OverRefs(over any, depth int) ([]values.Ref, error)
}

func (e *engine) listTools() []tool {
	verbs := e.catalog.Open().AllVerbs()
	seen := make(map[string]bool, len(verbs))
	out := make([]tool, 0, len(verbs))
	for _, spec := range verbs {
		seen[spec.ID] = true
		out = append(out, tool{Name: spec.ID, Description: spec.Description, InputSchema: inputSchema(spec)})
	}
	if _, listFn := e.getFallback(); listFn != nil {
		for _, fb := range listFn() {
			if seen[fb.Name] {
				continue
			}
			seen[fb.Name] = true
			out = append(out, tool{Name: fb.Name, Description: fb.Description, InputSchema: fb.InputSchema})
		}
	}
	slices.SortFunc(out, func(a, b tool) int { return cmp.Compare(a.Name, b.Name) })
	return out
}

func inputSchema(spec values.VerbSpec) values.Map {
	props := values.Map{}
	var required []string
	for _, param := range spec.Params {
		props[param.Name] = paramSchema(param)
		if param.Required {
			required = append(required, param.Name)
		}
	}
	if _, declared := props[contextArg]; !declared {
		props[contextArg] = refSchema("Optional record or registered instance to use as the focused subject")
	}
	schema := values.Map{"type": "object", "properties": props}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

func paramSchema(param values.ParamSpec) values.Map {
	schema := values.Map{"description": param.Description}
	switch param.Type {
	case "int":
		schema["type"] = "integer"
	case "float":
		schema["type"] = "number"
	case "bool":
		schema["type"] = "boolean"
	case "list":
		schema["type"] = "array"
	case "object":
		schema["type"] = "object"
	case "ref":
		schema = refSchema(param.Description)
	case "string", "duration", "path", "date", "time", "datetime", "enum":
		schema["type"] = "string"
	}
	if len(param.Enum) > 0 {
		schema["enum"] = param.Enum
	}
	return schema
}

func refSchema(description string) values.Map {
	return values.Map{"description": description, "anyOf": []values.Map{
		{"type": "string"},
		{"type": "object", "required": []string{"kind", "id"}, "properties": values.Map{
			"kind": values.Map{"type": "string"}, "id": values.Map{"type": "string"},
		}},
	}}
}

type callParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
	Context   any             `json:"context,omitempty"`
}

type toolContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type toolResult struct {
	Content    []toolContent `json:"content"`
	Structured values.Map    `json:"structuredContent,omitempty"`
	IsError    bool          `json:"isError,omitempty"`
}

func decodeCallArgs(raw json.RawMessage) (values.Args, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return values.Args{}, nil
	}
	var args values.Args
	if err := json.Unmarshal(trimmed, &args); err != nil {
		return nil, err
	}
	if args == nil {
		args = values.Args{}
	}
	return args, nil
}

func hasParam(spec values.VerbSpec, name string) bool {
	return slices.ContainsFunc(spec.Params, func(p values.ParamSpec) bool { return p.Name == name })
}

func (e *engine) callTool(ctx context.Context, meta CallContext, request callParams) (toolResult, *rpcError) {
	args, err := decodeCallArgs(request.Arguments)
	if err != nil {
		return toolResult{}, &rpcError{Code: -32602, Message: "Invalid tools/call arguments"}
	}
	spec, ok := e.catalog.Open().Verb(request.Name)
	if !ok {
		if res, handled := e.callFallback(ctx, meta, request); handled {
			return res, nil
		}
		return toolResult{}, &rpcError{Code: -32602, Message: fmt.Sprintf("Unknown tool %q", request.Name)}
	}
	if over, hasOver := args["over"]; hasOver && !hasParam(spec, "over") {
		return e.callToolOver(ctx, meta, spec, request, args, over)
	}
	return e.callToolOne(ctx, meta, spec, request, args)
}

func (e *engine) callToolOne(ctx context.Context, meta CallContext, spec values.VerbSpec, request callParams, rawArgs values.Args) (toolResult, *rpcError) {
	args := maps.Clone(rawArgs)
	if args == nil {
		args = values.Args{}
	}
	subject, supplied := takeContext(spec, request, args)
	screen, err := e.subjectScreen(subject, supplied)
	if err != nil {
		return toolFailure(err), nil
	}
	args[values.CallContextKey] = meta
	cmd := values.Command{Verb: request.Name, Args: args}
	eval := e.actions.Evaluate(values.CommandEvent{Command: cmd}, screen)
	run := e.actions.Execute(eval)
	if err := run.State().Err(); err != nil {
		if isMissingHandlerErr(err) {
			if res, handled := e.callFallback(ctx, meta, request); handled {
				return res, nil
			}
		}
		return toolFailure(err), nil
	}
	return toolOutput(run), nil
}

func (e *engine) callToolOver(ctx context.Context, meta CallContext, spec values.VerbSpec, request callParams, args values.Args, over any) (toolResult, *rpcError) {
	resolver, ok := e.records.(overResolver)
	if !ok {
		return toolFailure(fmt.Errorf("%s: over requires a store", request.Name)), nil
	}
	depth := overDepthArg(args["overDepth"])
	members, err := resolver.OverRefs(over, depth)
	if err != nil {
		return toolFailure(err), nil
	}
	base := maps.Clone(args)
	delete(base, "over")
	delete(base, "overDepth")
	results := make([]values.Map, 0, len(members))
	done, failed := 0, 0
	for _, ref := range members {
		itemArgs := maps.Clone(base)
		itemArgs["kind"] = ref.Kind
		itemArgs["id"] = ref.ID
		if hasParam(spec, "ref") && itemArgs["ref"] == nil {
			itemArgs["ref"] = ref.String()
		}
		if spec.SubjectParam != "" && itemArgs[spec.SubjectParam] == nil {
			itemArgs[spec.SubjectParam] = ref.String()
		}
		memberReq := callParams{Name: request.Name, Context: ref}
		res, rpcErr := e.callToolOne(ctx, meta, spec, memberReq, itemArgs)
		entry := values.Map{"ref": ref.String()}
		switch {
		case rpcErr != nil:
			entry["error"] = rpcErr.Message
			failed++
		case res.IsError:
			if len(res.Content) > 0 {
				entry["error"] = res.Content[0].Text
			} else {
				entry["error"] = "tool failed"
			}
			failed++
		default:
			if v, ok := res.Structured["result"]; ok {
				entry["result"] = v
			} else {
				entry["result"] = res.Structured
			}
			done++
		}
		results = append(results, entry)
	}
	out := values.Map{
		"over": over, "tool": request.Name,
		"done": done, "failed": failed, "results": results,
	}
	return encodeStructuredResult(out), nil
}

func overDepthArg(raw any) int {
	switch v := raw.(type) {
	case int:
		return v
	case float64:
		return int(v)
	case string:
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			return n
		}
	}
	return 1
}

func isMissingHandlerErr(err error) bool {
	return err != nil && strings.Contains(err.Error(), "actions: no live capability or global step for")
}

func (e *engine) callFallback(ctx context.Context, meta CallContext, request callParams) (toolResult, bool) {
	callFn, _ := e.getFallback()
	if callFn == nil {
		return toolResult{}, false
	}
	rawArgs := request.Arguments
	if trimmed := bytes.TrimSpace(rawArgs); len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		rawArgs = json.RawMessage("{}")
	}
	val, handled, err := callFn(ctx, meta, request.Name, rawArgs)
	if !handled {
		return toolResult{}, false
	}
	if err != nil {
		return toolFailure(err), true
	}
	return encodeFallbackResult(val), true
}

func encodeFallbackResult(val any) toolResult {
	encoded, err := json.Marshal(val)
	if err != nil {
		return toolFailure(err)
	}
	var decoded any
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		return toolFailure(err)
	}
	structured, ok := decoded.(map[string]any)
	if !ok {
		structured = values.Map{"result": decoded}
		encoded, _ = json.Marshal(structured)
	}
	return toolResult{Content: []toolContent{{Type: "text", Text: string(encoded)}}, Structured: structured}
}

func encodeStructuredResult(out values.Map) toolResult {
	encoded, err := json.Marshal(out)
	if err != nil {
		return toolFailure(err)
	}
	return toolResult{Content: []toolContent{{Type: "text", Text: string(encoded)}}, Structured: out}
}

func toolFailure(err error) toolResult {
	return toolResult{IsError: true, Content: []toolContent{{Type: "text", Text: err.Error()}}}
}

func toolOutput(run values.ActionRun) toolResult {
	fields := make(values.Map)
	for key, value := range run.State().Values() {
		if key == values.CallContextKey {
			continue
		}
		fields[key] = projectValue(value)
	}
	out := values.Map{
		"completed": run.Completed(), "values": fields, "steps": run.Steps(),
		"effects": run.Effects(), "screen": projectScreen(run.Screen()),
	}
	if prev, ok := fields["$prev"]; ok {
		out["result"] = prev
		mergeTopLevel(out, prev)
	}
	return encodeStructuredResult(out)
}

func mergeTopLevel(out values.Map, prev any) {
	if m, ok := prev.(values.Map); ok {
		for k, v := range m {
			out[k] = v
		}
	}
}

// takeContext uses transport-level context when supplied. Otherwise it
// accepts argument shorthands that do not overlap the verb's parameters.
func takeContext(spec values.VerbSpec, request callParams, args values.Args) (any, bool) {
	if request.Context != nil {
		return request.Context, true
	}
	for _, alias := range []string{contextArg, "subject", "ref"} {
		target, supplied := args[alias]
		declared := hasParam(spec, alias)
		if supplied && !declared {
			delete(args, alias)
			return target, true
		}
	}
	return nil, false
}

func (e *engine) subjectScreen(subject any, supplied bool) (values.Screen, error) {
	if !supplied {
		return values.Screen{}, nil
	}
	ref, valid := (values.Args{contextArg: subject}).Ref(contextArg)
	if !valid {
		return values.Screen{}, fmt.Errorf("subject must be a record or instance reference")
	}
	if inst, ok := e.registry.Get(ref); ok {
		if _, stored := inst.(values.Record); !stored {
			return mountInstance(inst)
		}
	}
	record, err := e.records.Load(ref)
	if err != nil {
		return values.Screen{}, err
	}
	return mountInstance(record)
}

func mountInstance(inst values.Instance) (values.Screen, error) {
	switch value := inst.(type) {
	case values.Screen:
		return value, nil
	case values.Page:
		return values.NewScreen(value, "", values.Size{}), nil
	case values.Region:
		return mountSubject(values.Record{}, value), nil
	case values.TextInput:
		region := values.NewRegion(values.RegionSpec{ID: value.ID(), Kind: values.RegionForm, Input: &value})
		return mountSubject(values.Record{}, region), nil
	case values.Record:
		return mountSubject(value), nil
	default:
		return values.Screen{}, fmt.Errorf("cannot mount context for %s", inst.Ref())
	}
}

func mountSubject(record values.Record, regions ...values.Region) values.Screen {
	page := values.NewPage(values.PageSpec{ID: "subject", Record: record, Regions: regions})
	return values.NewScreen(page, "", values.Size{})
}
