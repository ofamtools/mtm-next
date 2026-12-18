package checklists

import (
	"strconv"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
)

// ChecklistItem is a snapshot of one item and the handle to edit it.
type ChecklistItem struct {
	record      values.Record
	checklist   values.Ref
	engine      *engine
	highlighted bool
}

// ChecklistItems is an ordered collection of item snapshots.
type ChecklistItems []ChecklistItem

func newChecklistItem(record values.Record, checklist values.Ref, e *engine) ChecklistItem {
	return ChecklistItem{record: record, checklist: checklist, engine: e}
}

func (i ChecklistItem) Ref() values.Ref  { return i.record.Ref() }
func (i ChecklistItem) ID() string       { return i.Ref().ID }
func (i ChecklistItem) Title() string    { return i.record.Field("title").DisplayText() }
func (i ChecklistItem) Notes() string    { return i.record.Field("notes").DisplayText() }
func (i ChecklistItem) Assignee() string { return i.record.Field("assignee").DisplayText() }

// ItemStatus returns the arbitrary state of this item, falling back to completed/not_started.
func (i ChecklistItem) ItemStatus() string {
	if status := strings.TrimSpace(i.record.Field("itemStatus").DisplayText()); status != "" {
		return status
	}
	if i.IsChecked() {
		return "completed"
	}
	return "not_started"
}

func (i ChecklistItem) Order() int {
	order, _ := strconv.Atoi(i.record.Field("order").DisplayText())
	return order
}

func (i ChecklistItem) IsChecked() bool {
	checked, _ := i.record.Field("checked").AsBool()
	return checked
}

func (i ChecklistItem) IsUnchecked() bool { return !i.IsChecked() }

// IsHighlighted reports whether the item matched a non-filtering search.
func (i ChecklistItem) IsHighlighted() bool { return i.highlighted }

func (i ChecklistItem) highlight(match bool) ChecklistItem {
	i.highlighted = match
	return i
}

// Check marks the item checked and updates the checklist's progress.
func (i ChecklistItem) Check() (ChecklistItem, error) {
	return i.changeChecked(check)
}

// Uncheck marks the item unchecked and updates the checklist's progress.
func (i ChecklistItem) Uncheck() (ChecklistItem, error) {
	return i.changeChecked(uncheck)
}

// Toggle inverts the item's checked state and updates the checklist's progress.
func (i ChecklistItem) Toggle() (ChecklistItem, error) {
	return i.changeChecked(toggleChecked)
}

func (i ChecklistItem) changeChecked(change func(bool) bool) (ChecklistItem, error) {
	_, item, err := i.engine.changeChecked(i.checklist, i.ID(), change)
	return item, err
}

func (i ChecklistItem) set(field string, value any) (ChecklistItem, error) {
	_, item, err := i.engine.setItem(i.checklist, i.ID(), field, value)
	return item, err
}

// Annotate replaces the item's notes.
func (i ChecklistItem) Annotate(notes string) (ChecklistItem, error) {
	return i.set("notes", notes)
}

// Rename replaces the item's title.
func (i ChecklistItem) Rename(title string) (ChecklistItem, error) {
	return i.set("title", title)
}

// Assign records who owns this item.
func (i ChecklistItem) Assign(who string) (ChecklistItem, error) {
	return i.set("assignee", who)
}

// SetStatus sets an arbitrary item state and syncs checked for done/completed states.
func (i ChecklistItem) SetStatus(status string) (ChecklistItem, error) {
	_, item, err := i.engine.setItemStatus(i.checklist, i.ID(), status)
	return item, err
}

func check(bool) bool                 { return true }
func uncheck(bool) bool               { return false }
func toggleChecked(checked bool) bool { return !checked }
