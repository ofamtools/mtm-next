package todo

import (
	"maps"
	"slices"
	"strings"
	"time"

	"ofam.dev/mtm-next/subsystems/values"
)

// DayBucket is an immutable, encapsulated snapshot of one daily Todo bucket.
type DayBucket struct {
	key       string
	label     string
	active    bool
	tasks     []TaskNode
	openCount int
	doneCount int
}

func newDayBucket(key string, active bool, tasks []TaskNode) DayBucket {
	cloned := slices.Clone(tasks)
	openCount, doneCount := countTaskStates(cloned)
	return DayBucket{
		key:       key,
		label:     formatBucketLabel(key),
		active:    active,
		tasks:     cloned,
		openCount: openCount,
		doneCount: doneCount,
	}
}

func (b DayBucket) Key() string       { return b.key }
func (b DayBucket) Label() string     { return b.label }
func (b DayBucket) IsActive() bool    { return b.active }
func (b DayBucket) Tasks() []TaskNode { return slices.Clone(b.tasks) }
func (b DayBucket) OpenCount() int    { return b.openCount }
func (b DayBucket) DoneCount() int    { return b.doneCount }

// ToMap returns a plain serializable representation of this day bucket.
func (b DayBucket) ToMap() values.Map {
	rows := make([]values.Map, 0, len(b.tasks))
	for _, task := range b.tasks {
		rows = append(rows, task.ToMap())
	}
	return values.Map{
		"key":       b.key,
		"label":     b.label,
		"isActive":  b.active,
		"openCount": b.openCount,
		"doneCount": b.doneCount,
		"tasks":     rows,
	}
}

// TaskNode is an immutable, encapsulated node in a daily Todo task tree.
type TaskNode struct {
	ref        values.Ref
	title      string
	status     string
	depth      int
	children   []TaskNode
	steps      []values.Map
	rolledFrom values.Ref
}

func newTaskNode(ref values.Ref, title, status string, depth int, children []TaskNode, steps []values.Map, rolledFrom values.Ref) TaskNode {
	return TaskNode{
		ref:        ref,
		title:      title,
		status:     status,
		depth:      depth,
		children:   slices.Clone(children),
		steps:      cloneStepMaps(steps),
		rolledFrom: rolledFrom,
	}
}

func (n TaskNode) Ref() values.Ref        { return n.ref }
func (n TaskNode) ID() string             { return n.ref.ID }
func (n TaskNode) Title() string          { return n.title }
func (n TaskNode) IsBlank() bool          { return strings.TrimSpace(n.title) == "" }
func (n TaskNode) Status() string         { return n.status }
func (n TaskNode) Depth() int             { return n.depth }
func (n TaskNode) Children() []TaskNode   { return slices.Clone(n.children) }
func (n TaskNode) Steps() []values.Map    { return cloneStepMaps(n.steps) }
func (n TaskNode) RolledFrom() values.Ref { return n.rolledFrom }

// ToMap returns a plain serializable representation of this task tree node.
func (n TaskNode) ToMap() values.Map {
	children := make([]values.Map, 0, len(n.children))
	for _, child := range n.children {
		children = append(children, child.ToMap())
	}
	out := values.Map{
		"id":       n.ID(),
		"ref":      n.ref,
		"title":    n.title,
		"isBlank":  n.IsBlank(),
		"status":   n.status,
		"depth":    n.depth,
		"steps":    cloneStepMaps(n.steps),
		"children": children,
	}
	if !n.rolledFrom.IsZero() {
		out["rolledFrom"] = n.rolledFrom
	}
	return out
}

func cloneStepMaps(in []values.Map) []values.Map {
	if len(in) == 0 {
		return nil
	}
	out := make([]values.Map, len(in))
	for i, item := range in {
		out[i] = maps.Clone(item)
	}
	return out
}

// countTaskStates counts done and open tasks across roots and subtasks.
// Blank spacer rows are excluded from OpenCount unless explicitly marked done.
func countTaskStates(nodes []TaskNode) (openCount, doneCount int) {
	for _, node := range nodes {
		if node.Status() == "done" {
			doneCount++
		} else if !node.IsBlank() {
			openCount++
		}
		childOpen, childDone := countTaskStates(node.Children())
		openCount += childOpen
		doneCount += childDone
	}
	return openCount, doneCount
}

func formatBucketLabel(key string) string {
	base, seq, hasSeq := strings.Cut(key, "#")
	parsed, err := time.Parse("2006-01-02", base)
	if err != nil {
		return key
	}
	label := parsed.Format("Mon, Jan 2, 2006")
	if hasSeq && seq != "" {
		return label + " #" + seq
	}
	return label
}
