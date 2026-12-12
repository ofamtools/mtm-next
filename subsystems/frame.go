package subsystems

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"ofam.dev/mtm-next/subsystems/catalog"
	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/mtm-next/subsystems/viewtree"
)

// Frame is one UI state transition: the input, the state it met, the action
// it resolved to and what that did, the resulting state, and the projection
// and paint that ended it. Reflow and chord replay stay inside one Frame.
type Frame struct {
	number   int64
	at       time.Time
	event    values.InputEvent
	before   values.Screen
	after    values.Screen
	target   values.RenderTarget
	passes   []framePass
	effects  []values.Effect
	tree     viewtree.ViewTree
	paints   int
	paint    values.Frame
	err      error
	bindings *catalog.Catalog // what the input was resolved with
	revision frameRevision    // what the resulting state was read from
}

// framePass is one evaluation of the Frame's input and the run it started.
type framePass struct {
	event   values.InputEvent
	screen  values.Screen // the state the evaluation read
	outcome values.Outcome
	command *values.Command
	trace   values.KeyTrace
	steps   []values.StepTrace
	err     error
}

func newFrame(before values.Screen, event values.InputEvent, target values.RenderTarget) *Frame {
	return &Frame{at: time.Now(), event: event, before: before, target: target}
}

func newFramePass(event values.InputEvent, screen values.Screen, eval values.Evaluation) framePass {
	pass := framePass{event: event, screen: screen, outcome: eval.Outcome(), trace: eval.Trace()}
	if command, ok := eval.Command(); ok {
		command.Args = values.Args(values.CopyJSONMap(values.Map(command.Args)))
		pass.command = &command
	}
	return pass
}

func (f *Frame) evaluated(event values.InputEvent, screen values.Screen, eval values.Evaluation) {
	f.passes = append(f.passes, newFramePass(event, screen, eval))
}

func (f *Frame) ran(run values.ActionRun) {
	pass := &f.passes[len(f.passes)-1]
	pass.steps, pass.err = run.Steps(), run.Err()
}

func (f *Frame) projected(tree viewtree.ViewTree) { f.tree, f.paints = tree, f.paints+1 }

func (f *Frame) finish(after values.Screen, paint values.Frame, effects []values.Effect, err error) Frame {
	f.after, f.paint, f.effects, f.err = after, paint, slices.Clone(effects), err
	return *f
}

// Number identifies the Frame in its history, from 1.
func (f Frame) Number() int64 { return f.number }

// At is the clock the transition started at.
func (f Frame) At() time.Time { return f.at }

// Event is the original input.
func (f Frame) Event() values.InputEvent { return f.event }

// Before and After are the states around the transition.
func (f Frame) Before() values.Screen { return f.before }
func (f Frame) After() values.Screen  { return f.after }

// Target is what the Frame was painted for.
func (f Frame) Target() values.RenderTarget { return f.target }

// Tree is the projection the final paint drew; Paint is that paint.
func (f Frame) Tree() viewtree.ViewTree { return f.tree }
func (f Frame) Paint() values.Frame     { return f.paint }

// Paints counts the paints the transition took: two when it reflowed.
func (f Frame) Paints() int { return f.paints }

// Revision is the stored change set the resulting state was read at.
func (f Frame) Revision() int64 { return f.revision.store }

// Effects are the effects the transition handed to its host.
func (f Frame) Effects() []values.Effect { return slices.Clone(f.effects) }

// Err is the error that ended the turn, or that its action failed with.
func (f Frame) Err() error {
	if f.err != nil {
		return f.err
	}
	for _, pass := range f.passes {
		if pass.err != nil {
			return pass.err
		}
	}
	return nil
}

// Commands lists the actions the input resolved to, in order.
func (f Frame) Commands() []values.Command { return passCommands(f.passes) }

// Steps lists every step the transition's actions ran, skipped or failed.
func (f Frame) Steps() []values.StepTrace {
	var out []values.StepTrace
	for _, pass := range f.passes {
		out = append(out, pass.steps...)
	}
	return out
}

// Summary describes the transition on one line.
func (f Frame) Summary() string {
	input := strings.TrimPrefix(fmt.Sprintf("%T", f.event), "values.")
	if key, ok := f.event.(values.KeyEvent); ok {
		input = key.Key
	}
	parts := []string{fmt.Sprintf("Frame #%d", f.number), f.at.Format("15:04:05"), input}
	for _, command := range f.Commands() {
		parts = append(parts, command.Verb)
	}
	if err := f.Err(); err != nil {
		parts = append(parts, err.Error())
	}
	return strings.Join(parts, " · ")
}

func passCommands(passes []framePass) []values.Command {
	var out []values.Command
	for _, pass := range passes {
		if pass.command != nil {
			out = append(out, *pass.command)
		}
	}
	return out
}

// FrameReplay is a Frame's transition worked out again. Its dispatch is
// evaluated afresh; every outcome is the recorded one.
type FrameReplay struct {
	passes []framePass
	frame  Frame
}

// Commands lists the actions the captured input resolves to.
func (r FrameReplay) Commands() []values.Command { return passCommands(r.passes) }

// Outcomes lists how each evaluation ended.
func (r FrameReplay) Outcomes() []values.Outcome {
	out := make([]values.Outcome, len(r.passes))
	for i, pass := range r.passes {
		out[i] = pass.outcome
	}
	return out
}

// Steps and RecordedEffects are what the live transition did. They are for
// reading: a replay hands its host no effect to run.
func (r FrameReplay) Steps() []values.StepTrace        { return r.frame.Steps() }
func (r FrameReplay) RecordedEffects() []values.Effect { return r.frame.Effects() }

// Screen, Tree and Paint are the recorded result.
func (r FrameReplay) Screen() values.Screen   { return r.frame.After() }
func (r FrameReplay) Tree() viewtree.ViewTree { return r.frame.Tree() }
func (r FrameReplay) Paint() values.Frame     { return r.frame.Paint() }

// ReplayFrame resolves f's input again with the bindings it had, against the
// states it met. It executes no step and writes nothing.
func (p *Prototype) ReplayFrame(f Frame) FrameReplay {
	actions := p.actions.WithCatalog(f.bindings.Reader())
	replay := FrameReplay{frame: f}
	for _, pass := range f.passes {
		replay.passes = append(replay.passes, newFramePass(pass.event, pass.screen, actions.Evaluate(pass.event, pass.screen)))
	}
	return replay
}

// ProbeFrame resolves keys from the state f met, once with f's bindings and
// once with before's binding records replaced by after's. It runs nothing.
func (p *Prototype) ProbeFrame(f Frame, before, after []values.Record, keys []string) (original, rebound KeyProbe, err error) {
	original = p.probeKeys(f.bindings, f.before, keys)
	changed, err := rebind(f.bindings, before, after)
	if err != nil {
		return original, rebound, err
	}
	return original, p.probeKeys(changed, f.before, keys), nil
}
