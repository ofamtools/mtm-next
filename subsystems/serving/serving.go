// Package serving is the clean-room serving subsystem: it projects the live
// catalog as MCP tools over JSON-RPC and invokes them with the ordinary
// action evaluator and executor, so a tool call and a key press run the same
// verbs over the same records and registry.
package serving

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"

	"ofam.dev/mtm-next/subsystems/checklists"
	"ofam.dev/mtm-next/subsystems/decks"
	"ofam.dev/mtm-next/subsystems/values"
)

// CallContext carries per-request caller provenance (pane, task, agent).
type CallContext = values.CallContext

// FallbackTool describes a legacy MCP tool exposed through a temporary
// pass-through fallback while its domain migrates into subsystems/.
type FallbackTool struct {
	Name        string     `json:"name"`
	Description string     `json:"description"`
	InputSchema values.Map `json:"inputSchema"`
}

// FallbackCallFunc handles an unmigrated tool call; returning handled=false
// reports an unknown tool.
type FallbackCallFunc func(ctx context.Context, meta CallContext, name string, args json.RawMessage) (result any, handled bool, err error)

// FallbackListFunc returns legacy tool schemas not yet in the live catalog.
type FallbackListFunc func() []FallbackTool

// Actions is the action stack a tool call runs through.
type Actions interface {
	Evaluate(values.InputEvent, values.Screen) values.Evaluation
	Execute(values.Evaluation) values.ActionRun
}

// Records loads the stored record a tool call names as its context.
type Records interface {
	Load(values.Ref) (values.Record, error)
}

// Registry finds the live instance a tool call names as its context.
type Registry interface {
	Get(values.Ref) (values.Instance, bool)
}

// Serving is the serving subsystem's entry point: JSON-RPC (MCP) over one
// already-wired catalog, action stack, record store and registry.
type Serving struct {
	engine *engine
}

// New returns the serving subsystem over the given catalog, actions, records
// and registry: the very instances the terminal UI runs on.
func New(catalog values.CatalogReader, actions Actions, records Records, registry Registry) *Serving {
	return &Serving{engine: newEngine(catalog, actions, records, registry)}
}

// WithDecks returns a server that hosts the supplied deck service alongside MCP.
func (s *Serving) WithDecks(service *decks.Decks) *Serving {
	return &Serving{engine: s.engine.withDecks(service)}
}

// WithChecklists hosts the supplied living checklists. Missing records are
// identified by the store's not-found error.
func (s *Serving) WithChecklists(service *checklists.Checklists, notFound error) *Serving {
	return &Serving{engine: s.engine.withChecklists(checklistHTTP{service: service, notFound: notFound})}
}

// Handler returns the configured HTTP routes, including the JSON-RPC transport.
func (s *Serving) Handler() http.Handler { return s.engine.handler() }

// ListenAndServe serves the configured HTTP routes until the server stops.
func (s *Serving) ListenAndServe(addr string) error {
	return s.engine.listenAndServe(addr)
}

// Serve serves the configured routes and shuts down when ctx is canceled.
func (s *Serving) Serve(ctx context.Context, listener net.Listener) error {
	return s.engine.serve(ctx, listener)
}

// HandleJSON handles one JSON-RPC message or batch and returns the response
// body (nil for notifications), for any transport that carries JSON.
func (s *Serving) HandleJSON(message []byte) []byte { return s.engine.HandleJSON(message) }

// HandleJSONWithContext handles one JSON-RPC message or batch with per-request
// caller provenance (pane, task, agent) threaded into executed verbs.
func (s *Serving) HandleJSONWithContext(ctx context.Context, meta CallContext, message []byte) []byte {
	return s.engine.HandleJSONWithContext(ctx, meta, message)
}

// ServeStdio serves newline-delimited JSON-RPC over in and out until EOF or
// ctx cancellation, seeding CallContext from MTM_PANE_ID and MTM_TASK_ID.
func (s *Serving) ServeStdio(ctx context.Context, in io.Reader, out io.Writer) error {
	return s.engine.serveStdio(ctx, in, out)
}

// SetFallbackToolHandler installs an optional pass-through handler for tools
// not yet registered in the live action catalog.
func (s *Serving) SetFallbackToolHandler(call FallbackCallFunc, list ...FallbackListFunc) {
	s.engine.setFallback(call, list...)
}
