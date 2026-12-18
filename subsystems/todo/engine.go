package todo

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"ofam.dev/mtm-next/subsystems/values"
)

var (
	// ErrInvalidTaskRef reports a missing or non-task reference.
	ErrInvalidTaskRef = errors.New("todo: invalid task reference")
	// ErrNoSettingsStore reports a settings write without a configured SettingsStore.
	ErrNoSettingsStore = errors.New("todo: settings store unavailable")
)

type engine struct {
	mu       sync.RWMutex
	store    RecordStore
	settings SettingsStore
	steps    StepReader
}

func newEngine(store RecordStore, settings SettingsStore, steps StepReader) *engine {
	return &engine{store: store, settings: settings, steps: steps}
}

func (e *engine) eodHour() int {
	if e.settings == nil {
		return 0
	}
	h := e.settings.Int(SettingEODHour, 0)
	if h < 0 {
		return 0
	}
	if h > 23 {
		return 23
	}
	return h
}

func (e *engine) activeKey(now time.Time) string {
	effective := now
	if effective.Hour() < e.eodHour() {
		effective = effective.AddDate(0, 0, -1)
	}
	base := effective.Format("2006-01-02")
	if e.settings != nil {
		cursor := strings.TrimSpace(e.settings.String(SettingRetireCursor, ""))
		if cursor == base || strings.HasPrefix(cursor, base+"#") {
			return cursor
		}
	}
	return base
}

func (e *engine) today(now time.Time) (DayBucket, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()

	key := e.activeKey(now)
	tasks, err := e.loadActiveTasks()
	if err != nil {
		return DayBucket{}, err
	}
	nodes, err := e.buildBucketTree(tasks, key)
	if err != nil {
		return DayBucket{}, err
	}
	return newDayBucket(key, true, nodes), nil
}

func (e *engine) pastDays(now time.Time) ([]DayBucket, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()

	active := e.activeKey(now)
	tasks, err := e.loadActiveTasks()
	if err != nil {
		return nil, err
	}
	keySet := map[string]bool{}
	for _, rec := range tasks {
		dateKey := strings.TrimSpace(rec.Field("todoDate").DisplayText())
		if dateKey != "" && dateKey != active {
			keySet[dateKey] = true
		}
	}
	keys := make([]string, 0, len(keySet))
	for k := range keySet {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, compareBucketKeyDesc)

	out := make([]DayBucket, 0, len(keys))
	for _, k := range keys {
		nodes, err := e.buildBucketTree(tasks, k)
		if err != nil {
			return nil, err
		}
		if len(nodes) > 0 {
			out = append(out, newDayBucket(k, false, nodes))
		}
	}
	return out, nil
}

func (e *engine) addTask(now time.Time, title string, parentRef values.Ref) (values.Record, error) {
	if !parentRef.IsZero() && (parentRef.Kind != TaskKind || strings.TrimSpace(parentRef.ID) == "") {
		return values.Record{}, fmt.Errorf("%w: %s", ErrInvalidTaskRef, parentRef)
	}
	e.mu.Lock()
	defer e.mu.Unlock()

	fields := values.Map{
		"title":      title,
		"workStatus": "todo",
	}
	if parentRef.IsZero() {
		fields["todoDate"] = e.activeKey(now)
	} else {
		fields["parent"] = parentRef
	}
	return e.store.Create(TaskKind, fields)
}

func (e *engine) tagTask(now time.Time, taskRef values.Ref) (values.Record, error) {
	if taskRef.Kind != TaskKind || strings.TrimSpace(taskRef.ID) == "" {
		return values.Record{}, fmt.Errorf("%w: %s", ErrInvalidTaskRef, taskRef)
	}
	e.mu.Lock()
	defer e.mu.Unlock()

	saved, err := e.store.Patch(taskRef, values.Map{"todoDate": e.activeKey(now)})
	if err != nil {
		return values.Record{}, err
	}
	return saved.Record(), nil
}

func (e *engine) retireToday(now time.Time) (string, error) {
	if e.settings == nil {
		return "", ErrNoSettingsStore
	}
	e.mu.Lock()
	defer e.mu.Unlock()

	current := e.activeKey(now)
	base, seqStr, hasSeq := strings.Cut(current, "#")
	nextSeq := 2
	if hasSeq {
		if parsed, err := strconv.Atoi(seqStr); err == nil && parsed >= 2 {
			nextSeq = parsed + 1
		}
	}
	nextKey := fmt.Sprintf("%s#%d", base, nextSeq)
	if err := e.settings.Set(SettingRetireCursor, nextKey); err != nil {
		return "", err
	}
	return nextKey, nil
}

func (e *engine) rollover(now time.Time, sourceRef values.Ref, includeOpenSubtasks bool) (values.Record, error) {
	if sourceRef.Kind != TaskKind || strings.TrimSpace(sourceRef.ID) == "" {
		return values.Record{}, fmt.Errorf("%w: %s", ErrInvalidTaskRef, sourceRef)
	}
	e.mu.Lock()
	defer e.mu.Unlock()

	source, err := e.store.Load(sourceRef)
	if err != nil {
		return values.Record{}, err
	}
	if source.Kind() != TaskKind {
		return values.Record{}, fmt.Errorf("%w: %s", ErrInvalidTaskRef, source.Ref())
	}

	activeKey := e.activeKey(now)
	rootFields := cloneTaskFields(source)
	rootFields["workStatus"] = "todo"
	rootFields["todoDate"] = activeKey
	rootFields["rolledFrom"] = sourceRef

	created, err := e.store.Create(TaskKind, rootFields)
	if err != nil {
		return values.Record{}, err
	}
	if _, err := e.store.Relate(RelRolledFrom, created.Ref(), sourceRef); err != nil {
		return values.Record{}, err
	}

	if includeOpenSubtasks {
		tasks, err := e.loadActiveTasks()
		if err != nil {
			return values.Record{}, err
		}
		childrenByParent := indexChildren(tasks)
		visited := map[values.Ref]bool{sourceRef: true}
		if err := e.cloneOpenSubtasks(sourceRef, created.Ref(), childrenByParent, visited); err != nil {
			return values.Record{}, err
		}
	}
	return created, nil
}

func (e *engine) cloneOpenSubtasks(sourceParent, newParent values.Ref, childrenByParent map[values.Ref][]values.Record, visited map[values.Ref]bool) error {
	for _, child := range childrenByParent[sourceParent] {
		if visited[child.Ref()] {
			continue
		}
		visited[child.Ref()] = true
		if taskStatus(child) == "done" {
			continue
		}
		fields := cloneTaskFields(child)
		fields["parent"] = newParent
		fields["workStatus"] = "todo"
		fields["rolledFrom"] = child.Ref()

		cloned, err := e.store.Create(TaskKind, fields)
		if err != nil {
			return err
		}
		if _, err := e.store.Relate(RelRolledFrom, cloned.Ref(), child.Ref()); err != nil {
			return err
		}
		if err := e.cloneOpenSubtasks(child.Ref(), cloned.Ref(), childrenByParent, visited); err != nil {
			return err
		}
	}
	return nil
}

func cloneTaskFields(source values.Record) values.Map {
	fields := values.Map{
		"title": source.Field("title").DisplayText(),
	}
	for _, key := range []string{"description", "priority", "defaultDir", "repo", "defaultHarness"} {
		if text := source.Field(key).DisplayText(); text != "" {
			fields[key] = text
		}
	}
	if order := taskOrder(source); order != 0 {
		fields["order"] = order
	}
	return fields
}

func (e *engine) loadActiveTasks() ([]values.Record, error) {
	set, err := e.store.Query(values.QuerySpec{Kind: TaskKind})
	if err != nil {
		return nil, err
	}
	items := set.Items()
	out := make([]values.Record, 0, len(items))
	for _, rec := range items {
		if rec.Field("archiveStatus").DisplayText() == "archived" {
			continue
		}
		out = append(out, rec)
	}
	return out, nil
}

func (e *engine) buildBucketTree(tasks []values.Record, key string) ([]TaskNode, error) {
	byRef := make(map[values.Ref]values.Record, len(tasks))
	for _, rec := range tasks {
		byRef[rec.Ref()] = rec
	}
	childrenByParent := indexChildren(tasks)

	var roots []values.Record
	for _, rec := range tasks {
		if strings.TrimSpace(rec.Field("todoDate").DisplayText()) != key {
			continue
		}
		if hasAncestorInBucket(rec, key, byRef) {
			continue
		}
		roots = append(roots, rec)
	}
	slices.SortStableFunc(roots, compareTaskRecords)

	nodes := make([]TaskNode, 0, len(roots))
	for _, root := range roots {
		visited := map[values.Ref]bool{}
		node, err := e.buildNode(root, 0, childrenByParent, visited)
		if err != nil {
			return nil, err
		}
		nodes = append(nodes, node)
	}
	return nodes, nil
}

func (e *engine) buildNode(rec values.Record, depth int, childrenByParent map[values.Ref][]values.Record, visited map[values.Ref]bool) (TaskNode, error) {
	visited[rec.Ref()] = true
	var childNodes []TaskNode
	for _, child := range childrenByParent[rec.Ref()] {
		if visited[child.Ref()] {
			continue
		}
		node, err := e.buildNode(child, depth+1, childrenByParent, visited)
		if err != nil {
			return TaskNode{}, err
		}
		childNodes = append(childNodes, node)
	}
	var stepMaps []values.Map
	if e.steps != nil {
		var err error
		stepMaps, err = e.steps.ForTask(rec.Ref())
		if err != nil {
			return TaskNode{}, err
		}
	}
	rolledFrom, _ := rec.Field("rolledFrom").AsRef()
	return newTaskNode(
		rec.Ref(),
		rec.Field("title").DisplayText(),
		taskStatus(rec),
		depth,
		childNodes,
		stepMaps,
		rolledFrom,
	), nil
}

func indexChildren(tasks []values.Record) map[values.Ref][]values.Record {
	children := make(map[values.Ref][]values.Record)
	for _, rec := range tasks {
		parent, ok := rec.Field("parent").AsRef()
		if ok && !parent.IsZero() {
			children[parent] = append(children[parent], rec)
		}
	}
	for parent := range children {
		slices.SortStableFunc(children[parent], compareTaskRecords)
	}
	return children
}

func hasAncestorInBucket(rec values.Record, key string, byRef map[values.Ref]values.Record) bool {
	seen := map[values.Ref]bool{rec.Ref(): true}
	cur := rec
	for {
		parent, ok := cur.Field("parent").AsRef()
		if !ok || parent.IsZero() || seen[parent] {
			return false
		}
		seen[parent] = true
		ancestor, exists := byRef[parent]
		if !exists {
			return false
		}
		if strings.TrimSpace(ancestor.Field("todoDate").DisplayText()) == key {
			return true
		}
		cur = ancestor
	}
}

func taskStatus(rec values.Record) string {
	if st := strings.TrimSpace(rec.Field("workStatus").DisplayText()); st != "" {
		return st
	}
	return "todo"
}

func taskOrder(rec values.Record) int {
	order, _ := strconv.Atoi(rec.Field("order").DisplayText())
	return order
}

func compareTaskRecords(a, b values.Record) int {
	if order := cmp.Compare(taskOrder(a), taskOrder(b)); order != 0 {
		return order
	}
	return cmp.Compare(a.Ref().ID, b.Ref().ID)
}

func compareBucketKeyDesc(a, b string) int {
	baseA, seqA := splitBucketKey(a)
	baseB, seqB := splitBucketKey(b)
	if baseCmp := strings.Compare(baseB, baseA); baseCmp != 0 {
		return baseCmp
	}
	return cmp.Compare(seqB, seqA)
}

func splitBucketKey(key string) (string, int) {
	base, seqStr, hasSeq := strings.Cut(key, "#")
	if !hasSeq {
		return base, 1
	}
	n, err := strconv.Atoi(seqStr)
	if err != nil || n < 1 {
		return base, 1
	}
	return base, n
}
