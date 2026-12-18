// Package todo manages daily Todo buckets, retirement cursors, and rollover over tasks.
package todo

import (
	"time"

	"ofam.dev/mtm-next/subsystems/values"
)

const (
	// TaskKind is the underlying record kind stored for Todo items.
	TaskKind = "task"
	// RelRolledFrom links a rolled-over task to its source task.
	RelRolledFrom = "rolled_from"

	// SettingEODHour controls the local hour (0-23) when a new daily Todo list begins.
	SettingEODHour = "todo.eodHour"
	// SettingRetireCursor tracks manual same-day retirement sequences (YYYY-MM-DD#N).
	SettingRetireCursor = "todo.retireCursor"
)

// RecordStore is the narrow persistence boundary for the todo subsystem.
type RecordStore interface {
	Load(ref values.Ref) (values.Record, error)
	Query(spec values.QuerySpec) (values.RecordSet, error)
	Create(kind string, fields values.Map) (values.Record, error)
	Patch(ref values.Ref, fields values.Map) (values.SaveResult, error)
	Relate(kind string, from, to values.Ref) (values.SaveResult, error)
}

// SettingsStore reads and updates daily Todo settings without importing config.
type SettingsStore interface {
	String(key, fallback string) string
	Int(key string, fallback int) int
	Set(key string, value any) error
}

// StepReader fetches serialized execution steps attached to a task without importing steps.
type StepReader interface {
	ForTask(taskRef values.Ref) ([]values.Map, error)
}

// Service is the encapsulated entry point for the daily Todo subsystem.
type Service struct {
	engine *engine
}

// New constructs a daily Todo Service over narrow dependency interfaces.
func New(store RecordStore, settings SettingsStore, steps StepReader) *Service {
	return &Service{engine: newEngine(store, settings, steps)}
}

// ActiveKey computes the active daily Todo bucket key for now, honoring todo.eodHour
// and any active same-day todo.retireCursor.
func (s *Service) ActiveKey(now time.Time) string {
	return s.engine.activeKey(now)
}

// EODHour returns the configured local end-of-day hour clamped to 0..23.
func (s *Service) EODHour() int {
	return s.engine.eodHour()
}

// Today returns the active daily Todo bucket with recursive subtasks and attached steps.
func (s *Service) Today(now time.Time) (DayBucket, error) {
	return s.engine.today(now)
}

// PastDays returns non-active daily Todo buckets grouped newest first.
func (s *Service) PastDays(now time.Time) ([]DayBucket, error) {
	return s.engine.pastDays(now)
}

// AddTask creates a real task in today's active Todo bucket (or under parentRef).
// Blank and whitespace titles are allowed.
func (s *Service) AddTask(now time.Time, title string, parentRef values.Ref) (values.Record, error) {
	return s.engine.addTask(now, title, parentRef)
}

// TagTask tags an existing task into today's active daily Todo bucket.
func (s *Service) TagTask(now time.Time, taskRef values.Ref) (values.Record, error) {
	return s.engine.tagTask(now, taskRef)
}

// RetireToday advances the same-day retirement cursor so Today immediately starts blank.
func (s *Service) RetireToday(now time.Time) (string, error) {
	return s.engine.retireToday(now)
}

// Rollover clones sourceRef into today's active bucket with rolledFrom metadata
// and an optional recursive clone of open subtasks.
func (s *Service) Rollover(now time.Time, sourceRef values.Ref, includeOpenSubtasks bool) (values.Record, error) {
	return s.engine.rollover(now, sourceRef, includeOpenSubtasks)
}
