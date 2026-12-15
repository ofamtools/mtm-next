package subsystems

import (
	"fmt"
	"maps"
	"slices"

	"ofam.dev/mtm-next/subsystems/values"
)

// bindingMatrixContextSnapshot separates dispatch occupancy from declarations:
// a disabled guard or unbind is inspectable without claiming an available key.
type bindingMatrixContextSnapshot struct {
	NounKind     string
	Mode         string
	Rules        []values.BindingRule
	Declarations []values.BindingRule
	Verbs        []values.Map
}

// bindingMatrixScope supplies an explicit inspection mode while retaining the
// selected subject's capabilities, facts and binding profiles.
type bindingMatrixScope struct {
	values.Capable
	mode  string
	bases []string
	kinds []string
	facts values.Map
}

func (s bindingMatrixScope) LocalMode() string        { return s.mode }
func (s bindingMatrixScope) BaseModes() []string      { return slices.Clone(s.bases) }
func (s bindingMatrixScope) BindingKinds() []string   { return slices.Clone(s.kinds) }
func (s bindingMatrixScope) BindingFacts() values.Map { return maps.Clone(s.facts) }

// bindingMatrixContext always delegates guard, mode, class, unbind and capture
// precedence to the live action engine. Declaration filtering only determines
// which authored rows to display; it never determines occupied keys.
func (p *Prototype) bindingMatrixContext(screen values.Screen, args values.Args) (bindingMatrixContextSnapshot, error) {
	chain := p.actions.Evaluate(values.KeyEvent{}, screen).Chain()
	path := chain.Path()
	if kind := matrixContextName(args, "nounKind"); kind != "" {
		var err error
		path, err = p.bindingMatrixContextPath(path, screen, args)
		if err != nil {
			return bindingMatrixContextSnapshot{}, err
		}
		chain = p.actions.ChainForPath(path)
	}
	var out bindingMatrixContextSnapshot
	if len(path) > 0 {
		out.NounKind, out.Mode = path[0].NounKind(), path[0].LocalMode()
	}
	for _, binding := range chain.Bindings() {
		rule := binding.Rule
		rule.Keys = slices.Clone(binding.Keys)
		out.Rules = append(out.Rules, rule)
	}
	for _, choice := range p.commandChoices(chain, true, "") {
		out.Verbs = append(out.Verbs, choice.Raw())
	}
	records, err := p.reader.Query(values.QuerySpec{Kind: "binding"})
	if err != nil {
		return out, err
	}
	for _, rec := range records.Items() {
		rule, err := as[values.BindingRule](rec)
		if err != nil {
			return out, fmt.Errorf("binding %s: %w", rec.Ref(), err)
		}
		if matrixDeclarationInPath(rule, path) {
			out.Declarations = append(out.Declarations, rule)
		}
	}
	// Expanded row-derived sequences keep their declaration metadata and are
	// inspectable alongside the original keysFrom declaration.
	for _, binding := range slices.Concat(chain.Bindings(), chain.Shadowed()) {
		if binding.Rule.KeysFrom != "" {
			rule := binding.Rule
			rule.Keys = slices.Clone(binding.Keys)
			out.Declarations = append(out.Declarations, rule)
		}
	}
	return out, nil
}

func (p *Prototype) bindingMatrixContextPath(path []values.Capable, screen values.Screen, args values.Args) ([]values.Capable, error) {
	kind := matrixContextName(args, "nounKind")
	index := slices.IndexFunc(path, func(subject values.Capable) bool { return subject.NounKind() == kind })
	var subject values.Capable
	var parents []values.Capable
	if index >= 0 {
		subject = path[index]
		parents = path[index+1:]
	} else {
		schema, _ := p.reader.Schema(kind)
		subject = values.NewDraftRecord(values.Ref{Kind: kind, ID: "keyboard-context"}, schema, nil, p.reader)
		// A selected synthetic scope has the current page's settings and the
		// ordinary screen/app ancestors, without unrelated focused descendants.
		pageIndex := slices.IndexFunc(path, func(subject values.Capable) bool { return subject.Ref() == screen.Top().Page().Ref() })
		if pageIndex >= 0 {
			parents = path[pageIndex:]
		} else {
			parents = []values.Capable{screen.Top().Page()}
		}
	}
	mode := matrixContextName(args, "mode")
	if mode == "" {
		mode = subject.LocalMode()
	}
	bases := args.Strings("baseModes")
	if index >= 0 && len(bases) == 0 && args["facts"] == nil {
		if mode == subject.LocalMode() {
			return slices.Clone(path[index:]), nil
		}
		if changed, ok := p.bindingMatrixRuntimeMode(screen, subject.Ref(), mode); ok {
			return changed, nil
		}
	}
	if len(bases) == 0 && mode == subject.LocalMode() {
		bases = matrixBaseModes(subject)
	}
	if len(bases) == 0 {
		bases = p.bindingMatrixModeBases(mode)
	}
	facts := values.Map{}
	if source, ok := subject.(interface{ BindingFacts() values.Map }); ok {
		maps.Copy(facts, source.BindingFacts())
	}
	if supplied, ok := args["facts"].(values.Map); ok {
		maps.Copy(facts, supplied)
	}
	scope := bindingMatrixScope{Capable: subject, mode: mode, bases: bases, kinds: matrixBindingKinds(subject), facts: facts}
	return append([]values.Capable{scope}, parents...), nil
}

// bindingMatrixRuntimeMode edits only a copied screen through the same
// property writer used by inspectors, retaining native collection sources.
func (p *Prototype) bindingMatrixRuntimeMode(screen values.Screen, ref values.Ref, mode string) ([]values.Capable, bool) {
	for _, subject := range screen.RuntimeSubjects() {
		if subject.Ref() != ref {
			continue
		}
		next := subject.Apply(screen, values.Map{"mode": mode})
		path := p.actions.Evaluate(values.KeyEvent{}, next).Chain().Path()
		index := slices.IndexFunc(path, func(candidate values.Capable) bool { return candidate.Ref() == ref && candidate.LocalMode() == mode })
		if index >= 0 {
			return slices.Clone(path[index:]), true
		}
	}
	return nil, false
}

func matrixBaseModes(subject values.Capable) []string {
	if inherited, ok := subject.(interface{ BaseModes() []string }); ok {
		return inherited.BaseModes()
	}
	if inherited, ok := subject.(interface{ BaseMode() string }); ok && inherited.BaseMode() != "" {
		return []string{inherited.BaseMode()}
	}
	return nil
}

// Record wildcard inheritance and surface-provided profiles are the same
// profile inputs consumed by Actions; no key matching is performed here.
func matrixBindingKinds(subject values.Capable) []string {
	if inherited, ok := subject.(interface{ BindingKinds() []string }); ok {
		return inherited.BindingKinds()
	}
	kinds := []string{subject.NounKind()}
	if _, record := subject.(values.Record); record {
		kinds = append(kinds, "*")
	}
	return kinds
}

func (p *Prototype) bindingMatrixModeBases(mode string) []string {
	var bases []string
	seen := map[string]bool{mode: true}
	for mode != "" {
		record, err := p.reader.Load(values.Ref{Kind: "mode", ID: mode})
		if err != nil {
			break
		}
		base := record.Field("baseMode").DisplayText()
		if ref, ok := record.Field("baseMode").AsRef(); ok {
			base = ref.ID
		}
		if base == "" || seen[base] {
			break
		}
		seen[base] = true
		bases = append(bases, base)
		mode = base
	}
	return bases
}

func matrixDeclarationInPath(rule values.BindingRule, path []values.Capable) bool {
	for _, subject := range path {
		if !slices.Contains(matrixBindingKinds(subject), rule.NounKind) {
			continue
		}
		if rule.Mode == "" || rule.Mode == subject.LocalMode() || slices.Contains(matrixBaseModes(subject), rule.Mode) {
			return true
		}
	}
	return false
}

func matrixContextName(args values.Args, name string) string {
	if ref, ok := args.Ref(name); ok {
		return ref.ID
	}
	return args.String(name, "")
}
