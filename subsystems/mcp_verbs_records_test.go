package subsystems

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/serving"
	"ofam.dev/mtm-next/subsystems/values"
)

func newPhase2TestHarness(t *testing.T) (*data.Store, *Prototype, map[string]func(values.RunState, values.Args) values.RunState) {
	t.Helper()
	store, err := data.OpenTestDB(filepath.Join(t.TempDir(), "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	store.SetFilesRoot(t.TempDir())
	t.Cleanup(func() { _ = store.Close() })
	proto := NewPrototype(store, nil)
	steps := map[string]func(values.RunState, values.Args) values.RunState{}
	proto.registerRecordMCPPhase2Steps(steps)
	return store, proto, steps
}

func runPhase2Step(
	t *testing.T,
	steps map[string]func(values.RunState, values.Args) values.RunState,
	meta values.CallContext,
	name string,
	args values.Args,
) (values.Map, error) {
	t.Helper()
	fn, ok := steps[name]
	if !ok {
		t.Fatalf("step %q not registered", name)
	}
	rs := values.NewRunState(values.Screen{}, values.Map{values.CallContextKey: meta})
	out := fn(rs, args)
	if out.Err() != nil {
		return nil, out.Err()
	}
	prev, _ := out.Value("$prev")
	b, err := json.Marshal(prev)
	if err != nil {
		t.Fatalf("%s marshal: %v", name, err)
	}
	var decoded values.Map
	if err := json.Unmarshal(b, &decoded); err != nil {
		t.Fatalf("%s unmarshal: %v (%s)", name, err, b)
	}
	return decoded, nil
}

func mustPhase2Step(
	t *testing.T,
	steps map[string]func(values.RunState, values.Args) values.RunState,
	meta values.CallContext,
	name string,
	args values.Args,
) values.Map {
	t.Helper()
	got, err := runPhase2Step(t, steps, meta, name, args)
	if err != nil {
		t.Fatalf("%s failed: %v", name, err)
	}
	return got
}

func TestRecordMCPPhase2SpecAndRegistration(t *testing.T) {
	t.Parallel()
	_, proto, steps := newPhase2TestHarness(t)

	expected := []string{
		"data.task_tree",
		"data.history",
		"data.redo",
		"data.retype",
		"data.duplicate",
		"data.derive",
		"data.share_context",
		"record.derive",
		"data.relation.move",
		"data.inherit_from",
		"data.derive_links",
		"data.map",
		"data.create_note",
		"data.create_document",
		"data.add_context",
		"data.record_agent_input",
		"branch.sync",
		"pr.sync",
		"branch.dedupe",
		"clipboard.put",
		"clipboard.list",
		"clipboard.get",
	}
	catalogVerbs := []string{"record.purge", "data.purge_archived", "data.migrate_context"}
	if len(steps) != len(expected)+len(catalogVerbs) {
		t.Fatalf("registered %d steps, want %d", len(steps), len(expected)+len(catalogVerbs))
	}
	cat := proto.Catalog().Open()
	for _, id := range catalogVerbs {
		if _, ok := steps[id]; !ok {
			t.Errorf("missing registered step %q", id)
		}
		if _, ok := cat.Verb(id); !ok {
			t.Errorf("missing catalog verb %q", id)
		}
	}
	for _, name := range expected {
		if _, ok := steps[name]; !ok {
			t.Errorf("missing registered step %q", name)
		}
	}

	specs := recordMCPPhase2VerbSpecs()
	if len(specs) != len(expected) {
		t.Fatalf("recordMCPPhase2VerbSpecs returned %d specs, want %d", len(specs), len(expected))
	}
	byID := map[string]values.VerbSpec{}
	for _, spec := range specs {
		if spec.ID == "" || spec.NounKind == "" || spec.Method == "" || spec.Description == "" {
			t.Errorf("incomplete VerbSpec: %+v", spec)
		}
		if _, ok := steps[spec.ID]; !ok {
			t.Errorf("VerbSpec %q has no registered step", spec.ID)
		}
		byID[spec.ID] = spec
	}
	for _, name := range expected {
		if _, ok := byID[name]; !ok {
			t.Errorf("missing VerbSpec for %q", name)
		}
	}
}

func TestRecordMCPPhase2TreeHistoryRedoRetypeDuplicate(t *testing.T) {
	t.Parallel()
	_, proto, steps := newPhase2TestHarness(t)
	meta := values.CallContext{AgentID: "lane-2a"}

	root, err := proto.Records().Create("task", values.Map{"title": "Project Alpha"})
	if err != nil {
		t.Fatal(err)
	}
	child, err := proto.Records().Create("task", values.Map{"title": "Child Task", "parent": root.Ref()})
	if err != nil {
		t.Fatal(err)
	}
	archived, err := proto.Records().Create("task", values.Map{"title": "Old Task", "parent": root.Ref()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := proto.Records().Writer().Archive(archived.Ref()); err != nil {
		t.Fatal(err)
	}

	// data.task_tree
	treeActive := mustPhase2Step(t, steps, meta, "data.task_tree", values.Args{})
	tasks := treeActive["tasks"].([]any)
	if len(tasks) != 1 {
		t.Fatalf("data.task_tree active roots = %d, want 1", len(tasks))
	}
	rootNode := tasks[0].(values.Map)
	if kids := rootNode["children"].([]any); len(kids) != 1 {
		t.Fatalf("data.task_tree active children = %d, want 1", len(kids))
	}
	treeAll := mustPhase2Step(t, steps, meta, "data.task_tree", values.Args{"includeArchived": true})
	if kids := treeAll["tasks"].([]any)[0].(values.Map)["children"].([]any); len(kids) != 2 {
		t.Fatalf("data.task_tree includeArchived children = %d, want 2", len(kids))
	}

	// data.history + error case
	histAll := mustPhase2Step(t, steps, meta, "data.history", values.Args{"limit": 10})
	if latest := histAll["latest"].(float64); latest <= 0 {
		t.Fatalf("data.history latest = %v, want > 0", latest)
	}
	histChild := mustPhase2Step(t, steps, meta, "data.history", values.Args{"kind": "task", "id": child.Ref().ID})
	if sets := histChild["changeSets"].([]any); len(sets) == 0 {
		t.Fatalf("data.history(child) empty: %+v", histChild)
	}
	if _, err := runPhase2Step(t, steps, meta, "data.history", values.Args{"id": child.Ref().ID}); err == nil {
		t.Fatal("data.history with id but no kind should fail")
	}

	// data.redo (patch -> undo -> redo)
	patchRes, err := proto.Records().ApplyPropOp(child.Ref(), "set", "priority", "P1", nil, 0, "lane-2a")
	if err != nil {
		t.Fatal(err)
	}
	csNum := patchRes["changeSet"].(*data.ChangeSet).Number
	if _, err := proto.Records().UndoChangeSet(csNum, false, "", "lane-2a"); err != nil {
		t.Fatal(err)
	}
	afterUndo, err := proto.Records().Load(child.Ref())
	if err != nil {
		t.Fatal(err)
	}
	if got := afterUndo.Field("priority").DisplayText(); got == "P1" {
		t.Fatalf("expected undo to clear priority, still %q", got)
	}
	redoRes := mustPhase2Step(t, steps, meta, "data.redo", values.Args{"changeSet": csNum})
	if results := redoRes["results"].([]any); len(results) != 1 {
		t.Fatalf("data.redo results = %+v", redoRes)
	}
	afterRedo, err := proto.Records().Load(child.Ref())
	if err != nil {
		t.Fatal(err)
	}
	if got := afterRedo.Field("priority").DisplayText(); got != "P1" {
		t.Fatalf("after data.redo priority = %q, want P1", got)
	}
	if _, err := runPhase2Step(t, steps, meta, "data.redo", values.Args{}); err == nil {
		t.Fatal("data.redo without changeSet should fail")
	}

	// data.retype + error cases
	note, err := proto.Records().Create("note", values.Map{"title": "Promote me", "body": "Important details"})
	if err != nil {
		t.Fatal(err)
	}
	retyped := mustPhase2Step(t, steps, meta, "data.retype", values.Args{
		"ref":  note.Ref().String(),
		"kind": "document",
	})
	retypeRes := retyped["result"].(values.Map)
	toRef := retypeRes["to"].(values.Map)
	if toRef["kind"] != "document" || toRef["id"] != note.Ref().ID {
		t.Fatalf("data.retype to = %+v", toRef)
	}
	if retyped["changeSet"] == nil {
		t.Fatalf("data.retype missing changeSet: %+v", retyped)
	}
	if _, err := runPhase2Step(t, steps, meta, "data.retype", values.Args{"kind": "document"}); err == nil {
		t.Fatal("data.retype without ref should fail")
	}
	if _, err := runPhase2Step(t, steps, meta, "data.retype", values.Args{"ref": "bad-ref", "kind": "document"}); err == nil {
		t.Fatal("data.retype with malformed ref should fail")
	}

	// data.duplicate + error case
	tag, err := proto.Records().Create("tag", values.Map{"name": "backend"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := proto.Records().RelateEdge(child.Ref(), data.RelTag, tag.Ref(), "lane-2a"); err != nil {
		t.Fatal(err)
	}
	dup := mustPhase2Step(t, steps, meta, "data.duplicate", values.Args{
		"ref":       values.Map{"kind": "task", "id": child.Ref().ID},
		"id":        "child-copy-1",
		"relations": "outgoing",
	})
	dupResult := dup["result"].(values.Map)
	if dupResult["to"].(values.Map)["id"] != "child-copy-1" || dupResult["relations"].(float64) < 1 {
		t.Fatalf("data.duplicate = %+v", dup)
	}
	if _, err := runPhase2Step(t, steps, meta, "data.duplicate", values.Args{}); err == nil {
		t.Fatal("data.duplicate without ref should fail")
	}
}

func TestRecordMCPPhase2GraphOpsAndMap(t *testing.T) {
	t.Parallel()
	_, proto, steps := newPhase2TestHarness(t)

	proj, err := proto.Records().Create("task", values.Map{"title": "Graph Project"})
	if err != nil {
		t.Fatal(err)
	}
	pane, err := proto.Records().Create("pane", values.Map{"title": "Graph Pane", "task": proj.Ref()})
	if err != nil {
		t.Fatal(err)
	}
	meta := values.CallContext{PaneID: pane.Ref().ID, TaskID: proj.Ref().ID, AgentID: "graph-agent"}

	// Create 3 tags and relate them to proj for data.relation.move
	t1, _ := proto.Records().Create("tag", values.Map{"name": "alpha"})
	t2, _ := proto.Records().Create("tag", values.Map{"name": "beta"})
	t3, _ := proto.Records().Create("tag", values.Map{"name": "gamma"})
	for _, tg := range []values.Record{t1, t2, t3} {
		if _, err := proto.Records().RelateEdge(proj.Ref(), data.RelTag, tg.Ref(), "graph-agent"); err != nil {
			t.Fatal(err)
		}
	}

	// data.relation.move
	moved := mustPhase2Step(t, steps, meta, "data.relation.move", values.Args{
		"from":     proj.Ref().String(),
		"relation": data.RelTag,
		"to":       t3.Ref().String(),
		"where":    "top",
	})
	if moved["moved"] != true || moved["to"] != float64(1) || moved["count"] != float64(3) {
		t.Fatalf("data.relation.move = %+v", moved)
	}
	noopMove := mustPhase2Step(t, steps, meta, "data.relation.move", values.Args{
		"from":     proj.Ref().String(),
		"relation": data.RelTag,
		"to":       t3.Ref().String(),
		"where":    "up",
	})
	if noopMove["moved"] != false {
		t.Fatalf("data.relation.move at top should be noop: %+v", noopMove)
	}
	if _, err := runPhase2Step(t, steps, meta, "data.relation.move", values.Args{"from": proj.Ref().String(), "to": t1.Ref().String()}); err == nil {
		t.Fatal("data.relation.move without relation should fail")
	}

	// data.inherit_from
	target, _ := proto.Records().Create("task", values.Map{"title": "Inherited Target"})
	inherited := mustPhase2Step(t, steps, meta, "data.inherit_from", values.Args{
		"target":      target.Ref().String(),
		"source":      proj.Ref().String(),
		"kinds":       []string{data.RelTag},
		"direction":   "out",
		"includeRefs": true,
	})
	inhRes := inherited["result"].(values.Map)
	if inhRes["copied"].(float64) != 3 {
		t.Fatalf("data.inherit_from = %+v", inherited)
	}
	inheritedAgain := mustPhase2Step(t, steps, meta, "data.inherit_from", values.Args{
		"target":    target.Ref().String(),
		"source":    proj.Ref().String(),
		"kinds":     []string{data.RelTag},
		"direction": "out",
	})
	if againRes := inheritedAgain["result"].(values.Map); againRes["copied"].(float64) != 0 || againRes["skipped"].(float64) != 3 {
		t.Fatalf("data.inherit_from idempotency = %+v", inheritedAgain)
	}
	if _, err := runPhase2Step(t, steps, meta, "data.inherit_from", values.Args{"target": target.Ref().String()}); err == nil {
		t.Fatal("data.inherit_from without source should fail")
	}

	// data.derive_links
	wtDir := t.TempDir()
	_, err = proto.Records().Create("lane", values.Map{"title": "Link Lane", "worktree": wtDir})
	if err != nil {
		t.Fatal(err)
	}
	dryDerive := mustPhase2Step(t, steps, meta, "data.derive_links", values.Args{"dryRun": true, "list": true})
	if dryDerive["result"].(values.Map)["dryRun"] != true {
		t.Fatalf("data.derive_links dryRun = %+v", dryDerive)
	}
	realDerive := mustPhase2Step(t, steps, meta, "data.derive_links", values.Args{"list": false})
	if realDerive["result"].(values.Map)["relations"] != nil {
		t.Fatalf("data.derive_links list=false should omit relations: %+v", realDerive)
	}

	// data.map (json, md, mermaid, tree, publishPage create & update-in-place, errors)
	mapJSON := mustPhase2Step(t, steps, meta, "data.map", values.Args{"ref": proj.Ref().String()})
	if mapJSON["format"] != records.MapFormatJSON || mapJSON["text"] != nil {
		t.Fatalf("data.map json = %+v", mapJSON)
	}
	mapMD := mustPhase2Step(t, steps, meta, "data.map", values.Args{"kind": "task", "id": proj.Ref().ID, "format": "md"})
	if txt, _ := mapMD["text"].(string); !strings.Contains(txt, "```mermaid") || !strings.Contains(txt, "Graph Project") {
		t.Fatalf("data.map md text = %q", txt)
	}
	mapMermaid := mustPhase2Step(t, steps, meta, "data.map", values.Args{"ref": proj.Ref().String(), "format": "mermaid"})
	if txt, _ := mapMermaid["text"].(string); !strings.Contains(txt, "flowchart LR") {
		t.Fatalf("data.map mermaid text = %q", txt)
	}
	mapTree := mustPhase2Step(t, steps, meta, "data.map", values.Args{"ref": proj.Ref().String(), "format": "tree"})
	if txt, _ := mapTree["text"].(string); !strings.Contains(txt, "Graph Project") || !strings.Contains(txt, data.RelTag) {
		t.Fatalf("data.map tree text = %q", txt)
	}

	pub1 := mustPhase2Step(t, steps, meta, "data.map", values.Args{
		"ref":         proj.Ref().String(),
		"format":      "md",
		"publishPage": true,
		"slug":        "graph-map",
	})
	page1 := pub1["page"].(values.Map)
	if page1["slug"] != "graph-map" || page1["id"] == "" {
		t.Fatalf("data.map publishPage 1 = %+v", pub1)
	}
	pub2 := mustPhase2Step(t, steps, meta, "data.map", values.Args{
		"ref":         proj.Ref().String(),
		"format":      "md",
		"publishPage": true,
		"slug":        "graph-map",
		"title":       "Updated Graph Map",
	})
	page2 := pub2["page"].(values.Map)
	if page2["id"] != page1["id"] {
		t.Fatalf("data.map publishPage 2 created duplicate page %v != %v", page2["id"], page1["id"])
	}
	if _, err := runPhase2Step(t, steps, meta, "data.map", values.Args{}); err == nil {
		t.Fatal("data.map without ref/kind+id should fail")
	}
	if _, err := runPhase2Step(t, steps, meta, "data.map", values.Args{"ref": proj.Ref().String(), "format": "xml"}); err == nil {
		t.Fatal("data.map with unknown format should fail")
	}
}

func TestRecordMCPPhase2ContentAndProvenance(t *testing.T) {
	t.Parallel()
	store, proto, steps := newPhase2TestHarness(t)

	task, err := proto.Records().Create("task", values.Map{"title": "Content Task"})
	if err != nil {
		t.Fatal(err)
	}
	paneDir := t.TempDir()
	pane, err := proto.Records().Create("pane", values.Map{
		"title":      "Worker Pane",
		"cwd":        paneDir,
		"task":       task.Ref(),
		"promptedAt": "2026-01-01T00:00:00Z",
	})
	if err != nil {
		t.Fatal(err)
	}
	meta := values.CallContext{PaneID: pane.Ref().ID, TaskID: task.Ref().ID, AgentID: "content-agent"}

	// data.create_note (managed file + about relation + invalid about error)
	noteRes := mustPhase2Step(t, steps, meta, "data.create_note", values.Args{
		"title": "Design Notes",
		"body":  "# Notes\n\nDetails here.",
		"task":  task.Ref().ID,
		"about": task.Ref().String(),
	})
	noteObj := noteRes["note"].(values.Map)
	noteFields := noteObj["fields"].(values.Map)
	notePath, _ := noteFields["filePath"].(string)
	if notePath == "" || !strings.HasPrefix(notePath, store.FilesRoot()) {
		t.Fatalf("data.create_note managed filePath = %q (root=%q)", notePath, store.FilesRoot())
	}
	if _, err := os.Stat(notePath); err != nil {
		t.Fatalf("managed note file missing on disk: %v", err)
	}
	if noteRes["relation"] == nil {
		t.Fatalf("data.create_note missing about relation: %+v", noteRes)
	}
	if _, err := runPhase2Step(t, steps, meta, "data.create_note", values.Args{"title": "Bad", "about": "not-a-ref"}); err == nil {
		t.Fatal("data.create_note with invalid about ref should fail")
	}

	// data.create_document (inline managed markdown + CallContext pane/task inheritance + filePath basename title + error)
	docRes := mustPhase2Step(t, steps, meta, "data.create_document", values.Args{
		"title":   "Architecture Spec",
		"summary": "Core spec",
		"body":    "# Spec\n\nBody text.",
	})
	docObj := docRes["document"].(values.Map)
	docFields := docObj["fields"].(values.Map)
	docPath, _ := docFields["filePath"].(string)
	if docPath == "" || !strings.HasPrefix(docPath, store.FilesRoot()) {
		t.Fatalf("data.create_document managed filePath = %q", docPath)
	}
	if docFields["baseDir"] != paneDir {
		t.Fatalf("data.create_document baseDir = %v, want %q", docFields["baseDir"], paneDir)
	}
	if docRes["relation"] == nil {
		t.Fatalf("data.create_document missing created relation: %+v", docRes)
	}
	extDoc := mustPhase2Step(t, steps, meta, "data.create_document", values.Args{
		"filePath": filepath.Join(paneDir, "README.md"),
	})
	if extDoc["document"].(values.Map)["fields"].(values.Map)["title"] != "README.md" {
		t.Fatalf("data.create_document basename title = %+v", extDoc)
	}
	if _, err := runPhase2Step(t, steps, meta, "data.create_document", values.Args{}); err == nil {
		t.Fatal("data.create_document without title or filePath should fail")
	}

	// data.add_context (create + dedupe + URL upgrade + code newlines + errors)
	ctx1 := mustPhase2Step(t, steps, meta, "data.add_context", values.Args{
		"value": "ofam/matomeru#77",
	})
	if ctx1["deduplicated"] != nil {
		t.Fatalf("first add_context should not be deduplicated: %+v", ctx1)
	}
	ctx1ID := ctx1["context"].(values.Map)["id"].(string)
	if ctx1["context"].(values.Map)["fields"].(values.Map)["contextKind"] != "pr" {
		t.Fatalf("add_context inferred contextKind = %+v", ctx1)
	}
	if ctx1["relation"] == nil {
		t.Fatalf("add_context missing relation: %+v", ctx1)
	}
	ctx2 := mustPhase2Step(t, steps, meta, "data.add_context", values.Args{
		"value": "https://github.com/ofam/matomeru/pull/77",
	})
	if ctx2["deduplicated"] != true || ctx2["context"].(values.Map)["id"] != ctx1ID {
		t.Fatalf("second add_context should deduplicate into %q: %+v", ctx1ID, ctx2)
	}
	if ctx2["context"].(values.Map)["fields"].(values.Map)["value"] != "https://github.com/ofam/matomeru/pull/77" {
		t.Fatalf("deduplicated context did not upgrade URL value: %+v", ctx2)
	}
	codeCtx := mustPhase2Step(t, steps, meta, "data.add_context", values.Args{
		"value":       "\nfunc hi() {}\r\nfunc bye() {}\n",
		"contextKind": "code",
		"language":    "go",
		"line":        12,
		"col":         3,
	})
	if codeCtx["context"].(values.Map)["fields"].(values.Map)["value"] != "func hi() {}\nfunc bye() {}" {
		t.Fatalf("code context value = %+v", codeCtx)
	}
	if _, err := runPhase2Step(t, steps, meta, "data.add_context", values.Args{}); err == nil {
		t.Fatal("data.add_context without value should fail")
	}
	if _, err := runPhase2Step(t, steps, meta, "data.add_context", values.Args{"value": "https://example.com", "source": "bogus"}); err == nil {
		t.Fatal("data.add_context with invalid source should fail")
	}

	// data.record_agent_input (CallContext pane + agent provenance, promptedAt untouched, error on missing pane)
	recInput := mustPhase2Step(t, steps, meta, "data.record_agent_input", values.Args{})
	inFields := recInput["fields"].(values.Map)
	if inFields["lastAgentBy"] != "content-agent" || inFields["lastAgentInputAt"] == "" {
		t.Fatalf("data.record_agent_input fields = %+v", inFields)
	}
	if inFields["promptedAt"] != "2026-01-01T00:00:00Z" {
		t.Fatalf("data.record_agent_input moved promptedAt: %+v", inFields["promptedAt"])
	}
	recInputBy := mustPhase2Step(t, steps, meta, "data.record_agent_input", values.Args{"pane": pane.Ref().ID, "by": "explicit-bot"})
	if recInputBy["fields"].(values.Map)["lastAgentBy"] != "explicit-bot" {
		t.Fatalf("data.record_agent_input explicit by = %+v", recInputBy)
	}
	if _, err := runPhase2Step(t, steps, values.CallContext{}, "data.record_agent_input", values.Args{}); err == nil {
		t.Fatal("data.record_agent_input without pane should fail")
	}
}

func runGitCmd(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Test",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test",
		"GIT_COMMITTER_EMAIL=test@example.com",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s failed: %v\n%s", strings.Join(args, " "), err, out)
	}
}

func TestRecordMCPPhase2GitSyncAndClipboard(t *testing.T) {
	t.Parallel()
	_, proto, steps := newPhase2TestHarness(t)

	// Set up a real local git repository + worktree for branch.sync and branch.dedupe.
	baseDir := t.TempDir()
	mainRepo := filepath.Join(baseDir, "demo")
	wtRepo := filepath.Join(baseDir, "demo-wt")
	if err := os.MkdirAll(mainRepo, 0o755); err != nil {
		t.Fatal(err)
	}
	runGitCmd(t, mainRepo, "init", "-b", "main")
	if err := os.WriteFile(filepath.Join(mainRepo, "README.md"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitCmd(t, mainRepo, "add", "README.md")
	runGitCmd(t, mainRepo, "commit", "-m", "init")
	runGitCmd(t, mainRepo, "worktree", "add", "-b", "feat/demo", wtRepo)

	repoRec, err := proto.Records().Create("repo", values.Map{
		"name": "demo",
		"path": mainRepo,
	})
	if err != nil {
		t.Fatal(err)
	}
	wtRec, err := proto.Records().Create("repo", values.Map{
		"name": "demo-wt",
		"path": wtRepo,
	})
	if err != nil {
		t.Fatal(err)
	}

	// branch.sync (dryRun, real, idempotent second run)
	meta := values.CallContext{AgentID: "git-agent"}
	syncDry := mustPhase2Step(t, steps, meta, "branch.sync", values.Args{"dryRun": true})
	if syncDry["result"].(values.Map)["dryRun"] != true || syncDry["result"].(values.Map)["created"].(float64) < 2 {
		t.Fatalf("branch.sync dryRun = %+v", syncDry)
	}
	syncReal := mustPhase2Step(t, steps, meta, "branch.sync", values.Args{})
	if syncReal["result"].(values.Map)["created"].(float64) < 2 {
		t.Fatalf("branch.sync real = %+v", syncReal)
	}
	syncAgain := mustPhase2Step(t, steps, meta, "branch.sync", values.Args{})
	if syncAgain["result"].(values.Map)["created"].(float64) != 0 || syncAgain["result"].(values.Map)["updated"].(float64) != 0 {
		t.Fatalf("branch.sync second run not idempotent: %+v", syncAgain)
	}

	// branch.dedupe (dryRun + real)
	dedupeDry := mustPhase2Step(t, steps, meta, "branch.dedupe", values.Args{"dryRun": true})
	if dedupeDry["result"].(values.Map)["dryRun"] != true {
		t.Fatalf("branch.dedupe dryRun = %+v", dedupeDry)
	}
	dedupeReal := mustPhase2Step(t, steps, meta, "branch.dedupe", values.Args{"repos": []string{repoRec.Ref().ID, wtRec.Ref().ID}})
	if dedupeReal["result"] == nil {
		t.Fatalf("branch.dedupe real = %+v", dedupeReal)
	}

	// pr.sync (via step handler on non-GitHub local repo -> gracefully skipped, and via Records.GitSync with mocked gh runner)
	prStepRes := mustPhase2Step(t, steps, meta, "pr.sync", values.Args{"dryRun": true})
	if prStepRes["result"].(values.Map)["kind"] != data.KindPR {
		t.Fatalf("pr.sync step = %+v", prStepRes)
	}
	ghRepoDir := filepath.Join(baseDir, "gh-demo")
	if err := os.MkdirAll(ghRepoDir, 0o755); err != nil {
		t.Fatal(err)
	}
	runGitCmd(t, ghRepoDir, "init", "-b", "main")
	ghRepo, err := proto.Records().Create("repo", values.Map{
		"name":      "ofam/demo",
		"path":      ghRepoDir,
		"remoteUrl": "https://github.com/ofam/demo.git",
	})
	if err != nil {
		t.Fatal(err)
	}
	prMockRes, err := proto.Records().GitSync(context.Background(), records.GitSyncSpec{
		Mode:    "pr.sync",
		Repos:   []string{ghRepo.Ref().ID},
		ActorID: "git-agent",
		Run: func(_ context.Context, dir, name string, args ...string) ([]byte, error) {
			if name == "git" {
				return exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
			}
			return []byte(`[{"number":42,"url":"https://github.com/ofam/demo/pull/42","title":"Add Wave 7","state":"OPEN","isDraft":false,"headRefName":"feat/demo","baseRefName":"main"}]`), nil
		},
	})
	if err != nil {
		t.Fatalf("Records.GitSync(pr.sync) failed: %v", err)
	}
	if res := prMockRes["result"].(data.GitSyncResult); res.Created != 1 {
		t.Fatalf("Records.GitSync(pr.sync) created = %d, want 1 (%+v)", res.Created, res)
	}

	// Clipboard: clipboard.put, clipboard.list, clipboard.get + CallContext provenance + errors
	proj, _ := proto.Records().Create("task", values.Map{"title": "Clipboard Project"})
	subTask, _ := proto.Records().Create("task", values.Map{"title": "Clipboard Subtask", "parent": proj.Ref()})
	pane, _ := proto.Records().Create("pane", values.Map{"title": "Clip Pane", "task": subTask.Ref()})
	clipMeta := values.CallContext{PaneID: pane.Ref().ID, TaskID: subTask.Ref().ID, AgentID: "clip-agent"}

	put1 := mustPhase2Step(t, steps, clipMeta, "clipboard.put", values.Args{
		"content": "https://example.com/docs",
		"title":   "Docs link",
	})
	clip1 := put1["clip"].(values.Map)
	clip1ID := clip1["id"].(string)
	clip1Fields := clip1["fields"].(values.Map)
	if clip1Fields["clipKind"] != "url" || clip1Fields["authorKind"] != "agent" {
		t.Fatalf("clipboard.put fields = %+v", clip1Fields)
	}
	if projRef := clip1Fields["project"].(values.Map); projRef["id"] != proj.Ref().ID {
		t.Fatalf("clipboard.put project = %+v, want root project %q", projRef, proj.Ref().ID)
	}
	if fromRef := clip1Fields["fromPane"].(values.Map); fromRef["id"] != pane.Ref().ID {
		t.Fatalf("clipboard.put fromPane = %+v, want %q", fromRef, pane.Ref().ID)
	}

	mustPhase2Step(t, steps, clipMeta, "clipboard.put", values.Args{
		"content":    "/tmp/report.md",
		"authorKind": "owner",
	})

	listed := mustPhase2Step(t, steps, clipMeta, "clipboard.list", values.Args{
		"project":    subTask.Ref().ID,
		"authorKind": "agent",
		"clipKind":   "url",
		"limit":      10,
	})
	if clips := listed["clips"].([]any); len(clips) != 1 || clips[0].(values.Map)["id"] != clip1ID {
		t.Fatalf("clipboard.list filtered = %+v", listed)
	}

	gotClip := mustPhase2Step(t, steps, clipMeta, "clipboard.get", values.Args{"id": clip1ID})
	if gotClip["clip"].(values.Map)["fields"].(values.Map)["content"] != "https://example.com/docs" {
		t.Fatalf("clipboard.get = %+v", gotClip)
	}
	if _, err := runPhase2Step(t, steps, clipMeta, "clipboard.put", values.Args{}); err == nil {
		t.Fatal("clipboard.put without content should fail")
	}
	if _, err := runPhase2Step(t, steps, clipMeta, "clipboard.get", values.Args{"id": "nonexistent"}); err == nil {
		t.Fatal("clipboard.get nonexistent id should fail")
	}
}

func TestMCPPurgeAndMigrateContext(t *testing.T) {
	t.Parallel()
	store, proto, _ := newPhase2TestHarness(t)
	call := func(name string, args values.Map) values.Map {
		t.Helper()
		return callUIMCP(t, proto, serving.CallContext{}, name, args)
	}
	actor := data.NewActor("user", "owner", "")
	create := func(kind string, fields map[string]any) data.RecordRef {
		t.Helper()
		rec, _, err := store.Create(data.CreateInput{Kind: kind, Fields: fields}, actor)
		if err != nil {
			t.Fatal(err)
		}
		return rec.Ref()
	}
	legacy := create("context", map[string]any{"title": "example", "contextKind": "url", "value": "https://example.org"})
	call("data.migrate_context", values.Map{"dryRun": true})
	if _, err := store.Get(legacy); err != nil {
		t.Fatalf("migration preview mutated context: %v", err)
	}
	call("data.migrate_context", values.Map{})
	link := data.RecordRef{Kind: "link", ID: legacy.ID}
	if _, err := store.Get(link); err != nil {
		t.Fatalf("migration did not create link: %v", err)
	}
	if _, _, err := store.Archive(link, actor); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Patch(data.PatchInput{
		Ref: link, Fields: map[string]any{"archivedAt": time.Now().Add(-72 * time.Hour).Format(time.RFC3339Nano)},
	}, actor); err != nil {
		t.Fatal(err)
	}
	preview := call("data.purge_archived", values.Map{"dryRun": true})
	if preview["total"] != float64(1) {
		t.Fatalf("purge preview = %v", preview)
	}
	if _, err := store.Get(link); err != nil {
		t.Fatalf("purge preview mutated link: %v", err)
	}
	if got := call("data.purge_archived", values.Map{"by": "cleanup"}); got["total"] != float64(1) {
		t.Fatalf("purge result = %v", got)
	}
	if _, err := store.Get(link); !errors.Is(err, data.ErrNotFound) {
		t.Fatalf("purged link lookup: %v", err)
	}
	task := create("task", map[string]any{"title": "Active task"})
	if got := call("record.purge", values.Map{"ref": data.RefText(task)}); got["purged"] != true {
		t.Fatalf("explicit purge result = %v", got)
	}
	if _, err := store.Get(task); !errors.Is(err, data.ErrNotFound) {
		t.Fatalf("purged task lookup: %v", err)
	}
}

func TestMCPDataShareContext(t *testing.T) {
	t.Parallel()
	_, proto, _ := newPhase2TestHarness(t)
	create := func(kind, id string, fields map[string]any) values.Ref {
		t.Helper()
		rec, err := proto.Records().CreateWithOptions(records.CreateSpec{Kind: kind, ID: id, Fields: fields, ActorID: "owner"})
		if err != nil {
			t.Fatal(err)
		}
		return rec.Ref()
	}
	root := create("task", "sample-task", map[string]any{
		"title": "Visible task", "description": "private task details",
		"shareableFields": map[string]any{"description": false, "id": false, "extra": true}, "extra": "shared extra",
	})
	note := create("note", "sample-note", map[string]any{"title": "Visible note", "body": "Content"})
	if _, err := proto.Records().RelateEdge(note, data.RelAbout, root, "owner"); err != nil {
		t.Fatal(err)
	}

	call := func(name string, args values.Map) values.Map {
		t.Helper()
		return callUIMCP(t, proto, serving.CallContext{}, name, args)
	}
	plain := call("data.share_context", values.Map{"ref": "task:sample-task"})
	rootFields := plain["records"].([]any)[0].(map[string]any)
	if rootFields["id"] != root.ID || rootFields["recordKind"] != root.Kind || rootFields["title"] != "Visible task" ||
		rootFields["description"] != nil || rootFields["extra"] != "shared extra" || rootFields["createdAt"] != nil ||
		len(plain["related"].([]any)) != 0 {
		t.Fatalf("compact JSON = %v", plain)
	}
	related := call("data.share_context", values.Map{"refs": []any{root}, "includeRelated": true})
	neighbors := related["related"].([]any)
	if len(neighbors) != 1 || neighbors[0].(map[string]any)["body"] != "Content" {
		t.Fatalf("related JSON = %v", related)
	}
	md := call("data.share_context", values.Map{"refs": []any{root, "task:sample-task"}, "includeRelated": true, "format": "markdown"})["markdown"].(string)
	if strings.Count(md, "task:sample-task") != 1 || !strings.Contains(md, "note:sample-note") ||
		!strings.Contains(md, "Visible task") || strings.Contains(md, "private task details") {
		t.Fatalf("markdown = %s", md)
	}
	full := call("data.get", values.Map{"ref": root})
	if full["fields"].(map[string]any)["description"] != "private task details" {
		t.Fatalf("ordinary read lost fields: %v", full)
	}
	search := call("data.query", values.Map{"kind": "task", "query": "Visible task", "filterField": "title"})
	items := search["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["fields"].(map[string]any)["description"] != "private task details" {
		t.Fatalf("ordinary query lost fields: %v", search)
	}
}

func TestMCPFieldMetaRecordsExposeShareableAsContext(t *testing.T) {
	t.Parallel()
	store, proto, _ := newPhase2TestHarness(t)
	call := func(name string, args values.Map) values.Map {
		t.Helper()
		return callUIMCP(t, proto, serving.CallContext{}, name, args)
	}
	want := map[string]bool{"*.id": true, "*.createdAt": false, "task.title": true}
	for id, value := range want {
		row := call("data.get", values.Map{"ref": "field:" + id})
		if fields := row["fields"].(map[string]any); fields["shareableAsContext"] != value {
			t.Fatalf("field %s = %v, want shareableAsContext %v", id, fields, value)
		}
	}
	rows := call("data.query", values.Map{"kind": "field", "limit": -1})
	seen := 0
	for _, item := range rows["items"].([]any) {
		row := item.(map[string]any)
		if share, found := want[row["id"].(string)]; found {
			if got := row["fields"].(map[string]any)["shareableAsContext"]; got != share {
				t.Fatalf("queried field %v is missing shareableAsContext %v", row, share)
			}
			seen++
		}
	}
	if seen != len(want) {
		t.Fatalf("field query returned %d of %d expected fields (total %v)", seen, len(want), rows["total"])
	}

	call("data.update", values.Map{"ref": "field:task.title", "fields": values.Map{"shareableAsContext": false}})
	row := call("data.get", values.Map{"ref": "field:task.title"})
	if row["fields"].(map[string]any)["shareableAsContext"] != false {
		t.Fatalf("ordinary field edit did not read through: %v", row)
	}
	schema := store.ContextSchema("task")
	field, _ := schema.Field("title")
	if field.ShareableAsContext {
		t.Fatal("field edit did not apply to the effective context schema")
	}
}

func TestMCPShareableContextConfiguredNouns(t *testing.T) {
	t.Parallel()
	store, _, _ := newPhase2TestHarness(t)
	for _, tc := range []struct{ kind, field string }{
		{"checklist", "title"}, {"checklist_item", "title"}, {"ofam.tool", "name"},
		{"queue", "title"}, {"refinement", "rejectionReason"}, {"reminder", "title"}, {"review_deck", "description"},
	} {
		schema, ok := store.Registry().Get(tc.kind)
		field, found := schema.Field(tc.field)
		if !ok || !found || !field.ShareableAsContext {
			t.Errorf("effective %s.%s = %v (schema %v, field %v)", tc.kind, tc.field, field.ShareableAsContext, ok, found)
		}
	}
}

func TestMCPShareableContextLiveProjectMarkdown(t *testing.T) {
	t.Parallel()
	store, proto, _ := newPhase2TestHarness(t)
	call := func(name string, args values.Map) values.Map {
		t.Helper()
		return callUIMCP(t, proto, serving.CallContext{}, name, args)
	}
	project := call("data.create", values.Map{"kind": "task", "id": "project-test", "fields": values.Map{"title": "Project test"}})
	projectID := project["id"].(string)
	const url = "https://example.test/opt-out"
	const notes = "Optional context for the project"
	contextRecord := call("context.add_official", values.Map{
		"project": projectID, "title": "Shareable link", "value": url, "notes": notes,
	})["context"].(map[string]any)
	contextID := contextRecord["id"].(string)
	assertMarkdown := func(wantNotes bool) {
		t.Helper()
		block, err := store.PromptContextBlock(projectID, "")
		if err != nil {
			t.Fatal(err)
		}
		out := call("context.project", values.Map{"project": projectID, "includeAll": true})
		markdown, _ := out["markdown"].(string)
		for _, value := range []string{block, markdown} {
			if strings.Contains(value, notes) != wantNotes || !strings.Contains(value, "link:"+contextID) || !strings.Contains(value, url) {
				t.Fatalf("project document (notes wanted %v): %s", wantNotes, value)
			}
		}
		for _, key := range []string{"official", "all"} {
			rows := out[key].([]any)
			if len(rows) != 1 {
				t.Fatalf("ordinary %s rows = %v", key, rows)
			}
			fields := rows[0].(map[string]any)["fields"].(map[string]any)
			if fields["url"] != url || fields["notes"] != notes {
				t.Fatalf("ordinary %s values = %v", key, fields)
			}
		}
	}
	assertMarkdown(true)
	call("data.update", values.Map{"ref": "field:link.notes", "fields": values.Map{"shareableAsContext": false}})
	assertMarkdown(false)
}
