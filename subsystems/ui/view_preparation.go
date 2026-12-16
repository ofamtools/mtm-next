package ui

import (
	"fmt"
	"maps"
	"reflect"
	"strings"
	"time"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

// A mounted projection shares preparation with every adapter it invokes.
// Each result holds only the values used in that projection.
type viewPreparation struct {
	view, id          string
	region            values.Region
	reader            values.GraphReader
	settings          values.SettingsReader
	previous, current map[preparationKey]preparedValue
}

type preparationKey struct {
	placement, param string
	ref              values.Ref
}

type preparedValue struct {
	input, value any
}

func prepareValue[T any](p *viewPreparation, in values.ViewInput, param string, ref values.Ref, input any, resolve func() T) T {
	key := preparationKey{placement: values.Args(in.Params).String("id", ""), param: param, ref: ref}
	if p.current == nil {
		p.current = make(map[preparationKey]preparedValue)
	}
	for _, cache := range []map[preparationKey]preparedValue{p.current, p.previous} {
		if prior, ok := cache[key]; ok && reflect.DeepEqual(prior.input, input) {
			if value, ok := prior.value.(T); ok {
				p.current[key] = prior
				return value
			}
		}
	}
	value := resolve()
	p.current[key] = preparedValue{input: input, value: value}
	return value
}

// Build runs the adapter registered under key.
func (r *ViewRegistry) Build(key string, in values.ViewInput) (ochazukeui.ViewNode, error) {
	return r.build(key, in, nil)
}

func (r *ViewRegistry) build(key string, in values.ViewInput, prep *viewPreparation) (ochazukeui.ViewNode, error) {
	r.mu.RLock()
	a, ok := r.adapters[key]
	focusID := ""
	if !ok && strings.HasPrefix(key, "show.") {
		a, ok = r.adapters["show"]
		focusID = strings.TrimPrefix(key, "show.")
	}
	if !ok {
		fallback := ""
		if in.Record != nil {
			fallback = "show"
		} else if in.Nav != nil || in.Set != nil {
			fallback = "cards"
		}
		if fallback != "" {
			key = fallback
			a, ok = r.adapters[key]
		}
	}
	r.mu.RUnlock()
	if !ok {
		return ochazukeui.ViewNode{}, fmt.Errorf("ui: no view adapter %q", key)
	}
	in.Params = maps.Clone(in.Params)
	if in.Params == nil {
		in.Params = values.Map{}
	}
	if focusID != "" {
		in.Params["showFocus"] = focusID
	}
	if _, ok := in.Params["now"].(time.Time); !ok {
		in.Params["now"] = time.Now()
	}
	adapter, _ := a.adapter.(AdapterFunc)
	r.prepareDiagnostics(key, &in, prep)
	if prep != nil {
		if composed, ok := in.Params["composition"].(*composition); ok && composed != nil {
			scoped := *composed
			scoped.buildLeaf = func(key string, in values.ViewInput) (ochazukeui.ViewNode, error) {
				return r.build(key, in, prep)
			}
			in.Params["composition"] = &scoped
		}
		if adapter.prepare != nil || adapter.prepareInput != nil {
			var mounted *values.Region
			if key == prep.view && nodeID(in, key) == prep.id {
				mounted = &prep.region
			}
			if adapter.prepareInput != nil {
				adapter.prepareInput(&in, mounted, prep)
			}
			if adapter.prepare != nil {
				adapter.prepare(in, mounted, prep)
			}
		}
	}
	if adapter, ok := a.adapter.(interface {
		buildPrepared(values.ViewInput, *viewPreparation) (ochazukeui.ViewNode, error)
	}); ok {
		return finalizeView(func(in values.ViewInput) (ochazukeui.ViewNode, error) {
			return adapter.buildPrepared(in, prep)
		})(in)
	}
	return a.build(in)
}

func finalizeView(build viewBuilder) viewBuilder {
	return func(in values.ViewInput) (ochazukeui.ViewNode, error) {
		node, err := build(in)
		if err == nil {
			if in.Input != nil && node.Kind == ochazukeui.KindTree {
				node = withTreeInput(node, *in.Input, values.Args(in.Params).Bool("inPlaceCursor", true))
			}
			node = withRecordThemes(node, in)
			node = withDiagnostics(node, in)
		}
		return node, err
	}
}

type relationGraphInput struct {
	origin values.Record
	depth  int
	pinned map[string]values.Ref
	focus  []string
}

func regionRelationGraphState(r values.Region) any {
	return struct {
		depth, historyCount int
		path                string
		pinned              map[string]values.Ref
		trail               []string
	}{
		r.GraphMaxDepth(), r.GraphHistoryCount(), r.GraphFocusedPath(),
		r.GraphPinned(), r.GraphTrail(values.RelationGraph{}),
	}
}

func prepareRelationGraph(in values.ViewInput, mounted *values.Region, prep *viewPreparation) {
	if in.Params["relationGraph"] != nil {
		return
	}
	rec, err := inputRecord(in)
	if err != nil {
		return
	}
	args := values.Args(in.Params)
	input := relationGraphInput{origin: rec, depth: args.Int("maxDepth", 2), focus: args.Strings("focusRelations")}
	if mounted != nil {
		input.depth, input.pinned = mounted.GraphMaxDepth(), mounted.GraphPinned()
	}
	graph := prepareValue(prep, in, "relationGraph", rec.Ref(), input, func() values.RelationGraph {
		return input.origin.BuildRelationGraph(input.depth, input.pinned, input.focus)
	})
	in.Params["relationGraph"] = graph
	if mounted != nil {
		in.Params["focusedPath"] = mounted.GraphFocusedPath()
		in.Params["graphTrail"] = mounted.GraphTrail(graph)
		in.Params["graphHistoryCount"] = mounted.GraphHistoryCount()
	}
}
