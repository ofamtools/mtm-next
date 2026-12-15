package actions

import "ofam.dev/mtm-next/subsystems/values"

// Actions is the actions subsystem's entry point: the Evaluate -> Execute ->
// Cancel lifecycle over input.
type Actions struct {
	engine *engine
}

// New builds the actions subsystem over a catalog, an optional app root
// responder, and global step handlers.
func New(cat values.CatalogReader, root values.Capable, steps map[string]StepFunc) *Actions {
	return &Actions{engine: newEngine(cat, root, steps)}
}

// Evaluate resolves one input event against the screen's live ResponderChain.
func (a *Actions) Evaluate(ev values.InputEvent, screen values.Screen) values.Evaluation {
	return a.engine.Evaluate(ev, screen)
}

// ChainForPath builds a ResponderChain for an explicit responder path.
func (a *Actions) ChainForPath(path []values.Capable) values.ResponderChain {
	return newBindingTable(a.engine.open(), a.engine.globals).Build(path)
}

// StatusHints projects configured footer hints from the live responder chain.
func (a *Actions) StatusHints(screen values.Screen) []values.Hint {
	return a.engine.Chain(screen, a.engine.open()).StatusHints()
}

// SubjectBindings returns a responder's available binding candidates, including
// actions whose keys are shadowed during keyboard dispatch.
func (a *Actions) SubjectBindings(chain values.ResponderChain, depth int) []values.LiveBinding {
	return newBindingTable(a.engine.open(), a.engine.globals).subjectBindings(chain, depth)
}

// SubjectVerbs returns composed verbs available to the selected responder.
func (a *Actions) SubjectVerbs(chain values.ResponderChain, depth int) []values.Capability {
	return newBindingTable(a.engine.open(), a.engine.globals).subjectVerbs(chain, depth)
}

// Execute runs a ready evaluation's command steps.
func (a *Actions) Execute(eval values.Evaluation) values.ActionRun {
	return a.engine.Execute(eval)
}

// Cancel clears a pending chord and cancels the run.
func (a *Actions) Cancel(run values.ActionRun) values.ActionRun { return a.engine.Cancel(run) }

// WithCatalog resolves input against a different catalog with the same responder
// and registered steps. The original engine keeps its own reader.
func (a *Actions) WithCatalog(reader values.CatalogReader) *Actions {
	e := *a.engine
	e.catalog = reader
	return &Actions{engine: &e}
}
