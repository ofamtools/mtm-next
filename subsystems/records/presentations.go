package records

import (
	"sync"

	"ofam.dev/mtm-next/subsystems/values"
)

// presentations stores the live declarative NounPresentation table shared by
// all copies of an engine (As, In, Named), mirroring hierarchy.
type presentations struct {
	mu    sync.RWMutex
	specs map[string]*values.NounPresentation
}

func newPresentations() *presentations {
	return &presentations{specs: map[string]*values.NounPresentation{}}
}

func (p *presentations) get(kind string) *values.NounPresentation {
	if p == nil {
		return nil
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.specs[kind]
}

func (p *presentations) put(kind string, spec *values.NounPresentation) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if spec == nil {
		delete(p.specs, kind)
		return
	}
	p.specs[kind] = spec.Clone()
}

func (p *presentations) replace(all map[string]*values.NounPresentation) {
	if p == nil {
		return
	}
	next := make(map[string]*values.NounPresentation, len(all))
	for kind, spec := range all {
		if spec != nil {
			next[kind] = spec.Clone()
		}
	}
	p.mu.Lock()
	p.specs = next
	p.mu.Unlock()
}

func (e *engine) presentationOf(kind string) *values.NounPresentation {
	return e.presentations.get(kind)
}

// SetPresentation sets kind's declarative NounPresentation on the engine.
func (e *engine) SetPresentation(kind string, spec *values.NounPresentation) {
	e.presentations.put(kind, spec)
	e.entities.DeleteKind(kind)
	e.deps.Invalidate(nil, []string{kind}, nil)
}

// SetPresentations replaces the engine's declarative NounPresentation table.
func (e *engine) SetPresentations(all map[string]*values.NounPresentation) {
	e.presentations.replace(all)
	e.entities.Clear()
	e.deps.InvalidateAll()
}
