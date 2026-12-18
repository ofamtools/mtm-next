package checklists

import (
	"slices"

	"ofam.dev/mtm-next/subsystems/values"
)

// Checklist is a snapshot of a living checklist. Mutations use the current
// stored state and return the resulting snapshot.
type Checklist struct {
	record   values.Record
	items    ChecklistItems
	progress ProgressView
	engine   *engine
}

func newChecklist(record values.Record, items ChecklistItems, e *engine) Checklist {
	return Checklist{record: record, engine: e}.withItems(items)
}

func (c Checklist) Ref() values.Ref        { return c.record.Ref() }
func (c Checklist) Title() string          { return c.record.Title() }
func (c Checklist) Description() string    { return c.record.Field("description").DisplayText() }
func (c Checklist) OwnerKind() string      { return c.record.Field("ownerKind").DisplayText() }
func (c Checklist) Items() ChecklistItems  { return slices.Clone(c.items) }
func (c Checklist) Progress() ProgressView { return c.progress }
func (c Checklist) IsDone() bool           { return c.Progress().IsComplete() }
func (c Checklist) Empty() bool            { return c.Progress().IsEmpty() }

// States returns the custom state columns/labels configured for this checklist.
func (c Checklist) States() []string {
	switch raw := c.record.Field("states").Value.(type) {
	case []string:
		return slices.Clone(raw)
	case []any:
		out := make([]string, 0, len(raw))
		for _, v := range raw {
			if s, ok := v.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// SetStates replaces the custom state columns/labels on this checklist.
func (c Checklist) SetStates(states []string) (Checklist, error) {
	return c.engine.setStates(c.Ref(), states)
}

func (c Checklist) Status() string {
	if c.isArchived() {
		return statusArchived
	}
	if c.IsDone() {
		return statusDone
	}
	return statusActive
}

func (c Checklist) isArchived() bool {
	return c.record.Field("archiveStatus").DisplayText() == statusArchived
}

// Item looks up an active item by its ID in this snapshot.
func (c Checklist) Item(id string) (ChecklistItem, bool) {
	for _, item := range c.items {
		if item.ID() == id {
			return item, true
		}
	}
	return ChecklistItem{}, false
}

// AddItem appends an item and updates the checklist's progress.
func (c Checklist) AddItem(spec ItemSpec) (Checklist, ChecklistItem, error) {
	return c.engine.addItem(c.Ref(), spec)
}

// ToggleItem toggles the item and updates the checklist's progress.
func (c Checklist) ToggleItem(itemID string) (Checklist, error) {
	next, _, err := c.engine.changeChecked(c.Ref(), itemID, toggleChecked)
	return next, err
}

// EditItem updates the supplied title and checked state together.
func (c Checklist) EditItem(itemID string, title *string, checked *bool) (ChecklistItem, error) {
	var change func(bool) bool
	if checked != nil {
		change = uncheck
		if *checked {
			change = check
		}
	}
	_, item, err := c.engine.editItem(c.Ref(), itemID, title, change)
	return item, err
}

// ReorderItem moves the item to a zero-based position.
func (c Checklist) ReorderItem(itemID string, toIndex int) (Checklist, error) {
	return c.engine.reorderItem(c.Ref(), itemID, toIndex)
}

// AnnotateItem replaces an item's notes.
func (c Checklist) AnnotateItem(itemID, notes string) (Checklist, error) {
	next, _, err := c.engine.setItem(c.Ref(), itemID, "notes", notes)
	return next, err
}

// RemoveItem archives the item while retaining its history.
func (c Checklist) RemoveItem(itemID string) (Checklist, error) {
	return c.engine.removeItem(c.Ref(), itemID)
}

// Archive moves the checklist to the archive.
func (c Checklist) Archive() (Checklist, error) {
	return c.engine.setArchived(c.Ref(), true)
}

// Restore returns an archived checklist to the active collection.
func (c Checklist) Restore() (Checklist, error) {
	return c.engine.setArchived(c.Ref(), false)
}

func (c Checklist) withItems(items ChecklistItems) Checklist {
	c.items = items
	c.progress = countProgress(items)
	return c
}

func (c Checklist) withRecord(record values.Record) Checklist {
	c.record = record
	return c
}
