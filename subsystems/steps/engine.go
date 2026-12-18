package steps

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"ofam.dev/mtm-next/subsystems/values"
)

var (
	// ErrInvalidRef reports a missing or wrong-kind record reference.
	ErrInvalidRef = errors.New("steps: invalid reference")
	// ErrInvalidStatus reports a status outside the declared stepStatus enum.
	ErrInvalidStatus = errors.New("steps: invalid status")
)

var validStatuses = []string{
	StatusPending,
	StatusInProgress,
	StatusDone,
	StatusBlocked,
	StatusSkipped,
}

type engine struct {
	mu    sync.RWMutex
	store RecordStore
}

func newEngine(store RecordStore) *engine {
	return &engine{store: store}
}

func (e *engine) forTask(taskRef values.Ref) ([]Step, error) {
	if err := validateRef(taskRef, TaskKind); err != nil {
		return nil, err
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.listForTaskLocked(taskRef)
}

func (e *engine) listForTaskLocked(taskRef values.Ref) ([]Step, error) {
	set, err := e.store.Query(values.QuerySpec{Kind: Kind})
	if err != nil {
		return nil, err
	}
	var out []Step
	for _, rec := range set.Items() {
		if rec.Field("archiveStatus").DisplayText() == "archived" {
			continue
		}
		step := newStep(rec, e)
		if step.TaskRef() == taskRef {
			out = append(out, step)
		}
	}
	slices.SortStableFunc(out, compareStepOrder)
	return out, nil
}

func compareStepOrder(a, b Step) int {
	if order := cmp.Compare(a.Order(), b.Order()); order != 0 {
		return order
	}
	return cmp.Compare(a.ID(), b.ID())
}

func (e *engine) open(stepRef values.Ref) (Step, error) {
	if err := validateRef(stepRef, Kind); err != nil {
		return Step{}, err
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	rec, err := e.store.Load(stepRef)
	if err != nil {
		return Step{}, err
	}
	return newStep(rec, e), nil
}

func (e *engine) add(taskRef values.Ref, spec AddSpec) (Step, error) {
	if err := validateRef(taskRef, TaskKind); err != nil {
		return Step{}, err
	}
	status := strings.TrimSpace(spec.Status)
	if status == "" {
		status = StatusPending
	}
	if !isValidStatus(status) {
		return Step{}, fmt.Errorf("%w: %q", ErrInvalidStatus, status)
	}
	createdBy := strings.TrimSpace(spec.CreatedBy)
	if createdBy == "" {
		createdBy = "owner"
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	order := 0
	if spec.Order != nil {
		order = *spec.Order
	} else {
		existing, err := e.listForTaskLocked(taskRef)
		if err != nil {
			return Step{}, err
		}
		if len(existing) > 0 {
			order = existing[len(existing)-1].Order() + 1
		}
	}

	fields := values.Map{
		"title":      spec.Title,
		"task":       taskRef,
		"stepStatus": status,
		"assignee":   spec.Assignee,
		"aiCapable":  spec.AICapable,
		"createdBy":  createdBy,
		"order":      order,
		"notes":      spec.Notes,
	}
	if !spec.Pane.IsZero() {
		fields["pane"] = spec.Pane
	}
	if !spec.Lane.IsZero() {
		fields["lane"] = spec.Lane
	}
	rec, err := e.store.Create(Kind, fields)
	if err != nil {
		return Step{}, err
	}
	if _, err := e.store.Relate(RelStepOf, rec.Ref(), taskRef); err != nil {
		return Step{}, err
	}
	return newStep(rec, e), nil
}

func (e *engine) toggleAI(stepRef values.Ref) (Step, error) {
	if err := validateRef(stepRef, Kind); err != nil {
		return Step{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	rec, err := e.store.Load(stepRef)
	if err != nil {
		return Step{}, err
	}
	current := newStep(rec, e)
	saved, err := e.store.Patch(stepRef, values.Map{"aiCapable": !current.AICapable()})
	if err != nil {
		return Step{}, err
	}
	return newStep(saved.Record(), e), nil
}

func (e *engine) assign(stepRef values.Ref, who string) (Step, error) {
	return e.patchField(stepRef, "assignee", who)
}

func (e *engine) setStatus(stepRef values.Ref, status string) (Step, error) {
	status = strings.TrimSpace(status)
	if !isValidStatus(status) {
		return Step{}, fmt.Errorf("%w: %q", ErrInvalidStatus, status)
	}
	return e.patchField(stepRef, "stepStatus", status)
}

func (e *engine) rename(stepRef values.Ref, title string) (Step, error) {
	return e.patchField(stepRef, "title", title)
}

func (e *engine) setNotes(stepRef values.Ref, notes string) (Step, error) {
	return e.patchField(stepRef, "notes", notes)
}

func (e *engine) patchField(stepRef values.Ref, field string, value any) (Step, error) {
	if err := validateRef(stepRef, Kind); err != nil {
		return Step{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	saved, err := e.store.Patch(stepRef, values.Map{field: value})
	if err != nil {
		return Step{}, err
	}
	return newStep(saved.Record(), e), nil
}

func (e *engine) archive(stepRef values.Ref) (Step, error) {
	if err := validateRef(stepRef, Kind); err != nil {
		return Step{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	saved, err := e.store.Archive(stepRef)
	if err != nil {
		return Step{}, err
	}
	return newStep(saved.Record(), e), nil
}

func validateRef(ref values.Ref, wantKind string) error {
	if ref.Kind != wantKind || strings.TrimSpace(ref.ID) == "" {
		return fmt.Errorf("%w: expected %s ref, got %s", ErrInvalidRef, wantKind, ref)
	}
	return nil
}

func isValidStatus(status string) bool {
	return slices.Contains(validStatuses, status)
}
