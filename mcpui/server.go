package mcpui

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"sync"

	"ofam.dev/mtm-next/data"
	agentcfg "ofam.dev/mtm-next/internal/config"
	"ofam.dev/ochazuke/core"
)

const (
	ServerName         = "mtm"
	codeParseError     = -32700
	codeInvalidRequest = -32600
	codeMethodNotFound = -32601
	codeInvalidParams  = -32602
	codeInternalError  = -32603
	ctxPaneID          = contextKey("mtm_pane_id")
	ctxTaskID          = contextKey("mtm_task_id")
)

var (
	ProtocolVersions = []string{"2025-06-18", "2025-03-26", "2024-11-05"}
	nullID           = json.RawMessage("null")
)

type (
	contextKey string
	Toolbox    struct {
		ConfigAccess   ConfigAccessProvider
		Router         *Router
		Lanes          *LaneTools
		Data           *DataTools
		Triage         *TriageTools
		PaneSearch     *PaneSearchTools
		Panes          *PaneTools
		Mail           *MailTools
		Clipboard      *ClipboardTools
		Agents         *AgentProfileTools
		Tasks          *TaskTools
		Context        *ContextTools
		Getenv         func(string) string
		ActiveTurn     func(paneID string) string
		RefreshSchemas func() error

		dispOnce sync.Once
		disp     *Dispatcher
	}
	rpcRequest struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id,omitempty"`
		Method  *string         `json:"method"`
		Params  json.RawMessage `json:"params,omitempty"`
	}
	rpcError struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	rpcResponse struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id"`
		Result  any             `json:"result,omitempty"`
		Error   *rpcError       `json:"error,omitempty"`
	}
	server struct {
		box   *Toolbox
		tools []ToolSpec
		mu    sync.Mutex
		actor core.Actor
		wmu   sync.Mutex
		out   io.Writer
		werr  error
	}
)

func NewToolbox(store *data.Store, router *Router) *Toolbox {
	if router == nil {
		router = New(store)
	}
	panes := NewPaneTools(store)
	mail := NewMailTools(store)
	mail.Panes = panes
	return &Toolbox{
		Router: router, Lanes: NewLaneTools(store), Data: NewDataTools(store),
		Triage: NewTriageTools(store), PaneSearch: NewPaneSearchTools(store),
		Panes: panes, Mail: mail, Clipboard: NewClipboardTools(store),
		Agents: &AgentProfileTools{}, Tasks: NewTaskTools(store), Context: NewContextTools(store),
	}
}

func (b *Toolbox) ToolSpecs() []ToolSpec { return b.dispatcher().ToolSpecs() }
func (b *Toolbox) HasTool(n string) bool { return b.dispatcher().HasTool(n) }
func (b *Toolbox) Call(ctx context.Context, actor core.Actor, name string, raw json.RawMessage) (any, error) {
	return b.dispatcher().Call(ctx, actor, name, raw)
}

// CallAgent invokes a tool by agent ID without requiring callers to construct core.Actor.
func (b *Toolbox) CallAgent(ctx context.Context, agentID, name string, raw json.RawMessage) (any, error) {
	actor := core.Actor{Kind: "agent", ID: DefaultAgentID, Label: ServerName}
	if id := strings.TrimSpace(agentID); id != "" {
		actor.ID = id
	}
	return b.Call(ctx, actor, name, raw)
}

func WithPaneID(ctx context.Context, id string) context.Context {
	if id == "" {
		return ctx
	}
	return context.WithValue(ctx, ctxPaneID, id)
}
func PaneIDFromContext(ctx context.Context) (v string) {
	if ctx != nil {
		v, _ = ctx.Value(ctxPaneID).(string)
	}
	return v
}
func WithTaskID(ctx context.Context, id string) context.Context {
	if id == "" {
		return ctx
	}
	return context.WithValue(ctx, ctxTaskID, id)
}
func TaskIDFromContext(ctx context.Context) (v string) {
	if ctx != nil {
		v, _ = ctx.Value(ctxTaskID).(string)
	}
	return v
}

func (b *Toolbox) envFunc(ctx context.Context) func(string) string {
	ctxPane, ctxTask := PaneIDFromContext(ctx), TaskIDFromContext(ctx)
	return func(name string) string {
		if name == EnvPaneID && ctxPane != "" {
			return ctxPane
		}
		if name == EnvTaskID && ctxTask != "" {
			return ctxTask
		}
		if b.Getenv != nil {
			return b.Getenv(name)
		}
		return os.Getenv(name)
	}
}

func (b *Toolbox) envDefaults(getenv func(string) string, name string, raw json.RawMessage) json.RawMessage {
	if def, ok := b.dispatcher().byName[name]; ok && len(def.Context) > 0 {
		return applyContextDefaults(b.store(), getenv, def.Context, raw)
	}
	return raw
}

func (b *Toolbox) configDir(getenv func(string) string) string {
	if b.Agents != nil && b.Agents.ConfigDir != "" {
		return b.Agents.ConfigDir
	}
	return agentcfg.ConfigDir(getenv)
}

func normalizeRawArgs(raw json.RawMessage) json.RawMessage {
	if t := bytes.TrimSpace(raw); len(t) == 0 || bytes.Equal(t, []byte("null")) {
		return json.RawMessage("{}")
	}
	return raw
}

func (b *Toolbox) refreshSchemas() {
	if b.RefreshSchemas != nil {
		_ = b.RefreshSchemas()
	}
}

func errorReply(id json.RawMessage, code int, format string, a ...any) *rpcResponse {
	if len(id) == 0 {
		id = nullID
	}
	return &rpcResponse{JSONRPC: "2.0", ID: id, Error: &rpcError{Code: code, Message: fmt.Sprintf(format, a...)}}
}

func ServeStdio(ctx context.Context, in io.Reader, out io.Writer, store *data.Store, router *Router) error {
	return ServeStdioWithToolbox(ctx, in, out, NewToolbox(store, router))
}

func ServeStdioWithToolbox(ctx context.Context, in io.Reader, out io.Writer, box *Toolbox) error {
	s := &server{box: box, out: out, tools: box.ToolSpecs(), actor: core.Actor{Kind: "agent", ID: DefaultAgentID, Label: ServerName}}
	lines, readErr, done := make(chan []byte), make(chan error, 1), make(chan struct{})
	defer close(done)
	go func() {
		r := bufio.NewReader(in)
		for {
			line, err := r.ReadBytes('\n')
			if len(bytes.TrimSpace(line)) > 0 {
				select {
				case lines <- line:
				case <-done:
					return
				}
			}
			if err != nil {
				if errors.Is(err, io.EOF) {
					err = nil
				}
				readErr <- err
				return
			}
		}
	}()
	var wg sync.WaitGroup
	defer wg.Wait()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-readErr:
			wg.Wait()
			if err == nil {
				s.wmu.Lock()
				err = s.werr
				s.wmu.Unlock()
			}
			return err
		case line := <-lines:
			wg.Add(1)
			go func() {
				defer wg.Done()
				if reply, ok := s.handleMessage(ctx, line); ok {
					s.write(reply)
				}
			}()
		}
	}
}

func (s *server) write(msg any) {
	b, err := json.Marshal(msg)
	if err != nil {
		b, _ = json.Marshal(errorReply(nil, codeInternalError, "reply is not JSON: %v", err))
	}
	s.wmu.Lock()
	defer s.wmu.Unlock()
	if s.werr == nil {
		_, s.werr = s.out.Write(append(b, '\n'))
	}
}

func (s *server) handleMessage(ctx context.Context, body []byte) (any, bool) {
	body = bytes.TrimSpace(body)
	if len(body) == 0 {
		return errorReply(nil, codeParseError, "parse error: empty body"), true
	}
	if body[0] == '[' {
		var batch []json.RawMessage
		if err := json.Unmarshal(body, &batch); err != nil {
			return errorReply(nil, codeParseError, "parse error: %v", err), true
		}
		if len(batch) == 0 {
			return errorReply(nil, codeInvalidRequest, "invalid request: empty batch"), true
		}
		var replies []*rpcResponse
		for _, msg := range batch {
			if reply := s.handle(ctx, msg); reply != nil {
				replies = append(replies, reply)
			}
		}
		return replies, len(replies) > 0
	}
	if !json.Valid(body) {
		return errorReply(nil, codeParseError, "parse error: the line is not JSON"), true
	}
	reply := s.handle(ctx, body)
	return reply, reply != nil
}

func (s *server) handle(ctx context.Context, msg json.RawMessage) *rpcResponse {
	var req rpcRequest
	if err := json.Unmarshal(msg, &req); err != nil {
		return errorReply(nil, codeInvalidRequest, "invalid request: %v", err)
	}
	if req.JSONRPC != "2.0" || req.Method == nil {
		return errorReply(req.ID, codeInvalidRequest, `invalid request: needs "jsonrpc": "2.0" and a method`)
	}
	res, rerr := s.dispatch(ctx, *req.Method, req.Params)
	if len(req.ID) == 0 {
		return nil
	}
	if rerr != nil {
		return errorReply(req.ID, rerr.Code, "%s", rerr.Message)
	}
	return &rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: res}
}

func invalidParams(err error) *rpcError {
	return &rpcError{Code: codeInvalidParams, Message: "invalid params: " + err.Error()}
}

func params(raw json.RawMessage, into any) *rpcError {
	if t := bytes.TrimSpace(raw); len(t) == 0 || bytes.Equal(t, []byte("null")) {
		return nil
	}
	if err := json.Unmarshal(raw, into); err != nil {
		return invalidParams(err)
	}
	return nil
}

func (s *server) dispatch(ctx context.Context, method string, raw json.RawMessage) (any, *rpcError) {
	switch method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
			ClientInfo      struct {
				Name string `json:"name"`
			} `json:"clientInfo"`
		}
		if err := params(raw, &p); err != nil {
			return nil, err
		}
		ver := ProtocolVersions[0]
		if slices.Contains(ProtocolVersions, p.ProtocolVersion) {
			ver = p.ProtocolVersion
		}
		if p.ClientInfo.Name != "" {
			s.mu.Lock()
			s.actor.Label = p.ClientInfo.Name
			s.mu.Unlock()
		}
		return map[string]any{"protocolVersion": ver, "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]any{"name": ServerName, "version": "2"}}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": s.tools}, nil
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := params(raw, &p); err != nil {
			return nil, err
		}
		if p.Name == "" {
			return nil, invalidParams(errors.New("name is required"))
		}
		return s.callTool(ctx, p.Name, p.Arguments)
	}
	if strings.HasPrefix(method, "notifications/") {
		return nil, nil
	}
	return nil, &rpcError{Code: codeMethodNotFound, Message: "method not found: " + method}
}

func (s *server) callTool(ctx context.Context, name string, args json.RawMessage) (any, *rpcError) {
	s.mu.Lock()
	actor := s.actor
	s.mu.Unlock()
	if !s.box.HasTool(name) {
		return nil, invalidParams(fmt.Errorf("unknown tool %q", name))
	}
	out, err := s.box.Call(ctx, actor, name, args)
	if err != nil {
		return toolError(err), nil
	}
	b, err := json.Marshal(out)
	if err != nil {
		return toolError(err), nil
	}
	var structured any
	if err := json.Unmarshal(b, &structured); err != nil {
		return toolError(err), nil
	}
	if _, ok := structured.(map[string]any); !ok {
		structured = map[string]any{"result": structured}
		b, _ = json.Marshal(structured)
	}
	return map[string]any{"content": []map[string]any{{"type": "text", "text": string(b)}}, "structuredContent": structured}, nil
}

func toolError(err error) map[string]any {
	return map[string]any{"content": []map[string]any{{"type": "text", "text": err.Error()}}, "isError": true}
}
