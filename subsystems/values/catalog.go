package values

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
)

// ParamSpec describes one named parameter of a VerbSpec.
type ParamSpec struct {
	Name           string   `json:"name"`
	Type           string   `json:"type"`
	Required       bool     `json:"required,omitempty"`
	Enum           []string `json:"enum,omitempty"`
	RefKind        string   `json:"refKind,omitempty"`
	Default        any      `json:"default,omitempty"`
	Description    string   `json:"description,omitempty"`
	LiteralContent bool     `json:"literalContent,omitempty"`
}

// StepSpec is one atomic step inside a composedOf verb.
type StepSpec struct {
	Verb string `json:"verb"`
	Args Args   `json:"args,omitempty"`
	As   string `json:"as,omitempty"`
	When string `json:"when,omitempty"`
}

// VerbSpec declares one static Noun.method verb (atomic or composedOf).
type VerbSpec struct {
	ID           string      `json:"id"`
	NounKind     string      `json:"nounKind"`
	Method       string      `json:"method"`
	Description  string      `json:"description,omitempty"`
	Group        string      `json:"group,omitempty"`
	SubjectParam string      `json:"subjectParam,omitempty"` // explicit target parameter of a global fallback for a subject capability
	Params       []ParamSpec `json:"params,omitempty"`
	ComposedOf   []StepSpec  `json:"composedOf,omitempty"`
}

// IsComposed reports whether this verb expands into multiple atomic steps.
func (v VerbSpec) IsComposed() bool { return len(v.ComposedOf) > 0 }

// Expand resolves a verb into its ordered StepSpec list.
// A step argument ".name" forwards a declared parameter. "$args.name" reads
// the call's arguments, including inside step objects and lists. Dotted paths
// can read fields from a map or record argument. Missing values resolve to nil.
func (v VerbSpec) Expand(args Args) []StepSpec {
	return v.ExpandWith(args, nil)
}

// ExpandWith transforms forwarded values after argument lookup, leaving
// references authored in the steps available for later resolution.
func (v VerbSpec) ExpandWith(args Args, forward func(any) any) []StepSpec {
	if forward == nil {
		forward = func(value any) any { return value }
	}
	if !v.IsComposed() {
		cloned := make(Args, len(args))
		for name, value := range args {
			cloned[name] = forward(value)
		}
		return []StepSpec{{Verb: v.ID, Args: cloned}}
	}
	expand := func(value any) any {
		if text, ok := value.(string); ok {
			if path, ok := strings.CutPrefix(text, "$args."); ok {
				return forward(callArgValue(Map(args), path))
			}
		}
		return value
	}
	out := make([]StepSpec, len(v.ComposedOf))
	for i, step := range v.ComposedOf {
		merged := make(Args, len(step.Args)+len(args))
		for key, value := range step.Args {
			if text, ok := value.(string); ok {
				if name, ref := strings.CutPrefix(text, "."); ref && slices.ContainsFunc(v.Params, func(p ParamSpec) bool { return p.Name == name }) {
					merged[key] = forward(args[name])
					continue
				}
			}
			merged[key] = TransformArg(value, expand)
		}
		for k, val := range args {
			if _, exists := merged[k]; !exists {
				merged[k] = forward(val)
			}
		}
		step.Args = merged
		out[i] = step
	}
	return out
}

// LiteralText is text that passes unchanged through argument resolution.
type LiteralText string

// TransformArg copies the argument containers and transforms their leaves.
// Returned values are used as-is, so inserted data is never visited again.
func TransformArg(value any, transform func(any) any) any {
	switch value := value.(type) {
	case Map:
		return transformArgMap(value, transform)
	case Args:
		return transformArgMap(value, transform)
	case []any:
		out := slices.Clone(value)
		for i, item := range out {
			out[i] = TransformArg(item, transform)
		}
		return out
	default:
		return transform(value)
	}
}

func transformArgMap[M ~map[string]any](values M, transform func(any) any) M {
	out := maps.Clone(values)
	for key, value := range out {
		out[key] = TransformArg(value, transform)
	}
	return out
}

func callArgValue(value any, path string) any {
	name, rest, nested := strings.Cut(path, ".")
	switch value := value.(type) {
	case Args:
		return callArgValue(Map(value), path)
	case Map:
		if exact, ok := value[path]; ok {
			return exact
		}
		if nested {
			return callArgValue(value[name], rest)
		}
	case Record:
		if exact := value.Field(path).Value; exact != nil || !nested {
			return exact
		}
		return callArgValue(value.Field(name).Value, rest)
	}
	return nil
}

// BindingRule maps a key sequence or key class to a Noun.method for one NounKind + local Mode.
type BindingRule struct {
	NounKind         string   `json:"nounKind"`
	Mode             string   `json:"mode,omitempty"`
	Keys             []string `json:"keys,omitempty"`
	KeysFrom         string   `json:"keysFrom,omitempty"` // a collection row property holding a key sequence
	Class            string   `json:"class,omitempty"`    // digit | alpha | graphic | printable | paste | any
	Verb             string   `json:"verb,omitempty"`
	Args             Args     `json:"args,omitempty"`
	AwaitChar        bool     `json:"awaitChar,omitempty"`
	Capture          bool     `json:"capture,omitempty"`
	Priority         int      `json:"priority,omitempty"`         // higher values win within each capture tier
	ExceptModes      []string `json:"exceptModes,omitempty"`      // focused modes in which the rule does not dispatch
	IfSetting        string   `json:"ifSetting,omitempty"`        // boolean setting that enables the rule
	OverlayIfSetting string   `json:"overlayIfSetting,omitempty"` // boolean setting enabling this rule within and across an overlay key boundary
	When             string   `json:"when,omitempty"`             // guard over responder facts
	Enabled          *bool    `json:"enabled,omitempty"`
	Unbind           bool     `json:"unbind,omitempty"`
	Hint             string   `json:"hint,omitempty"`
	StatusHint       bool     `json:"statusHint,omitempty"` // also show the live key in the status footer
}

// IsEnabled reports whether this rule participates in binding resolution.
// Existing rules without an enabled value retain their enabled default.
func (b BindingRule) IsEnabled() bool { return b.Enabled == nil || *b.Enabled }

// UnmarshalJSON accepts either a JSON array or a scalar string for keys so
// hand-edited or legacy overrides (e.g. "keys": "d") never break binding loads.
func (b *BindingRule) UnmarshalJSON(data []byte) error {
	type ruleAlias BindingRule
	var raw struct {
		ruleAlias
		Keys json.RawMessage `json:"keys,omitempty"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*b = BindingRule(raw.ruleAlias)
	if len(raw.Keys) == 0 || string(raw.Keys) == "null" {
		return nil
	}
	var list []string
	if err := json.Unmarshal(raw.Keys, &list); err == nil {
		b.Keys = list
		return nil
	}
	var text string
	if err := json.Unmarshal(raw.Keys, &text); err != nil {
		return err
	}
	parsed, err := (Field{Kind: FieldList}).ParseText(text)
	if err != nil {
		return err
	}
	if keys, ok := parsed.([]string); ok {
		b.Keys = keys
	}
	return nil
}

// RouteSpec defines one route for a noun kind (matching defaults/routes/*.json).
type RouteSpec struct {
	Path         string   `json:"path"`
	SubjectKind  string   `json:"subjectKind"`
	Scope        string   `json:"scope,omitempty"`
	Name         string   `json:"name"`
	Label        string   `json:"label"`
	PageTemplate string   `json:"pageTemplate"`
	FocusRef     string   `json:"focusRef,omitempty"`
	When         string   `json:"when,omitempty"`
	Fallback     []string `json:"fallback,omitempty"`
	Priority     int      `json:"priority,omitempty"`
	IsDefault    bool     `json:"isDefault,omitempty"`
}

// CatalogWriter lets Catalog and NounProfile persist verb and binding changes.
type CatalogWriter interface {
	RegisterVerb(v VerbSpec) (SaveResult, error)
	Bind(rule BindingRule) (SaveResult, error)
	Unbind(rule BindingRule) (SaveResult, error)
}

// NounProfile is the aggregate of one noun kind's verbs, bindings, and routes.
type NounProfile struct {
	kind     string
	verbs    []VerbSpec
	bindings []BindingRule
	routes   []RouteSpec
	writer   CatalogWriter
}

// NewNounProfile constructs a NounProfile aggregate.
func NewNounProfile(kind string, verbs []VerbSpec, bindings []BindingRule, routes []RouteSpec, writer CatalogWriter) NounProfile {
	return NounProfile{
		kind:     kind,
		verbs:    slices.Clone(verbs),
		bindings: slices.Clone(bindings),
		routes:   slices.Clone(routes),
		writer:   writer,
	}
}

func (np NounProfile) Kind() string        { return np.kind }
func (np NounProfile) Verbs() []VerbSpec   { return slices.Clone(np.verbs) }
func (np NounProfile) Routes() []RouteSpec { return slices.Clone(np.routes) }

// BindingRules returns every rule, including capture rules and all modes.
func (np NounProfile) BindingRules() []BindingRule { return slices.Clone(np.bindings) }

// Verb returns the VerbSpec matching method (or full ID).
func (np NounProfile) Verb(method string) (VerbSpec, bool) {
	for _, v := range np.verbs {
		if v.Method == method || v.ID == method {
			return v, true
		}
	}
	return VerbSpec{}, false
}

// Bindings returns all BindingRules matching localMode (or mode-agnostic rules when rule.Mode == "").
func (np NounProfile) Bindings(localMode string) []BindingRule {
	out := make([]BindingRule, 0, len(np.bindings))
	for _, b := range np.bindings {
		if b.Capture {
			continue
		}
		if b.Mode == "" || b.Mode == localMode {
			out = append(out, b)
		}
	}
	return out
}

// Bind adds a BindingRule via the catalog writer.
func (np NounProfile) Bind(rule BindingRule) (SaveResult, error) {
	if rule.NounKind == "" {
		rule.NounKind = np.kind
	}
	if np.writer == nil {
		return SaveResult{}, nil
	}
	return np.writer.Bind(rule)
}

// RegisterVerb adds (or replaces) a verb of this noun kind via the catalog writer.
func (np NounProfile) RegisterVerb(v VerbSpec) (SaveResult, error) {
	if v.NounKind == "" {
		v.NounKind = np.kind
	}
	if np.writer == nil {
		return SaveResult{}, nil
	}
	return np.writer.RegisterVerb(v)
}

// Unbind removes a BindingRule via the catalog writer.
func (np NounProfile) Unbind(rule BindingRule) (SaveResult, error) {
	if rule.NounKind == "" {
		rule.NounKind = np.kind
	}
	if np.writer == nil {
		return SaveResult{}, nil
	}
	return np.writer.Unbind(rule)
}

// Catalog is the full aggregate of all verbs, bindings, and routes across every noun kind.
type Catalog struct {
	verbs    map[string]VerbSpec
	byNoun   map[string]NounProfile
	captures []BindingRule
	writer   CatalogWriter
}

// NewCatalog constructs a Catalog aggregate.
func NewCatalog(verbs []VerbSpec, profiles map[string]NounProfile, captures []BindingRule, writer CatalogWriter) Catalog {
	vmap := make(map[string]VerbSpec, len(verbs))
	for _, v := range verbs {
		vmap[v.ID] = v
	}
	pmap := make(map[string]NounProfile, len(profiles))
	maps.Copy(pmap, profiles)
	return Catalog{
		verbs:    vmap,
		byNoun:   pmap,
		captures: slices.Clone(captures),
		writer:   writer,
	}
}

// Noun returns the NounProfile for kind (or an empty profile wired to the writer).
func (c Catalog) Noun(kind string) NounProfile {
	if np, ok := c.byNoun[kind]; ok {
		return np
	}
	return NewNounProfile(kind, nil, nil, nil, c.writer)
}

// Verb returns any registered VerbSpec by full ID ("Noun.method").
func (c Catalog) Verb(id string) (VerbSpec, bool) {
	v, ok := c.verbs[id]
	return v, ok
}

// AllVerbs returns every statically registered VerbSpec (Law 1).
func (c Catalog) AllVerbs() []VerbSpec {
	out := make([]VerbSpec, 0, len(c.verbs))
	for _, v := range c.verbs {
		out = append(out, v)
	}
	return out
}

// RegisterVerb adds (or replaces) a verb via the catalog writer.
func (c Catalog) RegisterVerb(v VerbSpec) (SaveResult, error) {
	if c.writer == nil {
		return SaveResult{}, nil
	}
	return c.writer.RegisterVerb(v)
}

// CaptureBindings returns outer-first capture override bindings (e.g. ctrl+a, ctrl+c).
func (c Catalog) CaptureBindings() []BindingRule { return slices.Clone(c.captures) }

// CatalogReader lets actions inspect the catalog without importing subsystems/catalog.
type CatalogReader interface {
	ForNoun(kind string) NounProfile
	Open() Catalog
}
