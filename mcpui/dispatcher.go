package mcpui

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"maps"
	"strconv"
	"strings"
	"sync"

	"ofam.dev/mtm-next/data"
	"ofam.dev/ochazuke/core"
)

//go:embed tools.json
var toolsJSON []byte

const (
	argOver      = "over"
	argOverDepth = "overDepth"
)

type toolDef struct {
	Name              string            `json:"name"`
	Group             string            `json:"group"`
	Adapter           string            `json:"adapter"`
	Description       string            `json:"description"`
	InputSchema       map[string]any    `json:"inputSchema"`
	With              map[string]any    `json:"with,omitempty"`
	Context           []string          `json:"context,omitempty"`
	Over              bool              `json:"over,omitempty"`
	Creates           []string          `json:"creates,omitempty"`
	ChoicesFrom       map[string]string `json:"choicesFrom,omitempty"`
	SkipSchemaRefresh bool              `json:"skipSchemaRefresh,omitempty"`
}

var (
	catalogOnce   sync.Once
	catalogDefs   []toolDef
	catalogByName map[string]toolDef
)

func loadToolCatalog() ([]toolDef, map[string]toolDef) {
	catalogOnce.Do(func() {
		var defs []toolDef
		if err := json.Unmarshal(toolsJSON, &defs); err != nil {
			panic("mcpui: invalid embedded tools.json: " + err.Error())
		}
		byName := make(map[string]toolDef, len(defs))
		for i := range defs {
			normalizeSchemaMap(defs[i].InputSchema)
			byName[defs[i].Name] = defs[i]
		}
		catalogDefs = defs
		catalogByName = byName
	})
	return catalogDefs, catalogByName
}

func normalizeSchemaMap(m map[string]any) {
	for k, v := range m {
		switch tv := v.(type) {
		case map[string]any:
			normalizeSchemaMap(tv)
		case []any:
			if ss, ok := toStringSlice(tv); ok {
				m[k] = ss
			} else {
				for _, item := range tv {
					if im, ok := item.(map[string]any); ok {
						normalizeSchemaMap(im)
					}
				}
			}
		}
	}
}

func toStringSlice(xs []any) ([]string, bool) {
	out := make([]string, len(xs))
	for i, x := range xs {
		s, ok := x.(string)
		if !ok {
			return nil, false
		}
		out[i] = s
	}
	return out, true
}

// AdapterFunc runs one registered MCP tool adapter with decoded-ready JSON arguments.
type AdapterFunc func(ctx context.Context, raw json.RawMessage) (any, error)

// Typed adapts a strongly-typed handler into an AdapterFunc using strict JSON decoding.
func Typed[A, R any](fn func(context.Context, A) (R, error)) AdapterFunc {
	return func(ctx context.Context, raw json.RawMessage) (any, error) {
		var args A
		if err := decodeArgs(raw, &args); err != nil {
			return nil, err
		}
		return fn(ctx, args)
	}
}

const ctxActor contextKey = "mtm_actor"

// WithActor binds the calling core.Actor into ctx.
func WithActor(ctx context.Context, actor core.Actor) context.Context {
	return context.WithValue(ctx, ctxActor, actor)
}

// ActorFromContext returns the core.Actor bound into ctx, if any.
func ActorFromContext(ctx context.Context) core.Actor {
	if ctx == nil {
		return core.Actor{}
	}
	v, _ := ctx.Value(ctxActor).(core.Actor)
	return v
}

func callActor(ctx context.Context, by string) core.Actor {
	return agentActor(ActorFromContext(ctx), by)
}

// OverMemberResult is one member's run of a tool called with over.
type OverMemberResult struct {
	Ref    string `json:"ref"`
	Result any    `json:"result,omitempty"`
	Error  string `json:"error,omitempty"`
}

// OverResult is what a tool called with over answers.
type OverResult struct {
	Over    any                `json:"over"`
	Tool    string             `json:"tool"`
	Done    int                `json:"done"`
	Failed  int                `json:"failed"`
	Results []OverMemberResult `json:"results"`
}

// Dispatcher routes MCP tool listing and execution from declarative tools.json definitions.
type Dispatcher struct {
	defs           []toolDef
	byName         map[string]toolDef
	adapters       map[string]AdapterFunc
	store          func() *data.Store
	getenv         func(context.Context) func(string) string
	activeTurn     func(string) string
	refreshSchemas func()
	groupEnabled   func(string) bool
}

// NewDispatcher creates a Dispatcher backed by the embedded tools.json catalog.
func NewDispatcher() *Dispatcher {
	defs, byName := loadToolCatalog()
	return &Dispatcher{
		defs:     defs,
		byName:   byName,
		adapters: make(map[string]AdapterFunc, len(defs)),
	}
}

// Register binds an adapter key from tools.json to its handler function.
func (d *Dispatcher) Register(adapter string, fn AdapterFunc) {
	d.adapters[adapter] = fn
}

// ToolSpecs returns the ordered MCP ToolSpecs for all enabled groups,
// hydrating any dynamic choicesFrom enums against the store.
func (d *Dispatcher) ToolSpecs() []ToolSpec {
	var st *data.Store
	if d.store != nil {
		st = d.store()
	}
	out := make([]ToolSpec, 0, len(d.defs))
	for _, def := range d.defs {
		if d.groupEnabled != nil && !d.groupEnabled(def.Group) {
			continue
		}
		out = append(out, hydrateSpec(def, st))
	}
	return out
}

// HasTool reports whether name is an enabled tool in the catalog.
func (d *Dispatcher) HasTool(name string) bool {
	def, ok := d.byName[name]
	if !ok {
		return false
	}
	return d.groupEnabled == nil || d.groupEnabled(def.Group)
}

// Call executes one tool through the declarative pipeline:
// normalize args -> schema refresh -> over batching -> context defaults ->
// static with merge -> adapter invocation -> turn provenance linking.
func (d *Dispatcher) Call(ctx context.Context, actor core.Actor, name string, raw json.RawMessage) (any, error) {
	raw = normalizeRawArgs(raw)
	def, ok := d.byName[name]
	if !ok || (d.groupEnabled != nil && !d.groupEnabled(def.Group)) {
		return nil, fmt.Errorf("mcpui: unknown tool %q", name)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !def.SkipSchemaRefresh && d.refreshSchemas != nil {
		d.refreshSchemas()
	}
	ctx = WithActor(ctx, actor)
	if def.Over {
		if args, over, hasOver := overArgs(raw); hasOver {
			return d.callOver(ctx, actor, def, args, over)
		}
	}
	return d.callOne(ctx, actor, def, raw)
}

func (d *Dispatcher) callOne(ctx context.Context, actor core.Actor, def toolDef, raw json.RawMessage) (any, error) {
	var getenv func(string) string
	if d.getenv != nil {
		getenv = d.getenv(ctx)
	}
	var st *data.Store
	if d.store != nil {
		st = d.store()
	}
	if len(def.Context) > 0 && getenv != nil {
		raw = applyContextDefaults(st, getenv, def.Context, raw)
	}
	callRaw := raw
	if len(def.With) > 0 {
		var err error
		callRaw, err = mergeWithArgs(def, raw)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", def.Name, err)
		}
	}
	fn, ok := d.adapters[def.Adapter]
	if !ok {
		return nil, fmt.Errorf("mcpui: no adapter %q for tool %q", def.Adapter, def.Name)
	}
	out, err := fn(ctx, callRaw)
	if err != nil {
		if !strings.HasPrefix(err.Error(), def.Name+":") {
			err = fmt.Errorf("%s: %w", def.Name, err)
		}
		return nil, err
	}
	if len(def.Creates) > 0 {
		d.linkCreatedToTurn(ctx, actor, def, raw, out, st, getenv)
	}
	return out, nil
}

func (d *Dispatcher) callOver(ctx context.Context, actor core.Actor, def toolDef, args map[string]any, over any) (any, error) {
	var st *data.Store
	if d.store != nil {
		st = d.store()
	}
	if st == nil {
		return nil, fmt.Errorf("%s: over requires a store", def.Name)
	}
	depth := 1
	if v, ok := args[argOverDepth]; ok {
		if n, err := strconv.Atoi(strings.TrimSpace(data.Text(v))); err == nil {
			depth = n
		}
	}
	members, err := st.OverRefs(over, depth)
	if err != nil {
		return nil, err
	}
	delete(args, argOver)
	delete(args, argOverDepth)
	out := OverResult{Over: over, Tool: def.Name, Results: []OverMemberResult{}}
	for _, ref := range members {
		args["kind"], args["id"] = ref.Kind, ref.ID
		raw, err := json.Marshal(args)
		if err != nil {
			return nil, err
		}
		res := OverMemberResult{Ref: data.RefText(ref)}
		if v, err := d.callOne(ctx, actor, def, raw); err != nil {
			res.Error = err.Error()
			out.Failed++
		} else {
			res.Result = v
			out.Done++
		}
		out.Results = append(out.Results, res)
	}
	return out, nil
}

func overArgs(raw json.RawMessage) (map[string]any, any, bool) {
	if !strings.Contains(string(raw), `"`+argOver+`"`) {
		return nil, nil, false
	}
	var args map[string]any
	if err := json.Unmarshal(raw, &args); err != nil {
		return nil, nil, false
	}
	over, ok := args[argOver]
	return args, over, ok
}

func mergeWithArgs(def toolDef, raw json.RawMessage) (json.RawMessage, error) {
	args := map[string]json.RawMessage{}
	if len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, &args); err != nil {
			return raw, nil // let decodeArgs report the exact error
		}
	}
	if args == nil {
		args = map[string]json.RawMessage{}
	}
	declared, _ := def.InputSchema["properties"].(map[string]any)
	for k, v := range def.With {
		if _, given := args[k]; given {
			if _, ok := declared[k]; !ok {
				return nil, fmt.Errorf("invalid arguments: json: unknown field %q", k)
			}
		}
		b, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		args[k] = b
	}
	out, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	return out, nil
}

func applyContextDefaults(st *data.Store, getenv func(string) string, keys []string, raw json.RawMessage) json.RawMessage {
	if len(keys) == 0 || getenv == nil {
		return raw
	}
	pane, task := getenv(EnvPaneID), getenv(EnvTaskID)
	if task == "" && pane != "" && st != nil {
		if rec, err := st.Get(paneRef(pane)); err == nil {
			if ref, ok := rec.RefField("task"); ok {
				task = ref.ID
			}
		}
	}
	if pane == "" && task == "" {
		return raw
	}
	args := map[string]json.RawMessage{}
	if len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, &args); err != nil {
			return raw
		}
	}
	if args == nil {
		args = map[string]json.RawMessage{}
	}
	values := map[string]string{"pane": pane, "task": task}
	for _, key := range keys {
		value := values[key]
		if _, given := args[key]; given || value == "" {
			continue
		}
		args[key], _ = json.Marshal(value)
	}
	out, err := json.Marshal(args)
	if err != nil {
		return raw
	}
	return out
}

func (d *Dispatcher) linkCreatedToTurn(ctx context.Context, actor core.Actor, def toolDef, raw json.RawMessage, out any, st *data.Store, getenv func(string) string) {
	if d.activeTurn == nil || st == nil {
		return
	}
	paneID := turnPaneArg(raw)
	if paneID == "" && getenv != nil {
		paneID = getenv(EnvPaneID)
	}
	if paneID == "" {
		return
	}
	turnID := d.activeTurn(paneID)
	if turnID == "" {
		return
	}
	for _, ref := range extractCreatedRefs(out, def.Creates) {
		_ = data.LinkToTurn(st, ref, turnID, actor)
	}
}

func turnPaneArg(raw json.RawMessage) string {
	if len(bytes.TrimSpace(raw)) == 0 {
		return ""
	}
	var args struct {
		Pane string `json:"pane"`
	}
	if err := json.Unmarshal(raw, &args); err != nil {
		return ""
	}
	return strings.TrimPrefix(strings.TrimSpace(args.Pane), data.KindPane+":")
}

func extractCreatedRefs(out any, paths []string) []core.Ref {
	if out == nil || len(paths) == 0 {
		return nil
	}
	b, err := json.Marshal(out)
	if err != nil {
		return nil
	}
	var fields map[string]json.RawMessage
	var refs []core.Ref
	for _, path := range paths {
		var raw json.RawMessage
		if path == "." {
			raw = b
		} else {
			if fields == nil {
				if err := json.Unmarshal(b, &fields); err != nil {
					return nil
				}
			}
			raw = fields[path]
		}
		if len(raw) == 0 {
			continue
		}
		var ref core.Ref
		if err := json.Unmarshal(raw, &ref); err == nil && ref.Kind != "" && ref.ID != "" {
			refs = append(refs, ref)
		}
	}
	return refs
}

func hydrateSpec(def toolDef, st *data.Store) ToolSpec {
	schema := def.InputSchema
	if len(def.ChoicesFrom) > 0 && st != nil {
		var clonedProps map[string]any
		if origProps, ok := schema["properties"].(map[string]any); ok {
			for propName, source := range def.ChoicesFrom {
				vals := resolveChoicesFrom(st, source)
				if len(vals) == 0 {
					continue
				}
				propMap, ok := origProps[propName].(map[string]any)
				if !ok {
					continue
				}
				if clonedProps == nil {
					schema = maps.Clone(schema)
					clonedProps = maps.Clone(origProps)
					schema["properties"] = clonedProps
				}
				pm := maps.Clone(propMap)
				pm["enum"] = vals
				clonedProps[propName] = pm
			}
		}
	}
	return ToolSpec{
		Name:        def.Name,
		Description: def.Description,
		InputSchema: schema,
	}
}

func resolveChoicesFrom(st *data.Store, source string) []string {
	spec, ok := strings.CutPrefix(source, "schema:")
	if !ok {
		return nil
	}
	kind, colName, ok := strings.Cut(spec, ".")
	if !ok {
		return nil
	}
	schema, ok := st.Registry().Get(kind)
	if !ok {
		return nil
	}
	col, ok := schema.StatusColumn(colName)
	if !ok {
		return nil
	}
	return col.Names()
}

func toolSpecsForGroup(group string, st *data.Store) []ToolSpec {
	defs, _ := loadToolCatalog()
	var out []ToolSpec
	for _, def := range defs {
		if def.Group == group {
			out = append(out, hydrateSpec(def, st))
		}
	}
	return out
}
