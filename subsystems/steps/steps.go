// Package steps manages first-class execution steps attached to tasks.
package steps

import (
	"ofam.dev/mtm-next/subsystems/values"
)

const (
	// Kind is the record kind for task execution steps.
	Kind = "step"
	// TaskKind is the parent record kind steps attach to.
	TaskKind = "task"
	// RelStepOf links a step record to its owning task.
	RelStepOf = "step_of"

	StatusPending    = "pending"
	StatusInProgress = "in_progress"
	StatusDone       = "done"
	StatusBlocked    = "blocked"
	StatusSkipped    = "skipped"
)

// RecordStore is the narrow storage boundary used by the steps subsystem.
type RecordStore interface {
	Load(ref values.Ref) (values.Record, error)
	Query(spec values.QuerySpec) (values.RecordSet, error)
	Create(kind string, fields values.Map) (values.Record, error)
	Patch(ref values.Ref, fields values.Map) (values.SaveResult, error)
	Relate(kind string, from, to values.Ref) (values.SaveResult, error)
	Archive(ref values.Ref) (values.SaveResult, error)
}

// AddSpec carries plain call-seam data for creating a task execution step.
type AddSpec struct {
	Title     string     `json:"title"`
	Assignee  string     `json:"assignee,omitempty"`
	AICapable bool       `json:"aiCapable,omitempty"`
	CreatedBy string     `json:"createdBy,omitempty"`
	Status    string     `json:"stepStatus,omitempty"`
	Pane      values.Ref `json:"pane,omitempty"`
	Lane      values.Ref `json:"lane,omitempty"`
	Order     *int       `json:"order,omitempty"`
	Notes     string     `json:"notes,omitempty"`
}

// Service is the encapsulated entry point for managing task steps.
type Service struct {
	engine *engine
}

// New constructs a steps Service over a narrow RecordStore.
func New(store RecordStore) *Service {
	return &Service{engine: newEngine(store)}
}

// ForTask returns all active steps attached to taskRef in display order.
func (s *Service) ForTask(taskRef values.Ref) ([]Step, error) {
	return s.engine.forTask(taskRef)
}

// Open loads a single step by reference.
func (s *Service) Open(stepRef values.Ref) (Step, error) {
	return s.engine.open(stepRef)
}

// Add creates a new step attached to taskRef and links it via step_of.
func (s *Service) Add(taskRef values.Ref, spec AddSpec) (Step, error) {
	return s.engine.add(taskRef, spec)
}

// ToggleAI flips whether AI can perform the step.
func (s *Service) ToggleAI(stepRef values.Ref) (Step, error) {
	return s.engine.toggleAI(stepRef)
}

// Assign updates who should perform the step.
func (s *Service) Assign(stepRef values.Ref, who string) (Step, error) {
	return s.engine.assign(stepRef, who)
}

// SetStatus sets the step's execution status.
func (s *Service) SetStatus(stepRef values.Ref, status string) (Step, error) {
	return s.engine.setStatus(stepRef, status)
}

// Rename updates the step's title (blank titles are permitted).
func (s *Service) Rename(stepRef values.Ref, title string) (Step, error) {
	return s.engine.rename(stepRef, title)
}

// SetNotes replaces the step's notes.
func (s *Service) SetNotes(stepRef values.Ref, notes string) (Step, error) {
	return s.engine.setNotes(stepRef, notes)
}

// Archive archives the step while retaining its history.
func (s *Service) Archive(stepRef values.Ref) (Step, error) {
	return s.engine.archive(stepRef)
}
