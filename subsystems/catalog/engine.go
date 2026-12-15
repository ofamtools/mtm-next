package catalog

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/expr"
)

// BindingKind is the noun kind of the record a Bind or Unbind SaveResult carries.
const BindingKind = "binding"

// VerbKind is the noun kind of the record a RegisterVerb SaveResult carries.
const VerbKind = "verb"

// engine is the live catalog. It implements values.CatalogReader and
// values.CatalogWriter; every read is a snapshot of the current revision.
//
// A profile holds the rows declared for exactly its noun kind. The wildcard
// kind "*" is a profile of its own (ForNoun("*")): the rows every record
// shares, which a context chain reads after the focused noun's own.
type engine struct {
	mu         sync.RWMutex
	rev        int64
	verbs      []values.VerbSpec
	verbAt     map[string]int
	bindings   []values.BindingRule
	bindingIDs []string
	bindingAt  map[string]int
	routes     []values.RouteSpec

	// Memoized immutable Open() snapshot for openRev; cleared on any mutation.
	openValid bool
	openRev   int64
	openSnap  values.Catalog
}

var (
	_ values.CatalogReader = (*engine)(nil)
	_ values.CatalogWriter = (*engine)(nil)
)

// defaultEngine builds the embedded catalog once per process; callers get an
// isolated fork via load/mustLoad.
var defaultEngine = sync.OnceValues(loadDefault)

// newEmpty returns an engine with no verbs, bindings or routes.
func newEmpty() *engine {
	return &engine{
		verbAt:    map[string]int{},
		bindingAt: map[string]int{},
	}
}

// load returns a fresh isolated engine forked from the cached built-in catalog.
func load() (*engine, error) {
	base, err := defaultEngine()
	if err != nil {
		return nil, err
	}
	return base.fork(), nil
}

// loadDefault builds the base engine once from the shared default catalog and
// this package's configured verbs and bindings.
func loadDefault() (*engine, error) {
	e := newEmpty()
	verbs, err := DefaultVerbs()
	if err != nil {
		return nil, err
	}
	for _, v := range verbs {
		if _, err := e.RegisterVerb(v); err != nil {
			return nil, err
		}
	}
	if e.routes, err = bundledRoutes(); err != nil {
		return nil, err
	}
	rules, err := DefaultBindings()
	if err != nil {
		return nil, err
	}
	for _, rule := range rules {
		if _, err := e.Bind(rule); err != nil {
			return nil, err
		}
	}
	e.rev = 0
	e.invalidateLocked()
	return e, nil
}

// mustLoad is load for the embedded data, which a test proves loads.
func mustLoad() *engine {
	e, err := load()
	if err != nil {
		panic("subsystems/catalog: " + err.Error())
	}
	return e
}

// Rev returns the catalog revision: it grows by one with every change.
func (e *engine) Rev() int64 {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.rev
}

// ForNoun returns the profile of one noun kind at the current revision.
func (e *engine) ForNoun(kind string) values.NounProfile {
	e.mu.RLock()
	if e.openValid && e.openRev == e.rev {
		np := e.openSnap.Noun(kind)
		e.mu.RUnlock()
		return np
	}
	np := e.profile(kind)
	e.mu.RUnlock()
	return np
}

// Open returns the whole catalog at the current revision. The immutable
// snapshot is memoized by revision and invalidated on any mutation.
func (e *engine) Open() values.Catalog {
	e.mu.RLock()
	if e.openValid && e.openRev == e.rev {
		snap := e.openSnap
		e.mu.RUnlock()
		return snap
	}
	e.mu.RUnlock()

	e.mu.Lock()
	defer e.mu.Unlock()
	if e.openValid && e.openRev == e.rev {
		return e.openSnap
	}
	snap := e.buildCatalogLocked()
	e.openSnap = snap
	e.openRev = e.rev
	e.openValid = true
	return snap
}

func (e *engine) buildCatalogLocked() values.Catalog {
	verbsByKind := make(map[string][]values.VerbSpec)
	for _, v := range e.verbs {
		verbsByKind[v.NounKind] = append(verbsByKind[v.NounKind], v)
	}
	bindingsByKind := make(map[string][]values.BindingRule)
	var captures []values.BindingRule
	for _, b := range e.bindings {
		if !b.IsEnabled() {
			continue
		}
		cloned := cloneRule(b)
		bindingsByKind[cloned.NounKind] = append(bindingsByKind[cloned.NounKind], cloned)
		if cloned.Capture {
			captures = append(captures, cloned)
		}
	}
	routesByKind := make(map[string][]values.RouteSpec)
	for _, r := range e.routes {
		routesByKind[r.SubjectKind] = append(routesByKind[r.SubjectKind], r)
	}
	kinds := e.kinds()
	profiles := make(map[string]values.NounProfile, len(kinds))
	for _, kind := range kinds {
		profiles[kind] = values.NewNounProfile(kind, verbsByKind[kind], bindingsByKind[kind], routesByKind[kind], e)
	}
	return values.NewCatalog(e.verbs, profiles, captures, e)
}

func (e *engine) invalidateLocked() {
	e.openValid = false
	e.openSnap = values.Catalog{}
}

// RegisterVerb adds a verb (atomic or composedOf), or replaces the verb with
// the same ID. NounKind and Method are read from the ID when left empty.
func (e *engine) RegisterVerb(v values.VerbSpec) (values.SaveResult, error) {
	if v.ID == "" {
		return values.SaveResult{}, errors.New("catalog: a verb needs an id")
	}
	noun, method := SplitVerbID(v.ID)
	if v.NounKind == "" {
		v.NounKind = noun
	}
	if v.Method == "" {
		v.Method = method
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if i, ok := e.verbAt[v.ID]; ok {
		e.verbs[i] = v
	} else {
		e.verbAt[v.ID] = len(e.verbs)
		e.verbs = append(e.verbs, v)
	}
	e.rev++
	e.invalidateLocked()
	return values.NewSaveResult(verbRecord(v), e.rev, verbRecordFields), nil
}

// Bind adds a binding rule, or replaces the rule with the same noun kind,
// mode, keys, class, capture flag and setting condition.
func (e *engine) Bind(rule values.BindingRule) (values.SaveResult, error) {
	if err := checkRule(rule); err != nil {
		return values.SaveResult{}, err
	}
	rule = cloneRule(rule)
	id := ruleID(rule)
	e.mu.Lock()
	defer e.mu.Unlock()
	if i, ok := e.bindingAt[id]; ok {
		e.bindings[i] = rule
	} else {
		e.bindingAt[id] = len(e.bindings)
		e.bindings = append(e.bindings, rule)
		e.bindingIDs = append(e.bindingIDs, id)
	}
	e.rev++
	e.invalidateLocked()
	return e.saved(rule, id), nil
}

// Unbind removes the rule with the same noun kind, mode, keys, class and
// capture flag and setting condition. Removing a missing rule keeps
// the revision.
func (e *engine) Unbind(rule values.BindingRule) (values.SaveResult, error) {
	if err := checkRule(rule); err != nil {
		return values.SaveResult{}, err
	}
	id := ruleID(rule)
	e.mu.Lock()
	defer e.mu.Unlock()
	i, ok := e.bindingAt[id]
	if !ok {
		return values.NewSaveResult(ruleRecord(rule, id), e.rev, nil), nil
	}
	e.bindings = slices.Delete(e.bindings, i, i+1)
	e.bindingIDs = slices.Delete(e.bindingIDs, i, i+1)
	delete(e.bindingAt, id)
	for j := i; j < len(e.bindingIDs); j++ {
		e.bindingAt[e.bindingIDs[j]] = j
	}
	e.rev++
	e.invalidateLocked()
	return e.saved(rule, id), nil
}

// SplitVerbID splits "noun.method.path" at its first dot. An ID with no dot
// has no noun kind and is its own method.
func SplitVerbID(id string) (nounKind, method string) {
	noun, method, ok := strings.Cut(id, ".")
	if !ok {
		return "", id
	}
	return noun, method
}

func (e *engine) profile(kind string) values.NounProfile {
	var verbs []values.VerbSpec
	for _, v := range e.verbs {
		if v.NounKind == kind {
			verbs = append(verbs, v)
		}
	}
	var bindings []values.BindingRule
	for _, b := range e.bindings {
		if b.NounKind == kind && b.IsEnabled() {
			bindings = append(bindings, cloneRule(b))
		}
	}
	var routes []values.RouteSpec
	for _, r := range e.routes {
		if r.SubjectKind == kind {
			routes = append(routes, r)
		}
	}
	return values.NewNounProfile(kind, verbs, bindings, routes, e)
}

// kinds lists every noun kind a verb, binding or route names, in first-seen order.
func (e *engine) kinds() []string {
	var out []string
	seen := map[string]bool{}
	add := func(kind string) {
		if !seen[kind] {
			seen[kind] = true
			out = append(out, kind)
		}
	}
	for _, v := range e.verbs {
		add(v.NounKind)
	}
	for _, b := range e.bindings {
		add(b.NounKind)
	}
	for _, r := range e.routes {
		add(r.SubjectKind)
	}
	return out
}

var (
	validWhenExpr sync.Map // string -> struct{}

	bindingRecordFields = []string{
		"args", "awaitChar", "capture", "priority", "class", "enabled", "exceptModes",
		"hint", "ifSetting", "keys", "keysFrom", "mode",
		"nounKind", "overlayIfSetting", "statusHint", "unbind", "verb", "when",
	}
	verbRecordFields = []string{
		"composedOf", "description", "group", "id", "method", "nounKind", "params", "subjectParam",
	}
)

func (e *engine) saved(rule values.BindingRule, id string) values.SaveResult {
	return values.NewSaveResult(ruleRecord(rule, id), e.rev, bindingRecordFields)
}

func checkRule(rule values.BindingRule) error {
	if rule.When != "" {
		if _, ok := validWhenExpr.Load(rule.When); !ok {
			if _, err := expr.Parse(rule.When); err != nil {
				return err
			}
			validWhenExpr.Store(rule.When, struct{}{})
		}
	}
	if rule.NounKind == "" {
		return errors.New("catalog: a binding rule needs a nounKind")
	}
	if len(rule.Keys) == 0 && rule.Class == "" && rule.KeysFrom == "" {
		return errors.New("catalog: a binding rule needs keys or a class")
	}
	if rule.KeysFrom != "" && (len(rule.Keys) != 0 || rule.Class != "" || rule.AwaitChar) {
		return errors.New("catalog: collection bindings cannot combine row keys with fixed keys, class or character capture")
	}
	return nil
}

// ruleID names a rule by where it fires: two rules with the same ID cannot both be bound.
func ruleID(rule values.BindingRule) string {
	var b strings.Builder
	b.Grow(len(rule.NounKind) + len(rule.Mode) + len(rule.Class) + len(rule.KeysFrom) + len(rule.IfSetting) + len(rule.When) + 24)
	b.WriteString(rule.NounKind)
	b.WriteByte('|')
	b.WriteString(rule.Mode)
	b.WriteByte('|')
	if rule.Capture {
		b.WriteString("capture")
	}
	b.WriteByte('|')
	b.WriteString(rule.Class)
	b.WriteByte('|')
	if rule.KeysFrom != "" {
		b.WriteString("from:")
		b.WriteString(rule.KeysFrom)
	} else {
		for i, k := range rule.Keys {
			if i > 0 {
				b.WriteByte(' ')
			}
			b.WriteString(k)
		}
	}
	if rule.IfSetting != "" {
		b.WriteString("|if:")
		b.WriteString(rule.IfSetting)
	}
	if rule.When != "" {
		b.WriteString("|when:")
		b.WriteString(rule.When)
	}
	return b.String()
}

func cloneRule(rule values.BindingRule) values.BindingRule {
	if rule.Enabled != nil {
		enabled := *rule.Enabled
		rule.Enabled = &enabled
	}
	rule.Keys = slices.Clone(rule.Keys)
	rule.ExceptModes = slices.Clone(rule.ExceptModes)
	if rule.Args != nil {
		rule.Args = maps.Clone(rule.Args)
	}
	return rule
}

// ruleRecord shows a rule as a record: every field of the rule is a field of the record.
func ruleRecord(rule values.BindingRule, id string) values.Record {
	var args map[string]any
	if rule.Args != nil {
		args = maps.Clone(rule.Args)
	}
	raw := values.Map{
		"nounKind":         rule.NounKind,
		"mode":             rule.Mode,
		"keys":             slices.Clone(rule.Keys),
		"keysFrom":         rule.KeysFrom,
		"class":            rule.Class,
		"verb":             rule.Verb,
		"args":             args,
		"capture":          rule.Capture,
		"priority":         rule.Priority,
		"awaitChar":        rule.AwaitChar,
		"ifSetting":        rule.IfSetting,
		"overlayIfSetting": rule.OverlayIfSetting,
		"when":             rule.When,
		"enabled":          rule.IsEnabled(),
		"exceptModes":      slices.Clone(rule.ExceptModes),
		"unbind":           rule.Unbind,
		"hint":             rule.Hint,
		"statusHint":       rule.StatusHint,
	}
	ref := values.Ref{Kind: BindingKind, ID: id}
	return values.NewRecord(ref, values.Schema{Kind: BindingKind}, raw, nil, nil)
}

// verbRecord shows a verb as a record: every field of the verb is a field of the record.
func verbRecord(v values.VerbSpec) values.Record {
	raw := values.Map{
		"id":           v.ID,
		"nounKind":     v.NounKind,
		"method":       v.Method,
		"description":  v.Description,
		"group":        v.Group,
		"subjectParam": v.SubjectParam,
		"params":       slices.Clone(v.Params),
		"composedOf":   slices.Clone(v.ComposedOf),
	}
	ref := values.Ref{Kind: VerbKind, ID: v.ID}
	return values.NewRecord(ref, values.Schema{Kind: VerbKind}, raw, nil, nil)
}

func (e *engine) fork() *engine {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return &engine{
		rev:        e.rev,
		verbs:      slices.Clone(e.verbs),
		verbAt:     maps.Clone(e.verbAt),
		bindings:   slices.Clone(e.bindings),
		bindingIDs: slices.Clone(e.bindingIDs),
		bindingAt:  maps.Clone(e.bindingAt),
		routes:     slices.Clone(e.routes),
	}
}
