package serving

import (
	"context"
	"net"
	"net/http"
	"sync"

	httpdriver "ofam.dev/mtm-next/ext/http"
	"ofam.dev/mtm-next/subsystems/decks"
	"ofam.dev/mtm-next/subsystems/values"
)

type fallbackSlot struct {
	mu   sync.RWMutex
	call FallbackCallFunc
	list FallbackListFunc
}

// engine handles JSON-RPC over an existing catalog and action stack.
type engine struct {
	catalog    values.CatalogReader
	actions    Actions
	records    Records
	registry   Registry
	decks      *decks.Decks
	checklists *checklistHTTP
	fallback   *fallbackSlot
}

func newEngine(catalog values.CatalogReader, actions Actions, records Records, registry Registry) *engine {
	return &engine{catalog: catalog, actions: actions, records: records, registry: registry, fallback: &fallbackSlot{}}
}

func (e *engine) setFallback(call FallbackCallFunc, list ...FallbackListFunc) {
	e.fallback.mu.Lock()
	defer e.fallback.mu.Unlock()
	e.fallback.call = call
	if len(list) > 0 {
		e.fallback.list = list[0]
	} else {
		e.fallback.list = nil
	}
}

func (e *engine) getFallback() (FallbackCallFunc, FallbackListFunc) {
	if e.fallback == nil {
		return nil, nil
	}
	e.fallback.mu.RLock()
	defer e.fallback.mu.RUnlock()
	return e.fallback.call, e.fallback.list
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
	return handler
}

func (e *engine) serve(ctx context.Context, listener net.Listener) error {
	return httpdriver.Serve(ctx, listener, e.handler())
}

func (e *engine) listenAndServe(addr string) error {
	return httpdriver.ListenAndServe(addr, e.handler())
}
