package subsystems

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/actions"
	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/serving"
	"ofam.dev/mtm-next/subsystems/values"
)

func newUIMCPPhase2Fixture(t *testing.T) (*data.Store, *Prototype) {
	t.Helper()
	store, err := data.OpenTestDB(filepath.Join(t.TempDir(), "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	proto := NewPrototype(store, nil)
	for _, spec := range uiMCPPhase2VerbSpecs() {
		if _, err := proto.catalog.Writer().RegisterVerb(spec); err != nil {
			t.Fatalf("register verb %s: %v", spec.ID, err)
		}
	}
	steps := proto.globalSteps()
	proto.registerUIMCPPhase2Steps(steps)
	proto.actions = actions.New(proto.catalog.Reader(), prototypeAppRoot{proto: proto}, steps)
	proto.serving = serving.New(proto.catalog.Reader(), proto.actions, proto.records, proto.registry)
	return store, proto
}

func callUIMCP(t *testing.T, proto *Prototype, meta serving.CallContext, name string, args values.Map) values.Map {
	t.Helper()
	res, errMsg := callUIMCPAllowErr(t, proto, meta, name, args)
	if errMsg != "" {
		t.Fatalf("%s failed: %s", name, errMsg)
	}
	return res
}

func callUIMCPAllowErr(t *testing.T, proto *Prototype, meta serving.CallContext, name string, args values.Map) (values.Map, string) {
	t.Helper()
	payload, err := json.Marshal(values.Map{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": values.Map{"name": name, "arguments": args},
	})
	if err != nil {
		t.Fatal(err)
	}
	raw := proto.Serving().HandleJSONWithContext(context.Background(), meta, payload)
	var resp struct {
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
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatalf("%s decode: %v (%s)", name, err, raw)
	}
	if resp.Error != nil {
		return nil, resp.Error.Message
	}
	if resp.Result.IsError {
		if len(resp.Result.Content) > 0 {
			return nil, resp.Result.Content[0].Text
		}
		return nil, "tool error"
	}
	return resp.Result.Structured, ""
}

func decodeStoredPageRoot(t *testing.T, store *data.Store, pageID string) (data.Record, records.PageNode) {
	t.Helper()
	rec, err := store.Get(data.Record{Kind: data.KindPage, ID: pageID}.Ref())
	if err != nil {
		t.Fatalf("get page %s: %v", pageID, err)
	}
	raw, err := json.Marshal(rec.Fields["root"])
	if err != nil {
		t.Fatal(err)
	}
	var root records.PageNode
	if err := json.Unmarshal(raw, &root); err != nil {
		t.Fatalf("decode page root: %v", err)
	}
	return *rec, root
}

func pageChildIDs(n records.PageNode) []string {
	out := make([]string, len(n.Children))
	for i, c := range n.Children {
		out[i] = c.ID
	}
	return out
}

func TestUIMCPPhase2VerbSpecs(t *testing.T) {
	t.Parallel()
	_, proto := newUIMCPPhase2Fixture(t)

	specs := uiMCPPhase2VerbSpecs()
	if len(specs) != 5 {
		t.Fatalf("got %d verb specs, want 5", len(specs))
	}
	wantIDs := []string{"ui.create_page", "ui.update_page", "ui.ask", "ui.list_pages", "data.log_qa"}
	for i, want := range wantIDs {
		if specs[i].ID != want || specs[i].NounKind == "" || specs[i].Method == "" || specs[i].Description == "" {
			t.Fatalf("spec[%d] = %+v, want %s", i, specs[i], want)
		}
	}

	raw := proto.Serving().HandleJSONWithContext(context.Background(), serving.CallContext{}, []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	var listResp struct {
		Result struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &listResp); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, tool := range listResp.Result.Tools {
		seen[tool.Name] = true
	}
	for _, id := range wantIDs {
		if !seen[id] {
			t.Errorf("tools/list missing %q", id)
		}
	}
}

func TestUIMCPPhase2CreateAndUpdatePage(t *testing.T) {
	t.Parallel()
	store, proto := newUIMCPPhase2Fixture(t)

	task, err := proto.Records().Create(data.KindTask, values.Map{"title": "Ship UI Phase 2"})
	if err != nil {
		t.Fatal(err)
	}
	pane, err := proto.Records().Create(data.KindPane, values.Map{
		"title": "Builder",
		"task":  task.Ref(),
		"cwd":   "/proj/mtm-next",
	})
	if err != nil {
		t.Fatal(err)
	}
	lane, err := proto.Records().Create(data.KindLane, values.Map{"title": "UI Pages Lane", "task": task.Ref()})
	if err != nil {
		t.Fatal(err)
	}
	meta := serving.CallContext{PaneID: pane.Ref().ID, AgentID: "lane-2b"}

	// Create page with CallContext pane, inherited task/baseDir, and lane relation.
	created := callUIMCP(t, proto, meta, "ui.create_page", values.Map{
		"title":    "Compare v2 architectures",
		"pageKind": "response",
		"lane":     lane.Ref().ID,
		"root": values.Map{
			"kind": "vstack", "id": "body", "gap": 1,
			"children": []values.Map{
				{"kind": "card", "id": "prompt", "title": "Prompt", "props": values.Map{"summary": "Propose 4 ways"}},
				{"kind": "grid", "id": "options", "minColW": 36, "children": []values.Map{
					{"kind": "card", "id": "opt-1", "focusable": true, "scope": "choice", "title": "1. Concentric rings"},
				}},
			},
		},
	})
	pageID, _ := created["id"].(string)
	if pageID == "" || created["slug"] != "compare-v2-architectures" {
		t.Fatalf("ui.create_page = %+v", created)
	}
	rec, root := decodeStoredPageRoot(t, store, pageID)
	if rec.Text("pageKind") != "response" || !rec.IsUnread() || rec.Text("baseDir") != "/proj/mtm-next" {
		t.Fatalf("stored page fields = %+v", rec.Fields)
	}
	if pRef, _ := rec.RefField("pane"); pRef.ID != pane.Ref().ID {
		t.Fatalf("pane ref = %v, want %s", pRef, pane.Ref().ID)
	}
	if tRef, _ := rec.RefField("task"); tRef.ID != task.Ref().ID {
		t.Fatalf("task ref = %v, want %s", tRef, task.Ref().ID)
	}
	if got := root.Find("opt-1"); got == nil || got.Scope != "choice" || !got.Focusable || root.Find("options").MinColW != 36 {
		t.Fatalf("stored tree lost fields: %+v", root)
	}
	for _, check := range []struct {
		from values.Ref
		rel  string
	}{
		{pane.Ref(), data.RelPage},
		{task.Ref(), data.RelPage},
		{lane.Ref(), data.RelCreated},
	} {
		relRes, err := proto.Records().RelatedEdges(check.from, check.rel, "outgoing")
		if err != nil {
			t.Fatal(err)
		}
		recs, _ := relRes["records"].([]data.Record)
		if len(recs) != 1 || recs[0].ID != pageID {
			t.Fatalf("relation %s from %s = %+v", check.rel, check.from, recs)
		}
	}

	// Duplicate title in same pane gets unique slug suffix, and markdown shorthand works.
	twin := callUIMCP(t, proto, meta, "ui.create_page", values.Map{
		"title":    "Compare v2 architectures",
		"markdown": "# Details\n\nLong markdown body.",
	})
	if twin["slug"] != "compare-v2-architectures-2" {
		t.Fatalf("duplicate slug = %+v", twin)
	}
	_, twinRoot := decodeStoredPageRoot(t, store, twin["id"].(string))
	if twinRoot.Kind != "markdown" || twinRoot.Props["markdown"] != "# Details\n\nLong markdown body." {
		t.Fatalf("markdown shorthand root = %+v", twinRoot)
	}

	// Cards shorthand creates vstack of cards.
	cardsPage := callUIMCP(t, proto, meta, "ui.create_page", values.Map{
		"title": "Card Deck",
		"cards": []values.Map{{"kind": "card", "id": "c1", "title": "First"}},
	})
	_, cardsRoot := decodeStoredPageRoot(t, store, cardsPage["id"].(string))
	if cardsRoot.Kind != "vstack" || !reflect.DeepEqual(pageChildIDs(cardsRoot), []string{"c1"}) {
		t.Fatalf("cards shorthand root = %+v", cardsRoot)
	}

	// Mark read, then append (by slug via CallContext pane) and prepend card -> unread again.
	if _, err := proto.Records().PatchWithOptions(records.PatchSpec{
		Ref: values.Ref{Kind: data.KindPage, ID: pageID}, Fields: values.Map{"viewedAt": data.WriteTime{}},
	}); err != nil {
		t.Fatal(err)
	}
	callUIMCP(t, proto, meta, "ui.update_page", values.Map{
		"page": "compare-v2-architectures",
		"mode": "append",
		"node": values.Map{"kind": "markdown", "id": "notes", "props": values.Map{"markdown": "## Notes"}},
	})
	callUIMCP(t, proto, meta, "ui.update_page", values.Map{
		"page": pageID,
		"mode": "prepend",
		"card": values.Map{"kind": "card", "id": "news", "title": "New finding"},
	})
	rec, root = decodeStoredPageRoot(t, store, pageID)
	if !rec.IsUnread() {
		t.Fatal("updated page should be unread")
	}
	if got := pageChildIDs(root); !reflect.DeepEqual(got, []string{"news", "prompt", "options", "notes"}) {
		t.Fatalf("children after prepend+append = %v", got)
	}
	if !root.Find("news").Unread || root.Find("notes").Unread {
		t.Fatal("only inserted card should be marked unread")
	}

	// Prepend into targetId container and patch card in place.
	callUIMCP(t, proto, meta, "ui.update_page", values.Map{
		"page": pageID, "mode": "prepend", "targetId": "options",
		"card": values.Map{"kind": "card", "id": "opt-0", "title": "0. Do nothing"},
	})
	callUIMCP(t, proto, meta, "ui.update_page", values.Map{
		"page": pageID, "mode": "patch",
		"card": values.Map{"kind": "card", "id": "opt-1", "title": "1. Rings (picked)", "badges": []values.Map{{"text": "picked"}}},
	})
	_, root = decodeStoredPageRoot(t, store, pageID)
	if got := pageChildIDs(*root.Find("options")); !reflect.DeepEqual(got, []string{"opt-0", "opt-1"}) {
		t.Fatalf("grid children = %v", got)
	}
	if opt1 := root.Find("opt-1"); opt1.Title != "1. Rings (picked)" || len(opt1.Badges) != 1 {
		t.Fatalf("patched card = %+v", opt1)
	}

	// Replace root + retitle + clear baseDir, then append to leaf root wraps in vstack.
	callUIMCP(t, proto, meta, "ui.update_page", values.Map{
		"page": pageID, "mode": "replace", "title": "Decision", "baseDir": "",
		"root": values.Map{"kind": "text", "id": "done", "props": values.Map{"text": "Rings."}},
	})
	rec, root = decodeStoredPageRoot(t, store, pageID)
	if root.Kind != "text" || root.ID != "done" || rec.Text("title") != "Decision" || rec.Text("baseDir") != "" {
		t.Fatalf("after replace: root=%+v fields=%+v", root, rec.Fields)
	}
	callUIMCP(t, proto, meta, "ui.update_page", values.Map{
		"page": pageID, "mode": "append",
		"node": values.Map{"kind": "text", "id": "more"},
	})
	_, root = decodeStoredPageRoot(t, store, pageID)
	if root.Kind != "vstack" || !reflect.DeepEqual(pageChildIDs(root), []string{"done", "more"}) {
		t.Fatalf("append to leaf root = %+v", root)
	}

	// Validation error paths.
	for name, tc := range map[string]struct {
		verb string
		args values.Map
		want string
	}{
		"missing root":      {"ui.create_page", values.Map{"title": "x"}, "root is required"},
		"unknown node kind": {"ui.create_page", values.Map{"title": "x", "root": values.Map{"kind": "carousel"}}, "unknown kind"},
		"duplicate ids":     {"ui.create_page", values.Map{"title": "x", "root": values.Map{"kind": "vstack", "id": "a", "children": []values.Map{{"kind": "text", "id": "a"}}}}, "used twice"},
		"unknown mode":      {"ui.update_page", values.Map{"page": pageID, "mode": "merge", "node": values.Map{"kind": "text"}}, "mode"},
		"missing patch id":  {"ui.update_page", values.Map{"page": pageID, "mode": "patch", "node": values.Map{"kind": "text", "id": "nope"}}, "nope"},
		"unknown page":      {"ui.update_page", values.Map{"page": "nope", "mode": "append", "node": values.Map{"kind": "text"}}, "nope"},
	} {
		if _, errMsg := callUIMCPAllowErr(t, proto, meta, tc.verb, tc.args); !strings.Contains(errMsg, tc.want) {
			t.Errorf("%s: err = %q, want substring %q", name, errMsg, tc.want)
		}
	}
}

func TestUIMCPPhase2AskSingleAndBatch(t *testing.T) {
	t.Parallel()
	store, proto := newUIMCPPhase2Fixture(t)

	task, _ := proto.Records().Create(data.KindTask, values.Map{"title": "Decisions Task"})
	pane, _ := proto.Records().Create(data.KindPane, values.Map{"title": "Architect", "task": task.Ref()})
	meta := serving.CallContext{PaneID: pane.Ref().ID, AgentID: "architect"}

	// 1. Single ui.ask with choices auto-creates pinned Questions page & KindQuestion record.
	asked := callUIMCP(t, proto, meta, "ui.ask", values.Map{
		"id":      "q-wal",
		"title":   "Use WAL mode?",
		"details": "SQLite journal mode for local DB.",
		"choices": []values.Map{
			{"id": "yes", "label": "Yes", "description": "enable concurrent reads"},
			{"id": "no", "label": "No"},
		},
	})
	pageID, _ := asked["id"].(string)
	if asked["slug"] != "decisions" || asked["cardId"] != "q-wal" {
		t.Fatalf("single ui.ask = %+v", asked)
	}
	page, root := decodeStoredPageRoot(t, store, pageID)
	if page.Text("pageKind") != "decisions" || !page.Bool("pinned") || page.Text("title") != "Decisions" || !page.IsUnread() {
		t.Fatalf("decisions page = %+v", page.Fields)
	}
	card := root.Find("q-wal")
	if card == nil || !card.Unread || card.Scope != "question" || !card.Focusable || card.Facts["answered"] != false {
		t.Fatalf("question card = %+v", card)
	}
	form := root.Find("q-wal.form")
	if form == nil || form.Kind != "form" || form.Props["onSubmit"] != "ui.answer" {
		t.Fatalf("question form = %+v", form)
	}

	// 2. Archive Questions page, then ask again -> ensurePage restores it and prepends on top.
	if _, err := proto.Records().Writer().Archive(values.Ref{Kind: data.KindPage, ID: pageID}); err != nil {
		t.Fatal(err)
	}
	second := callUIMCP(t, proto, meta, "ui.ask", values.Map{
		"id":    "q-model",
		"title": "Which model for the lane?",
		"form": values.Map{
			"fields": []values.Map{{"name": "model", "type": "string", "required": true}},
		},
	})
	if second["id"] != pageID {
		t.Fatalf("second ui.ask did not reuse questions page: %+v vs %s", second, pageID)
	}
	page, root = decodeStoredPageRoot(t, store, pageID)
	if page.IsArchived() || !reflect.DeepEqual(pageChildIDs(root), []string{"q-model", "q-wal"}) {
		t.Fatalf("after restore+second ask: archived=%v children=%v", page.IsArchived(), pageChildIDs(root))
	}

	// Duplicate card ID rejected.
	if _, errMsg := callUIMCPAllowErr(t, proto, meta, "ui.ask", values.Map{
		"id": "q-model", "title": "Duplicate", "choices": []values.Map{{"id": "a"}},
	}); !strings.Contains(errMsg, "already has a card") {
		t.Fatalf("duplicate card ID err = %q", errMsg)
	}

	// 3. Batch ui.ask creates batch metadata and one decision per card.
	batch := callUIMCP(t, proto, meta, "ui.ask", values.Map{
		"id":    "b1",
		"title": "Architecture choices",
		"questions": []values.Map{
			{"id": "q-db", "title": "Pick database", "choices": []values.Map{{"id": "sqlite"}, {"id": "pg"}}},
			{"id": "q-port", "title": "Pick port", "form": values.Map{"fields": []values.Map{{"name": "port", "type": "string", "required": true}}}},
		},
	})
	if batch["batchId"] != "b1" || batch["cardId"] != "q-db" {
		t.Fatalf("batch ui.ask = %+v", batch)
	}
	if ids, _ := batch["cardIds"].([]any); len(ids) != 2 || ids[0] != "q-db" || ids[1] != "q-port" {
		t.Fatalf("batch cardIds = %+v", batch["cardIds"])
	}
	_, root = decodeStoredPageRoot(t, store, pageID)
	if qdb := root.Find("q-db"); qdb == nil || qdb.Props["batchId"] != "b1" || qdb.Props["batchTitle"] != "Architecture choices" {
		t.Fatalf("batch card props = %+v", qdb)
	}

	// Verify all 4 synchronized decision records; ui.ask never makes a question.
	qRes, err := store.Query(data.Query{Kind: data.KindDecision})
	if err != nil || len(qRes.Items) != 4 {
		t.Fatalf("decision count = %d, err = %v", len(qRes.Items), err)
	}
	if owned, _ := store.Query(data.Query{Kind: data.KindQuestion}); len(owned.Items) != 0 {
		t.Fatalf("ui.ask created questions: %+v", owned.Items)
	}
	byCard := map[string]data.Record{}
	for _, q := range qRes.Items {
		byCard[q.Text("cardId")] = q
	}
	qWal := byCard["q-wal"]
	if qWal.Kind != data.KindDecision || qWal.Text("prompt") != "Use WAL mode?" || qWal.Text("status") != "open" {
		t.Fatalf("q-wal record = %+v", qWal.Fields)
	}
	if tr, _ := qWal.RefField("task"); tr.ID != task.Ref().ID {
		t.Fatalf("q-wal task = %v, want %s", tr, task.Ref().ID)
	}
	if pr, _ := qWal.RefField("pane"); pr.ID != pane.Ref().ID {
		t.Fatalf("q-wal pane = %v, want %s", pr, pane.Ref().ID)
	}

	// Reject mixing batch questions with single-question form/choices/card.
	if _, errMsg := callUIMCPAllowErr(t, proto, meta, "ui.ask", values.Map{
		"choices":   []values.Map{{"id": "a"}},
		"questions": []values.Map{{"title": "Q1", "choices": []values.Map{{"id": "b"}}}},
	}); !strings.Contains(errMsg, "cannot specify both") {
		t.Fatalf("mixed ask err = %q", errMsg)
	}
}

func TestUIMCPPhase2ListPagesAndLogQA(t *testing.T) {
	t.Parallel()
	store, proto := newUIMCPPhase2Fixture(t)

	task1, _ := proto.Records().Create(data.KindTask, values.Map{"title": "Task One"})
	task2, _ := proto.Records().Create(data.KindTask, values.Map{"title": "Task Two"})
	pane1, _ := proto.Records().Create(data.KindPane, values.Map{"title": "Pane 1", "task": task1.Ref()})
	pane2, _ := proto.Records().Create(data.KindPane, values.Map{"title": "Pane 2", "task": task2.Ref()})
	lane1, _ := proto.Records().Create(data.KindLane, values.Map{"title": "Lane 1", "task": task1.Ref()})

	meta1 := serving.CallContext{PaneID: pane1.Ref().ID, AgentID: "claude"}
	meta2 := serving.CallContext{PaneID: pane2.Ref().ID, TaskID: task2.Ref().ID, AgentID: "codex"}

	// 1. data.log_qa with page="qa" creates an answered question + read Q&A card with zero unread nagging.
	qa1 := callUIMCP(t, proto, meta1, "data.log_qa", values.Map{
		"prompt":  "Why WAL mode?",
		"answer":  "## WAL\n\n- Concurrent readers alongside one writer",
		"details": "SQLite tuning",
		"page":    "qa",
		"lane":    lane1.Ref().ID,
	})
	q1Map := qa1["question"].(values.Map)
	q1Fields := q1Map["fields"].(values.Map)
	if q1Map["kind"] != data.KindQuestion || q1Fields["status"] != "answered" || qa1["cardId"] == "" {
		t.Fatalf("data.log_qa question = %+v", qa1)
	}
	qaPageMap := qa1["page"].(values.Map)
	qaPageID := qaPageMap["id"].(string)
	qaPageRec, qaRoot := decodeStoredPageRoot(t, store, qaPageID)
	if qaPageRec.IsUnread() || qaPageRec.Text("title") != "Q&A" || qaPageRec.Text("slug") != "qa" || qaPageRec.Bool("pinned") {
		t.Fatalf("qa page should be read and unpinned: unread=%v fields=%+v", qaPageRec.IsUnread(), qaPageRec.Fields)
	}
	qaCard := qaRoot.Find(qa1["cardId"].(string))
	if qaCard == nil || qaCard.Unread || qaCard.Facts["answered"] != true || qaCard.Facts["qa"] != true {
		t.Fatalf("qa card = %+v", qaCard)
	}
	// Task inherited from pane1 when CallContext.TaskID is empty.
	q1Rec, err := store.Get(data.Record{Kind: data.KindQuestion, ID: q1Map["id"].(string)}.Ref())
	if err != nil {
		t.Fatal(err)
	}
	if tr, _ := q1Rec.RefField("task"); tr.ID != task1.Ref().ID {
		t.Fatalf("qa1 task = %v, want %s", tr, task1.Ref().ID)
	}

	// Second log_qa to same "qa" page keeps page read and appends second card.
	qa2 := callUIMCP(t, proto, meta1, "data.log_qa", values.Map{
		"prompt": "How is undo stored?",
		"answer": "Change sets in SQLite.",
		"page":   "qa",
	})
	qaPageRec, qaRoot = decodeStoredPageRoot(t, store, qaPageID)
	if qaPageRec.IsUnread() || len(qaRoot.Children) != 2 || qa2["cardId"] == qa1["cardId"] {
		t.Fatalf("second qa page state: unread=%v children=%d", qaPageRec.IsUnread(), len(qaRoot.Children))
	}

	// log_qa without page creates question only and honors explicit CallContext.TaskID override.
	qaNoPage := callUIMCP(t, proto, serving.CallContext{PaneID: pane1.Ref().ID, TaskID: task2.Ref().ID}, "data.log_qa", values.Map{
		"prompt": "Standalone Q?",
		"answer": "Standalone A.",
	})
	if qaNoPage["page"] != nil || qaNoPage["cardId"] != nil {
		t.Fatalf("log_qa without page should omit page/cardId: %+v", qaNoPage)
	}
	qNoPageRec, _ := store.Get(data.Record{Kind: data.KindQuestion, ID: qaNoPage["question"].(values.Map)["id"].(string)}.Ref())
	if tr, _ := qNoPageRec.RefField("task"); tr.ID != task2.Ref().ID {
		t.Fatalf("CallContext.TaskID did not override pane task: got %v want %s", tr, task2.Ref().ID)
	}

	// 2. Create unread page on pane2 and open question on pane1 to test ui.list_pages ordering & filters.
	p2Page := callUIMCP(t, proto, meta2, "ui.create_page", values.Map{
		"title":    "Pane 2 Plan",
		"pageKind": "plan",
		"root":     values.Map{"kind": "text", "props": values.Map{"text": "plan"}},
	})
	callUIMCP(t, proto, meta1, "ui.ask", values.Map{
		"id":      "q-open",
		"title":   "Ship now?",
		"choices": []values.Map{{"id": "yes"}, {"id": "no"}},
	})

	// Global ui.list_pages (pane omitted even with meta1 CallContext!) returns all panes, unread first.
	global := callUIMCP(t, proto, meta1, "ui.list_pages", values.Map{})
	pages := global["pages"].([]any)
	if len(pages) != 3 {
		t.Fatalf("global ui.list_pages count = %d, want 3: %+v", len(pages), pages)
	}
	// First two are unread (decisions + pane2 plan), last is read Q&A page.
	if pages[0].(values.Map)["unread"] != true || pages[1].(values.Map)["unread"] != true || pages[2].(values.Map)["unread"] != false {
		t.Fatalf("global unread-first ordering broken: %+v", pages)
	}
	qaSummary := pages[2].(values.Map)
	qaQuestions := qaSummary["questions"].([]any)
	if len(qaQuestions) != 2 || qaQuestions[0].(values.Map)["answered"] != true || qaQuestions[1].(values.Map)["answered"] != true {
		t.Fatalf("qa page questions summary = %+v", qaQuestions)
	}

	// Scoped to pane1 + unreadOnly filter.
	unreadPane1 := callUIMCP(t, proto, meta2, "ui.list_pages", values.Map{"pane": pane1.Ref().ID, "unreadOnly": true})
	uPages := unreadPane1["pages"].([]any)
	if len(uPages) != 1 || uPages[0].(values.Map)["slug"] != "decisions" {
		t.Fatalf("pane1 unreadOnly = %+v", uPages)
	}
	askQuestions := uPages[0].(values.Map)["questions"].([]any)
	if len(askQuestions) != 1 || askQuestions[0].(values.Map)["cardId"] != "q-open" || askQuestions[0].(values.Map)["answered"] != false {
		t.Fatalf("questions page state = %+v", askQuestions)
	}

	// Filter by pageKind & includeArchived.
	if _, err := proto.Records().Writer().Archive(values.Ref{Kind: data.KindPage, ID: p2Page["id"].(string)}); err != nil {
		t.Fatal(err)
	}
	activePlans := callUIMCP(t, proto, meta1, "ui.list_pages", values.Map{"pageKind": "plan"})
	if len(activePlans["pages"].([]any)) != 0 {
		t.Fatalf("archived plan should be excluded: %+v", activePlans)
	}
	allPlans := callUIMCP(t, proto, meta1, "ui.list_pages", values.Map{"pageKind": "plan", "includeArchived": true})
	if len(allPlans["pages"].([]any)) != 1 {
		t.Fatalf("includeArchived plan should be returned: %+v", allPlans)
	}
}
