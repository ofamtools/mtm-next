package actions

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"ofam.dev/mtm-next/subsystems/capabilities"
	"ofam.dev/mtm-next/subsystems/values"
)

// Execute runs a Ready evaluation's command: a statically registered verb
// expands into its composedOf steps, anything else runs as one atomic step.
// An evaluation that is not Ready yields a completed run with no steps.
func (e *engine) Execute(eval values.Evaluation) values.ActionRun {
	cmd, ok := eval.Command()
	var initial values.Map
	if ok {
		if call, hasCall := cmd.Args[values.CallContextKey]; hasCall {
			initial = values.Map{values.CallContextKey: call}
		}
	}
	rs := values.NewRunState(eval.Screen(), initial)
	if !ok {
		return complete(rs)
	}
	return e.execute(rs, cmd, e.open(), eval.Chain(), nil, false, complete)
}

type continuation func(values.RunState) values.ActionRun

func complete(rs values.RunState) values.ActionRun {
	return values.NewActionRun(rs, true, nil)
}

type invocation struct {
	command values.Command
	route   string
	step    bool
}

func (e *engine) execute(rs values.RunState, cmd values.Command, catalog values.Catalog, chain values.ResponderChain, stack []invocation, stepCall bool, after continuation) values.ActionRun {
	route := rs.Screen().ActiveRoute().Key()
	composedPath := stepCall
	for _, active := range slices.Backward(stack) {
		if active.route == route && active.command.Verb == cmd.Verb &&
			(composedPath || reflect.DeepEqual(active.command, cmd)) {
			return after(rs.Fail(fmt.Errorf("actions: recursive invocation of %q on %s", cmd.Verb, route)))
		}
		// Explicit invocations keep the command-and-route recursion check.
		composedPath = composedPath && active.step
	}
	stack = append(slices.Clone(stack), invocation{command: cmd, route: route, step: stepCall})
	if sub, ok := cmd.Args["subject"].(values.Capable); ok {
		if slices.ContainsFunc(chain.Path(), func(c values.Capable) bool { return c.Ref() == sub.Ref() }) {
			chain = chain.PreferOwner(sub.Ref())
		} else {
			chain = newBindingTable(catalog, e.globals).Build(append([]values.Capable{sub}, chain.Path()...))
		}
	}
	subject, explicit := cmd.Args["subject"]
	if !explicit {
		if stepCall {
			subject, _ = rs.Value("$subject")
		} else {
			subject = subjectOf(chain, cmd)
		}
	}
	spec, ok := catalog.Verb(cmd.Verb)
	if !ok {
		spec.ID = cmd.Verb
	}
	var forward func(any) any
	if stepCall {
		forward = func(value any) any { return resolvedArg{value} }
	}
	steps := spec.ExpandWith(commandArgs(cmd), forward)
	var owner values.Ref
	if len(steps) == 1 && steps[0].Verb == cmd.Verb {
		owner = cmd.Owner
	} else if !cmd.Owner.IsZero() {
		chain = chain.PreferOwner(cmd.Owner)
	}
	return newStepRunner(e, catalog, chain, stack, after).Run(rs.WithSubject(subject), steps, owner)
}

// Cancel clears any pending chord on the run's Screen and marks it cancelled.
func (e *engine) Cancel(run values.ActionRun) values.ActionRun {
	st := run.State()
	st = st.WithScreen(st.Screen().WithChord(st.Screen().Chord().Clear()))
	return values.NewActionRun(st, run.Completed(), nil).MarkCancelled()
}

// subjectOf is the selected record on the walked chain, else the command owner.
func subjectOf(chain values.ResponderChain, cmd values.Command) any {
	var focused values.Record
	for _, obj := range chain.Path() {
		if rec, ok := obj.(values.Record); ok {
			if rec.Ref() == cmd.Owner {
				return rec
			}
			if focused.Ref().IsZero() {
				focused = rec
			}
		}
	}
	if !focused.Ref().IsZero() {
		return focused
	}
	if cmd.Owner.IsZero() {
		return nil
	}
	return cmd.Owner
}

func commandArgs(cmd values.Command) values.Args {
	args := make(values.Args, len(cmd.Args)+1)
	maps.Copy(args, cmd.Args)
	delete(args, values.CallContextKey)
	if _, set := args["count"]; !set && cmd.Count > 0 {
		args["count"] = cmd.Count
	}
	return args
}

// StepRunner threads action state through a command's steps and continuations.
type StepRunner struct {
	engine  *engine
	catalog values.Catalog
	chain   values.ResponderChain
	stack   []invocation
	after   continuation
}

func newStepRunner(e *engine, catalog values.Catalog, chain values.ResponderChain, stack []invocation, after continuation) StepRunner {
	return StepRunner{engine: e, catalog: catalog, chain: chain, stack: stack, after: after}
}

// Run advances through the steps until they complete, fail or ask for an
// asynchronous result or nested invocation.
func (r StepRunner) Run(rs values.RunState, steps []values.StepSpec, owner values.Ref) values.ActionRun {
	for i, step := range steps {
		before := len(rs.Effects())
		next, stepCall := r.runOne(rs, step, owner)
		rs = next
		if rs.Err() != nil {
			return r.after(rs)
		}
		remaining := steps[i+1:]
		if awaitsAsync(rs.Effects()[before:]) {
			return r.PauseForAsync(rs, remaining)
		}
		if st, cmd, ok := rs.TakeInvocation(); ok {
			var composed *values.StepSpec
			if stepCall {
				composed = &step
			}
			return r.invoke(st, cmd, remaining, composed)
		}
	}
	return r.after(rs)
}

// PauseForAsync resumes the remaining steps after the result is available.
func (r StepRunner) PauseForAsync(rs values.RunState, remaining []values.StepSpec) values.ActionRun {
	return values.NewActionRun(rs, false, func(st values.RunState, ev values.EffectResultEvent) values.ActionRun {
		if ev.Err != nil {
			return r.after(st.Fail(ev.Err))
		}
		return r.resume(st.WithValue(ev.Slot, ev.Value), remaining)
	})
}

func (r StepRunner) resume(rs values.RunState, remaining []values.StepSpec) values.ActionRun {
	if st, cmd, ok := rs.TakeInvocation(); ok {
		return r.invoke(st, cmd, remaining, nil)
	}
	return r.Run(rs, remaining, values.Ref{})
}

func (r StepRunner) invoke(rs values.RunState, cmd values.Command, remaining []values.StepSpec, step *values.StepSpec) values.ActionRun {
	subject, _ := rs.Value("$subject")
	catalog, chain := r.catalog, r.chain
	if step == nil {
		catalog = r.engine.open()
		chain = r.engine.Chain(rs.Screen(), catalog)
	}
	return r.engine.execute(rs, cmd, catalog, chain, r.stack, step != nil, func(st values.RunState) values.ActionRun {
		if step == nil {
			st = st.WithSubject(subject)
		} else {
			st = traceStep(st.RestoreCaller(rs, step.As), step.Verb, cmd.Owner)
		}
		if st.Err() != nil {
			return r.after(st)
		}
		return r.Run(st, remaining, values.Ref{})
	})
}

func awaitsAsync(fx []values.Effect) bool {
	for _, f := range fx {
		if f.Kind == "async" {
			return true
		}
	}
	return false
}

// RunOne guards and resolves a step, then applies its atomic handler or
// queues a composed step's invocation.
func (r StepRunner) RunOne(rs values.RunState, step values.StepSpec, target values.Ref) values.RunState {
	next, _ := r.runOne(rs, step, target)
	return next
}

// runOne also reports whether the invocation came from the catalog step.
func (r StepRunner) runOne(rs values.RunState, step values.StepSpec, target values.Ref) (values.RunState, bool) {
	resolver := newRefResolver(rs.Values())
	if step.When != "" {
		page := rs.Screen().Top().Page()
		active, _ := page.FocusedLeaf()
		resolver.settings = active.Settings()
		if resolver.settings == nil {
			resolver.settings = page.Settings()
		}
	}
	pass, err := parseGuard(step.When).Eval(resolver)
	if err != nil {
		return failStep(rs, step.Verb, err), false
	}
	if !pass {
		return rs.WithStep(values.StepTrace{Verb: step.Verb, Skipped: true}), false
	}
	var parent string
	if len(r.stack) > 0 {
		parent = r.stack[len(r.stack)-1].command.Verb
	}
	if _, composed := nestedComposition(r.catalog, parent, step.Verb); composed {
		return rs.Invoke(values.Command{Verb: step.Verb, Args: resolver.ResolveArgs(step.Args), Owner: target}), true
	}
	apply, owner, ok := r.handler(step.Verb, target)
	if ok {
		return finishStep(apply(rs, resolver.ResolveArgs(step.Args)), step, owner), false
	}
	return failStep(rs, step.Verb, fmt.Errorf("actions: no live capability or global step for %q", step.Verb)), false
}

// A step using its enclosing verb's name calls that verb's atomic handler.
func nestedComposition(cat values.Catalog, parent, verb string) (values.VerbSpec, bool) {
	if verb == parent {
		return values.VerbSpec{}, false
	}
	spec, ok := cat.Verb(verb)
	return spec, ok && spec.IsComposed()
}

func failStep(rs values.RunState, verb string, err error) values.RunState {
	return rs.WithStep(values.StepTrace{Verb: verb, Err: err.Error()}).Fail(err)
}

func finishStep(next values.RunState, step values.StepSpec, owner values.Ref) values.RunState {
	next = traceStep(next, step.Verb, owner)
	if next.Err() == nil && step.As != "" {
		prev, _ := next.Value("$prev")
		next = next.WithValue(step.As, prev)
	}
	return next
}

func traceStep(rs values.RunState, verb string, owner values.Ref) values.RunState {
	trace := values.StepTrace{Verb: verb, Owner: owner}
	if err := rs.Err(); err != nil {
		trace.Err = err.Error()
	}
	return rs.WithStep(trace)
}

// handler finds the live capability on the walked chain, else a global step.
func (r StepRunner) handler(verb string, target values.Ref) (StepFunc, values.Ref, bool) {
	c, ok := r.capability(verb, target)
	if ok && c.Apply != nil {
		return c.Apply, c.Owner, true
	}
	if g := r.engine.globalStep(verb); g != nil {
		return g, values.Ref{}, true
	}
	return nil, values.Ref{}, false
}

func (r StepRunner) capability(verb string, target values.Ref) (values.Capability, bool) {
	if target.IsZero() {
		// Implicit commands see the winner recorded when the chain was evaluated.
		return r.chain.Lookup(verb)
	}
	return capabilities.GetOwned(r.chain.Path(), verb, target)
}

func (e *engine) globalStep(verb string) StepFunc { return e.globals[verb] }

// RefResolver resolves the values visible to a step.
type RefResolver struct {
	values   values.Map
	settings values.SettingsReader
}

func newRefResolver(vals values.Map) RefResolver { return RefResolver{values: vals} }

// ResolveArgs resolves the references in the step's named arguments.
func (r RefResolver) ResolveArgs(args values.Args) values.Args {
	if args == nil {
		return values.Args{}
	}
	return r.Resolve(args).(values.Args)
}

func isReference(s string) bool {
	return s == "$subject" || s == "$prev" || strings.HasPrefix(s, "$step.") ||
		strings.HasPrefix(s, "$subject.") || strings.HasPrefix(s, "$prev.")
}

type literalArg string

// resolvedArg protects a forwarded result from being resolved a second time.
type resolvedArg struct{ value any }

// Resolve replaces "$subject", "$prev", "$step.<name>" and their
// map keys or ".first" / ".len" accessors with values from earlier steps.
func (r RefResolver) Resolve(v any) any {
	return values.TransformArg(v, r.resolveLeaf)
}

func (r RefResolver) resolveLeaf(v any) any {
	if text, ok := v.(literalArg); ok {
		return string(text)
	}
	if arg, ok := v.(resolvedArg); ok {
		return arg.value
	}
	s, ok := v.(string)
	if !ok || !isReference(s) {
		return v
	}
	if val, found := r.values[s]; found {
		return val
	}
	base, accessor, cut := cutLast(s, ".")
	if !cut {
		return nil
	}
	if fields, ok := r.values[base].(values.Map); ok {
		if value, exists := fields[accessor]; exists {
			return value
		}
	}
	if record, ok := r.values[base].(values.Record); ok {
		switch accessor {
		case "ref":
			return record.Ref()
		case "id":
			return record.Ref().ID
		default:
			if field := record.Field(accessor); !field.IsZero() {
				return field.Value
			}
		}
	}
	switch accessor {
	case "first":
		return firstOf(r.values[base])
	case "len":
		return lenOf(r.values[base])
	}
	return nil
}

func cutLast(s, sep string) (string, string, bool) {
	i := strings.LastIndex(s, sep)
	if i < 0 {
		return s, "", false
	}
	return s[:i], s[i+len(sep):], true
}

func firstOf(v any) any {
	if set, ok := v.(values.RecordSet); ok {
		if rec, has := set.First(); has {
			return rec
		}
		return nil
	}
	rv := reflect.ValueOf(v)
	if rv.Kind() == reflect.Slice || rv.Kind() == reflect.Array {
		if rv.Len() == 0 {
			return nil
		}
		return rv.Index(0).Interface()
	}
	return v
}

func lenOf(v any) int {
	if v == nil {
		return 0
	}
	if set, ok := v.(values.RecordSet); ok {
		return set.Len()
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Slice, reflect.Array, reflect.Map, reflect.String:
		return rv.Len()
	}
	return 1
}

// GuardExpr holds the tokens of a step's When expression.
type GuardExpr struct {
	expr   string
	fields []string
}

func parseGuard(expr string) GuardExpr {
	fields := strings.Fields(expr)
	if len(fields) >= 3 {
		rhs := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(expr), fields[0]))
		rhs = strings.TrimSpace(strings.TrimPrefix(rhs, fields[1]))
		if strings.HasPrefix(rhs, `"`) {
			fields = append(fields[:2], rhs)
		}
	}
	return GuardExpr{expr: expr, fields: fields}
}

// Eval evaluates an empty guard, a truth test or a binary comparison.
func (g GuardExpr) Eval(r RefResolver) (bool, error) {
	switch len(g.fields) {
	case 0:
		return true, nil
	case 1:
		value, err := r.guardValue(g.fields[0], false)
		return truthy(value), err
	case 3:
		rhs, err := r.literal(g.fields[2])
		if err != nil {
			return false, fmt.Errorf("actions: cannot parse when guard %q: %w", g.expr, err)
		}
		lhs, err := r.guardValue(g.fields[0], rhs)
		if err != nil {
			return false, err
		}
		return compare(g.fields[1], lhs, rhs)
	}
	return false, fmt.Errorf("actions: cannot parse when guard %q", g.expr)
}

func truthy(v any) bool {
	if b, ok := v.(bool); ok {
		return b
	}
	return !isNil(v)
}

func (r RefResolver) literal(s string) (any, error) {
	switch s {
	case "nil":
		return nil, nil
	case "true":
		return true, nil
	case "false":
		return false, nil
	}
	if strings.HasPrefix(s, `"`) {
		return strconv.Unquote(s)
	}
	if n, err := strconv.Atoi(s); err == nil {
		return n, nil
	}
	return r.Resolve(s), nil
}

func (r RefResolver) guardValue(term string, like any) (any, error) {
	key, setting := strings.CutPrefix(term, "settings.")
	if !setting {
		return r.Resolve(term), nil
	}
	settings := r.settings
	if settings == nil {
		settings = values.Args(nil)
	}
	switch like.(type) {
	case string:
		return settings.String(key, ""), nil
	case bool:
		return settings.Bool(key, false), nil
	case int, int64, float64:
		return settings.Int(key, 0), nil
	}
	return nil, fmt.Errorf("actions: setting guard %q needs a string, boolean, or numeric comparison", term)
}

func isNil(v any) bool {
	if v == nil {
		return true
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Pointer, reflect.Map, reflect.Slice, reflect.Interface, reflect.Func:
		return rv.IsNil()
	}
	return false
}

func compare(op string, lhs, rhs any) (bool, error) {
	if isNil(lhs) || isNil(rhs) {
		return compareEquality(op, isNil(lhs) == isNil(rhs))
	}
	if r, ok := rhs.(int); ok {
		if l, lok := toInt(lhs); lok {
			return compareInts(op, l, r)
		}
	}
	return compareEquality(op, fmt.Sprint(lhs) == fmt.Sprint(rhs))
}

func compareEquality(op string, equal bool) (bool, error) {
	switch op {
	case "==":
		return equal, nil
	case "!=":
		return !equal, nil
	}
	return false, fmt.Errorf("actions: operator %q needs numbers", op)
}

func compareInts(op string, l, r int) (bool, error) {
	switch op {
	case "==":
		return l == r, nil
	case "!=":
		return l != r, nil
	case ">":
		return l > r, nil
	case "<":
		return l < r, nil
	case ">=":
		return l >= r, nil
	case "<=":
		return l <= r, nil
	}
	return false, fmt.Errorf("actions: unknown operator %q", op)
}

func toInt(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case float64:
		return int(n), true
	}
	return 0, false
}
