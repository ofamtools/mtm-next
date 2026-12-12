package subsystems_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/serving"
	"ofam.dev/mtm-next/subsystems/values"
)

// canonicalMCPTools lists every one of the 83 canonical MCP tools previously
// declared in legacy mcpui/tools.json.
var canonicalMCPTools = []string{
	"ui.create_page",
	"ui.update_page",
	"ui.ask",
	"ui.list_pages",
	"lane.start",
	"lane.update",
	"lane.log",
	"lane.attach",
	"config.defaults",
	"config.sources",
	"work.idea.mark",
	"work.idea.promote",
	"work.mark_reviewed",
	"refiner.run",
	"refiner.propose",
	"refiner.approve",
	"refiner.approve_queue",
	"refiner.leave_raw",
	"refiner.deny",
	"data.schemas",
	"data.query",
	"data.get",
	"data.related",
	"data.task_tree",
	"data.history",
	"data.create_note",
	"data.record_agent_input",
	"data.suggest_command",
	"data.create_document",
	"data.add_context",
	"data.log_qa",
	"data.create",
	"data.update",
	"data.relate",
	"data.unrelate",
	"data.relation.move",
	"data.inherit_from",
	"data.derive_links",
	"data.retype",
	"data.duplicate",
	"branch.sync",
	"pr.sync",
	"branch.dedupe",
	"data.undo",
	"data.redo",
	"data.prop.set",
	"data.prop.toggle",
	"data.prop.cycle",
	"data.map",
	"triage.ingest",
	"triage.evaluate",
	"pane.search",
	"pane.spawn",
	"pane.snapshot",
	"pane.send",
	"pane.status",
	"pane.close",
	"pane.deprecate",
	"pane.undeprecate",
	"pane.handoff.refresh",
	"pane.rotate",
	"agent.send",
	"agent.inbox",
	"agent.ack",
	"agent.reply",
	"clipboard.put",
	"clipboard.list",
	"clipboard.get",
	"agent.profiles",
	"agent.segments",
	"agent.compose",
	"task.queue",
	"task.flag_agent",
	"task.note",
	"task.thread",
	"task.dispatch",
	"task.rewrite",
	"task.split",
	"task.join",
	"context.official",
	"context.project",
	"context.add_official",
	"context.extract",
}

func newContractProto(t *testing.T) *subsystems.Prototype {
	t.Helper()
	store, err := data.OpenTestDB(filepath.Join(t.TempDir(), "contract.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return subsystems.NewPrototype(store, nil)
}

func callContractMCP(t *testing.T, proto *subsystems.Prototype, meta serving.CallContext, name string, args values.Map) values.Map {
	t.Helper()
	payload, err := json.Marshal(values.Map{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params":  values.Map{"name": name, "arguments": args},
	})
	if err != nil {
		t.Fatalf("marshal %s: %v", name, err)
	}
	raw := proto.Serving().HandleJSONWithContext(context.Background(), meta, payload)
	var rpc struct {
		Result struct {
			Structured values.Map `json:"structuredContent"`
			IsError    bool       `json:"isError"`
			Content    []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
		Error *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &rpc); err != nil {
		t.Fatalf("%s decode response %q: %v", name, string(raw), err)
	}
	if rpc.Error != nil {
		t.Fatalf("%s returned RPC error %+v", name, rpc.Error)
	}
	if rpc.Result.IsError {
		msg := ""
		if len(rpc.Result.Content) > 0 {
			msg = rpc.Result.Content[0].Text
		}
		t.Fatalf("%s returned tool error: %s", name, msg)
	}
	if rpc.Result.Structured["completed"] != true {
		t.Fatalf("%s did not execute through subsystems/actions (missing completed=true): %+v", name, rpc.Result.Structured)
	}
	return rpc.Result.Structured
}

func TestMCP83ToolContractParity(t *testing.T) {
	t.Parallel()
	if len(canonicalMCPTools) != 83 {
		t.Fatalf("canonicalMCPTools has %d entries, want 83", len(canonicalMCPTools))
	}

	proto := newContractProto(t)
	raw := proto.Serving().HandleJSON([]byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	var resp struct {
		Result struct {
			Tools []struct {
				Name        string     `json:"name"`
				Description string     `json:"description"`
				InputSchema values.Map `json:"inputSchema"`
			} `json:"tools"`
		} `json:"result"`
		Error any `json:"error"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatalf("decode tools/list: %v", err)
	}
	if resp.Error != nil {
		t.Fatalf("tools/list error: %+v", resp.Error)
	}

	advertised := make(map[string]struct {
		desc   string
		schema values.Map
	}, len(resp.Result.Tools))
	for _, tool := range resp.Result.Tools {
		if _, dup := advertised[tool.Name]; dup {
			t.Fatalf("duplicate tool %q in tools/list", tool.Name)
		}
		advertised[tool.Name] = struct {
			desc   string
			schema values.Map
		}{desc: tool.Description, schema: tool.InputSchema}
	}

	for _, name := range canonicalMCPTools {
		entry, ok := advertised[name]
		if !ok {
			t.Errorf("canonical MCP tool %q missing from tools/list", name)
			continue
		}
		if strings.TrimSpace(entry.desc) == "" {
			t.Errorf("canonical MCP tool %q has empty description", name)
		}
		if entry.schema["type"] != "object" {
			t.Errorf("canonical MCP tool %q inputSchema.type = %v, want object", name, entry.schema["type"])
		}
	}
}

func TestMCPPhase2DispatchExecution(t *testing.T) {
	t.Parallel()
	proto := newContractProto(t)

	taskRec, err := proto.Records().Create(data.KindTask, values.Map{"title": "Contract Root Task"})
	if err != nil {
		t.Fatal(err)
	}
	paneRec, err := proto.Records().Create(data.KindPane, values.Map{"title": "Contract Pane", "task": taskRec.Ref()})
	if err != nil {
		t.Fatal(err)
	}
	meta := serving.CallContext{PaneID: paneRec.Ref().ID, TaskID: taskRec.Ref().ID, AgentID: "contract-test"}

	// Domain 2A: records, graph, content, clipboard.
	noteRes := callContractMCP(t, proto, meta, "data.create_note", values.Map{"title": "Contract Note", "body": "Body", "about": taskRec.Ref().String()})
	if noteRes["note"] == nil {
		t.Fatalf("data.create_note missing note: %+v", noteRes)
	}
	docRes := callContractMCP(t, proto, meta, "data.create_document", values.Map{"title": "Contract Doc", "body": "# Doc"})
	if docRes["document"] == nil {
		t.Fatalf("data.create_document missing document: %+v", docRes)
	}
	ctxRes := callContractMCP(t, proto, meta, "data.add_context", values.Map{"value": "https://example.com/spec"})
	if ctxRes["context"] == nil {
		t.Fatalf("data.add_context missing context: %+v", ctxRes)
	}
	treeRes := callContractMCP(t, proto, meta, "data.task_tree", values.Map{})
	if treeRes["tasks"] == nil {
		t.Fatalf("data.task_tree missing tasks: %+v", treeRes)
	}
	histRes := callContractMCP(t, proto, meta, "data.history", values.Map{"limit": 10})
	if histRes["changeSets"] == nil {
		t.Fatalf("data.history missing changeSets: %+v", histRes)
	}
	mapRes := callContractMCP(t, proto, meta, "data.map", values.Map{"ref": taskRec.Ref().String(), "format": "md"})
	if mapRes["map"] == nil || mapRes["text"] == "" {
		t.Fatalf("data.map missing map/text: %+v", mapRes)
	}
	clipPut := callContractMCP(t, proto, meta, "clipboard.put", values.Map{"content": "hello clipboard"})
	clipMap := clipPut["clip"].(values.Map)
	clipID := clipMap["id"].(string)
	callContractMCP(t, proto, meta, "clipboard.list", values.Map{})
	clipGet := callContractMCP(t, proto, meta, "clipboard.get", values.Map{"id": clipID})
	if clipGet["clip"] == nil {
		t.Fatalf("clipboard.get missing clip: %+v", clipGet)
	}

	// Domain 2B: UI pages & Q&A.
	pageRes := callContractMCP(t, proto, meta, "ui.create_page", values.Map{"title": "Contract Page", "markdown": "# Hello"})
	pageID := pageRes["id"].(string)
	callContractMCP(t, proto, meta, "ui.update_page", values.Map{"page": pageID, "mode": "replace", "markdown": "# Updated"})
	callContractMCP(t, proto, meta, "ui.ask", values.Map{
		"title": "Pick one",
		"choices": []values.Map{
			{"id": "a", "label": "Option A"},
			{"id": "b", "label": "Option B"},
		},
	})
	pagesRes := callContractMCP(t, proto, meta, "ui.list_pages", values.Map{"pane": paneRec.Ref().ID})
	if pagesRes["pages"] == nil {
		t.Fatalf("ui.list_pages missing pages: %+v", pagesRes)
	}
	qaRes := callContractMCP(t, proto, meta, "data.log_qa", values.Map{"prompt": "How does dispatch work?", "answer": "- Via `subsystems/actions`."})
	if qaRes["question"] == nil {
		t.Fatalf("data.log_qa missing question: %+v", qaRes)
	}

	// Domain 2C: tasks, ideas, triage.
	callContractMCP(t, proto, meta, "work.idea.mark", values.Map{"id": taskRec.Ref().ID})
	promoted := callContractMCP(t, proto, meta, "work.idea.promote", values.Map{"id": taskRec.Ref().ID})
	promotedList, _ := promoted["tasks"].([]any)
	if len(promotedList) == 0 {
		t.Fatalf("work.idea.promote returned no tasks: %+v", promoted)
	}
	promotedID := promotedList[0].(values.Map)["id"].(string)
	callContractMCP(t, proto, meta, "work.mark_reviewed", values.Map{"id": promotedID})
	callContractMCP(t, proto, meta, "task.flag_agent", values.Map{"task": promotedID, "status": "queued"})
	callContractMCP(t, proto, meta, "task.note", values.Map{"task": promotedID, "body": "Ready for pickup"})
	callContractMCP(t, proto, meta, "task.thread", values.Map{"task": promotedID})
	callContractMCP(t, proto, meta, "task.dispatch", values.Map{"project": promotedID})
	callContractMCP(t, proto, meta, "triage.ingest", values.Map{"source": "ci", "eventKind": "failure", "title": "Build failed"})
	callContractMCP(t, proto, meta, "triage.evaluate", values.Map{})

	// Domain 2D: panes, agent catalogs, context.
	callContractMCP(t, proto, meta, "pane.search", values.Map{"query": "Contract"})
	callContractMCP(t, proto, meta, "pane.handoff.refresh", values.Map{"pane": paneRec.Ref().ID})
	callContractMCP(t, proto, meta, "agent.profiles", values.Map{})
	callContractMCP(t, proto, meta, "agent.segments", values.Map{})
	callContractMCP(t, proto, meta, "agent.compose", values.Map{"prompt": "Ship it"})
	addOff := callContractMCP(t, proto, meta, "context.add_official", values.Map{"project": taskRec.Ref().ID, "value": "https://example.com/official"})
	offID := addOff["context"].(values.Map)["id"].(string)
	callContractMCP(t, proto, meta, "context.official", values.Map{"id": offID, "official": true})
	callContractMCP(t, proto, meta, "context.project", values.Map{"project": taskRec.Ref().ID})
	callContractMCP(t, proto, meta, "context.extract", values.Map{"target": "See https://example.com/extracted", "dryRun": true})
}

func TestMCPNullArgumentsNeverPanic(t *testing.T) {
	t.Parallel()
	proto := newContractProto(t)

	for _, name := range canonicalMCPTools {
		for _, tc := range []struct {
			label   string
			payload string
		}{
			{"null", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":` + mustQuote(name) + `,"arguments":null}}`},
			{"omitted", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":` + mustQuote(name) + `}}`},
			{"empty", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":` + mustQuote(name) + `,"arguments":{}}}`},
		} {
			raw := proto.Serving().HandleJSON([]byte(tc.payload))
			var resp struct {
				Result *struct {
					IsError bool `json:"isError"`
					Content []struct {
						Text string `json:"text"`
					} `json:"content"`
				} `json:"result"`
				Error *struct {
					Code    int    `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
			}
			if err := json.Unmarshal(raw, &resp); err != nil {
				t.Fatalf("%s (%s): invalid JSON-RPC reply %q: %v", name, tc.label, string(raw), err)
			}
			if resp.Error != nil {
				t.Errorf("%s (%s): unexpected RPC error %+v (tool must be registered in catalog)", name, tc.label, resp.Error)
				continue
			}
			if resp.Result == nil {
				t.Errorf("%s (%s): nil result in %q", name, tc.label, string(raw))
				continue
			}
			if resp.Result.IsError && len(resp.Result.Content) > 0 {
				msg := resp.Result.Content[0].Text
				if strings.Contains(msg, "no live capability or global step for") {
					t.Errorf("%s (%s): missing action handler: %s", name, tc.label, msg)
				}
			}
		}
	}
}

func mustQuote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
