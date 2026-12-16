package ui

import (
	"slices"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

// ViewAdapter builds one ochazuke ViewNode tree from a ViewInput.
type ViewAdapter interface {
	Key() string
	Build(in values.ViewInput) (ochazukeui.ViewNode, error)
}

// AdapterFunc adapts a plain function into a ViewAdapter.
type AdapterFunc struct {
	Name string
	Fn   func(in values.ViewInput) (ochazukeui.ViewNode, error)
	// CollectionInputs optionally describes the mounted collection values Build uses.
	CollectionInputs func(values.ViewInput) any
	// ReadsGraph declares that Build resolves data through its input records.
	ReadsGraph bool
	// Traits declares the interaction profile this adapter contributes to regions
	// and composed templates.
	Traits          values.ViewTraits
	prepareInput    func(*values.ViewInput, *values.Region, *viewPreparation)
	prepare         func(values.ViewInput, *values.Region, *viewPreparation)
	projectionState func(values.Region) any
	textEditor      textEditorFactory
}

func (a AdapterFunc) Key() string { return a.Name }

func (a AdapterFunc) MountedCollection(in values.ViewInput) (any, bool) {
	if a.CollectionInputs == nil {
		return nil, false
	}
	return a.CollectionInputs(in), true
}

func (a AdapterFunc) Build(in values.ViewInput) (ochazukeui.ViewNode, error) { return a.Fn(in) }

func (a AdapterFunc) DependsOnGraph() bool {
	return a.ReadsGraph || a.prepare != nil || a.prepareInput != nil
}

func (a AdapterFunc) ViewTraits() values.ViewTraits {
	if !a.Traits.IsZero() {
		traits := a.Traits.Clone()
		if a.Name != "" && a.Name != "composition" && !slices.Contains(traits.LeafViews, a.Name) {
			traits.LeafViews = append([]string{a.Name}, traits.LeafViews...)
		}
		return traits
	}
	return values.DefaultViewTraits(a.Name)
}

func usesGraph(component any) bool {
	dep, ok := component.(interface{ DependsOnGraph() bool })
	return ok && dep.DependsOnGraph()
}

// Traits returns the pure-data interaction profile declared by key's adapter.
func (r *ViewRegistry) Traits(key string) values.ViewTraits {
	if key == "" || key == "composition" {
		return values.ViewTraits{}
	}
	if r != nil {
		if adapter, ok := r.Lookup(key); ok {
			if provider, ok := adapter.(interface{ ViewTraits() values.ViewTraits }); ok {
				traits := provider.ViewTraits()
				if !slices.Contains(traits.LeafViews, key) {
					traits.LeafViews = append([]string{key}, traits.LeafViews...)
				}
				return traits
			}
		}
	}
	return values.DefaultViewTraits(key)
}

func (r *ViewRegistry) dependsOnGraph(key string, in values.ViewInput) bool {
	if values.Args(in.Params).String("diagnostic", "") != "" {
		return true
	}
	if key == "tree" {
		if hasOutlineGutters(in) || hasOutlineRelatedStatusBadges(in) {
			return true
		}
	} else if key != "composition" && r.adapterDependsOnGraph(key) {
		return true
	}
	for _, key := range in.Decorators {
		decorator, _ := r.decorators.Lookup(key)
		if usesGraph(decorator) {
			return true
		}
	}
	c := r.compositionForInput(in)
	if c == nil {
		return false
	}
	if r.partDependsOnGraph(c.root) {
		return true
	}
	for _, template := range c.templates {
		if r.partDependsOnGraph(template) {
			return true
		}
	}
	return false
}

func (r *ViewRegistry) adapterDependsOnGraph(key string) bool {
	adapter, _ := r.Lookup(key)
	return usesGraph(adapter)
}

func (r *ViewRegistry) partDependsOnGraph(p *part) bool {
	if p == nil {
		return false
	}
	if spec, ok := p.Leaf.(values.Map); ok {
		return r.adapterDependsOnGraph(values.Args(spec).String("viewKey", ""))
	}
	for _, branch := range [][]*part{p.Stack, p.Split, {p.Body, p.Else}} {
		for _, child := range branch {
			if r.partDependsOnGraph(child) {
				return true
			}
		}
	}
	return false
}
