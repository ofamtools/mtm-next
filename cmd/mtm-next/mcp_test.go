package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/panehost"
	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/ochazuke/core"
)

func TestDaemonMCPHandlerRoutesAndDispatch(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	store, err := records.OpenStore(filepath.Join(dir, "matomeru.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	handler := newDaemonMCPHandler(panehost.MCPHostDeps{Store: store, ConfigDir: dir})

	// /health
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "{\"ok\":true}\n" {
		t.Fatalf("GET /health = %d %q", rec.Code, rec.Body.String())
	}

	// DELETE /mcp
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/mcp/p1", nil))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE /mcp/p1 = %d, want 204", rec.Code)
	}

	// tools/list includes all migrated Buckets A, B, and C with zero duplicates.
	post := func(path, body string) map[string]any {
		t.Helper()
		r := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		handler.ServeHTTP(r, req)
		if r.Code != http.StatusOK {
			t.Fatalf("POST %s status=%d body=%s", path, r.Code, r.Body.String())
		}
		var out map[string]any
		if err := json.Unmarshal(r.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode %s: %v", r.Body.String(), err)
		}
		return out
	}

	listResp := post("/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	tools := listResp["result"].(map[string]any)["tools"].([]any)
	seen := map[string]bool{}
	for _, item := range tools {
		name := item.(map[string]any)["name"].(string)
		if seen[name] {
			t.Fatalf("duplicate tool %q in tools/list", name)
		}
		seen[name] = true
	}
	for _, want := range []string{
		"data.create", "data.query", "lane.start", "agent.send", "pane.spawn",
		"refiner.run", "config.defaults", "task.queue",
		"ui.create_page", "data.create_note", "data.map",
		"pane.search", "agent.profiles", "context.extract",
	} {
		if !seen[want] {
			t.Errorf("tools/list missing %q", want)
		}
	}

	// Bucket A executes through subsystems/actions (has "completed": true + top-level "id").
	createResp := post("/mcp", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"data.create","arguments":{"kind":"task","fields":{"title":"Daemon dispatch task"}}}}`)
	sc := createResp["result"].(map[string]any)["structuredContent"].(map[string]any)
	if sc["completed"] != true || sc["id"] == "" {
		t.Fatalf("data.create did not run through subsystems/actions: %+v", sc)
	}

	// Phase 2 verbs execute directly through subsystems/actions (zero fallback).
	noteResp := post("/mcp", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"data.create_note","arguments":{"title":"Dispatch note","body":"Works"}}}`)
	noteSC := noteResp["result"].(map[string]any)["structuredContent"].(map[string]any)
	if noteSC["completed"] != true || noteSC["note"] == nil {
		t.Fatalf("data.create_note did not run through subsystems/actions: %+v", noteSC)
	}

	// Host bridges are wired live: agent.profiles (internal/config), pane.search (panesearch), context.extract (contextitems).
	profResp := post("/mcp", `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"agent.profiles","arguments":{}}}`)
	profSC := profResp["result"].(map[string]any)["structuredContent"].(map[string]any)
	if profSC["completed"] != true || len(profSC["profiles"].([]any)) == 0 {
		t.Fatalf("agent.profiles bridge failed: %+v", profSC)
	}
	searchResp := post("/mcp", `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"pane.search","arguments":{"query":""}}}`)
	searchSC := searchResp["result"].(map[string]any)["structuredContent"].(map[string]any)
	if searchSC["completed"] != true || searchSC["source"] != "all" {
		t.Fatalf("pane.search bridge failed: %+v", searchSC)
	}
	extractResp := post("/mcp", `{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"context.extract","arguments":{"target":"See https://example.com/docs","dryRun":true}}}`)
	extractSC := extractResp["result"].(map[string]any)["structuredContent"].(map[string]any)
	if extractSC["completed"] != true || extractSC["found"].(float64) < 1 {
		t.Fatalf("context.extract bridge failed: %+v", extractSC)
	}
}

func TestRunMCPServeStdio(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "stdio.db")
	in := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"data.create","arguments":{"kind":"task","fields":{"title":"Stdio task"}}}}`,
	}, "\n") + "\n"
	var out bytes.Buffer
	if err := runMCP(context.Background(), []string{"serve", "--db", dbPath, "--config-dir", dir}, strings.NewReader(in), &out); err != nil {
		t.Fatalf("runMCP serve: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 stdio lines, got %d: %q", len(lines), out.String())
	}
}

func TestDaemonHTTPPortCoexistence(t *testing.T) {
	dir := daemonTestDir(t)
	socket, db := filepath.Join(dir, "coexist.sock"), filepath.Join(dir, "coexist.db")

	served := make(chan error, 1)
	go func() {
		_, err := daemonCommand(t, "serve", "--socket", socket, "--db", db, "--config-dir", dir, "--mcp-addr", "127.0.0.1:0")
		served <- err
	}()
	t.Cleanup(func() {
		_, _ = daemonCommand(t, "stop", "--socket", socket)
		<-served
	})
	status := waitDaemonRunning(t, socket)
	base := status.MCPURL

	// /health
	resp, err := http.Get(base + "/health")
	if err != nil {
		t.Fatalf("GET /health: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /health status = %d, want 200", resp.StatusCode)
	}

	// /md/
	resp, err = http.Get(base + "/md/")
	if err != nil {
		t.Fatalf("GET /md/: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /md/ status = %d, want 200", resp.StatusCode)
	}

	// /deck/missing (routed to deck handler -> 404 JSON error, not MCP 405/404 text)
	resp, err = http.Get(base + "/deck/missing")
	if err != nil {
		t.Fatalf("GET /deck/missing: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound || !strings.Contains(resp.Header.Get("Content-Type"), "application/json") {
		t.Fatalf("GET /deck/missing status=%d ct=%q, want 404 JSON from deck handler", resp.StatusCode, resp.Header.Get("Content-Type"))
	}

	// DELETE /mcp/p1 -> 204
	delReq, _ := http.NewRequest(http.MethodDelete, base+"/mcp/p1", nil)
	resp, err = http.DefaultClient.Do(delReq)
	if err != nil {
		t.Fatalf("DELETE /mcp/p1: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("DELETE /mcp/p1 status = %d, want 204", resp.StatusCode)
	}

	// POST /mcp/p1 -> ui.create_page auto-binds pane p1 end-to-end through daemon + subsystems/serving.
	resp, err = http.Post(base+"/mcp/p1", "application/json", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"ui.create_page","arguments":{"title":"From Daemon Pane","root":{"kind":"text","props":{"text":"hello"}}}}}`))
	if err != nil {
		t.Fatalf("POST /mcp/p1: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /mcp/p1 status = %d, want 200", resp.StatusCode)
	}
	var rpc map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&rpc); err != nil {
		t.Fatalf("decode ui.create_page: %v", err)
	}
	pageSC := rpc["result"].(map[string]any)["structuredContent"].(map[string]any)
	pageID, _ := pageSC["id"].(string)
	if pageSC["completed"] != true || pageID == "" {
		t.Fatalf("ui.create_page structuredContent = %+v", pageSC)
	}
	store, err := records.OpenStore(db)
	if err != nil {
		t.Fatalf("open daemon db: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	pageRec, err := store.Get(core.Ref{Kind: data.KindPage, ID: pageID})
	if err != nil {
		t.Fatalf("load created page %s: %v", pageID, err)
	}
	if paneRef, _ := pageRec.RefField("pane"); paneRef.ID != "p1" {
		t.Fatalf("HTTP MCP page pane = %v, want p1", paneRef)
	}
}

type fakeHostPaneRuntime struct {
	opened  []panehost.PaneOpenRequest
	written map[string][]byte
}

func (f *fakeHostPaneRuntime) Open(_ context.Context, req panehost.PaneOpenRequest) error {
	f.opened = append(f.opened, req)
	return nil
}

func (f *fakeHostPaneRuntime) Write(_ context.Context, paneID string, data []byte) error {
	if f.written == nil {
		f.written = map[string][]byte{}
	}
	f.written[paneID] = append(f.written[paneID], data...)
	return nil
}

func (f *fakeHostPaneRuntime) Snapshot(_ context.Context, _ string) (panehost.PaneSnapshot, bool, error) {
	return panehost.PaneSnapshot{Plain: []string{"ready>"}}, true, nil
}

func (f *fakeHostPaneRuntime) Status(_ context.Context, _ string) (panehost.PaneLiveStatus, error) {
	return panehost.PaneLiveStatus{Live: true}, nil
}

func (f *fakeHostPaneRuntime) Close(_ context.Context, _ string) error { return nil }

func TestHostPaneControlSpawnHonorsPromptContext(t *testing.T) {
	t.Parallel()
	store, err := records.OpenStore(filepath.Join(t.TempDir(), "spawn-ctx.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	owner := core.Actor{Kind: "user", ID: "owner"}
	proj, _, err := store.Create(data.CreateInput{Kind: data.KindTask, Fields: map[string]any{"title": "Apollo"}}, owner)
	if err != nil {
		t.Fatal(err)
	}
	ctxRec, _, err := store.Create(data.CreateInput{
		Kind:   data.KindContext,
		Fields: map[string]any{"title": "Runbook", "value": "https://example.test/runbook", "official": true, "task": proj.Ref()},
	}, owner)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Relate(data.RelateInput{From: proj.Ref(), Kind: data.RelContext, To: ctxRec.Ref()}, owner); err != nil {
		t.Fatal(err)
	}

	rt := &fakeHostPaneRuntime{}
	var launchPrompts []string
	ctrl := &hostPaneControl{deps: panehost.MCPHostDeps{
		Store:   store,
		Runtime: rt,
		ResolveLaunchWithModel: func(harnessID, model, mcpURL, paneID, customCmd, prompt string) (panehost.PaneLaunchSpec, error) {
			launchPrompts = append(launchPrompts, prompt)
			return panehost.PaneLaunchSpec{Cmd: harnessID, PromptDeliveredInCmd: true}, nil
		},
	}}

	out, err := ctrl.SpawnPane(context.Background(), subsystems.PaneSpawnRequest{
		PaneID:        "p-ctx",
		Harness:       "claude",
		ProjectID:     proj.ID,
		Prompt:        "Investigate failing build",
		PromptContext: "official",
	})
	if err != nil {
		t.Fatalf("SpawnPane with PromptContext: %v", err)
	}
	for _, want := range []string{"## Project Context", "Runbook", "https://example.test/runbook", "Investigate failing build"} {
		if !strings.Contains(out.Prompt, want) || !strings.Contains(launchPrompts[0], want) {
			t.Fatalf("prompt missing %q: out=%q launch=%q", want, out.Prompt, launchPrompts[0])
		}
	}

	outNone, err := ctrl.SpawnPane(context.Background(), subsystems.PaneSpawnRequest{
		PaneID:        "p-none",
		Harness:       "claude",
		ProjectID:     proj.ID,
		Prompt:        "Plain prompt",
		PromptContext: data.PromptContextNone,
	})
	if err != nil {
		t.Fatalf("SpawnPane with PromptContext=none: %v", err)
	}
	if outNone.Prompt != "Plain prompt" {
		t.Fatalf("PromptContext=none modified prompt: %q", outNone.Prompt)
	}

	outEmpty, err := ctrl.SpawnPane(context.Background(), subsystems.PaneSpawnRequest{
		PaneID:    "p-empty",
		Harness:   "claude",
		ProjectID: proj.ID,
		Prompt:    "Unchanged prompt",
	})
	if err != nil {
		t.Fatalf("SpawnPane with empty PromptContext: %v", err)
	}
	if outEmpty.Prompt != "Unchanged prompt" {
		t.Fatalf("empty PromptContext modified prompt: %q", outEmpty.Prompt)
	}
}
