package subsystems

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
)

func (g *nounGraph) shortestPaths(from, to values.Ref, schema bool) []values.Map {
	links := g.liveLinks
	_, hasFrom := g.records[from]
	_, hasTo := g.records[to]
	if schema {
		links = g.schemaLinks
		_, hasFrom = g.schemas[from.ID]
		_, hasTo = g.schemas[to.ID]
	}
	if !hasFrom || !hasTo {
		return nil
	}
	label := func(ref values.Ref) string {
		if schema {
			return ref.ID
		}
		return ref.String()
	}
	var rows []values.Map
	links.eachShortestPath(from, to, func(path []nounGraphEdge) {
		var text strings.Builder
		text.WriteString(label(from))
		at := from
		for _, edge := range path {
			next, direction := edge.relativeTo(at)
			if direction == "outgoing" {
				fmt.Fprintf(&text, " —[%s]→ %s", edge.property, label(next))
			} else {
				fmt.Fprintf(&text, " —[%s]← %s", edge.property, label(next))
			}
			at = next
		}
		description := text.String()
		rows = append(rows, values.Map{
			"title": description, "text": description, "hops": len(path),
			"targetRef": to.String(), "fromRef": from.String(),
		})
	})
	return rows
}

// eachShortestPath stores only the shortest predecessor DAG during BFS. Paths
// are emitted one at a time without copying prefixes while searching.
func (l nounGraphLinks) eachShortestPath(from, to values.Ref, yield func([]nounGraphEdge)) {
	queue := []values.Ref{from}
	distance := map[values.Ref]int{from: 0}
	previous := map[values.Ref][]nounGraphEdge{}
	for head := 0; head < len(queue); head++ {
		at := queue[head]
		depth := distance[at]
		if goal, found := distance[to]; found && depth >= goal {
			break
		}
		for _, edge := range l.incident[at] {
			next, _ := edge.relativeTo(at)
			if known, visited := distance[next]; visited {
				if known == depth+1 {
					previous[next] = append(previous[next], edge)
				}
				continue
			}
			distance[next] = depth + 1
			queue = append(queue, next)
			previous[next] = []nounGraphEdge{edge}
		}
	}
	size, found := distance[to]
	if !found {
		return
	}
	path := make([]nounGraphEdge, size)
	var emit func(values.Ref, int)
	emit = func(at values.Ref, length int) {
		if length == 0 {
			yield(path)
			return
		}
		for _, edge := range previous[at] {
			path[length-1] = edge
			prev, _ := edge.relativeTo(at)
			emit(prev, length-1)
		}
	}
	emit(to, size)
}

// articulationPoints uses the Tarjan DFS low-link rule on the undirected
// projection. Parallel named edges do not affect articulation.
func (l nounGraphLinks) articulationPoints(refs []values.Ref) []values.Ref {
	time := 0
	visited, low := map[values.Ref]int{}, map[values.Ref]int{}
	points := map[values.Ref]struct{}{}
	var walk func(values.Ref, values.Ref)
	walk = func(at, parent values.Ref) {
		time++
		visited[at], low[at] = time, time
		children := 0
		for _, edge := range l.incident[at] {
			next, _ := edge.relativeTo(at)
			if next == parent {
				continue
			}
			if visited[next] != 0 {
				low[at] = min(low[at], visited[next])
				continue
			}
			children++
			walk(next, at)
			low[at] = min(low[at], low[next])
			if !parent.IsZero() && low[next] >= visited[at] {
				points[at] = struct{}{}
			}
		}
		if parent.IsZero() && children > 1 {
			points[at] = struct{}{}
		}
	}
	for _, ref := range refs {
		if visited[ref] == 0 {
			walk(ref, values.Ref{})
		}
	}
	return slices.SortedFunc(maps.Keys(points), compareGraphRef)
}

// directedCycles reports strongly connected components with at least two
// nouns. Individual same-noun edges are reported separately as self refs.
func (l nounGraphLinks) directedCycles(refs []values.Ref) [][]values.Ref {
	time := 0
	visited, low := map[values.Ref]int{}, map[values.Ref]int{}
	onStack := map[values.Ref]bool{}
	var stack []values.Ref
	var cycles [][]values.Ref
	var walk func(values.Ref)
	walk = func(at values.Ref) {
		time++
		visited[at], low[at] = time, time
		stack = append(stack, at)
		onStack[at] = true
		for _, edge := range l.outgoing[at] {
			next := edge.to
			if visited[next] == 0 {
				walk(next)
				low[at] = min(low[at], low[next])
			} else if onStack[next] {
				low[at] = min(low[at], visited[next])
			}
		}
		if low[at] != visited[at] {
			return
		}
		var component []values.Ref
		for len(stack) > 0 {
			next := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			onStack[next] = false
			component = append(component, next)
			if next == at {
				break
			}
		}
		if len(component) > 1 {
			slices.SortFunc(component, compareGraphRef)
			cycles = append(cycles, component)
		}
	}
	for _, ref := range refs {
		if visited[ref] == 0 {
			walk(ref)
		}
	}
	return cycles
}
