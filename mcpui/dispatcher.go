package mcpui

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"strconv"
	"strings"
	"sync"

	"ofam.dev/mtm-next/data"
	agentcfg "ofam.dev/mtm-next/internal/config"
	"ofam.dev/ochazuke/core"
)

//go:embed tools.json
var toolsJSON []byte

const (
	argOver      = "over"
	argOverDepth = "overDepth"
	ctxActor     = contextKey("mtm_actor")
	ctxCallState = contextKey("mtm_call_state")
)

type (
	callState struct {
		getenv       func(string) string
		configDir    string
		capturedText func(context.Context, core.Ref) (string, bool)
	}
	toolDef struct {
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
	AdapterFunc      func(ctx context.Context, raw json.RawMessage) (any, error)
	OverMemberResult struct {
		Ref    string `json:"ref"`
		Result any    `json:"result,omitempty"`
		Error  string `json:"error,omitempty"`
	}
	OverResult struct {
		Over    any                `json:"over"`
		Tool    string             `json:"tool"`
		Done    int                `json:"done"`
		Failed  int                `json:"failed"`
		Results []OverMemberResult `json:"results"`
	}
	Dispatcher struct {
		defs           []toolDef
		byName         map[string]toolDef
		adapters       map[string]AdapterFunc
		store          func() *data.Store
		callState      func(context.Context) callState
		activeTurn     func(string) string
		refreshSchemas func()
		groupEnabled   func(string) bool
	}
)

var (
	catalogOnce   sync.Once
	catalogDefs   []toolDef
	catalogByName map[string]toolDef
)

func getCallState(ctx context.Context) (cs callState) {
	if ctx != nil {
		cs, _ = ctx.Value(ctxCallState).(callState)
	}
	return cs
}

func resolveEnv(ctx context.Context, local func(string) string, name string) string {
	if name == EnvPaneID && PaneIDFromContext(ctx) != "" {
		return PaneIDFromContext(ctx)
	}
	if name == EnvTaskID && TaskIDFromContext(ctx) != "" {
		return TaskIDFromContext(ctx)
	}
	if local != nil {
		return local(name)
	}
	if fn := getCallState(ctx).getenv; fn != nil {
		return fn(name)
	}
	return os.Getenv(name)
}

func resolveConfigDir(ctx context.Context, local string, localEnv func(string) string) string {
	if local != "" {
		return local
	}
	if dir := getCallState(ctx).configDir; dir != "" {
		return dir
	}
	return agentcfg.ConfigDir(func(k string) string { return resolveEnv(ctx, localEnv, k) })
}

func loadToolCatalog() ([]toolDef, map[string]toolDef) {
	catalogOnce.Do(func() {
		if err := json.Unmarshal(toolsJSON, &catalogDefs); err != nil {
			panic("mcpui: invalid embedded tools.json: " + err.Error())
		}
		catalogByName = make(map[string]toolDef, len(catalogDefs))
		for i := range catalogDefs {
			normalizeSchemaMap(catalogDefs[i].InputSchema)
			catalogByName[catalogDefs[i].Name] = catalogDefs[i]
		}
	})
	return catalogDefs, catalogByName
}

func normalizeSchemaMap(m map[string]any) {
	for k, v := range m {
		switch tv := v.(type) {
		case map[string]any:
			normalizeSchemaMap(tv)
		case []any:
			ss, allStr := make([]string, len(tv)), true
			for i, item := range tv {
				if s, ok := item.(string); ok {
					ss[i] = s
				} else {
					allStr = false
					if im, ok := item.(map[string]any); ok {
						normalizeSchemaMap(im)
					}
				}
			}
			if allStr {
				m[k] = ss
			}
		}
	}
}

func Typed[A, R any](fn func(context.Context, A) (R, error)) AdapterFunc {
	return func(ctx context.Context, raw json.RawMessage) (any, error) {
		var args A
		if err := decodeArgs(raw, &args); err != nil {
			return nil, err
		}
		return fn(ctx, args)
	}
}

func reg[A, R any](d *Dispatcher, name string, fn func(context.Context, A) (R, error)) {
	d.Register(name, Typed(fn))
}
func regFn[A, R any](d *Dispatcher, name string, fn func(A) (R, error)) {
	d.Register(name, Typed(func(_ context.Context, a A) (R, error) { return fn(a) }))
}
func regAct[A, R any](d *Dispatcher, name string, fn func(core.Actor, A) (R, error)) {
	d.Register(name, Typed(func(ctx context.Context, a A) (R, error) { return fn(ActorFromContext(ctx), a) }))
}
func regCtxAct[A, R any](d *Dispatcher, name string, fn func(context.Context, core.Actor, A) (R, error)) {
	d.Register(name, Typed(func(ctx context.Context, a A) (R, error) { return fn(ctx, ActorFromContext(ctx), a) }))
}
func regAgent[A, R any](d *Dispatcher, name string, fn func(core.Actor, A) (R, error)) {
	regCtxAgent(d, name, func(_ context.Context, act core.Actor, a A) (R, error) { return fn(act, a) })
}
func regCtxAgent[A, R any](d *Dispatcher, name string, fn func(context.Context, core.Actor, A) (R, error)) {
	d.Register(name, func(ctx context.Context, raw json.RawMessage) (any, error) {
		var a A
		if err := decodeArgs(raw, &a); err != nil {
			return nil, err
		}
		return fn(ctx, callActor(ctx, rawStringField(raw, "by")), a)
	})
}

func decodeRawMap(raw json.RawMessage) (map[string]json.RawMessage, error) {
	args := map[string]json.RawMessage{}
	if len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, &args); err != nil {
			return nil, err
		}
	}
	if args == nil {
		args = map[string]json.RawMessage{}
	}
	return args, nil
}

func rawStringField(raw json.RawMessage, key string) (s string) {
	if m, err := decodeRawMap(raw); err == nil {
		_ = json.Unmarshal(m[key], &s)
	}
	return s
}

func WithActor(ctx context.Context, actor core.Actor) context.Context {
	return context.WithValue(ctx, ctxActor, actor)
}
func ActorFromContext(ctx context.Context) (v core.Actor) {
	if ctx != nil {
		v, _ = ctx.Value(ctxActor).(core.Actor)
	}
	return v
}
func callActor(ctx context.Context, by string) core.Actor {
	return agentActor(ActorFromContext(ctx), by)
}

func NewDispatcher() *Dispatcher {
	defs, byName := loadToolCatalog()
	return &Dispatcher{defs: defs, byName: byName, adapters: make(map[string]AdapterFunc, len(defs))}
}
func (d *Dispatcher) Register(adapter string, fn AdapterFunc) { d.adapters[adapter] = fn }
func (d *Dispatcher) currentStore() *data.Store {
	if d.store != nil {
		return d.store()
	}
	return nil
}

func (d *Dispatcher) ToolSpecs() []ToolSpec {
	st := d.currentStore()
	out := make([]ToolSpec, 0, len(d.defs))
	for _, def := range d.defs {
		if d.groupEnabled == nil || d.groupEnabled(def.Group) {
			out = append(out, hydrateSpec(def, st))
		}
	}
	return out
}

func (d *Dispatcher) HasTool(name string) bool {
	def, ok := d.byName[name]
	return ok && (d.groupEnabled == nil || d.groupEnabled(def.Group))
}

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
	if d.callState != nil {
		ctx = context.WithValue(ctx, ctxCallState, d.callState(ctx))
	}
	if def.Over && strings.Contains(string(raw), `"`+argOver+`"`) {
		var args map[string]any
		if json.Unmarshal(raw, &args) == nil {
			if over, has := args[argOver]; has {
				return d.callOver(ctx, actor, def, args, over)
			}
		}
	}
	return d.callOne(ctx, actor, def, raw)
}

func (d *Dispatcher) callOne(ctx context.Context, actor core.Actor, def toolDef, raw json.RawMessage) (any, error) {
	st, getenv := d.currentStore(), getCallState(ctx).getenv
	if len(def.Context) > 0 && getenv != nil {
		raw = applyContextDefaults(st, getenv, def.Context, raw)
	}
	callRaw := raw
	if len(def.With) > 0 {
		var err error
		if callRaw, err = mergeWithArgs(def, raw); err != nil {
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
		d.linkCreatedToTurn(actor, def, raw, out, st, getenv)
	}
	return out, nil
}

func (d *Dispatcher) callOver(ctx context.Context, actor core.Actor, def toolDef, args map[string]any, over any) (any, error) {
	st := d.currentStore()
	if st == nil {
		return nil, fmt.Errorf("%s: over requires a store", def.Name)
	}
	depth := 1
	if n, err := strconv.Atoi(strings.TrimSpace(data.Text(args[argOverDepth]))); err == nil {
		depth = n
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
			res.Error, out.Failed = err.Error(), out.Failed+1
		} else {
			res.Result, out.Done = v, out.Done+1
		}
		out.Results = append(out.Results, res)
	}
	return out, nil
}

func mergeWithArgs(def toolDef, raw json.RawMessage) (json.RawMessage, error) {
	args, err := decodeRawMap(raw)
	if err != nil {
		return raw, nil
	}
	declared, _ := def.InputSchema["properties"].(map[string]any)
	for k, v := range def.With {
		if _, given := args[k]; given {
			if _, ok := declared[k]; !ok {
				return nil, fmt.Errorf("invalid arguments: json: unknown field %q", k)
			}
		}
		if args[k], err = json.Marshal(v); err != nil {
			return nil, err
		}
	}
	return json.Marshal(args)
}

func applyContextDefaults(st *data.Store, getenv func(string) string, keys []string, raw json.RawMessage) json.RawMessage {
	if len(keys) == 0 || getenv == nil {
		return raw
	}
	pane := getenv(EnvPaneID)
	task := contentPaneTask(lookupContentPane(st, pane), getenv(EnvTaskID))
	args, err := decodeRawMap(raw)
	if (pane == "" && task == "") || err != nil {
		return raw
	}
	vals := map[string]string{"pane": pane, "task": task}
	for _, key := range keys {
		if _, given := args[key]; !given && vals[key] != "" {
			args[key], _ = json.Marshal(vals[key])
		}
	}
	if out, err := json.Marshal(args); err == nil {
		return out
	}
	return raw
}

func (d *Dispatcher) linkCreatedToTurn(actor core.Actor, def toolDef, raw json.RawMessage, out any, st *data.Store, getenv func(string) string) {
	if d.activeTurn == nil || st == nil || out == nil {
		return
	}
	paneID := strings.TrimPrefix(strings.TrimSpace(rawStringField(raw, "pane")), data.KindPane+":")
	if paneID == "" && getenv != nil {
		paneID = getenv(EnvPaneID)
	}
	if paneID == "" {
		return
	}
	turnID := d.activeTurn(paneID)
	b, err := json.Marshal(out)
	if turnID == "" || err != nil {
		return
	}
	var fields map[string]json.RawMessage
	for _, path := range def.Creates {
		slot := json.RawMessage(b)
		if path != "." {
			if fields == nil && json.Unmarshal(b, &fields) != nil {
				return
			}
			slot = fields[path]
		}
		var ref core.Ref
		if len(slot) > 0 && json.Unmarshal(slot, &ref) == nil && ref.Kind != "" && ref.ID != "" {
			_ = data.LinkToTurn(st, ref, turnID, actor)
		}
	}
}

func hydrateSpec(def toolDef, st *data.Store) ToolSpec {
	schema := def.InputSchema
	if origProps, ok := schema["properties"].(map[string]any); ok && len(def.ChoicesFrom) > 0 && st != nil {
		var clonedProps map[string]any
		for propName, source := range def.ChoicesFrom {
			spec, ok := strings.CutPrefix(source, "schema:")
			kind, colName, ok2 := strings.Cut(spec, ".")
			s, ok3 := st.Registry().Get(kind)
			col, ok4 := s.StatusColumn(colName)
			propMap, ok5 := origProps[propName].(map[string]any)
			if !ok || !ok2 || !ok3 || !ok4 || !ok5 || len(col.Names()) == 0 {
				continue
			}
			if clonedProps == nil {
				schema, clonedProps = maps.Clone(schema), maps.Clone(origProps)
				schema["properties"] = clonedProps
			}
			pm := maps.Clone(propMap)
			pm["enum"] = col.Names()
			clonedProps[propName] = pm
		}
	}
	return ToolSpec{Name: def.Name, Description: def.Description, InputSchema: schema}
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

// ToolSummary is read-only catalog metadata exposed for CLI guidance.
type ToolSummary struct {
	Name        string `json:"name"`
	Group       string `json:"group"`
	Description string `json:"description"`
}

// ToolSummaries returns every MCP tool defined in embedded tools.json.
func ToolSummaries() []ToolSummary {
	defs, _ := loadToolCatalog()
	out := make([]ToolSummary, len(defs))
	for i, d := range defs {
		out[i] = ToolSummary{Name: d.Name, Group: d.Group, Description: d.Description}
	}
	return out
}

func needStore(st *data.Store) error {
	if st == nil {
		return fmt.Errorf("store is nil")
	}
	return nil
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

func firstTrim(vals ...string) string {
	for _, v := range vals {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}
