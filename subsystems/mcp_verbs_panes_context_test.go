package subsystems

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/actions"
	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/serving"
	"ofam.dev/mtm-next/subsystems/values"
)

type stubPhase2PaneCtrl struct {
	spawnErr error
	spawned  []PaneSpawnRequest
	snaps    map[string][]string
}

func (s *stubPhase2PaneCtrl) SpawnPane(_ context.Context, req PaneSpawnRequest) (PaneSpawnOutcome, error) {
	if s.spawnErr != nil {
		return PaneSpawnOutcome{}, s.spawnErr
	}
	s.spawned = append(s.spawned, req)
	return PaneSpawnOutcome{Command: req.Harness, Prompt: req.Prompt, OnDoneRegistered: !req.OnDone.Empty()}, nil
}

func (s *stubPhase2PaneCtrl) SnapshotPane(_ context.Context, paneID string, lines int) (PaneSnapshotData, error) {
	out := s.snaps[paneID]
	if lines > 0 && len(out) > lines {
		out = out[len(out)-lines:]
	}
	return PaneSnapshotData{Found: len(out) > 0, Lines: out, Cols: 120, Rows: 36}, nil
}

func (s *stubPhase2PaneCtrl) SendPane(_ context.Context, _, text string, enter bool) (int, error) {
	if enter {
		return len(text) + 1, nil
	}
	return len(text), nil
}

func (s *stubPhase2PaneCtrl) PaneStatus(_ context.Context, _ string) (PaneLiveInfo, error) {
	return PaneLiveInfo{Live: true, Cols: 120, Rows: 36}, nil
}

func (s *stubPhase2PaneCtrl) ClosePane(_ context.Context, _ string) error { return nil }

type stubPaneOpsBridge struct {
	searchReqs  []PaneSearchRequest
	searchRes   PaneSearchResult
	handoffReqs []PaneHandoffRequest
	handoffRes  PaneHandoffResult
}

func (s *stubPaneOpsBridge) SearchPanes(_ context.Context, req PaneSearchRequest) (PaneSearchResult, error) {
	s.searchReqs = append(s.searchReqs, req)
	return s.searchRes, nil
}

func (s *stubPaneOpsBridge) RefreshHandoff(_ context.Context, req PaneHandoffRequest) (PaneHandoffResult, error) {
	s.handoffReqs = append(s.handoffReqs, req)
	res := s.handoffRes
	if res.PaneID == "" {
		res.PaneID = req.PaneID
	}
	return res, nil
}

type stubAgentCatalogBridge struct {
	profilesQ []AgentProfilesQuery
	segmentsQ []AgentSegmentsQuery
	composeR  []AgentComposeRequest
}

func (s *stubAgentCatalogBridge) ListProfiles(_ context.Context, q AgentProfilesQuery) (AgentProfilesResult, error) {
	s.profilesQ = append(s.profilesQ, q)
	return AgentProfilesResult{
		Default:  "opus-implementer",
		Roles:    []string{"implementer", "reviewer"},
		Levels:   []string{"low", "high"},
		Profiles: []AgentProfileItem{{ID: "opus-implementer", Role: "implementer", Harness: "claude-opus"}},
	}, nil
}

func (s *stubAgentCatalogBridge) ListSegments(_ context.Context, q AgentSegmentsQuery) (AgentSegmentsResult, error) {
	s.segmentsQ = append(s.segmentsQ, q)
	return AgentSegmentsResult{
		Default:  "development",
		Segments: []PromptSegmentItem{{ID: "development", Kind: "type", ProfileID: "opus-implementer"}},
	}, nil
}

func (s *stubAgentCatalogBridge) ComposeDispatch(_ context.Context, req AgentComposeRequest) (AgentComposedDispatch, error) {
	s.composeR = append(s.composeR, req)
	return AgentComposedDispatch{
		SegmentID:     req.Segment,
		Tags:          req.Tags,
		Profile:       AgentProfileItem{ID: "opus-implementer", Harness: "claude-opus", ReasoningLevel: "high"},
		ProfileSource: req.Segment,
		Prompt:        "BRIDGE: " + req.Prompt,
	}, nil
}

type stubContextBridge struct {
	reqs []ContextExtractRequest
	res  ContextExtractResult
}

func (s *stubContextBridge) ExtractContext(_ context.Context, req ContextExtractRequest) (ContextExtractResult, error) {
	s.reqs = append(s.reqs, req)
	res := s.res
	res.Target = req.Target
	res.Pane = req.Pane
	res.Task = req.Task
	res.DryRun = req.DryRun
	return res, nil
}

type stubClosablePaneHost struct {
	live   map[string]bool
	closed []string
}

func (s *stubClosablePaneHost) PaneLive(id string) (bool, bool) {
	v, ok := s.live[id]
	return v, ok
}

func (s *stubClosablePaneHost) Close(id string) error {
	s.closed = append(s.closed, id)
	return nil
}

func newPhase2TestServing(t *testing.T, opts ...PrototypeOption) (*Prototype, *serving.Serving) {
	t.Helper()
	store, err := data.OpenTestDB(filepath.Join(t.TempDir(), "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	proto := NewPrototype(store, nil, opts...)
	cat := proto.catalog.Open()
	for _, spec := range paneAgentContextMCPPhase2VerbSpecs() {
		if _, err := cat.RegisterVerb(spec); err != nil {
			t.Fatalf("RegisterVerb(%s): %v", spec.ID, err)
		}
	}
	steps := proto.globalSteps()
	proto.registerPaneAgentContextMCPPhase2Steps(steps)
	act := actions.New(proto.catalog.Reader(), prototypeAppRoot{proto: proto}, steps)
	srv := serving.New(proto.catalog.Reader(), act, proto.records, proto.registry)
	return proto, srv
}

func callPhase2MCP(t *testing.T, srv *serving.Serving, meta serving.CallContext, name string, args values.Map) (values.Map, string) {
	t.Helper()
	payload, err := json.Marshal(values.Map{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": values.Map{"name": name, "arguments": args},
	})
	if err != nil {
		t.Fatal(err)
	}
	raw := srv.HandleJSONWithContext(context.Background(), meta, payload)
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
		msg := "tool error"
		if len(resp.Result.Content) > 0 {
			msg = resp.Result.Content[0].Text
		}
		return nil, msg
	}
	return resp.Result.Structured, ""
}

func mustCallPhase2MCP(t *testing.T, srv *serving.Serving, meta serving.CallContext, name string, args values.Map) values.Map {
	t.Helper()
	res, errMsg := callPhase2MCP(t, srv, meta, name, args)
	if errMsg != "" {
		t.Fatalf("%s failed unexpectedly: %s", name, errMsg)
	}
	return res
}

func TestPaneAgentContextMCPPhase2VerbSpecsAndRegistration(t *testing.T) {
	t.Parallel()
	proto, srv := newPhase2TestServing(t)
	specs := paneAgentContextMCPPhase2VerbSpecs()
	steps := map[string]func(values.RunState, values.Args) values.RunState{}
	proto.registerPaneAgentContextMCPPhase2Steps(steps)

	want := []string{
		"pane.search", "pane.handoff.refresh", "pane.rotate",
		"agent.profiles", "agent.segments", "agent.compose",
		"context.official", "context.project", "context.add_official", "context.extract", "data.extract",
	}
	if len(specs) != len(want) || len(steps) != len(want) {
		t.Fatalf("specs=%d steps=%d, want %d", len(specs), len(steps), len(want))
	}
	specByID := map[string]values.VerbSpec{}
	for _, s := range specs {
		specByID[s.ID] = s
	}
	for _, id := range want {
		if _, ok := specByID[id]; !ok {
			t.Errorf("missing VerbSpec %q", id)
		}
		if steps[id] == nil {
			t.Errorf("missing step handler %q", id)
		}
	}

	// Verify tools/list advertises every registered tool.
	raw := srv.HandleJSONWithContext(context.Background(), serving.CallContext{}, []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	var listResp struct {
		Result struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &listResp); err != nil {
		t.Fatalf("tools/list decode: %v", err)
	}
	listed := map[string]bool{}
	for _, tool := range listResp.Result.Tools {
		listed[tool.Name] = true
	}
	for _, id := range want {
		if !listed[id] {
			t.Errorf("tools/list missing %q", id)
		}
	}
}

func TestPaneAgentContextMCPPhase2PaneTools(t *testing.T) {
	t.Parallel()

	t.Run("fallback records search, handoff refresh, and rotate", func(t *testing.T) {
		t.Parallel()
		ctrl := &stubPhase2PaneCtrl{snaps: map[string][]string{}}
		proto, srv := newPhase2TestServing(t, WithPaneControl(ctrl))

		proj, err := proto.records.Create("task", values.Map{"title": "Alpha Project"})
		if err != nil {
			t.Fatal(err)
		}
		pane, err := proto.records.Create("pane", values.Map{
			"title": "Build Worker", "harness": "claude-opus", "cwd": "/tmp/alpha", "task": proj.Ref(),
		})
		if err != nil {
			t.Fatal(err)
		}
		ctrl.snaps[pane.Ref().ID] = []string{"compiling package subsystems", "NEEDLE_SCROLLBACK_TOKEN"}
		if _, err := proto.records.Create("note", values.Map{"title": "Investigation", "body": "FOUND_IN_NOTE", "pane": pane.Ref()}); err != nil {
			t.Fatal(err)
		}
		openLane, err := proto.records.Create("lane", values.Map{"title": "Active lane", "laneStatus": "running"})
		if err != nil {
			t.Fatal(err)
		}
		doneLane, err := proto.records.Create("lane", values.Map{"title": "Finished lane", "laneStatus": "done"})
		if err != nil {
			t.Fatal(err)
		}
		_, _ = proto.records.RelateEdge(openLane.Ref(), data.RelClaim, pane.Ref(), "test")
		_, _ = proto.records.RelateEdge(doneLane.Ref(), data.RelClaim, pane.Ref(), "test")

		// pane.search finds note content and live scrollback.
		noteSearch := mustCallPhase2MCP(t, srv, serving.CallContext{}, "pane.search", values.Map{"query": "FOUND_IN_NOTE", "source": "records"})
		if noteSearch["total"] != float64(1) {
			t.Fatalf("pane.search(records) = %+v", noteSearch)
		}
		scrollSearch := mustCallPhase2MCP(t, srv, serving.CallContext{}, "pane.search", values.Map{"query": "NEEDLE_SCROLLBACK", "source": "scrollback"})
		if scrollSearch["total"] != float64(1) {
			t.Fatalf("pane.search(scrollback) = %+v", scrollSearch)
		}
		if _, errMsg := callPhase2MCP(t, srv, serving.CallContext{}, "pane.search", values.Map{"source": "bogus"}); errMsg == "" {
			t.Fatalf("pane.search(bogus source) expected error")
		}
		if _, errMsg := callPhase2MCP(t, srv, serving.CallContext{}, "pane.search", values.Map{"mode": "bogus"}); errMsg == "" {
			t.Fatalf("pane.search(bogus mode) expected error")
		}
		badRegex := mustCallPhase2MCP(t, srv, serving.CallContext{}, "pane.search", values.Map{"query": "[unclosed", "mode": "regex"})
		if badRegex["filterErr"] == nil || badRegex["filterErr"] == "" {
			t.Fatalf("pane.search(bad regex) expected filterErr: %+v", badRegex)
		}

		// pane.handoff.refresh creates baseline doc then reuses it.
		h1 := mustCallPhase2MCP(t, srv, serving.CallContext{}, "pane.handoff.refresh", values.Map{"pane": pane.Ref().ID})
		if h1["refreshed"] != true || h1["document"] == nil {
			t.Fatalf("pane.handoff.refresh #1 = %+v", h1)
		}
		docID := h1["document"].(values.Map)["id"].(string)
		h2 := mustCallPhase2MCP(t, srv, serving.CallContext{}, "pane.handoff.refresh", values.Map{"pane": pane.Ref().ID})
		if h2["refreshed"] != false || h2["document"].(values.Map)["id"] != docID {
			t.Fatalf("pane.handoff.refresh #2 = %+v", h2)
		}

		// pane.rotate deprecates old pane, spawns successor, links continues + handoff + open lane only.
		rot := mustCallPhase2MCP(t, srv, serving.CallContext{PaneID: pane.Ref().ID}, "pane.rotate", values.Map{
			"pane": pane.Ref().ID, "prompt": "Focus on tests",
		})
		oldMap := rot["oldPane"].(values.Map)
		if oldMap["fields"].(values.Map)["paneState"] != data.PaneStateDeprecated {
			t.Fatalf("old pane not deprecated: %+v", oldMap)
		}
		newPane := rot["newPane"].(values.Map)
		newID := newPane["id"].(string)
		if newID == "" || newID == pane.Ref().ID {
			t.Fatalf("invalid successor pane: %+v", newPane)
		}
		if fields := newPane["fields"].(values.Map); fields["parentPane"] != nil || fields["paneKind"] != nil {
			t.Fatalf("successor should be top-level: %+v", fields)
		}
		if !strings.Contains(rot["prompt"].(string), "Focus on tests") || rot["continues"] == nil || rot["handoffRelation"] == nil {
			t.Fatalf("pane.rotate missing prompt/relations: %+v", rot)
		}
		claims, err := proto.records.RelatedEdges(values.Ref{Kind: data.KindPane, ID: newID}, data.RelClaim, data.DirectionIncoming)
		if err != nil {
			t.Fatal(err)
		}
		if rels, _ := claims["relations"].([]data.Relation); len(rels) != 1 || rels[0].From.ID != openLane.Ref().ID {
			t.Fatalf("successor pane claims = %+v, want only openLane %s", rels, openLane.Ref().ID)
		}
	})

	t.Run("injected PaneOpsBridge and rotate rollback on spawn failure", func(t *testing.T) {
		t.Parallel()
		ctrl := &stubPhase2PaneCtrl{}
		bridge := &stubPaneOpsBridge{
			searchRes: PaneSearchResult{
				Query: "q", Source: "all", MatchMode: "substring", Total: 1,
				Results: []PaneSearchMatch{{PaneID: "p-1", Title: "Bridge Pane", Score: 1000, MatchCount: 1}},
			},
			handoffRes: PaneHandoffResult{
				Path: "/tmp/handoff.md", Refreshed: true, Summarized: true,
			},
		}
		proto, srv := newPhase2TestServing(t, WithPaneControl(ctrl), WithPaneOpsBridge(bridge))
		doc, _ := proto.records.Create("document", values.Map{"title": "Handoff Doc", "filePath": "/tmp/handoff.md"})
		bridge.handoffRes.DocumentID = doc.Ref().ID
		bridge.handoffRes.Document = mcpRecord(doc)

		res := mustCallPhase2MCP(t, srv, serving.CallContext{}, "pane.search", values.Map{"query": "q", "limit": 5})
		if len(bridge.searchReqs) != 1 || bridge.searchReqs[0].Limit != 5 || res["total"] != float64(1) {
			t.Fatalf("bridge pane.search = %+v reqs=%+v", res, bridge.searchReqs)
		}

		pane, _ := proto.records.Create("pane", values.Map{"title": "Live Pane", "harness": "zsh"})
		hRes := mustCallPhase2MCP(t, srv, serving.CallContext{AgentID: "neon"}, "pane.handoff.refresh", values.Map{"pane": pane.Ref().ID})
		if len(bridge.handoffReqs) != 1 || bridge.handoffReqs[0].Mode != PaneHandoffIfStale || hRes["summarized"] != true {
			t.Fatalf("bridge pane.handoff.refresh = %+v reqs=%+v", hRes, bridge.handoffReqs)
		}

		// Force spawn failure: pane.rotate rolls back deprecated state.
		ctrl.spawnErr = errors.New("pty limit reached")
		_, errMsg := callPhase2MCP(t, srv, serving.CallContext{}, "pane.rotate", values.Map{"pane": pane.Ref().ID, "noRefresh": true})
		if !strings.Contains(errMsg, "pty limit reached") {
			t.Fatalf("expected spawn error, got %q", errMsg)
		}
		if len(bridge.handoffReqs) != 2 || bridge.handoffReqs[1].Mode != PaneHandoffEnsure {
			t.Fatalf("expected PaneHandoffEnsure with noRefresh=true, got %+v", bridge.handoffReqs)
		}
		reloaded, _ := proto.records.Load(pane.Ref())
		if reloaded.Field(data.FieldPaneState).DisplayText() != "" {
			t.Fatalf("expected rollback of paneState, got %q", reloaded.Field(data.FieldPaneState).DisplayText())
		}
	})
}

func TestPaneAgentContextMCPPhase2AgentCatalogTools(t *testing.T) {
	t.Parallel()

	t.Run("fallback reads agent.profile and prompt.segment records", func(t *testing.T) {
		t.Parallel()
		proto, srv := newPhase2TestServing(t)
		_, err := proto.records.CreateWithOptions(records.CreateSpec{
			Kind: "agent.profile", ID: "opus-impl",
			Fields: values.Map{
				"name": "Opus Implementer", "role": "implementer", "harness": "claude-opus",
				"reasoningLevel": "medium", "systemPrompt": "Be thorough.", "promptPrefix": "[PREFIX]",
				"default": true,
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		_, err = proto.records.CreateWithOptions(records.CreateSpec{
			Kind: "agent.profile", ID: "retired-prof",
			Fields: values.Map{"name": "Retired", "role": "reviewer", "disabled": true},
		})
		if err != nil {
			t.Fatal(err)
		}
		_, err = proto.records.CreateWithOptions(records.CreateSpec{
			Kind: "prompt.segment", ID: "code_change",
			Fields: values.Map{
				"name": "Code Change", "kind": "type", "profileId": "opus-impl",
				"instructions": "Write clean Go.", "promptTemplate": "Task ({{segment}}): {{prompt}}",
				"default": true,
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		_, err = proto.records.CreateWithOptions(records.CreateSpec{
			Kind: "prompt.segment", ID: "deep",
			Fields: values.Map{
				"name": "Deep", "kind": "tweak", "reasoningLevel": "xhigh",
				"instructions": "Verify edge cases.", "budgetHint": "large",
			},
		})
		if err != nil {
			t.Fatal(err)
		}

		profs := mustCallPhase2MCP(t, srv, serving.CallContext{}, "agent.profiles", values.Map{})
		if list, _ := profs["profiles"].([]any); len(list) != 1 || profs["default"] != "opus-impl" {
			t.Fatalf("agent.profiles = %+v", profs)
		}
		allProfs := mustCallPhase2MCP(t, srv, serving.CallContext{}, "agent.profiles", values.Map{"includeDisabled": true})
		if list, _ := allProfs["profiles"].([]any); len(list) != 2 {
			t.Fatalf("agent.profiles(includeDisabled) = %+v", allProfs)
		}
		if _, errMsg := callPhase2MCP(t, srv, serving.CallContext{}, "agent.profiles", values.Map{"id": "missing"}); errMsg == "" {
			t.Fatalf("expected error for unknown profile id")
		}

		segs := mustCallPhase2MCP(t, srv, serving.CallContext{}, "agent.segments", values.Map{})
		if list, _ := segs["segments"].([]any); len(list) != 2 || list[0].(values.Map)["id"] != "code_change" {
			t.Fatalf("agent.segments = %+v", segs)
		}
		tweaks := mustCallPhase2MCP(t, srv, serving.CallContext{}, "agent.segments", values.Map{"kind": "tweak"})
		if list, _ := tweaks["segments"].([]any); len(list) != 1 || list[0].(values.Map)["id"] != "deep" {
			t.Fatalf("agent.segments(tweak) = %+v", tweaks)
		}

		comp := mustCallPhase2MCP(t, srv, serving.CallContext{}, "agent.compose", values.Map{
			"segment": "code_change", "tags": []string{"deep", "nonexistent"}, "prompt": "Ship Phase 2",
		})
		prof := comp["profile"].(values.Map)
		if prof["reasoningLevel"] != "xhigh" || comp["budgetHint"] != "large" || comp["systemPrompt"] != "Be thorough." {
			t.Fatalf("agent.compose = %+v", comp)
		}
		if !strings.Contains(comp["prompt"].(string), "[PREFIX]") || !strings.Contains(comp["prompt"].(string), "Task (code_change): Ship Phase 2") {
			t.Fatalf("agent.compose prompt = %q", comp["prompt"])
		}
		if warns, _ := comp["warnings"].([]any); len(warns) != 1 {
			t.Fatalf("expected 1 warning for unknown tag, got %+v", comp["warnings"])
		}
	})

	t.Run("injected AgentCatalogBridge", func(t *testing.T) {
		t.Parallel()
		bridge := &stubAgentCatalogBridge{}
		_, srv := newPhase2TestServing(t, WithAgentCatalogBridge(bridge))

		pRes := mustCallPhase2MCP(t, srv, serving.CallContext{}, "agent.profiles", values.Map{"role": "implementer"})
		if len(bridge.profilesQ) != 1 || bridge.profilesQ[0].Role != "implementer" || pRes["default"] != "opus-implementer" {
			t.Fatalf("bridge agent.profiles = %+v", pRes)
		}
		sRes := mustCallPhase2MCP(t, srv, serving.CallContext{}, "agent.segments", values.Map{"kind": "type"})
		if len(bridge.segmentsQ) != 1 || bridge.segmentsQ[0].Kind != "type" || sRes["default"] != "development" {
			t.Fatalf("bridge agent.segments = %+v", sRes)
		}
		cRes := mustCallPhase2MCP(t, srv, serving.CallContext{}, "agent.compose", values.Map{"segment": "development", "tags": []string{"deep"}, "prompt": "Hi"})
		if len(bridge.composeR) != 1 || cRes["prompt"] != "BRIDGE: Hi" {
			t.Fatalf("bridge agent.compose = %+v", cRes)
		}
	})
}

func TestPaneAgentContextMCPPhase2ContextTools(t *testing.T) {
	t.Parallel()

	t.Run("official, project, add_official, and fallback extract", func(t *testing.T) {
		t.Parallel()
		ctrl := &stubPhase2PaneCtrl{snaps: map[string][]string{}}
		proto, srv := newPhase2TestServing(t, WithPaneControl(ctrl))

		proj, err := proto.records.Create("task", values.Map{"title": "Root Proj", "defaultDir": "/tmp/root-proj"})
		if err != nil {
			t.Fatal(err)
		}
		child, err := proto.records.Create("task", values.Map{"title": "Subtask", "parent": proj.Ref()})
		if err != nil {
			t.Fatal(err)
		}
		pane, err := proto.records.Create("pane", values.Map{"title": "Dev Pane", "task": child.Ref()})
		if err != nil {
			t.Fatal(err)
		}
		meta := serving.CallContext{PaneID: pane.Ref().ID, TaskID: child.Ref().ID}

		// context.add_official resolves leaf task to root project and deduplicates.
		added := mustCallPhase2MCP(t, srv, meta, "context.add_official", values.Map{
			"value": "https://docs.google.com/document/d/abc123", "title": "Architecture Spec", "notes": "Primary design",
		})
		if added["projectId"] != proj.Ref().ID || added["deduplicated"] != nil {
			t.Fatalf("context.add_official #1 = %+v", added)
		}
		ctxRec := added["context"].(values.Map)
		if ctxRec["kind"] != "link" {
			t.Fatalf("context.add_official created %v, want link", ctxRec["kind"])
		}
		ctxID := ctxRec["id"].(string)
		ctxRef := values.Ref{Kind: "link", ID: ctxID}
		tags, err := proto.reader.Related(ctxRef, "tag")
		if err != nil || len(tags) != 1 || tags[0].Ref().ID != "context" {
			t.Fatalf("curated tags = %+v, err=%v", tags, err)
		}

		dup := mustCallPhase2MCP(t, srv, meta, "context.add_official", values.Map{
			"value": "https://docs.google.com/document/d/abc123/",
		})
		if dup["deduplicated"] != true || dup["context"].(values.Map)["id"] != ctxID {
			t.Fatalf("context.add_official #2 (dedupe) = %+v", dup)
		}

		// context.project returns official, worktrees, markdown, and optional all.
		projCtx := mustCallPhase2MCP(t, srv, serving.CallContext{PaneID: pane.Ref().ID}, "context.project", values.Map{"includeAll": true})
		if projCtx["projectId"] != proj.Ref().ID {
			t.Fatalf("context.project projectId = %+v", projCtx)
		}
		if off, _ := projCtx["official"].([]any); len(off) != 1 {
			t.Fatalf("context.project official = %+v", projCtx["official"])
		}
		if wts, _ := projCtx["worktrees"].([]any); len(wts) != 1 {
			t.Fatalf("context.project worktrees = %+v", projCtx["worktrees"])
		}
		if md, _ := projCtx["markdown"].(string); !strings.Contains(md, "Architecture Spec") {
			t.Fatalf("context.project markdown = %q", md)
		}

		// context.official demotes and updates notes/pinned.
		demoted := mustCallPhase2MCP(t, srv, meta, "context.official", values.Map{
			"id": ctxID, "official": false, "pinned": false, "notes": "Superseded",
		})
		demFields := demoted["context"].(values.Map)["fields"].(values.Map)
		if demFields["pinStatus"] != "unpinned" || demFields["notes"] != "Superseded" {
			t.Fatalf("context.official = %+v", demoted)
		}

		tags, err = proto.reader.Related(ctxRef, "tag")
		if err != nil || len(tags) != 0 {
			t.Fatalf("curated tags after demotion = %+v, err=%v", tags, err)
		}

		// context.extract fallback over dryRun, file, and pane record with live snapshot.
		dry := mustCallPhase2MCP(t, srv, meta, "context.extract", values.Map{
			"target": "Check https://example.test/pr/1 and ofam/mtm-next#42", "dryRun": true,
		})
		if dry["found"] != float64(2) || dry["created"] != float64(0) {
			t.Fatalf("context.extract(dryRun) = %+v", dry)
		}
		tmpFile := filepath.Join(t.TempDir(), "notes.txt")
		if err := os.WriteFile(tmpFile, []byte("See https://example.test/spec and ofam/mtm-next#99"), 0o600); err != nil {
			t.Fatal(err)
		}
		fromFile := mustCallPhase2MCP(t, srv, meta, "context.extract", values.Map{"target": tmpFile})
		if fromFile["targetKind"] != "file" || fromFile["found"] != float64(2) || fromFile["created"] != float64(2) {
			t.Fatalf("context.extract(file) = %+v", fromFile)
		}
		// Second run on same file deduplicates (created == 0).
		fromFile2 := mustCallPhase2MCP(t, srv, meta, "context.extract", values.Map{"target": tmpFile})
		if fromFile2["created"] != float64(0) {
			t.Fatalf("context.extract(file #2) expected idempotent created=0: %+v", fromFile2)
		}
		// Extract from pane record including live snapshot.
		ctrl.snaps[pane.Ref().ID] = []string{"Opened https://example.test/from-screen"}
		fromPane := mustCallPhase2MCP(t, srv, meta, "context.extract", values.Map{"target": pane.Ref().String()})
		if fromPane["targetKind"] != "record" || fromPane["created"] != float64(1) {
			t.Fatalf("context.extract(pane) = %+v", fromPane)
		}
		if _, errMsg := callPhase2MCP(t, srv, meta, "context.extract", values.Map{"target": "clipboard"}); errMsg == "" {
			t.Fatalf("expected error for clipboard without ContextBridge")
		}
	})

	t.Run("injected ContextBridge", func(t *testing.T) {
		t.Parallel()
		bridge := &stubContextBridge{
			res: ContextExtractResult{
				TargetKind: "clipboard",
				Items:      []ContextExtractedItem{{Kind: "url", Value: "https://bridge.test", Rule: "url", Created: true}},
				Found:      1, Created: 1, Related: 1,
			},
		}
		_, srv := newPhase2TestServing(t, WithContextBridge(bridge))
		res := mustCallPhase2MCP(t, srv, serving.CallContext{PaneID: "p-9", TaskID: "t-9", AgentID: "fable"}, "context.extract", values.Map{
			"target": "clipboard",
		})
		if len(bridge.reqs) != 1 || bridge.reqs[0].Pane != "p-9" || bridge.reqs[0].ActorID != "fable" || res["found"] != float64(1) {
			t.Fatalf("bridge context.extract = %+v reqs=%+v", res, bridge.reqs)
		}
	})
}

func TestPaneAgentContextMCPPhase2BridgePreservesPaneHost(t *testing.T) {
	t.Parallel()
	host := &stubClosablePaneHost{live: map[string]bool{"p-live": true}}
	proto, _ := newPhase2TestServing(t,
		WithPaneHost(host),
		WithPaneOpsBridge(&stubPaneOpsBridge{}),
		WithAgentCatalogBridge(&stubAgentCatalogBridge{}),
		WithContextBridge(&stubContextBridge{}),
	)
	if proto.paneOpsBridge() == nil || proto.agentCatalogBridge() == nil || proto.contextBridge() == nil {
		t.Fatalf("expected all three bridges attached")
	}
	if state := values.PaneHostStateOf(proto.reader, "p-live"); state != values.PaneHostRunning {
		t.Fatalf("PaneHostState(p-live) = %v, want PaneHostRunning", state)
	}
	if proto.terminal == nil {
		t.Fatalf("expected closable terminal preserved")
	}
	if err := proto.terminal.Close("p-live"); err != nil || len(host.closed) != 1 {
		t.Fatalf("terminal.Close failed: err=%v closed=%v", err, host.closed)
	}

	// Without WithPaneHost, terminal stays nil and PaneHostState stays PaneHostUnobserved.
	noHostProto, _ := newPhase2TestServing(t, WithPaneOpsBridge(&stubPaneOpsBridge{}))
	if noHostProto.terminal != nil {
		t.Fatalf("expected terminal == nil when WithPaneHost omitted")
	}
	if state := values.PaneHostStateOf(noHostProto.reader, "p-live"); state != values.PaneHostUnobserved {
		t.Fatalf("PaneHostState without host = %v, want PaneHostUnobserved", state)
	}
}
