package pipeline

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"ofam.dev/mtm-next/subsystems/values"
)

// HookFunc handles one pipeline lifecycle event.
type HookFunc func(LifecycleEvent) error

// ActionFunc executes a named action for a run and resolved stage.
type ActionFunc func(run Run, stage ResolvedStage, args values.Args) (ActionResult, error)

// HookRegistry stores lifecycle callbacks keyed by event name (or "*" for all events).
type HookRegistry struct {
	mu    sync.RWMutex
	hooks map[string][]HookFunc
}

// NewHookRegistry creates an empty thread-safe lifecycle hook registry.
func NewHookRegistry() *HookRegistry {
	return &HookRegistry{hooks: map[string][]HookFunc{}}
}

// Register appends fn under event (e.g. before_run, after_step, on_fail, before_qa, before_merge, after_run, or "*").
func (r *HookRegistry) Register(event string, fn HookFunc) {
	event = strings.TrimSpace(event)
	if event == "" || fn == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.hooks == nil {
		r.hooks = map[string][]HookFunc{}
	}
	r.hooks[event] = append(r.hooks[event], fn)
}

// Fire invokes all hooks registered for ev.Name (and "*" wildcards) in registration order.
func (r *HookRegistry) Fire(ev LifecycleEvent) error {
	if r == nil {
		return nil
	}
	if ev.At.IsZero() {
		ev.At = time.Now()
	}
	ev.Payload = maps.Clone(ev.Payload)

	r.mu.RLock()
	specific := slices.Clone(r.hooks[ev.Name])
	wildcard := slices.Clone(r.hooks["*"])
	r.mu.RUnlock()

	var errs []error
	for _, fn := range specific {
		if err := fn(ev); err != nil {
			errs = append(errs, err)
		}
	}
	if ev.Name != "*" {
		for _, fn := range wildcard {
			if err := fn(ev); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

// Count returns how many hooks are registered for event.
func (r *HookRegistry) Count(event string) int {
	if r == nil {
		return 0
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.hooks[strings.TrimSpace(event)])
}

// Events returns the sorted list of event names with at least one hook registered.
func (r *HookRegistry) Events() []string {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]string, 0, len(r.hooks))
	for name, list := range r.hooks {
		if len(list) > 0 {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// ActionCatalog is a thread-safe registry of named pipeline actions.
type ActionCatalog struct {
	mu      sync.RWMutex
	actions map[string]ActionFunc
}

// NewActionCatalog creates an empty action catalog.
func NewActionCatalog() *ActionCatalog {
	return &ActionCatalog{actions: map[string]ActionFunc{}}
}

// Register installs fn under name, replacing any prior handler with the same name.
func (c *ActionCatalog) Register(name string, fn ActionFunc) {
	name = strings.TrimSpace(name)
	if name == "" || fn == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.actions == nil {
		c.actions = map[string]ActionFunc{}
	}
	c.actions[name] = fn
}

// Lookup returns the action registered under name.
func (c *ActionCatalog) Lookup(name string) (ActionFunc, bool) {
	if c == nil {
		return nil, false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	fn, ok := c.actions[strings.TrimSpace(name)]
	return fn, ok
}

// Execute invokes the named action with a cloned args map.
func (c *ActionCatalog) Execute(name string, run Run, stage ResolvedStage, args values.Args) (ActionResult, error) {
	fn, ok := c.Lookup(name)
	if !ok {
		return ActionResult{Action: name, OK: false}, fmt.Errorf("pipeline: action %q is not registered", name)
	}
	res, err := fn(run, stage, maps.Clone(args))
	if res.Action == "" {
		res.Action = name
	}
	return res, err
}

// Names returns all registered action names in sorted order.
func (c *ActionCatalog) Names() []string {
	if c == nil {
		return nil
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make([]string, 0, len(c.actions))
	for name := range c.actions {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}
