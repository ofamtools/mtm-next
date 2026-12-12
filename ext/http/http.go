// Package http carries byte-oriented JSON-RPC over the standard HTTP server.
package http

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	// HeaderPaneID identifies the calling pane when not embedded in /mcp/{paneID}.
	HeaderPaneID = "X-MTM-Pane-ID"
	// HeaderTaskID identifies the calling task on an HTTP MCP request.
	HeaderTaskID = "X-MTM-Task-ID"
	// HeaderAgentID identifies the calling agent actor on an HTTP MCP request.
	HeaderAgentID = "X-MTM-Agent-ID"
	// MaxBodyBytes caps JSON-RPC HTTP request bodies at 16 MiB.
	MaxBodyBytes = 16 << 20
)

// RequestMeta holds caller provenance extracted from an HTTP MCP request.
type RequestMeta struct {
	PaneID  string
	TaskID  string
	AgentID string
}

// MCP turns a context-aware JSON-RPC handler into the HTTP MCP transport:
// GET|HEAD /health, POST|DELETE /mcp, /mcp/, and /mcp/{paneID}, with 16 MiB
// request-body protection and 404 on unknown paths.
func MCP(handle func(context.Context, RequestMeta, []byte) []byte) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			serveHealth(w, r)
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
			paneID = cleanHeaderID(r.Header.Get(HeaderPaneID))
		}
		meta := RequestMeta{
			PaneID:  paneID,
			TaskID:  cleanHeaderID(r.Header.Get(HeaderTaskID)),
			AgentID: strings.TrimSpace(r.Header.Get(HeaderAgentID)),
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, MaxBodyBytes+1))
		if err != nil {
			writeRPCError(w, http.StatusBadRequest, `{"jsonrpc":"2.0","id":null,"error":{"code":-32700,"message":"Unable to read the request body"}}`+"\n")
			return
		}
		if len(body) > MaxBodyBytes {
			writeRPCError(w, http.StatusRequestEntityTooLarge, `{"jsonrpc":"2.0","id":null,"error":{"code":-32600,"message":"request body too large"}}`+"\n")
			return
		}
		response := handle(r.Context(), meta, body)
		if len(response) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(response)
	})
}

func serveHealth(w http.ResponseWriter, r *http.Request) {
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

func cleanHeaderID(raw string) string {
	id := strings.TrimSpace(raw)
	if strings.Contains(id, "${") {
		return ""
	}
	return id
}

func writeRPCError(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

// JSONRPC turns a JSON message handler into a POST transport. An empty
// response means the message was a notification.
func JSONRPC(handle func([]byte) []byte) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "Use POST for JSON-RPC requests", http.StatusMethodNotAllowed)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "Unable to read the request body", http.StatusBadRequest)
			return
		}
		response := handle(body)
		if len(response) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(response)
	})
}

// ListenAndServe listens at addr and serves handler until the server stops.
func ListenAndServe(addr string, handler http.Handler) error {
	err := http.ListenAndServe(addr, handler)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// Serve runs a server on an already-bound listener until ctx is canceled or
// the listener fails. Shutdown gives requests already in flight time to finish.
func Serve(ctx context.Context, listener net.Listener, handler http.Handler) error {
	server := &http.Server{Handler: handler}
	stopped := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(stopped)
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			_ = server.Close()
		}
	})
	defer func() {
		if !stop() {
			<-stopped
		}
	}()
	err := server.Serve(listener)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
