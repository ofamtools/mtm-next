// Package pipeline implements the deterministic composable pipeline engine over the record graph.
package pipeline

import (
	"ofam.dev/mtm-next/subsystems/events"
	"ofam.dev/mtm-next/subsystems/values"
)

// DefaultKey names the default registered Pipeline instance.
const DefaultKey = values.DefaultKey

var instances = values.NewNamed[Pipeline]("pipeline", nil)

// Register installs inst under key.
func Register(key string, inst *Pipeline) *Pipeline { return instances.Register(key, inst) }

// Get returns the instance registered under key.
func Get(key string) (*Pipeline, bool) { return instances.Get(key) }

// Remove drops the instance registered under key.
func Remove(key string) bool { return instances.Remove(key) }

// Keys lists registered instance keys in sorted order.
func Keys() []string { return instances.Keys() }

// Pipeline is the sealed package-as-namespace entry point for deterministic pipeline runs.
type Pipeline struct {
	engine *engine
}

// New constructs a Pipeline connected to the shared record graph interfaces and optional event bus.
func New(reader values.GraphReader, writer values.RecordWriter, creator values.RecordCreator, bus *events.Events) *Pipeline {
	return &Pipeline{engine: newEngine(reader, writer, creator, bus)}
}

// StartRun resolves presets, creates a pipeline.run record, and seeds its initial step.
func (p *Pipeline) StartRun(spec RunSpec) (Run, error) { return p.engine.startRun(spec) }

// OpenRun loads a pipeline.run aggregate together with its resolved stages and step history.
func (p *Pipeline) OpenRun(ref values.Ref) (Run, error) { return p.engine.openRun(ref) }

// Advance validates a StepCheck against the active stage and transitions the run forward or loops back.
func (p *Pipeline) Advance(ref values.Ref, check StepCheck) (Run, error) {
	return p.engine.advance(ref, check)
}

// SyncTouchedFiles records branch-touched files on a run and recomputes active branch conflicts.
func (p *Pipeline) SyncTouchedFiles(ref values.Ref, files []string) (Run, error) {
	return p.engine.syncTouchedFiles(ref, files)
}

// ActiveRuns returns all non-archived pipeline.run aggregates.
func (p *Pipeline) ActiveRuns() ([]Run, error) { return p.engine.activeRuns() }

// LiveRuns returns non-archived runs that are not done, failed, or cancelled.
func (p *Pipeline) LiveRuns() ([]Run, error) { return p.engine.liveRuns() }

// Pause stops a live run from advancing until Resume.
func (p *Pipeline) Pause(ref values.Ref) (Run, error) { return p.engine.pause(ref) }

// Resume returns a paused run to running (or awaiting_qa on a required QA stage).
func (p *Pipeline) Resume(ref values.Ref) (Run, error) { return p.engine.resume(ref) }

// Cancel ends a live run as cancelled and closes its running steps.
func (p *Pipeline) Cancel(ref values.Ref) (Run, error) { return p.engine.cancel(ref) }

// AttachStep writes fields (such as pane and lane refs) onto a step and relates each ref value.
func (p *Pipeline) AttachStep(stepRef values.Ref, fields values.Map) (Step, error) {
	return p.engine.attachStep(stepRef, fields)
}

// RegisterHook installs a lifecycle callback for event (before_run, step_started, after_step, on_fail, before_qa, before_merge, after_run, or "*").
func (p *Pipeline) RegisterHook(event string, fn HookFunc) { p.engine.registerHook(event, fn) }

// RegisterAction installs a named deterministic or integration action handler.
func (p *Pipeline) RegisterAction(name string, fn ActionFunc) { p.engine.registerAction(name, fn) }

// ExecuteAction invokes a previously registered action handler.
func (p *Pipeline) ExecuteAction(name string, run Run, stage ResolvedStage, args values.Args) (ActionResult, error) {
	return p.engine.executeAction(name, run, stage, args)
}
