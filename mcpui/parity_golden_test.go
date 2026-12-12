package mcpui

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"testing"

	"ofam.dev/ochazuke/core"
)

type goldenToolSpec struct {
	Name      string
	SHA256    string
	Required  []string
	PropTypes map[string]string
}

// goldenTools captures the exact ordered wire contract of all 83 registered
// MCP tools (name, required properties, declared property names/types, and
// canonical JSON hash of the complete ToolSpec).
var goldenTools = []goldenToolSpec{
	{
		Name:     "ui.create_page",
		SHA256:   "01f7c366e93e3227",
		Required: []string{"root", "title"},
		PropTypes: map[string]string{
			"baseDir": "string", "cwd": "string", "id": "string", "pageKind": "string",
			"pane": "string", "pinned": "boolean", "root": "object", "routes": "array",
			"slug": "string", "tabSetting": "string", "task": "string", "title": "string",
		},
	},
	{
		Name:     "ui.update_page",
		SHA256:   "35fe677f94987283",
		Required: []string{"mode", "page"},
		PropTypes: map[string]string{
			"baseDir": "string", "card": "object", "cwd": "string", "mode": "string",
			"node": "object", "page": "string", "pane": "string", "root": "object",
			"targetId": "string", "title": "string",
		},
	},
	{
		Name:   "ui.ask",
		SHA256: "9434a0651617f4da",
		PropTypes: map[string]string{
			"card": "object", "choices": "array", "details": "string", "form": "object",
			"id": "string", "page": "string", "pane": "string", "questions": "array",
			"task": "string", "title": "string",
		},
	},
	{
		Name:      "ui.list_pages",
		SHA256:    "061a85f951c0b416",
		PropTypes: map[string]string{"includeArchived": "boolean", "pane": "string"},
	},
	{
		Name:     "lane.start",
		SHA256:   "c47cf7f4bbd10dfc",
		Required: []string{"title"},
		PropTypes: map[string]string{
			"agentModel": "string", "baseCommit": "string", "branch": "string", "by": "string",
			"description": "string", "harness": "string", "headCommit": "string", "id": "string",
			"ownerWords": "string", "pane": "string", "parentLane": "string", "repo": "string",
			"status": "string", "summary": "string", "task": "string", "title": "string", "worktree": "string",
		},
	},
	{
		Name:     "lane.update",
		SHA256:   "b8c81bbe558a336e",
		Required: []string{"lane"},
		PropTypes: map[string]string{
			"agentModel": "string", "baseCommit": "string", "branch": "string", "by": "string",
			"description": "string", "harness": "string", "headCommit": "string", "lane": "string",
			"ownerWords": "string", "parentLane": "string", "repo": "string", "status": "string",
			"summary": "string", "task": "string", "title": "string", "worktree": "string",
		},
	},
	{
		Name:      "lane.log",
		SHA256:    "e6c44ca49d1d809e",
		Required:  []string{"lane", "text"},
		PropTypes: map[string]string{"body": "string", "by": "string", "kind": "string", "lane": "string", "text": "string"},
	},
	{
		Name:      "lane.attach",
		SHA256:    "66b31e0a5d7a3fac",
		Required:  []string{"id", "kind", "lane"},
		PropTypes: map[string]string{"by": "string", "id": "string", "kind": "string", "lane": "string", "relation": "string"},
	},
	{
		Name:      "config.defaults",
		SHA256:    "abf6eb7dca34cef6",
		PropTypes: map[string]string{"kind": "string"},
	},
	{
		Name:      "config.sources",
		SHA256:    "91e65099eab2345d",
		PropTypes: map[string]string{},
	},
	{
		Name:      "work.idea.mark",
		SHA256:    "6e23cbca14d19420",
		PropTypes: map[string]string{"id": "string", "ids": "array"},
	},
	{
		Name:      "work.idea.promote",
		SHA256:    "b9196115b2e1e4b2",
		PropTypes: map[string]string{"id": "string", "ids": "array"},
	},
	{
		Name:      "work.mark_reviewed",
		SHA256:    "ce78602ccdfd9f16",
		PropTypes: map[string]string{"id": "string", "ids": "array"},
	},
	{
		Name:      "refiner.run",
		SHA256:    "79e04279a23a2355",
		PropTypes: map[string]string{"project": "string", "sources": "array"},
	},
	{
		Name:      "refiner.propose",
		SHA256:    "b89919074b070d73",
		Required:  []string{"items", "sources"},
		PropTypes: map[string]string{"items": "array", "sources": "array"},
	},
	{
		Name:      "refiner.approve",
		SHA256:    "8a2b8a9ecf254272",
		Required:  []string{"items"},
		PropTypes: map[string]string{"items": "array"},
	},
	{
		Name:      "refiner.approve_queue",
		SHA256:    "f3ce42fc7dfa7a01",
		Required:  []string{"items"},
		PropTypes: map[string]string{"items": "array", "queue": "string"},
	},
	{
		Name:      "refiner.leave_raw",
		SHA256:    "7898a8638f70e74b",
		Required:  []string{"sources"},
		PropTypes: map[string]string{"sources": "array"},
	},
	{
		Name:      "refiner.deny",
		SHA256:    "a9b7742677d2c953",
		Required:  []string{"items"},
		PropTypes: map[string]string{"items": "array"},
	},
	{
		Name:      "data.schemas",
		SHA256:    "e0026c22b8a8dafe",
		PropTypes: map[string]string{"kind": "string"},
	},
	{
		Name:   "data.query",
		SHA256: "f3da4ab68037b7c1",
		PropTypes: map[string]string{
			"filterField": "string", "includeArchived": "boolean", "kind": "string", "limit": "integer",
			"markedOnly": "boolean", "matchMode": "string", "offset": "integer", "parent": "object",
			"parentField": "string", "pinnedOnly": "boolean", "project": "string", "q": "string",
			"query": "string", "roots": "boolean", "saved": "string", "sort": "string",
			"sortDesc": "boolean", "starredOnly": "boolean", "tag": "string",
		},
	},
	{
		Name:      "data.get",
		SHA256:    "c450bb0b4a76c49f",
		Required:  []string{"id", "kind"},
		PropTypes: map[string]string{"id": "string", "kind": "string"},
	},
	{
		Name:      "data.related",
		SHA256:    "848dbb5b36ed65cc",
		Required:  []string{"id", "kind"},
		PropTypes: map[string]string{"direction": "string", "id": "string", "kind": "string", "relation": "string"},
	},
	{
		Name:      "data.task_tree",
		SHA256:    "70d633578586f5aa",
		PropTypes: map[string]string{"includeArchived": "boolean"},
	},
	{
		Name:      "data.history",
		SHA256:    "a495baa23a16903a",
		PropTypes: map[string]string{"id": "string", "kind": "string", "limit": "integer"},
	},
	{
		Name:      "data.create_note",
		SHA256:    "ce47b9c7903bebc6",
		PropTypes: map[string]string{"about": "object", "body": "string", "by": "string", "id": "string", "task": "string", "title": "string"},
	},
	{
		Name:      "data.record_agent_input",
		SHA256:    "5b9456d84e9074d7",
		Required:  []string{"pane"},
		PropTypes: map[string]string{"by": "string", "pane": "string"},
	},
	{
		Name:     "data.suggest_command",
		SHA256:   "114c17ea2f919ac7",
		Required: []string{"command", "title"},
		PropTypes: map[string]string{
			"by": "string", "command": "string", "cwd": "string", "id": "string",
			"notes": "string", "pane": "string", "scriptPath": "string", "task": "string", "title": "string",
		},
	},
	{
		Name:   "data.create_document",
		SHA256: "3f267cf9753f58d8",
		PropTypes: map[string]string{
			"baseDir": "string", "body": "string", "by": "string", "cwd": "string",
			"filePath": "string", "id": "string", "pane": "string", "summary": "string",
			"task": "string", "title": "string",
		},
	},
	{
		Name:     "data.add_context",
		SHA256:   "ed40e4aa78dceb07",
		Required: []string{"value"},
		PropTypes: map[string]string{
			"by": "string", "col": "integer", "contextKind": "string", "id": "string",
			"language": "string", "line": "integer", "pane": "string", "source": "string",
			"task": "string", "title": "string", "value": "string",
		},
	},
	{
		Name:     "data.log_qa",
		SHA256:   "a2f93e9b9f805df4",
		Required: []string{"answer", "prompt"},
		PropTypes: map[string]string{
			"answer": "string", "by": "string", "details": "string", "id": "string",
			"page": "string", "pane": "string", "prompt": "string", "task": "string",
		},
	},
	{
		Name:      "data.create",
		SHA256:    "e7b86d432f0d78f2",
		Required:  []string{"kind"},
		PropTypes: map[string]string{"by": "string", "fields": "object", "id": "string", "kind": "string"},
	},
	{
		Name:      "data.update",
		SHA256:    "0260980f23d43750",
		Required:  []string{"fields", "id", "kind"},
		PropTypes: map[string]string{"by": "string", "fields": "object", "id": "string", "ifRevision": "integer", "kind": "string"},
	},
	{
		Name:      "data.relate",
		SHA256:    "b5153d958f38abb4",
		Required:  []string{"from", "relation", "to"},
		PropTypes: map[string]string{"by": "string", "from": "", "relation": "string", "to": ""},
	},
	{
		Name:      "data.unrelate",
		SHA256:    "6e8ab6739f85e5c4",
		Required:  []string{"from", "relation", "to"},
		PropTypes: map[string]string{"by": "string", "from": "", "relation": "string", "to": ""},
	},
	{
		Name:      "data.relation.move",
		SHA256:    "4bf93d98942311d3",
		Required:  []string{"from", "relation", "to"},
		PropTypes: map[string]string{"by": "string", "from": "", "position": "integer", "relation": "string", "to": "", "where": "string"},
	},
	{
		Name:     "data.inherit_from",
		SHA256:   "884289ffbbdc9bed",
		Required: []string{"source", "target"},
		PropTypes: map[string]string{
			"by": "string", "depth": "integer", "direction": "string", "excludeKinds": "array",
			"includeRefs": "boolean", "kinds": "array", "recursive": "boolean", "source": "", "target": "",
		},
	},
	{
		Name:      "data.derive_links",
		SHA256:    "15efb3f23a67e60e",
		PropTypes: map[string]string{"by": "string", "dryRun": "boolean", "includeArchived": "boolean", "kinds": "array", "list": "boolean"},
	},
	{
		Name:      "data.retype",
		SHA256:    "ec2e5a5b41c0347b",
		Required:  []string{"kind", "ref"},
		PropTypes: map[string]string{"by": "string", "kind": "string", "ref": ""},
	},
	{
		Name:      "data.duplicate",
		SHA256:    "5c4557245a9ec957",
		Required:  []string{"ref"},
		PropTypes: map[string]string{"by": "string", "id": "string", "ref": "", "relations": "string"},
	},
	{
		Name:      "branch.sync",
		SHA256:    "444e3e2aab876654",
		PropTypes: map[string]string{"by": "string", "dryRun": "boolean", "limit": "integer", "repos": "array"},
	},
	{
		Name:      "pr.sync",
		SHA256:    "e7743ae6cc7c5805",
		PropTypes: map[string]string{"by": "string", "dryRun": "boolean", "limit": "integer", "repos": "array"},
	},
	{
		Name:      "branch.dedupe",
		SHA256:    "643240a226099809",
		PropTypes: map[string]string{"by": "string", "dryRun": "boolean", "limit": "integer", "repos": "array"},
	},
	{
		Name:      "data.undo",
		SHA256:    "c72bb0007244f58d",
		Required:  []string{"changeSet"},
		PropTypes: map[string]string{"by": "string", "changeSet": "integer", "onLater": "string", "to": "boolean"},
	},
	{
		Name:      "data.redo",
		SHA256:    "8fe59a30277bcacb",
		Required:  []string{"changeSet"},
		PropTypes: map[string]string{"by": "string", "changeSet": "integer", "onLater": "string"},
	},
	{
		Name:      "data.prop.set",
		SHA256:    "622ce18a03d82360",
		Required:  []string{"id", "kind"},
		PropTypes: map[string]string{"by": "string", "id": "string", "kind": "string", "prop": "string", "value": ""},
	},
	{
		Name:      "data.prop.toggle",
		SHA256:    "43f847ec34da830d",
		Required:  []string{"id", "kind"},
		PropTypes: map[string]string{"by": "string", "id": "string", "kind": "string", "prop": "string"},
	},
	{
		Name:      "data.prop.cycle",
		SHA256:    "c412b73443ad25b3",
		Required:  []string{"id", "kind"},
		PropTypes: map[string]string{"by": "string", "dir": "integer", "id": "string", "kind": "string", "prop": "string", "values": "array"},
	},
	{
		Name:   "data.map",
		SHA256: "2f8c2f4fdadaff38",
		PropTypes: map[string]string{
			"by": "string", "depth": "integer", "dir": "string", "format": "string",
			"id": "string", "includeArchived": "boolean", "kind": "string", "maxNodes": "integer",
			"pane": "string", "publishPage": "boolean", "ref": "", "slug": "string",
			"task": "string", "title": "string",
		},
	},
	{
		Name:   "triage.ingest",
		SHA256: "9af76ffd0b28d313",
		PropTypes: map[string]string{
			"author": "string", "body": "string", "by": "string", "container": "string",
			"eventKind": "string", "occurredAt": "string", "source": "string", "task": "string",
			"title": "string", "url": "string",
		},
	},
	{
		Name:      "triage.evaluate",
		SHA256:    "fbeb5a6ec084104d",
		PropTypes: map[string]string{"by": "string", "signal": "string"},
	},
	{
		Name:   "pane.search",
		SHA256: "68d9829fd83e110a",
		PropTypes: map[string]string{
			"includeArchived": "boolean", "includeTranscripts": "boolean", "limit": "integer",
			"mode": "string", "query": "string", "source": "string",
		},
	},
	{
		Name:   "pane.spawn",
		SHA256: "27969fc4fe753657",
		PropTypes: map[string]string{
			"by": "string", "cmd": "string", "cols": "integer", "cwd": "string",
			"directory": "string", "env": "object", "harness": "string", "id": "string",
			"lane": "string", "noLaunch": "boolean", "onDone": "object", "project": "string",
			"prompt": "string", "promptContext": "string", "rows": "integer", "task": "string", "title": "string",
		},
	},
	{
		Name:      "pane.snapshot",
		SHA256:    "38cc167034d8acb8",
		Required:  []string{"pane"},
		PropTypes: map[string]string{"lines": "integer", "pane": "string"},
	},
	{
		Name:      "pane.send",
		SHA256:    "b2a5be4596dea7a6",
		Required:  []string{"pane", "text"},
		PropTypes: map[string]string{"enter": "boolean", "pane": "string", "text": "string"},
	},
	{
		Name:      "pane.status",
		SHA256:    "d5ced5ce6bf8e37f",
		Required:  []string{"pane"},
		PropTypes: map[string]string{"pane": "string"},
	},
	{
		Name:      "pane.close",
		SHA256:    "2d72c03209564687",
		Required:  []string{"pane"},
		PropTypes: map[string]string{"by": "string", "pane": "string"},
	},
	{
		Name:      "pane.deprecate",
		SHA256:    "26295ba4e9de26e2",
		Required:  []string{"pane"},
		PropTypes: map[string]string{"by": "string", "pane": "string"},
	},
	{
		Name:      "pane.undeprecate",
		SHA256:    "4833d50c507b27e0",
		Required:  []string{"pane"},
		PropTypes: map[string]string{"by": "string", "pane": "string"},
	},
	{
		Name:      "pane.handoff.refresh",
		SHA256:    "bef3607188f34ca6",
		Required:  []string{"pane"},
		PropTypes: map[string]string{"by": "string", "pane": "string"},
	},
	{
		Name:     "pane.rotate",
		SHA256:   "6ec089f63f8f33b1",
		Required: []string{"pane"},
		PropTypes: map[string]string{
			"by": "string", "cols": "integer", "harness": "string", "noLaunch": "boolean",
			"noRefresh": "boolean", "onDone": "object", "pane": "string", "prompt": "string",
			"rows": "integer", "title": "string",
		},
	},
	{
		Name:     "agent.send",
		SHA256:   "464d2a3946739931",
		Required: []string{"to"},
		PropTypes: map[string]string{
			"artifacts": "array", "body": "string", "by": "string", "from": "string",
			"lane": "string", "msgKind": "string", "subject": "string", "thread": "string", "to": "string",
		},
	},
	{
		Name:      "agent.inbox",
		SHA256:    "5ab0661902699c82",
		PropTypes: map[string]string{"ack": "boolean", "all": "boolean", "by": "string", "limit": "integer", "pane": "string", "thread": "string"},
	},
	{
		Name:      "agent.ack",
		SHA256:    "c68f14e9bb51f753",
		PropTypes: map[string]string{"by": "string", "id": "string", "ids": "array"},
	},
	{
		Name:     "agent.reply",
		SHA256:   "7a15252c36a2a3a3",
		Required: []string{"id"},
		PropTypes: map[string]string{
			"artifacts": "array", "body": "string", "by": "string", "from": "string",
			"id": "string", "lane": "string", "msgKind": "string", "subject": "string",
			"thread": "string", "to": "string",
		},
	},
	{
		Name:     "clipboard.put",
		SHA256:   "9e11cd7e3125cdad",
		Required: []string{"content"},
		PropTypes: map[string]string{
			"authorKind": "string", "by": "string", "clipKind": "string", "content": "string",
			"fromPane": "string", "project": "string", "title": "string",
		},
	},
	{
		Name:      "clipboard.list",
		SHA256:    "e4cf4e554eecbec0",
		PropTypes: map[string]string{"authorKind": "string", "clipKind": "string", "limit": "integer", "project": "string"},
	},
	{
		Name:      "clipboard.get",
		SHA256:    "b845ee3ffb3bece2",
		Required:  []string{"id"},
		PropTypes: map[string]string{"id": "string"},
	},
	{
		Name:      "agent.profiles",
		SHA256:    "887a960b4878df87",
		PropTypes: map[string]string{"id": "string", "includeDisabled": "boolean", "role": "string"},
	},
	{
		Name:      "agent.segments",
		SHA256:    "8a3f753c0371bcf3",
		PropTypes: map[string]string{"id": "string", "kind": "string"},
	},
	{
		Name:      "agent.compose",
		SHA256:    "ee3825e2d41eefc0",
		PropTypes: map[string]string{"prompt": "string", "segment": "string", "tags": "array"},
	},
	{
		Name:   "task.queue",
		SHA256: "609da7281dc83ee8",
		PropTypes: map[string]string{
			"contextIds": "array", "includeContext": "boolean", "includeNotes": "boolean",
			"includeProjectContext": "boolean", "project": "string", "promptContext": "string", "status": "string",
		},
	},
	{
		Name:     "task.flag_agent",
		SHA256:   "c25a2f1a45739127",
		Required: []string{"task"},
		PropTypes: map[string]string{
			"agentStatus": "string", "assignee": "string", "by": "string",
			"forAgent": "boolean", "status": "string", "task": "string",
		},
	},
	{
		Name:     "task.note",
		SHA256:   "cc59012ed9ad6a60",
		Required: []string{"task"},
		PropTypes: map[string]string{
			"attachments": "array", "authorKind": "string", "authorLabel": "string", "body": "string",
			"by": "string", "pane": "string", "task": "string", "title": "string",
		},
	},
	{
		Name:      "task.thread",
		SHA256:    "6a6aba387ae93c3b",
		Required:  []string{"task"},
		PropTypes: map[string]string{"task": "string"},
	},
	{
		Name:   "task.dispatch",
		SHA256: "fe93bd1ca6faafda",
		PropTypes: map[string]string{
			"contextIds": "array", "includeProjectContext": "boolean", "project": "string",
			"prompt": "string", "promptContext": "string", "status": "string",
		},
	},
	{
		Name:      "task.rewrite",
		SHA256:    "77616f76ef091447",
		Required:  []string{"sourceID", "title"},
		PropTypes: map[string]string{"body": "string", "by": "string", "pane": "string", "sourceID": "string", "title": "string"},
	},
	{
		Name:      "task.split",
		SHA256:    "e16895c0c69b7752",
		Required:  []string{"parts", "sourceID"},
		PropTypes: map[string]string{"by": "string", "pane": "string", "parts": "array", "sourceID": "string"},
	},
	{
		Name:      "task.join",
		SHA256:    "9e9a7c2ae2d4efc1",
		Required:  []string{"sourceIDs", "title"},
		PropTypes: map[string]string{"body": "string", "by": "string", "pane": "string", "sourceIDs": "array", "title": "string"},
	},
	{
		Name:      "context.official",
		SHA256:    "a5ac7c92b6502d3c",
		Required:  []string{"id"},
		PropTypes: map[string]string{"by": "string", "id": "string", "notes": "string", "official": "boolean", "pinned": "boolean"},
	},
	{
		Name:      "context.project",
		SHA256:    "ea1186eb43f2f8fc",
		PropTypes: map[string]string{"includeAll": "boolean", "includeMarkdown": "boolean", "pane": "string", "project": "string"},
	},
	{
		Name:     "context.add_official",
		SHA256:   "9c28b1c325f02f03",
		Required: []string{"value"},
		PropTypes: map[string]string{
			"by": "string", "contextKind": "string", "language": "string", "notes": "string",
			"pane": "string", "pinned": "boolean", "project": "string", "title": "string", "value": "string",
		},
	},
	{
		Name:      "context.extract",
		SHA256:    "2c96a844b63ee915",
		Required:  []string{"target"},
		PropTypes: map[string]string{"by": "string", "dryRun": "boolean", "pane": "string", "target": "string", "task": "string"},
	},
}

func TestToolListingGolden(t *testing.T) {
	t.Parallel()

	const wantCount = 83
	if len(goldenTools) != wantCount {
		t.Fatalf("golden table has %d entries, want %d", len(goldenTools), wantCount)
	}

	f := setup(t)
	box := NewToolbox(f.store, f.r)
	specs := box.ToolSpecs()
	if len(specs) != wantCount {
		t.Fatalf("Toolbox.ToolSpecs() returned %d tools, want %d", len(specs), wantCount)
	}

	// Verify wire output via JSON-RPC tools/list matches Toolbox.ToolSpecs() 1:1.
	srv := &server{
		box:   box,
		tools: specs,
		actor: core.Actor{Kind: "agent", ID: DefaultAgentID, Label: ServerName},
	}
	reply := srv.handle(context.Background(), json.RawMessage(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	if reply == nil || reply.Error != nil {
		t.Fatalf("tools/list RPC failed: %+v", reply)
	}
	wireBytes, err := json.Marshal(reply.Result)
	if err != nil {
		t.Fatalf("marshal tools/list result: %v", err)
	}
	var wirePayload struct {
		Tools []json.RawMessage `json:"tools"`
	}
	if err := json.Unmarshal(wireBytes, &wirePayload); err != nil {
		t.Fatalf("unmarshal tools/list result: %v", err)
	}
	if len(wirePayload.Tools) != wantCount {
		t.Fatalf("tools/list returned %d tools, want %d", len(wirePayload.Tools), wantCount)
	}

	for i, want := range goldenTools {
		got := specs[i]
		if got.Name != want.Name {
			t.Errorf("tool[%d].Name = %q, want %q", i, got.Name, want.Name)
			continue
		}
		if got.Description == "" {
			t.Errorf("tool %q has empty description", got.Name)
		}

		canonical, err := json.Marshal(got)
		if err != nil {
			t.Errorf("tool %q marshal error: %v", got.Name, err)
			continue
		}
		if string(canonical) != string(wirePayload.Tools[i]) {
			t.Errorf("tool %q wire JSON differs from ToolSpecs()", got.Name)
		}

		var decoded struct {
			InputSchema map[string]any `json:"inputSchema"`
		}
		if err := json.Unmarshal(canonical, &decoded); err != nil {
			t.Errorf("tool %q unmarshal error: %v", got.Name, err)
			continue
		}
		schema := decoded.InputSchema
		if schema["type"] != "object" {
			t.Errorf("tool %q inputSchema.type = %v, want object", got.Name, schema["type"])
		}
		if schema["additionalProperties"] != false {
			t.Errorf("tool %q inputSchema.additionalProperties = %v, want false", got.Name, schema["additionalProperties"])
		}

		var gotReq []string
		if rawReq, ok := schema["required"].([]any); ok {
			for _, item := range rawReq {
				gotReq = append(gotReq, item.(string))
			}
		}
		slices.Sort(gotReq)
		if !slices.Equal(gotReq, want.Required) {
			t.Errorf("tool %q required = %v, want %v", got.Name, gotReq, want.Required)
		}

		gotPropTypes := map[string]string{}
		if rawProps, ok := schema["properties"].(map[string]any); ok {
			for k, v := range rawProps {
				pm, _ := v.(map[string]any)
				typ, _ := pm["type"].(string)
				gotPropTypes[k] = typ
			}
		}
		if !maps.Equal(gotPropTypes, want.PropTypes) {
			t.Errorf("tool %q properties = %v, want %v", got.Name, gotPropTypes, want.PropTypes)
		}

		sum := sha256.Sum256(canonical)
		gotHash := hex.EncodeToString(sum[:8])
		if gotHash != want.SHA256 {
			t.Errorf("tool %q canonical JSON sha256 = %s, want %s (wire spec changed)", got.Name, gotHash, want.SHA256)
		}
	}
}

func TestNullArgumentsDoNotPanic(t *testing.T) {
	t.Parallel()

	f := setup(t)
	box := NewToolbox(f.store, f.r)
	box.Getenv = func(string) string { return "" }
	box.Agents.ConfigDir = t.TempDir()

	// Bind pane and task into ctx so envDefaults actually injects defaults for
	// every tool that reads them (the exact path that panicked on nil map write).
	ctx := WithTaskID(WithPaneID(context.Background(), f.pane.ID), f.task.ID)
	srv := &server{
		box:   box,
		tools: box.ToolSpecs(),
		actor: agent,
	}

	getenv := box.envFunc(ctx)
	for _, spec := range box.ToolSpecs() {
		name := spec.Name
		t.Run(name, func(t *testing.T) {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("tool %q panicked on null/empty arguments: %v", name, r)
				}
			}()

			// 1. Direct envDefaults with JSON null.
			_ = box.envDefaults(getenv, name, json.RawMessage("null"))

			// 2. Direct Toolbox.Call with JSON null and nil raw arguments.
			_, _ = box.Call(ctx, agent, name, json.RawMessage("null"))
			_, _ = box.Call(ctx, agent, name, nil)

			// 3. JSON-RPC tools/call with {"arguments": null} and omitted arguments.
			nullReq, _ := json.Marshal(map[string]any{
				"jsonrpc": "2.0",
				"id":      1,
				"method":  "tools/call",
				"params":  map[string]any{"name": name, "arguments": nil},
			})
			reply := srv.handle(ctx, nullReq)
			if reply == nil {
				t.Fatalf("tool %q returned nil RPC reply for null arguments", name)
			}
			if reply.Error != nil && reply.Error.Code == codeInternalError {
				t.Fatalf("tool %q returned internal error for null arguments: %+v", name, reply.Error)
			}

			omittedReq, _ := json.Marshal(map[string]any{
				"jsonrpc": "2.0",
				"id":      2,
				"method":  "tools/call",
				"params":  map[string]any{"name": name},
			})
			reply2 := srv.handle(ctx, omittedReq)
			if reply2 == nil {
				t.Fatalf("tool %q returned nil RPC reply for omitted arguments", name)
			}
			if reply2.Error != nil && reply2.Error.Code == codeInternalError {
				t.Fatalf("tool %q returned internal error for omitted arguments: %+v", name, reply2.Error)
			}
		})
	}

	// Verify envDefaults with null produces valid JSON containing injected defaults.
	injected := box.envDefaults(getenv, ToolCreatePage, json.RawMessage("null"))
	var got map[string]string
	if err := json.Unmarshal(injected, &got); err != nil {
		t.Fatalf("envDefaults(null) produced invalid JSON %q: %v", string(injected), err)
	}
	want := map[string]string{"pane": f.pane.ID, "task": f.task.ID}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("envDefaults(null) = %v, want %v", got, want)
	}
}
