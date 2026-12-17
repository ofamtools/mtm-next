// Package actions owns the ResponderChain (Child -> Parent -> Top Z Layer ->
// App, first claim wins), the multi-key Chord trie, and the composedOf step
// executor behind actions.Actions: Evaluate, Execute, Cancel.
package actions

import (
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"ofam.dev/mtm-next/subsystems/capabilities"
	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/trie"
)

// StepFunc is one engine-registered global step handler (store reads such as
// records.related, route.open, ui.notify, ui.pick).
type StepFunc = func(values.RunState, values.Args) values.RunState

// WildcardNoun is the NounKind whose bindings every record noun inherits.
const WildcardNoun = "*"

// engine evaluates input against the live ResponderChain and executes the
// resulting commands as threaded RunState steps.
type engine struct {
	catalog values.CatalogReader
	appRoot values.Capable
	globals map[string]StepFunc
}

// newEngine builds an engine over a catalog, an optional app root responder, and
// global step handlers.
func newEngine(cat values.CatalogReader, appRoot values.Capable, globals map[string]StepFunc) *engine {
	g := make(map[string]StepFunc, len(globals))
	maps.Copy(g, globals)
	return &engine{catalog: cat, appRoot: appRoot, globals: g}
}

// Evaluate resolves one InputEvent against the Screen's top Z layer.
func (e *engine) Evaluate(ev values.InputEvent, screen values.Screen) values.Evaluation {
	screen = screen.WithVisibleDetailField()
	var candidate func(values.BindingRule) bool
	if key, ok := ev.(values.KeyEvent); ok && key.Key != "" {
		candidate = bindingCandidate(key.Key, screen.Chord().Keys())
	}
	table := newBindingTable(e.open(), e.globals)
	if key, ok := ev.(values.KeyEvent); ok {
		table.event = values.Map{"key": key.Key, "text": key.Text}
	}
	chain, order := table.build(screen.ResponderPath(e.appRoot), candidate)
	switch in := ev.(type) {
	case values.KeyEvent:
		return e.evalKey(in, screen, chain, order)
	case values.TimeoutEvent:
		return evalTimeout(in, screen, chain)
	case values.CommandEvent:
		cmd := in.Command
		trace := values.KeyTrace{Outcome: values.OutcomeMatched, Note: "command"}
		return values.NewEvaluation(values.OutcomeMatched, screen, &cmd, false, nil, chain, trace)
	}
	trace := values.KeyTrace{Outcome: values.OutcomeUnmatched, Note: "event not evaluated by actions"}
	return values.NewEvaluation(values.OutcomeUnmatched, screen, nil, false, nil, chain, trace)
}

// Chain builds the live ResponderChain for screen.
func (e *engine) Chain(screen values.Screen, catalog values.Catalog) values.ResponderChain {
	path := screen.WithVisibleDetailField().ResponderPath(e.appRoot)
	return newBindingTable(catalog, e.globals).Build(path)
}

// BindingTable combines live capabilities with the catalog's binding rules.
type BindingTable struct {
	event   values.Map
	catalog values.Catalog
	globals map[string]StepFunc
}

func newBindingTable(cat values.Catalog, globals map[string]StepFunc) BindingTable {
	return BindingTable{catalog: cat, globals: globals}
}

// Build resolves bindings in precedence order against the focused path.
func (t BindingTable) Build(path []values.Capable) values.ResponderChain {
	chain, _ := t.build(path, nil)
	return chain
}

func (t BindingTable) build(path []values.Capable, candidate func(values.BindingRule) bool) (values.ResponderChain, bindingOrder) {
	byName := capabilities.Mapping(path)
	settings := pathSettings(path)
	focusMode := focusedMode(path)
	enabled := bindingAvailabilityWith(path, settings, focusMode, candidate, t.event)
	pickerOverlay := inPickerOverlay(path)
	all := t.captureBindings(path, byName, focusMode, settings, enabled, pickerOverlay)
	for depth, obj := range path {
		available := enabled
		// Picker rows participate through their item modes. Their shared
		// workspace shortcuts otherwise sit inside the layer's key boundary.
		if _, record := obj.(values.Record); record && pickerOverlay {
			available = func(rule values.BindingRule) bool { return rule.Mode != "" && enabled(rule) }
		}
		all = append(all, t.objectBindings(depth, obj, focusMode, byName, available, settings)...)
	}
	scope := exclusiveKeyScope(path)
	if len(path) > 0 && passThroughKeys(path[0]) {
		scope = keyScope{maxDepth: -1, owner: path[0].Ref()}
	}
	order := scope.bindingOrder(all, settings)
	order.sort(all)
	live, shadowed := scope.partition(all)
	return values.NewResponderChain(path, byName, live, shadowed), order
}

func inPickerOverlay(path []values.Capable) bool {
	for depth, obj := range path {
		region, ok := obj.(values.Region)
		if ok {
			return region.IsPicker() && slices.ContainsFunc(path[depth+1:], func(parent values.Capable) bool {
				layer, ok := parent.(values.Layer)
				return ok && layer.ExclusiveKeys()
			})
		}
	}
	return false
}

func pathSettings(path []values.Capable) values.SettingsReader {
	var settings values.SettingsReader
	for _, obj := range path {
		if page, ok := obj.(values.Page); ok && page.Settings() != nil {
			settings = page.Settings()
			break
		}
	}
	return settings
}

type keyScope struct {
	maxDepth        int
	owner           values.Ref
	overlay         bool
	overlaySettings map[string]bool
}

// exclusiveKeyScope bounds ordinary dispatch at the first exclusive responder
// or its declared enclosing scope. Candidates outside it remain inspectable.
func exclusiveKeyScope(path []values.Capable) keyScope {
	for depth, obj := range path {
		if !exclusiveKeys(obj) {
			continue
		}
		if scoped, ok := obj.(interface{ KeyScope() values.Ref }); ok {
			scope := scoped.KeyScope()
			if offset := slices.IndexFunc(path[depth:], func(r values.Capable) bool { return r.Ref() == scope }); offset >= 0 {
				return keyScope{maxDepth: depth + offset, owner: obj.Ref()}
			}
		}
		_, overlay := obj.(values.Layer)
		return keyScope{maxDepth: depth, owner: obj.Ref(), overlay: overlay}
	}
	return keyScope{maxDepth: len(path)}
}

func (s keyScope) admits(binding values.LiveBinding) bool {
	if s.overlay && binding.Rule.OverlayIfSetting != "" {
		return s.overlaySettings[binding.Rule.OverlayIfSetting]
	}
	if s.overlay && binding.Depth > s.maxDepth {
		// An overlay fences captures too: nothing below it may claim a key.
		return false
	}
	return binding.Depth <= s.maxDepth || binding.Capture
}

// bindingOrder keeps each opted-in exact prefix together with local exact
// bindings for that prefix. The trie can then resolve both standalone keys
// and longer chords before the overlay's ordinary printable fallback.
func (s *keyScope) bindingOrder(bindings []values.LiveBinding, settings values.SettingsReader) bindingOrder {
	if !s.overlay {
		return bindingOrder{}
	}
	s.overlaySettings = make(map[string]bool)
	prefixes := make(map[string]bool)
	for _, binding := range bindings {
		setting := binding.Rule.OverlayIfSetting
		if setting == "" {
			continue
		}
		enabled, checked := s.overlaySettings[setting]
		if !checked {
			enabled = bindingSettingEnabled(setting, settings)
			s.overlaySettings[setting] = enabled
		}
		if enabled && len(binding.Keys) > 0 {
			prefixes[binding.Keys[0]] = true
		}
	}
	return bindingOrder{scope: *s, overlayPrefixes: prefixes}
}

func (e *engine) open() values.Catalog {
	if e.catalog == nil {
		return values.Catalog{}
	}
	return e.catalog.Open()
}

func (t BindingTable) captureBindings(path []values.Capable, byName map[string]values.Capability, focusMode string, settings values.SettingsReader, enabled func(values.BindingRule) bool, pickerOverlay bool) []values.LiveBinding {
	var out []values.LiveBinding
	captureLimit := len(path)
	for depth, obj := range path {
		if exclusive, ok := obj.(interface{ ExclusiveCaptureKeys() bool }); ok && exclusive.ExclusiveCaptureKeys() {
			captureLimit = depth
			break
		}
	}
	for _, rule := range t.catalog.CaptureBindings() {
		if rule.Unbind || !captureInPath(rule, path, pickerOverlay) || slices.Contains(rule.ExceptModes, focusMode) || !enabled(rule) {
			continue
		}
		c, ok := byName[rule.Verb]
		if !ok {
			c, ok = t.staticCapability(rule.Verb, values.Ref{}, byName)
		}
		if ok {
			depth := captureDepth(path, c.Owner, rule)
			if depth > captureLimit {
				continue
			}
			if pickerOverlay && rule.Mode == "" && depth >= 0 {
				if _, record := path[depth].(values.Record); record {
					continue
				}
			}
			if rule.Mode != "" && (depth < 0 || !slices.Contains(bindingKinds(path[depth]), rule.NounKind) || !inMode(path[depth], rule.Mode)) {
				continue
			}
			if rule.KeysFrom != "" && depth >= 0 {
				out = append(out, collectionBindings(path[depth], rule, c, depth, settings)...)
				continue
			}
			out = append(out, values.LiveBinding{Keys: rule.Keys, Class: rule.Class, Rule: rule, Capability: c, Depth: depth, Capture: true})
		}
	}
	return out
}

func captureInPath(rule values.BindingRule, path []values.Capable, pickerOverlay bool) bool {
	if rule.NounKind == "" {
		return true
	}
	for _, responder := range path {
		if _, record := responder.(values.Record); record && pickerOverlay && rule.Mode == "" {
			continue
		}
		if slices.Contains(bindingKinds(responder), rule.NounKind) && (rule.Mode == "" || inMode(responder, rule.Mode)) {
			return true
		}
	}
	return false
}

// captureDepth finds the responder a capture rule runs at: the capability's
// owner, else the first responder of the rule's noun that is in the rule's
// mode. A selected record can share the region's noun kind without its mode.
func captureDepth(path []values.Capable, owner values.Ref, rule values.BindingRule) int {
	for depth, obj := range path {
		if !owner.IsZero() && owner == obj.Ref() {
			return depth
		}
	}
	for depth, obj := range path {
		if slices.Contains(bindingKinds(obj), rule.NounKind) && (rule.Mode == "" || inMode(obj, rule.Mode)) {
			return depth
		}
	}
	return len(path) - 1
}

func (t BindingTable) objectBindings(depth int, obj values.Capable, focusMode string, byName map[string]values.Capability, enabled func(values.BindingRule) bool, settings values.SettingsReader) []values.LiveBinding {
	bases := baseModes(obj)
	var rules []values.BindingRule
	for _, kind := range bindingKinds(obj) {
		rules = append(rules, modeBindings(t.catalog.Noun(kind), obj.LocalMode(), bases, enabled)...)
	}
	if _, isRecord := obj.(values.Record); isRecord {
		rules = append(rules, modeBindings(t.catalog.Noun(WildcardNoun), obj.LocalMode(), bases, enabled)...)
	}
	if len(rules) == 0 {
		return nil
	}
	caps := obj.Capabilities()
	var live map[string]values.Capability
	if len(caps) > 0 {
		live = make(map[string]values.Capability, len(caps))
		for _, c := range caps {
			live[c.Name] = c
		}
	}
	var unbound map[bindingKey]bool
	for _, r := range rules {
		if r.Unbind && !slices.Contains(r.ExceptModes, focusMode) {
			if unbound == nil {
				unbound = make(map[bindingKey]bool)
			}
			unbound[ruleKey(r)] = true
		}
	}
	out := make([]values.LiveBinding, 0, len(rules))
	for _, r := range rules {
		if r.Unbind || (len(unbound) > 0 && unbound[ruleKey(r)]) || slices.Contains(r.ExceptModes, focusMode) {
			continue
		}
		c, ok := live[r.Verb]
		if !ok {
			c, ok = t.staticCapability(r.Verb, obj.Ref(), byName)
		}
		if ok {
			if r.KeysFrom != "" {
				out = append(out, collectionBindings(obj, r, c, depth, settings)...)
			} else {
				out = append(out, values.LiveBinding{Keys: r.Keys, Class: r.Class, Rule: r, Capability: c, Depth: depth})
			}
		}
	}
	return out
}

// bindingKinds lists the responder's noun profiles in dispatch order.
func bindingKinds(obj values.Capable) []string {
	if inherited, ok := obj.(interface{ BindingKinds() []string }); ok {
		return inherited.BindingKinds()
	}
	return []string{obj.NounKind()}
}

// baseModes are the modes obj inherits bindings from, nearest first.
func baseModes(obj values.Capable) []string {
	if chained, ok := obj.(interface{ BaseModes() []string }); ok {
		return chained.BaseModes()
	}
	if scoped, ok := obj.(interface{ BaseMode() string }); ok && scoped.BaseMode() != "" {
		return []string{scoped.BaseMode()}
	}
	return nil
}

// inMode reports whether obj is in mode, directly or through a base mode.
func inMode(obj values.Capable, mode string) bool {
	return obj.LocalMode() == mode || slices.Contains(baseModes(obj), mode)
}

// modeBindings orders the mode's own rules, then the declared bases nearest
// first, then the rules shared by every mode: a nearer mode's keys override
// a farther one's, and any mode's keys override the shared ones.
func modeBindings(profile values.NounProfile, mode string, bases []string, enabled func(values.BindingRule) bool) []values.BindingRule {
	own := profile.Bindings(mode)
	hasBases := false
	for _, base := range bases {
		if base != "" && base != mode {
			hasBases = true
			break
		}
	}
	if len(own) == 0 && !hasBases {
		return nil
	}
	var specific, shared []values.BindingRule
	if !hasBases {
		for _, rule := range own {
			if !enabled(rule) {
				continue
			}
			if rule.Mode == "" {
				shared = append(shared, rule)
			} else {
				specific = append(specific, rule)
			}
		}
		if len(specific) == 0 {
			return shared
		}
		return append(specific, shared...)
	}
	overrides := make(map[bindingKey]bool, len(own))
	for _, rule := range own {
		if !enabled(rule) {
			continue
		}
		if rule.Mode == "" {
			shared = append(shared, rule)
		} else {
			specific = append(specific, rule)
			overrides[ruleKey(rule)] = true
		}
	}
	for _, base := range bases {
		if base == "" || base == mode {
			continue
		}
		var inherited []values.BindingRule
		for _, rule := range profile.Bindings(base) {
			if rule.Mode == base && !overrides[ruleKey(rule)] && enabled(rule) {
				inherited = append(inherited, rule)
			}
		}
		for _, rule := range inherited {
			overrides[ruleKey(rule)] = true
		}
		specific = append(specific, inherited...)
	}
	return append(specific, shared...)
}

// staticCapability resolves explicitly scoped binding rows to a composed
// catalog verb or global step. The rule owns the input context and the
// verb keeps its catalog identity.
func (t BindingTable) staticCapability(verb string, owner values.Ref, byName map[string]values.Capability) (values.Capability, bool) {
	if vs, ok := t.catalog.Verb(verb); ok && vs.IsComposed() {
		if t.composedAvailable(vs, nil, byName, t.hasGlobal, nil) {
			return values.Capability{Name: verb, Hint: vs.Description, Owner: owner}, true
		}
		return values.Capability{}, false
	}
	// A binding belongs to its responder, while its atomic action may be
	// supplied by any responder on the same live path. Preserve that owner.
	if capability, ok := byName[verb]; ok {
		return capability, true
	}
	if _, ok := t.globals[verb]; ok {
		return values.Capability{Name: verb, Owner: owner}, true
	}
	return values.Capability{}, false
}

func (t BindingTable) hasGlobal(verb string, _ values.Args) bool {
	return t.globals[verb] != nil
}

func (t BindingTable) composedAvailable(vs values.VerbSpec, args values.Args, byName map[string]values.Capability, globalAvailable func(string, values.Args) bool, seen map[string]bool) bool {
	if seen[vs.ID] {
		return false
	}
	steps := vs.Expand(args)
	for _, step := range steps {
		if sub, composed := nestedComposition(t.catalog, vs.ID, step.Verb); composed {
			if seen == nil {
				seen = make(map[string]bool, 4)
			}
			seen[vs.ID] = true
			ok := t.composedAvailable(sub, step.Args, byName, globalAvailable, seen)
			delete(seen, vs.ID)
			if !ok {
				return false
			}
			continue
		}
		if _, ok := byName[step.Verb]; ok {
			continue
		}
		if globalAvailable(step.Verb, step.Args) {
			continue
		}
		return false
	}
	return true
}

const (
	bindingKeyClass uint8 = iota
	bindingKeyFrom
	bindingKeySingle
	bindingKeyChord
)

// bindingKey uniquely identifies a rule's trigger without string concatenation
// on the common single-key, class, and keysFrom paths.
type bindingKey struct {
	kind uint8
	key  string
}

func ruleKey(r values.BindingRule) bindingKey {
	if r.KeysFrom != "" {
		return bindingKey{kind: bindingKeyFrom, key: r.KeysFrom}
	}
	if len(r.Keys) == 1 {
		return bindingKey{kind: bindingKeySingle, key: r.Keys[0]}
	}
	if len(r.Keys) > 1 {
		return bindingKey{kind: bindingKeyChord, key: strings.Join(r.Keys, " ")}
	}
	return bindingKey{kind: bindingKeyClass, key: r.Class}
}

// KeyClass is a binding's named class of input.
type KeyClass string

// classRank orders key classes from most to least specific; exact keys rank 0.
var classRank = map[KeyClass]int{"digit": 1, "alpha": 2, "graphic": 3, "printable": 4, "paste": 5, "any": 6}

func specificity(lb values.LiveBinding) int {
	if len(lb.Keys) > 0 {
		return 0
	}
	return KeyClass(lb.Class).Rank()
}

// Rank orders named classes by decreasing specificity.
func (c KeyClass) Rank() int {
	if r, ok := classRank[c]; ok {
		return r
	}
	return len(classRank) + 1
}

type bindingOrder struct {
	scope           keyScope
	overlayPrefixes map[string]bool
}

func (o bindingOrder) captureRank(lb values.LiveBinding) int {
	if lb.Capture || len(lb.Keys) > 0 && o.overlayPrefixes[lb.Keys[0]] && o.scope.admits(lb) {
		return 0
	}
	return 1
}

// sort orders bindings by capture, priority, depth, then
// exact keys before classes. Zero priority retains the original depth ordering.
func (o bindingOrder) sort(all []values.LiveBinding) {
	slices.SortStableFunc(all, func(a, b values.LiveBinding) int {
		if d := o.captureRank(a) - o.captureRank(b); d != 0 {
			return d
		}
		if a.Rule.Priority != b.Rule.Priority {
			if a.Rule.Priority > b.Rule.Priority {
				return -1
			}
			return 1
		}
		if d := o.depth(a) - o.depth(b); d != 0 {
			return d
		}
		return specificity(a) - specificity(b)
	})
}

func (o bindingOrder) depth(binding values.LiveBinding) int {
	if o.captureRank(binding) == 0 {
		return 0
	}
	return binding.Depth
}

// partition separates live bindings from candidates shadowed by an
// earlier claim or outside the exclusive key scope.
func (s keyScope) partition(all []values.LiveBinding) (live, shadowed []values.LiveBinding) {
	claimed := make(map[bindingKey]values.Ref, len(all))
	live = make([]values.LiveBinding, 0, len(all))
	var classes []values.LiveBinding
	for _, lb := range all {
		sig := ruleKey(lb.Rule)
		owner, hit := claimed[sig]
		if !hit {
			owner, hit = shadowingClass(classes, lb)
		}
		if !hit && !s.admits(lb) {
			owner, hit = s.owner, true
		}
		if hit {
			by := owner
			lb.ShadowedBy = &by
			shadowed = append(shadowed, lb)
			continue
		}
		claimed[sig] = lb.Capability.Owner
		if len(lb.Keys) == 0 {
			classes = append(classes, lb)
		}
		live = append(live, lb)
	}
	return live, shadowed
}

// shadowingClass reports an earlier class binding that claims lb's first key
// (a child "printable" swallowing a parent's exact "j").
func shadowingClass(classes []values.LiveBinding, lb values.LiveBinding) (values.Ref, bool) {
	if len(lb.Keys) == 0 {
		return values.Ref{}, false
	}
	probe := values.KeyEvent{Key: lb.Keys[0]}
	for _, c := range classes {
		if KeyClass(c.Class).Matches(probe) {
			return c.Capability.Owner, true
		}
	}
	return values.Ref{}, false
}

func keyText(ev values.KeyEvent) string {
	if ev.Text != "" {
		return ev.Text
	}
	return ev.Key
}

func singleRune(ev values.KeyEvent) (rune, bool) {
	s := keyText(ev)
	if s == "" {
		return 0, false
	}
	r, size := utf8.DecodeRuneInString(s)
	return r, size == len(s)
}

// Matches reports whether the key class claims ev.
func (class KeyClass) Matches(ev values.KeyEvent) bool {
	switch class {
	case "any":
		return true
	case "paste":
		return ev.Key == "paste"
	}
	r, ok := singleRune(ev)
	if !ok {
		return false
	}
	switch class {
	case "graphic":
		return unicode.IsPrint(r) && !unicode.IsSpace(r)
	case "printable":
		return unicode.IsPrint(r)
	case "alpha":
		return unicode.IsLetter(r)
	case "digit":
		return unicode.IsDigit(r)
	}
	return false
}

// level is one precedence group of the live table: the capture group, then
// one group per depth.
type level struct {
	exact   *trie.Trie[values.LiveBinding]
	classes []values.LiveBinding
}

// DispatchLevels compiles each precedence level's exact keys and classes.
type DispatchLevels struct {
	levels []level
}

func compileDispatch(live []values.LiveBinding, order bindingOrder) DispatchLevels {
	var out []level
	var entries []trie.Entry[values.LiveBinding]
	var classes []values.LiveBinding
	flush := func() {
		if len(entries) > 0 || len(classes) > 0 {
			out = append(out, level{exact: trie.Build(entries), classes: classes})
		}
		entries, classes = nil, nil
	}
	for i, lb := range live {
		if i > 0 && (order.captureRank(live[i-1]) != order.captureRank(lb) || order.depth(live[i-1]) != order.depth(lb) || live[i-1].Rule.Priority != lb.Rule.Priority) {
			flush()
		}
		if len(lb.Keys) > 0 {
			entries = append(entries, trie.Entry[values.LiveBinding]{Keys: lb.Keys, Value: lb})
		} else {
			classes = append(classes, lb)
		}
	}
	flush()
	return DispatchLevels{levels: out}
}

func (lv level) stepExact(prefix []string, key string) trie.Result[values.LiveBinding] {
	return lv.exact.Step(prefix, key)
}

func (lv level) classMatch(ev values.KeyEvent) (values.LiveBinding, bool) {
	for _, lb := range lv.classes {
		if KeyClass(lb.Class).Matches(ev) {
			return lb, true
		}
	}
	return values.LiveBinding{}, false
}

// Step takes the first exact or class match in precedence order.
func (d DispatchLevels) Step(chord values.Chord, ev values.KeyEvent) (trie.Result[values.LiveBinding], *values.LiveBinding) {
	for _, lv := range d.levels {
		if res := lv.stepExact(chord.Keys(), ev.Key); res.Kind != trie.None {
			return res, nil
		}
		if chord.Idle() {
			if binding, ok := lv.classMatch(ev); ok {
				return trie.Result[values.LiveBinding]{}, &binding
			}
		}
	}
	return trie.Result[values.LiveBinding]{}, nil
}

// classFallback preserves the input when a chord prefix introduces a wait in
// front of a printable binding. Elsewhere than overlay-promoted keys, an exact
// binding in the next dispatch level still takes precedence over lower classes.
func (d DispatchLevels) classFallback(ev values.KeyEvent, overlayPrefix bool) *values.Command {
	sawPrefix := false
	for _, lv := range d.levels {
		if !overlayPrefix && lv.stepExact(nil, ev.Key).Kind != trie.None {
			if sawPrefix {
				return nil
			}
			sawPrefix = true
		}
		if binding, ok := lv.classMatch(ev); ok {
			if binding.Rule.AwaitChar {
				return nil
			}
			command := commandFor(binding, ev, true)
			return &command
		}
	}
	return nil
}

// admitsContinuation keeps a prefix with a printable fallback within its
// original dispatch level. A lower chord could otherwise steal input from the
// class that would have received the first key without the prefix.
func (o bindingOrder) admitsContinuation(chord values.Chord, key string) bool {
	fallback, ok := chord.Fallback()
	if !ok {
		return true
	}
	_, fromClass := fallback.Args["event"].(values.KeyEvent)
	if !fromClass || o.overlayPrefixes[chord.Keys()[0]] {
		return true
	}
	_, continuation := chord.NextKeys()[key]
	return continuation
}

func (e *engine) evalKey(ev values.KeyEvent, screen values.Screen, chain values.ResponderChain, order bindingOrder) values.Evaluation {
	chord := screen.Chord()
	bindings := chain.Bindings()
	if ev.Key == "esc" && !chord.Idle() {
		screen = screen.WithChord(chord.Clear())
		for _, binding := range bindings {
			if binding.Capture && len(binding.Keys) == 1 && binding.Keys[0] == ev.Key {
				cmd := commandFor(binding, ev, false)
				return finish(values.OutcomeMatched, ev, screen, &cmd, chain, &binding, "exact capture")
			}
		}
		return finish(values.OutcomeCancelled, ev, screen, nil, chain, nil, "chord cancelled")
	}
	if command, ok := chord.CharacterCommand(); ok {
		if !KeyClass("printable").Matches(ev) {
			return finish(values.OutcomePending, ev, screen, nil, chain, nil, "awaiting one printable character")
		}
		if command.Args == nil {
			command.Args = values.Args{}
		}
		command.Args["char"] = keyText(ev)
		return finish(values.OutcomeMatched, ev, screen.WithChord(chord.Clear()), &command, chain, nil, "character captured")
	}
	dispatch := compileDispatch(bindings, order)
	exact, byClass := dispatch.Step(chord, ev)
	if exact.Kind != trie.None && order.admitsContinuation(chord, ev.Key) {
		var fallback *values.Command
		if exact.Kind == trie.Prefix && chord.Idle() {
			fallback = dispatch.classFallback(ev, order.overlayPrefixes[ev.Key])
		}
		return stepResult(ev, screen, chain, exact, fallback)
	}
	path := chain.Path()
	if aliased, as := dispatch.StepAlias(chord, ev, pathKeyAliases(path)); aliased.Kind != trie.None && order.admitsContinuation(chord, as.Key) {
		return stepResult(as, screen, chain, aliased, nil)
	}
	if byClass != nil {
		cmd := commandFor(*byClass, ev, true)
		if byClass.Rule.AwaitChar {
			return awaitCharacter(ev, screen, chain, *byClass, cmd)
		}
		return finish(values.OutcomeMatched, ev, screen, &cmd, chain, byClass, "class "+byClass.Class)
	}
	if !chord.Idle() {
		return brokenChord(ev, screen, chain)
	}
	if len(path) > 0 && passThroughKeys(path[0]) {
		return finish(values.OutcomePassThrough, ev, screen, nil, chain, nil, "focused input sink")
	}
	return finish(values.OutcomeUnmatched, ev, screen, nil, chain, nil, "no live binding")
}

func focusedMode(path []values.Capable) string {
	for _, obj := range path {
		if mode := obj.LocalMode(); mode != "" {
			return mode
		}
	}
	return ""
}

func exclusiveKeys(obj values.Capable) bool {
	target, ok := obj.(interface{ ExclusiveKeys() bool })
	return ok && target.ExclusiveKeys()
}

func passThroughKeys(obj values.Capable) bool {
	target, ok := obj.(interface{ PassThroughKeys() bool })
	return ok && target.PassThroughKeys()
}

func stepResult(ev values.KeyEvent, screen values.Screen, chain values.ResponderChain, res trie.Result[values.LiveBinding], fallback *values.Command) values.Evaluation {
	chord := screen.Chord()
	if res.Value != nil && res.Value.Rule.AwaitChar {
		return awaitCharacter(ev, screen, chain, *res.Value, commandFor(*res.Value, ev, false))
	}
	if res.Kind == trie.Exact {
		cmd := commandFor(*res.Value, ev, false)
		return finish(values.OutcomeMatched, ev, screen.WithChord(chord.Clear()), &cmd, chain, res.Value, "exact")
	}
	if res.Kind == trie.Ambiguous {
		fb := commandFor(*res.Value, ev, false)
		fallback = &fb
	}
	next := chord.Extend(ev.Key, fallback, res.NextKeys)
	fx := values.Effect{Kind: "timeout", Token: next.Token()}
	trace := traceFor(ev, chord.Keys(), values.OutcomePending, chain, res.Value, res.Kind.String())
	return values.NewEvaluation(values.OutcomePending, screen.WithChord(next), nil, false, &fx, chain, trace)
}

func awaitCharacter(ev values.KeyEvent, screen values.Screen, chain values.ResponderChain, binding values.LiveBinding, command values.Command) values.Evaluation {
	next := screen.Chord().AwaitCharacter(ev.Key, command)
	return finish(values.OutcomePending, ev, screen.WithChord(next), nil, chain, &binding, "awaiting one printable character")
}

func brokenChord(ev values.KeyEvent, screen values.Screen, chain values.ResponderChain) values.Evaluation {
	chord := screen.Chord()
	cleared := screen.WithChord(chord.Clear())
	cmd, ok := chord.Fallback()
	if !ok {
		return finish(values.OutcomeUnmatched, ev, cleared, nil, chain, nil, "broken prefix")
	}
	trace := traceFor(ev, chord.Keys(), values.OutcomeMatched, chain, nil, "fallback fired; replay key")
	return values.NewEvaluation(values.OutcomeMatched, cleared, &cmd, true, nil, chain, trace)
}

func evalTimeout(ev values.TimeoutEvent, screen values.Screen, chain values.ResponderChain) values.Evaluation {
	chord := screen.Chord()
	cmd, ok := chord.Fallback()
	if chord.Token() != ev.Token || !ok {
		trace := values.KeyTrace{Prefix: chord.Keys(), Outcome: values.OutcomeUnmatched, Note: "stale timeout"}
		return values.NewEvaluation(values.OutcomeUnmatched, screen, nil, false, nil, chain, trace)
	}
	trace := values.KeyTrace{Prefix: chord.Keys(), Outcome: values.OutcomeMatched, Note: "timeout fallback"}
	return values.NewEvaluation(values.OutcomeMatched, screen.WithChord(chord.Clear()), &cmd, false, nil, chain, trace)
}

func commandFor(lb values.LiveBinding, ev values.KeyEvent, byClass bool) values.Command {
	if !byClass && len(lb.Rule.Args) == 0 {
		return values.Command{Verb: lb.Rule.Verb, Owner: lb.Capability.Owner}
	}
	size := len(lb.Rule.Args)
	if byClass {
		size++
	}
	args := make(values.Args, size)
	maps.Copy(args, lb.Rule.Args)
	if byClass {
		text := keyText(ev)
		args["key"] = values.LiteralText(ev.Key)
		args["text"] = text
		if isReference(text) {
			args["text"] = values.LiteralText(text)
		}
	}
	return values.Command{Verb: lb.Rule.Verb, Args: args, Owner: lb.Capability.Owner}
}

func finish(out values.Outcome, ev values.KeyEvent, screen values.Screen, cmd *values.Command, chain values.ResponderChain, winner *values.LiveBinding, note string) values.Evaluation {
	trace := traceFor(ev, screen.Chord().Keys(), out, chain, winner, note)
	return values.NewEvaluation(out, screen, cmd, false, nil, chain, trace)
}

func traceFor(ev values.KeyEvent, prefix []string, out values.Outcome, chain values.ResponderChain, winner *values.LiveBinding, note string) values.KeyTrace {
	bindings := chain.Bindings()
	shadowed := chain.Shadowed()
	cands := make([]values.Candidate, 0, len(bindings)+len(shadowed))
	for _, lb := range bindings {
		cands = append(cands, values.Candidate{Rule: lb.Rule, Depth: lb.Depth, Active: true})
	}
	for _, lb := range shadowed {
		cands = append(cands, values.Candidate{Rule: lb.Rule, Depth: lb.Depth})
	}
	return values.KeyTrace{Key: ev.Key, Prefix: slices.Clone(prefix), Outcome: out, Winner: winner, Candidates: cands, Note: note}
}
