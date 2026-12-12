package mcpui

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/panehost"
	"ofam.dev/ochazuke/core"
)

const (
	HeaderPaneID     = "X-MTM-Pane-ID"
	HeaderTaskID     = "X-MTM-Task-ID"
	HeaderAgentID    = "X-MTM-Agent-ID"
	maxHTTPBodyBytes = 16 << 20
)

type HTTPHandler struct{ srv *server }

func NewHTTPHandler(store *data.Store, router *Router) *HTTPHandler {
	return NewHTTPHandlerWithToolbox(NewToolbox(store, router))
}

func NewHTTPHandlerWithToolbox(box *Toolbox) *HTTPHandler {
	return &HTTPHandler{srv: &server{box: box, tools: box.ToolSpecs(), actor: core.Actor{Kind: "agent", ID: DefaultAgentID, Label: ServerName}}}
}

// NewToolboxFromHost wires a Toolbox to daemon MCPHostDeps.
func NewToolboxFromHost(deps panehost.MCPHostDeps) *Toolbox {
	box := NewToolbox(deps.Store, nil)
	box.ConfigAccess, box.RefreshSchemas, box.ActiveTurn = deps.ConfigAccess, deps.RefreshSchemas, deps.ActiveTurn
	if deps.Store != nil {
		_, _ = LoadContextRules(deps.ConfigDir, deps.Store.Registry())
	}
	if box.PaneSearch != nil {
		box.PaneSearch.LiveData = deps.PaneSearchLiveData
	}
	if p := box.Panes; p != nil {
		p.Runtime, p.Handoffs, p.ConfigDir = deps.Runtime, deps.Handoffs, deps.ConfigDir
		p.ResolveLaunch, p.ResolveLaunchWithPrompt = deps.ResolveLaunch, deps.ResolveLaunchWithPrompt
		p.Deliver, p.MCPURL = deps.Deliver, deps.MCPURL
	}
	return box
}

func NewHTTPHandlerFromHost(deps panehost.MCPHostDeps) http.Handler {
	return NewHTTPHandlerWithToolbox(NewToolboxFromHost(deps))
}

func (h *HTTPHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/health" {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(`{"ok":true}` + "\n"))
		}
		return
	}
	paneID, ok := parseMCPPath(r.URL.Path)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if r.Method == http.MethodDelete {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST, DELETE")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if paneID == "" {
		if paneID = strings.TrimSpace(r.Header.Get(HeaderPaneID)); strings.Contains(paneID, "${") {
			paneID = ""
		}
	}
	ctx := WithTaskID(WithPaneID(r.Context(), paneID), strings.TrimSpace(r.Header.Get(HeaderTaskID)))
	body, err := io.ReadAll(io.LimitReader(r.Body, maxHTTPBodyBytes+1))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, errorReply(nil, codeParseError, "read error: %v", err))
		return
	}
	if len(body) > maxHTTPBodyBytes {
		writeJSON(w, http.StatusRequestEntityTooLarge, errorReply(nil, codeInvalidRequest, "request body too large"))
		return
	}
	srv := h.srv
	if agentID := strings.TrimSpace(r.Header.Get(HeaderAgentID)); agentID != "" {
		h.srv.mu.Lock()
		actor := h.srv.actor
		h.srv.mu.Unlock()
		actor.ID = agentID
		srv = &server{box: h.srv.box, tools: h.srv.tools, actor: actor}
	}
	if reply, hasReply := srv.handleMessage(ctx, body); !hasReply {
		w.WriteHeader(http.StatusAccepted)
	} else {
		writeJSON(w, http.StatusOK, reply)
	}
}

func parseMCPPath(path string) (string, bool) {
	if path == "/mcp" || path == "/mcp/" {
		return "", true
	}
	rest, found := strings.CutPrefix(path, "/mcp/")
	if !found || rest == "" || strings.Contains(rest, "/") {
		return "", false
	}
	if decoded, err := url.PathUnescape(rest); err == nil {
		return decoded, true
	}
	return rest, true
}

func writeJSON(w http.ResponseWriter, status int, msg any) {
	b, err := json.Marshal(msg)
	if err != nil {
		b, _ = json.Marshal(errorReply(nil, codeInternalError, "reply is not JSON: %v", err))
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(append(b, '\n'))
}
