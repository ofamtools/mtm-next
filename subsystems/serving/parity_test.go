package serving_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/serving"
	"ofam.dev/mtm-next/subsystems/values"
)

func postMCP(t *testing.T, h http.Handler, path string, headers map[string]string, body []byte) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestHTTPParityRoutesAndBodyLimit(t *testing.T) {
	t.Parallel()
	proto, _ := testServer(t)
	h := proto.Serving().Handler()

	// GET /health -> 200 {"ok":true}\n
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "{\"ok\":true}\n" {
		t.Fatalf("GET /health = %d %q", rec.Code, rec.Body.String())
	}

	// HEAD /health -> 200 empty body
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodHead, "/health", nil))
	if rec.Code != http.StatusOK || rec.Body.Len() != 0 {
		t.Fatalf("HEAD /health = %d len=%d", rec.Code, rec.Body.Len())
	}

	// POST /health -> 405
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/health", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /health = %d, want 405", rec.Code)
	}

	// DELETE /mcp and DELETE /mcp/{paneID} -> 204
	for _, p := range []string{"/mcp", "/mcp/", "/mcp/pane-1"} {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, p, nil))
		if rec.Code != http.StatusNoContent {
			t.Fatalf("DELETE %s = %d, want 204", p, rec.Code)
		}
	}

	// GET /mcp -> 405
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/mcp", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET /mcp = %d, want 405", rec.Code)
	}

	// Unknown paths -> 404
	for _, p := range []string{"/", "/unknown", "/mcp/a/b"} {
		rec = postMCP(t, h, p, nil, []byte(`{}`))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("POST %s = %d, want 404", p, rec.Code)
		}
	}

	// 16 MiB body limit -> 413 + JSON-RPC -32600
	oversized := bytes.Repeat([]byte("a"), (16<<20)+10)
	rec = postMCP(t, h, "/mcp", nil, oversized)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized body status = %d, want 413", rec.Code)
	}
	var errResp response
	if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil || errResp.Error == nil || errResp.Error.Code != -32600 {
		t.Fatalf("oversized body response = %q (%v)", rec.Body.String(), err)
	}
}

func TestJSONRPCProtocolEdgesAndCallContext(t *testing.T) {
	t.Parallel()
	proto, _ := testServer(t)
	h := proto.Serving().Handler()

	// Empty / missing protocolVersion defaults to "2025-06-18".
	for _, payload := range []string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize"}`,
		`{"jsonrpc":"2.0","id":2,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","id":3,"method":"initialize","params":{"protocolVersion":""}}`,
	} {
		rec := postMCP(t, h, "/mcp", nil, []byte(payload))
		if rec.Code != http.StatusOK {
			t.Fatalf("initialize %s status = %d", payload, rec.Code)
		}
		var res response
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || res.Error != nil {
			t.Fatalf("initialize %s: %+v (%v)", payload, res, err)
		}
		var body values.Map
		_ = json.Unmarshal(res.Result, &body)
		if body["protocolVersion"] != "2025-06-18" {
			t.Fatalf("initialize protocolVersion = %v, want 2025-06-18", body["protocolVersion"])
		}
	}

	// Any notifications/* method is silently accepted with 202 Accepted.
	for _, method := range []string{"notifications/initialized", "notifications/cancelled", "notifications/progress"} {
		payload, _ := json.Marshal(values.Map{"jsonrpc": "2.0", "method": method})
		rec := postMCP(t, h, "/mcp", nil, payload)
		if rec.Code != http.StatusAccepted || rec.Body.Len() != 0 {
			t.Fatalf("%s status=%d body=%q, want 202 empty", method, rec.Code, rec.Body.String())
		}
	}

	// Pane path /mcp/{paneID} and X-MTM-Pane-ID provenance (ignoring ${...}).
	task, err := proto.Records().Create("task", values.Map{"title": "Anchored task"})
	if err != nil {
		t.Fatal(err)
	}
	pane, err := proto.Records().Create("pane", values.Map{"title": "Worker pane", "task": task.Ref()})
	if err != nil {
		t.Fatal(err)
	}

	// /mcp/{paneID} auto-claims lane + inherits pane's task.
	callBody, _ := json.Marshal(rpcRequest("tools/call", values.Map{
		"name":      "lane.start",
		"arguments": values.Map{"title": "Path pane lane"},
	}))
	rec := postMCP(t, h, "/mcp/"+pane.Ref().ID, nil, callBody)
	if rec.Code != http.StatusOK {
		t.Fatalf("lane.start status = %d %s", rec.Code, rec.Body.String())
	}
	var rpcRes response
	_ = json.Unmarshal(rec.Body.Bytes(), &rpcRes)
	var toolRes struct {
		Structured values.Map `json:"structuredContent"`
		IsError    bool       `json:"isError"`
	}
	_ = json.Unmarshal(rpcRes.Result, &toolRes)
	if toolRes.IsError {
		t.Fatalf("lane.start error: %s", rpcRes.Result)
	}
	// Verify top-level $prev merge: both "lane"/"claim" AND "completed"/"result" exist!
	if toolRes.Structured["completed"] != true || toolRes.Structured["result"] == nil {
		t.Fatalf("missing v2 envelope keys: %+v", toolRes.Structured)
	}
	claim, ok := toolRes.Structured["claim"].(values.Map)
	if !ok {
		t.Fatalf("missing top-level claim from $prev merge: %+v", toolRes.Structured)
	}
	if to, _ := claim["to"].(values.Map); to["id"] != pane.Ref().ID {
		t.Fatalf("claim target = %+v, want %s", to, pane.Ref().ID)
	}

	// Unexpanded ${MTM_PANE_ID} header must be ignored and claim nothing.
	for _, literal := range []string{"${MTM_PANE_ID}", "${MTM_PANE_ID:-}", ""} {
		rec = postMCP(t, h, "/mcp", map[string]string{"X-MTM-Pane-ID": literal}, callBody)
		_ = json.Unmarshal(rec.Body.Bytes(), &rpcRes)
		toolRes.Structured = nil
		_ = json.Unmarshal(rpcRes.Result, &toolRes)
		if toolRes.Structured["claim"] != nil {
			t.Fatalf("header %q unexpectedly claimed pane: %+v", literal, toolRes.Structured["claim"])
		}
	}

	// Valid X-MTM-Pane-ID header claims the pane.
	rec = postMCP(t, h, "/mcp", map[string]string{"X-MTM-Pane-ID": pane.Ref().ID}, callBody)
	_ = json.Unmarshal(rec.Body.Bytes(), &rpcRes)
	toolRes.Structured = nil
	_ = json.Unmarshal(rpcRes.Result, &toolRes)
	if claim, _ := toolRes.Structured["claim"].(values.Map); claim == nil {
		t.Fatalf("X-MTM-Pane-ID header did not claim pane: %+v", toolRes.Structured)
	}
}

func TestOverCollectionFanOut(t *testing.T) {
	t.Parallel()
	proto, server := testServer(t)

	list, err := proto.Records().Create("list", values.Map{"title": "Batch targets"})
	if err != nil {
		t.Fatal(err)
	}
	t1, err := proto.Records().Create("task", values.Map{"title": "First"})
	if err != nil {
		t.Fatal(err)
	}
	n1, err := proto.Records().Create("note", values.Map{"title": "Second"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := list.Relate("member", t1.Ref()); err != nil {
		t.Fatal(err)
	}
	if _, err := list.Relate("member", n1.Ref()); err != nil {
		t.Fatal(err)
	}

	res := invoke(t, server, "data.update", values.Map{
		"over":   list.Ref().String(),
		"fields": values.Map{"starStatus": "starred"},
	})
	if res["done"] != float64(2) || res["failed"] != float64(0) || res["tool"] != "data.update" {
		t.Fatalf("over fan-out result = %+v", res)
	}
	for _, ref := range []values.Ref{t1.Ref(), n1.Ref()} {
		loaded, err := proto.Records().Load(ref)
		if err != nil || loaded.Field("starStatus").DisplayText() != "starred" {
			t.Fatalf("%s starStatus = %q (err=%v), want starred", ref, loaded.Field("starStatus").DisplayText(), err)
		}
	}
}

func TestServeStdio(t *testing.T) {
	proto, _ := testServer(t)
	pane, err := proto.Records().Create("pane", values.Map{"title": "Stdio pane"})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("MTM_PANE_ID", pane.Ref().ID)

	in := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize"}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"lane.start","arguments":{"title":"Stdio lane"}}}`,
	}, "\n") + "\n"
	var out bytes.Buffer
	if err := proto.Serving().ServeStdio(context.Background(), strings.NewReader(in), &out); err != nil {
		t.Fatalf("ServeStdio: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("ServeStdio produced %d responses, want 2: %q", len(lines), out.String())
	}
	sawInit, sawLane := false, false
	for _, line := range lines {
		var r response
		if err := json.Unmarshal([]byte(line), &r); err != nil || r.Error != nil {
			t.Fatalf("bad response %q: %v", line, err)
		}
		if string(r.ID) == "1" {
			sawInit = true
		}
		if string(r.ID) == "2" {
			var tr struct {
				Structured values.Map `json:"structuredContent"`
			}
			_ = json.Unmarshal(r.Result, &tr)
			if tr.Structured["claim"] == nil {
				t.Fatalf("ServeStdio did not propagate MTM_PANE_ID: %+v", tr.Structured)
			}
			sawLane = true
		}
	}
	if !sawInit || !sawLane {
		t.Fatalf("missing expected stdio replies: init=%v lane=%v", sawInit, sawLane)
	}
}

func TestFallbackToolHandlerTransition(t *testing.T) {
	t.Parallel()
	proto, server := testServer(t)
	called := ""
	proto.Serving().SetFallbackToolHandler(
		func(_ context.Context, meta serving.CallContext, name string, _ json.RawMessage) (any, bool, error) {
			if name != "legacy.demo" {
				return nil, false, nil
			}
			called = name + ":" + meta.PaneID
			return values.Map{"legacy": true, "pane": meta.PaneID}, true, nil
		},
		func() []serving.FallbackTool {
			return []serving.FallbackTool{
				{Name: "legacy.demo", Description: "Legacy demo tool", InputSchema: values.Map{"type": "object"}},
				{Name: "data.get", Description: "Duplicate should be skipped", InputSchema: values.Map{"type": "object"}},
			}
		},
	)

	listed := tools(t, server)
	if _, ok := listed["legacy.demo"]; !ok {
		t.Fatal("fallback tool missing from tools/list")
	}
	res := invoke(t, server, "legacy.demo", nil)
	if res["legacy"] != true || called != "legacy.demo:" {
		t.Fatalf("fallback call result=%+v called=%q", res, called)
	}
}
