package serving

import (
	"context"
	"net"
	"net/http"

	httpdriver "ofam.dev/mtm-next/ext/http"
	"ofam.dev/mtm-next/subsystems/decks"
	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/mtm-next/subsystems/webproto"
)

// engine handles JSON-RPC over an existing catalog and action stack.
type engine struct {
	catalog    values.CatalogReader
	actions    Actions
	records    Records
	registry   Registry
	decks      *decks.Decks
	checklists *checklistHTTP
	webproto   *webproto.Service
}

func newEngine(catalog values.CatalogReader, actions Actions, records Records, registry Registry) *engine {
	return &engine{catalog: catalog, actions: actions, records: records, registry: registry}
}

func (e *engine) withDecks(service *decks.Decks) *engine {
	next := *e
	next.decks = service
	return &next
}

func (e *engine) withChecklists(routes checklistHTTP) *engine {
	next := *e
	next.checklists = &routes
	return &next
}

func (e *engine) withWebPrototype(service *webproto.Service) *engine {
	next := *e
	next.webproto = service
	return &next
}

func (e *engine) mcpHandler() http.Handler {
	return httpdriver.MCP(func(ctx context.Context, meta httpdriver.RequestMeta, body []byte) []byte {
		return e.HandleJSONWithContext(ctx, CallContext{
			PaneID:  meta.PaneID,
			TaskID:  meta.TaskID,
			AgentID: meta.AgentID,
		}, body)
	})
}

func (e *engine) handler() http.Handler {
	handler := e.mcpHandler()
	if e.decks != nil {
		handler = deckHandler(e.decks, handler)
	}
	if e.checklists != nil {
		handler = e.checklists.handler(handler)
	}
	if e.webproto != nil {
		handler = e.webproto.Handler(handler)
	}
	return handler
}

func (e *engine) serve(ctx context.Context, listener net.Listener) error {
	return httpdriver.Serve(ctx, listener, e.handler())
}

func (e *engine) listenAndServe(addr string) error {
	return httpdriver.ListenAndServe(addr, e.handler())
}
