package ui

import (
	"reflect"
	"sync/atomic"
	"time"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/ui"
)

type readerRevision struct {
	reader values.GraphReader
	rev    int64
}

func (p *projection) revision(reader values.GraphReader) int64 {
	if reader == nil {
		return 0
	}
	for _, stamp := range p.readers {
		if sameGraphReader(stamp.reader, reader) {
			return stamp.rev
		}
	}
	rev := reader.Rev()
	p.readers = append(p.readers, readerRevision{reader, rev})
	return rev
}

func sameGraphReader(a, b values.GraphReader) bool {
	t := reflect.TypeOf(a)
	return t == reflect.TypeOf(b) && (t == nil || reflect.ValueOf(a).Comparable() && reflect.ValueOf(b).Comparable() && a == b)
}

type viewDependencies struct {
	view, route, theme   string
	runtimeRev           uint64
	readerRev            int64
	size                 values.Size
	geometry             values.Rect
	input                values.ViewInput
	registry, decorators uint64
	hints                pickerHintSettings
	graph                graphDependencies
	graphPath            string
	graphHistory         []string
	graphHistoryCount    int
}

type graphDependencies struct {
	origin values.Record
	depth  int
	pinned map[string]values.Ref
	focus  []string
}

type pickerHintSettings struct {
	enabled         bool
	modes, alphabet string
	baseModes       []string
}

type mountedRevision struct {
	screen, page int64
}

type projectedView struct {
	deps       viewDependencies
	mounted    mountedRevision
	reader     values.GraphReader
	node       ui.ViewNode
	expires    time.Time
	properties []values.PropertyPresentation
	graph      values.RelationGraph
}

var projectionCacheKey atomic.Uint64

// projectView keeps only the last mounted projection at each placement. The
// immutable inputs share their record sets across turns, so DeepEqual stops
// at their shared slices and maps on hits. The draft belongs to its own input.
func (p RegionProjector) projectView(r values.Region, id string, in values.ViewInput, view, route string) ui.ViewNode {
	views := p.projector.views
	reader := p.page.Reader()
	deps := viewDependencies{
		view: view, route: route, theme: p.screen.Theme(), size: p.screen.Size(),
		registry: views.revision, decorators: views.decorators.revision, input: in,
	}
	deps.geometry, _ = p.screen.Layout().InnerRectOf(id)
	if settings := p.page.Settings(); settings != nil && in.Nav != nil {
		deps.hints.enabled = settings.Bool("picker.hintKeys", false)
		if deps.hints.enabled {
			deps.hints.modes = settings.String("picker.hintModes", "")
			deps.hints.alphabet = settings.String("picker.hintAlphabet", "")
			deps.hints.baseModes = r.BaseModes()
		}
	}
	if view == "relation-graph" && in.Record != nil {
		deps.graph.origin, _ = r.Nav().Selected()
		deps.graph.depth = r.GraphMaxDepth()
		deps.graph.pinned = r.GraphPinned()
		deps.graph.focus = values.Args(r.ViewParams()).Strings("focusRelations")
		deps.graphPath = r.GraphFocusedPath()
		deps.graphHistory = r.GraphTrail(values.RelationGraph{})
		deps.graphHistoryCount = r.GraphHistoryCount()
	}

	prepareGraph := !deps.graph.origin.Ref().IsZero() && in.Params["relationGraph"] == nil
	prepareProperties := view == "show" && in.Record != nil && in.Params["properties"] == nil
	previous, found := p.projector.previous[id]
	// Prepared values and adapters that resolve through the graph depend on
	// its revision. Mounted inputs already carry the data for pure adapters.
	graphDependent := views.dependsOnGraph(view, in) || prepareProperties || prepareGraph
	if graphDependent {
		deps.readerRev = p.output.revision(reader)
		runtime := p.projector.runtime
		if direct, ok := reader.(*Runtime); ok {
			runtime = direct
		}
		if runtime != nil {
			deps.runtimeRev = runtime.projectionRevision()
		}
	} else {
		reader = nil
	}
	cacheable := !graphDependent || reader != nil && sameGraphReader(reader, reader)
	sameReader := cacheable && sameGraphReader(reader, previous.reader)
	mounted := mountedRevision{p.screen.StoreRev(), p.page.Revision()}
	if found && sameReader && views.sameProjectionInputs(deps, previous.deps, mounted != previous.mounted) &&
		(previous.expires.IsZero() || p.output.now.Before(previous.expires)) {
		previous.deps.input.Nav, previous.deps.input.Set = in.Nav, in.Set
		previous.mounted = mounted
		p.projector.current[id] = previous
		return previous.node
	}

	// Keep the dependency snapshot and the adapter's mutable parameter
	// containers separate. Mounted value objects share immutable storage.
	deps.input.Params = values.CopyJSONMap(in.Params)
	in.Params = values.CopyJSONMap(in.Params)
	if in.Nav != nil && deps.hints.enabled {
		nav := r.WithPickerHints(p.page.Settings()).Nav()
		in.Nav = &nav
		if rec, ok := nav.Selected(); ok {
			in.Record = &rec
		}
	}
	result := projectedView{deps: deps, mounted: mounted, reader: reader}
	if _, fixed := in.Params["now"].(time.Time); !fixed {
		in.Params["now"] = p.output.now
		in.Params[timestampExpiryParam] = &result.expires
	}
	sameData := found && sameReader && deps.view == previous.deps.view &&
		deps.readerRev == previous.deps.readerRev && deps.runtimeRev == previous.deps.runtimeRev
	if prepareProperties {
		if sameData && previous.deps.input.Params["properties"] == nil && reflect.DeepEqual(deps.input.Record, previous.deps.input.Record) {
			result.properties = previous.properties
		} else {
			result.properties = in.Record.PresentProperties()
		}
		in.Params["properties"] = result.properties
	}
	if prepareGraph {
		if sameData && previous.deps.input.Params["relationGraph"] == nil && reflect.DeepEqual(deps.graph, previous.deps.graph) {
			result.graph = previous.graph
		} else {
			result.graph, _ = r.BuildRegionRelationGraph()
		}
		in.Params["relationGraph"] = result.graph
		in.Params["focusedPath"] = deps.graphPath
		in.Params["graphTrail"] = r.GraphTrail(result.graph)
		in.Params["graphHistoryCount"] = deps.graphHistoryCount
	}
	prepareApprovals(in, view)
	node, err := views.Build(view, in)
	if err != nil {
		p.output.warn(err)
		return textNode(id, err.Error(), "error")
	}
	// Scroll state is keyed by route so it never bleeds across selections.
	node = newNodeBuilder(node).WithProp("scrollKey", r.ID()+"@"+route).WithFact("view", view).Node()
	if cacheable {
		if len(node.Children) == 0 && node.CacheKey == 0 && node.Kind != ui.KindRaw {
			node.CacheKey = projectionCacheKey.Add(1)
		}
		result.node = node
		p.projector.current[id] = result
	}
	return node
}

func (r *ViewRegistry) sameProjectionInputs(current, prior viewDependencies, remounted bool) bool {
	// Prefer the shared navigation values on ordinary turns. A source refresh
	// can replace the full collection while leaving a mounted viewport equal.
	if !remounted && reflect.DeepEqual(current, prior) {
		return true
	}
	if current.hints.enabled || prior.hints.enabled || current.view != prior.view {
		return remounted && reflect.DeepEqual(current, prior)
	}
	adapter, _ := r.Lookup(current.view)
	collection, ok := adapter.(interface {
		MountedCollection(values.ViewInput) (any, bool)
	})
	if !ok {
		return remounted && reflect.DeepEqual(current, prior)
	}
	currentInput, priorInput := current.input, prior.input
	current.input.Nav, current.input.Set = nil, nil
	prior.input.Nav, prior.input.Set = nil, nil
	if !reflect.DeepEqual(current, prior) {
		return false
	}
	mounted, declared := collection.MountedCollection(currentInput)
	if !declared {
		current.input, prior.input = currentInput, priorInput
		return remounted && reflect.DeepEqual(current, prior)
	}
	previous, _ := collection.MountedCollection(priorInput)
	return reflect.DeepEqual(mounted, previous)
}
