package ui

import (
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
	ReadsGraph      bool
	prepare         func(values.ViewInput, *values.Region, *viewPreparation)
	projectionState func(values.Region) any
}

func (a AdapterFunc) Key() string { return a.Name }

func (a AdapterFunc) MountedCollection(in values.ViewInput) (any, bool) {
	if a.CollectionInputs == nil {
		return nil, false
	}
	return a.CollectionInputs(in), true
}

func (a AdapterFunc) Build(in values.ViewInput) (ochazukeui.ViewNode, error) { return a.Fn(in) }

func (a AdapterFunc) DependsOnGraph() bool { return a.ReadsGraph || a.prepare != nil }

func usesGraph(component any) bool {
	dep, ok := component.(interface{ DependsOnGraph() bool })
	return ok && dep.DependsOnGraph()
}

func (r *ViewRegistry) dependsOnGraph(key string, in values.ViewInput) bool {
	if r.adapterDependsOnGraph(key) {
		return true
	}
	for _, key := range in.Decorators {
		decorator, _ := r.decorators.Lookup(key)
		if usesGraph(decorator) {
			return true
		}
	}
	c, _ := in.Params["composition"].(*composition)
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
