package steps

import (
	"strconv"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
)

// Step is an encapsulated snapshot and handle for one task execution step.
type Step struct {
	record values.Record
	engine *engine
}

func newStep(record values.Record, e *engine) Step {
	return Step{record: record, engine: e}
}

func (s Step) Ref() values.Ref { return s.record.Ref() }
func (s Step) ID() string      { return s.Ref().ID }

// Title returns the stored title text, preserving blank spacer rows.
func (s Step) Title() string { return s.record.Field("title").DisplayText() }

func (s Step) TaskRef() values.Ref {
	ref, _ := s.record.Field("task").AsRef()
	return ref
}

func (s Step) Status() string {
	if status := strings.TrimSpace(s.record.Field("stepStatus").DisplayText()); status != "" {
		return status
	}
	return StatusPending
}

func (s Step) Assignee() string { return s.record.Field("assignee").DisplayText() }

func (s Step) AICapable() bool {
	ok, _ := s.record.Field("aiCapable").AsBool()
	return ok
}

func (s Step) CreatedBy() string {
	if by := strings.TrimSpace(s.record.Field("createdBy").DisplayText()); by != "" {
		return by
	}
	return "owner"
}

func (s Step) Order() int {
	order, _ := strconv.Atoi(s.record.Field("order").DisplayText())
	return order
}

func (s Step) Notes() string { return s.record.Field("notes").DisplayText() }

func (s Step) paneRef() values.Ref {
	ref, _ := s.record.Field("pane").AsRef()
	return ref
}

func (s Step) laneRef() values.Ref {
	ref, _ := s.record.Field("lane").AsRef()
	return ref
}

// ToggleAI flips whether AI can perform this step.
func (s Step) ToggleAI() (Step, error) {
	return s.engine.toggleAI(s.Ref())
}

// Assign updates who should perform this step.
func (s Step) Assign(who string) (Step, error) {
	return s.engine.assign(s.Ref(), who)
}

// SetStatus changes this step's execution status.
func (s Step) SetStatus(st string) (Step, error) {
	return s.engine.setStatus(s.Ref(), st)
}

// Rename updates this step's title.
func (s Step) Rename(title string) (Step, error) {
	return s.engine.rename(s.Ref(), title)
}

// SetNotes replaces this step's notes.
func (s Step) SetNotes(notes string) (Step, error) {
	return s.engine.setNotes(s.Ref(), notes)
}

// Archive archives this step.
func (s Step) Archive() (Step, error) {
	return s.engine.archive(s.Ref())
}

// ToMap returns a plain serializable projection of this step.
func (s Step) ToMap() values.Map {
	out := values.Map{
		"id":         s.ID(),
		"ref":        s.Ref(),
		"title":      s.Title(),
		"task":       s.TaskRef(),
		"stepStatus": s.Status(),
		"assignee":   s.Assignee(),
		"aiCapable":  s.AICapable(),
		"createdBy":  s.CreatedBy(),
		"order":      s.Order(),
		"notes":      s.Notes(),
	}
	if pane := s.paneRef(); !pane.IsZero() {
		out["pane"] = pane
	}
	if lane := s.laneRef(); !lane.IsZero() {
		out["lane"] = lane
	}
	return out
}
