package checklists

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"sync"

	"ofam.dev/mtm-next/subsystems/events"
	"ofam.dev/mtm-next/subsystems/values"
)

const (
	Kind     = "checklist"
	ItemKind = "checklist_item"

	statusActive   = "active"
	statusDone     = "done"
	statusArchived = "archived"

	topicCreated   = "checklist.created"
	topicToggled   = "checklist.item_toggled"
	topicCompleted = "checklist.completed"
)

// ErrItemNotFound indicates that the item is absent from the checklist.
var ErrItemNotFound = errors.New("checklists: item not found")

// An engine serializes its aggregate mutations so stale snapshots can edit
// the same checklist without overwriting another edit's rollup.
type engine struct {
	mu      sync.RWMutex
	reader  values.GraphReader
	writer  values.RecordWriter
	creator values.RecordCreator
	bus     *events.Events
}

func newEngine(reader values.GraphReader, writer values.RecordWriter, creator values.RecordCreator, bus *events.Events) *engine {
	return &engine{reader: reader, writer: writer, creator: creator, bus: bus}
}

func (e *engine) create(spec ChecklistSpec) (Checklist, error) {
	emit, finish := e.beginMutation()
	defer finish()

	owner := spec.OwnerKind
	if owner == "" {
		owner = "shared"
	}
	rec, err := e.creator.Create(Kind, values.Map{
		"title": spec.Title, "description": spec.Description, "ownerKind": owner,
	})
	if err != nil {
		return Checklist{}, err
	}
	empty := newChecklist(rec, nil, e)
	items := make(ChecklistItems, 0, len(spec.Items))
	for index, itemSpec := range spec.Items {
		item, err := e.createItem(empty.Ref(), itemSpec, index)
		if err != nil {
			return Checklist{}, errors.Join(err, e.archiveCreated(empty.Ref(), items))
		}
		items = append(items, item)
	}
	next := empty.withItems(items)
	emit(events.Event{Topic: topicCreated, Subject: next.Ref()})
	emitCompletion(empty, next, emit)
	return next, nil
}

// archiveCreated compensates for a failed creation using the same record
// lifecycle as remove and archive. Failed writes remain in store history.
func (e *engine) archiveCreated(ref values.Ref, items ChecklistItems) error {
	_, err := e.writer.Archive(ref)
	for _, item := range items {
		_, itemErr := e.writer.Archive(item.Ref())
		err = errors.Join(err, itemErr)
	}
	return err
}

func (e *engine) open(ref values.Ref) (Checklist, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.load(ref)
}

func (e *engine) load(ref values.Ref) (Checklist, error) {
	if ref.Kind != Kind || ref.ID == "" {
		return Checklist{}, fmt.Errorf("checklists: expected a checklist reference, got %s", ref)
	}
	rec, err := e.reader.Load(ref)
	if err != nil {
		return Checklist{}, err
	}
	children, err := e.reader.Related(ref, ItemKind)
	if err != nil {
		return Checklist{}, err
	}
	items := make(ChecklistItems, 0, len(children))
	for _, child := range children {
		parent, _ := child.Field("parent").AsRef()
		if child.Kind() == ItemKind && parent == ref && child.Field("archiveStatus").DisplayText() != statusArchived {
			items = append(items, newChecklistItem(child, ref, e))
		}
	}
	slices.SortFunc(items, comparePosition)
	return newChecklist(rec, items, e), nil
}

func comparePosition(a, b ChecklistItem) int {
	if order := cmp.Compare(a.Order(), b.Order()); order != 0 {
		return order
	}
	return cmp.Compare(a.ID(), b.ID())
}

func (e *engine) query(spec values.QuerySpec) (values.RecordSet, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	spec.Kind = Kind
	return e.reader.Query(spec)
}

// beginMutation serializes item changes and completion transitions. Events reach
// subscribers after unlocking because a subscriber can edit a checklist.
func (e *engine) beginMutation() (func(events.Event), func()) {
	e.mu.Lock()
	var pending []events.Event
	return func(event events.Event) {
			pending = append(pending, event)
		}, func() {
			e.mu.Unlock()
			if e.bus != nil {
				for _, event := range pending {
					e.bus.Emit(event)
				}
			}
		}
}

func (e *engine) createItem(ref values.Ref, spec ItemSpec, order int) (ChecklistItem, error) {
	rec, err := e.creator.Create(ItemKind, values.Map{
		"parent": ref, "title": spec.Title, "notes": spec.Notes,
		"assignee": spec.Assignee, "checked": spec.Checked, "order": order,
	})
	if err != nil {
		return ChecklistItem{}, err
	}
	return newChecklistItem(rec, ref, e), nil
}

func (e *engine) addItem(ref values.Ref, spec ItemSpec) (Checklist, ChecklistItem, error) {
	emit, finish := e.beginMutation()
	defer finish()
	current, err := e.load(ref)
	if err != nil {
		return Checklist{}, ChecklistItem{}, err
	}
	items := current.Items()
	order := 0
	if len(items) > 0 {
		order = items[len(items)-1].Order() + 1
	}
	item, err := e.createItem(ref, spec, order)
	if err != nil {
		return Checklist{}, ChecklistItem{}, err
	}
	next := current.withItems(append(items, item))
	emitCompletion(current, next, emit)
	return next, item, nil
}

func (e *engine) changeChecked(ref values.Ref, itemID string, change func(bool) bool) (Checklist, ChecklistItem, error) {
	return e.editItem(ref, itemID, nil, change)
}

func (e *engine) editItem(ref values.Ref, itemID string, title *string, change func(bool) bool) (Checklist, ChecklistItem, error) {
	emit, finish := e.beginMutation()
	defer finish()
	current, index, err := e.loadItem(ref, itemID)
	if err != nil {
		return Checklist{}, ChecklistItem{}, err
	}
	items := current.Items()
	prior := items[index]
	patch := values.Map{}
	if title != nil && *title != prior.Title() {
		patch["title"] = *title
	}
	if change != nil {
		if checked := change(prior.IsChecked()); checked != prior.IsChecked() {
			patch["checked"] = checked
		}
	}
	if len(patch) == 0 {
		return current, prior, nil
	}
	item, err := e.patchItem(ref, prior, patch)
	if err != nil {
		return Checklist{}, ChecklistItem{}, err
	}
	items[index] = item
	if item.IsChecked() == prior.IsChecked() {
		current.items = items
		return current, item, nil
	}
	next := current.withItems(items)
	emit(events.Event{
		Topic: topicToggled, Subject: ref,
		Payload: values.Map{"item": item.Ref(), "checked": item.IsChecked()},
	})
	emitCompletion(current, next, emit)
	return next, item, nil
}

func (e *engine) setItem(ref values.Ref, itemID, field string, value any) (Checklist, ChecklistItem, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	current, index, err := e.loadItem(ref, itemID)
	if err != nil {
		return Checklist{}, ChecklistItem{}, err
	}
	items := current.Items()
	item, err := e.writeItem(ref, items[index], field, value)
	if err != nil {
		return Checklist{}, ChecklistItem{}, err
	}
	items[index] = item
	current.items = items
	return current, item, nil
}

func (e *engine) writeItem(ref values.Ref, item ChecklistItem, field string, value any) (ChecklistItem, error) {
	return e.patchItem(ref, item, values.Map{field: value})
}

func (e *engine) patchItem(ref values.Ref, item ChecklistItem, fields values.Map) (ChecklistItem, error) {
	saved, err := e.writer.Patch(item.Ref(), fields)
	if err != nil {
		return ChecklistItem{}, err
	}
	return newChecklistItem(saved.Record(), ref, e), nil
}

func (e *engine) loadItem(ref values.Ref, itemID string) (Checklist, int, error) {
	current, err := e.load(ref)
	if err != nil {
		return Checklist{}, 0, err
	}
	index := slices.IndexFunc(current.items, func(item ChecklistItem) bool { return item.ID() == itemID })
	if index < 0 {
		return Checklist{}, 0, fmt.Errorf("%w: %q in %s", ErrItemNotFound, itemID, ref)
	}
	return current, index, nil
}

func (e *engine) reorderItem(ref values.Ref, itemID string, toIndex int) (Checklist, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	current, index, err := e.loadItem(ref, itemID)
	if err != nil {
		return Checklist{}, err
	}
	items := current.Items()
	if toIndex < 0 || toIndex >= len(items) {
		return Checklist{}, fmt.Errorf("checklists: item position %d outside 0–%d", toIndex, len(items)-1)
	}
	if index == toIndex {
		return current, nil
	}
	item := items[index]
	items = slices.Insert(slices.Delete(items, index, index+1), toIndex, item)
	if err := e.writeOrder(ref, items); err != nil {
		return Checklist{}, err
	}
	current.items = items
	return current, nil
}

func (e *engine) writeOrder(ref values.Ref, items ChecklistItems) error {
	var prior ChecklistItems
	for index, item := range items {
		if item.Order() == index {
			continue
		}
		next, err := e.writeItem(ref, item, "order", index)
		if err != nil {
			for _, changed := range prior {
				_, rollback := e.writeItem(ref, changed, "order", changed.Order())
				err = errors.Join(err, rollback)
			}
			return err
		}
		prior = append(prior, item)
		items[index] = next
	}
	return nil
}

func (e *engine) removeItem(ref values.Ref, itemID string) (Checklist, error) {
	emit, finish := e.beginMutation()
	defer finish()
	current, index, err := e.loadItem(ref, itemID)
	if err != nil {
		return Checklist{}, err
	}
	items := current.Items()
	item := items[index]
	if _, err := e.writer.Archive(item.Ref()); err != nil {
		return Checklist{}, err
	}
	next := current.withItems(slices.Delete(items, index, index+1))
	emitCompletion(current, next, emit)
	return next, nil
}

func (e *engine) setArchived(ref values.Ref, archived bool) (Checklist, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	current, err := e.load(ref)
	if err != nil {
		return Checklist{}, err
	}
	saved, err := e.changeArchive(ref, archived)
	if err != nil {
		return Checklist{}, err
	}
	return current.withRecord(saved.Record()), nil
}

func (e *engine) changeArchive(ref values.Ref, archived bool) (values.SaveResult, error) {
	if archived {
		return e.writer.Archive(ref)
	}
	return e.writer.Restore(ref)
}

func emitCompletion(before, after Checklist, emit func(events.Event)) {
	progress := after.Progress()
	if !before.IsDone() && progress.IsComplete() {
		emit(events.Event{
			Topic: topicCompleted, Subject: after.Ref(),
			Payload: values.Map{"doneCount": progress.DoneCount(), "totalCount": progress.TotalCount()},
		})
	}
}
