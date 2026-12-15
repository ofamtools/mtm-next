package subsystems

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/values"
)

var (
	standardAgentRoles      = []string{"orchestrator", "architect-reviewer", "implementer", "reviewer", "refiner", "researcher", "verifier", "qa", "custom"}
	standardReasoningLevels = []string{"low", "medium", "high", "xhigh", "inherit"}
	contextKindEnum         = []string{"url", "pr", "file", "doc", "gdoc", "sheet", "code", "ref", "issue", "commit", "branch", "repo", "error", "image", "command", "dir"}
	paneSearchSources       = []string{"all", "scrollback", "chat", "records"}
	paneSearchModes         = []string{"substring", "fuzzy", "regex"}
	fallbackURLRe           = regexp.MustCompile(`https?://[^\s<>"'` + "`" + `\)\]]+`)
	fallbackPRRe            = regexp.MustCompile(`\b[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+#[0-9]+\b`)
	contextLangStripRe      = regexp.MustCompile(`[^a-z0-9+#\-_.]`)
)

func (p *Prototype) registerPaneAgentContextMCPPhase2Steps(steps map[string]func(values.RunState, values.Args) values.RunState) {
	for id, fn := range map[string]func(values.RunState, values.Args) values.RunState{
		"pane.search": p.stepPaneSearch, "pane.handoff.refresh": p.stepPaneHandoffRefresh, "pane.rotate": p.stepPaneRotate,
		"agent.profiles": p.stepAgentProfiles, "agent.segments": p.stepAgentSegments, "agent.compose": p.stepAgentCompose,
		"context.official": p.stepContextOfficial, "context.project": p.stepContextProject, "context.add_official": p.stepContextAddOfficial, "context.extract": p.stepContextExtract, "data.extract": p.stepDataExtract,
	} {
		steps[id] = fn
	}
}

func paneAgentContextMCPPhase2VerbSpecs() []values.VerbSpec {
	v := func(id, desc string, params ...values.ParamSpec) values.VerbSpec {
		noun, method, _ := strings.Cut(id, ".")
		return values.VerbSpec{ID: id, NounKind: noun, Method: method, Description: desc, Params: params}
	}
	p := func(name, typ, desc string, req bool, enum ...string) values.ParamSpec {
		return values.ParamSpec{Name: name, Type: typ, Description: desc, Required: req, Enum: enum}
	}
	return []values.VerbSpec{
		v("pane.search", "Search across panes: metadata, live PTY scrollback, agent chat turns, pane-linked records, and transcripts.",
			p("query", "string", "search query (empty lists panes with recent excerpts)", false), p("source", "string", "restrict search to one source; default all", false, paneSearchSources...),
			p("mode", "string", "query match mode; default substring", false, paneSearchModes...), p("includeArchived", "bool", "also search archived panes", false),
			p("includeTranscripts", "bool", "include external session transcripts; default true", false), p("limit", "int", "maximum number of ranked panes (0 = unlimited)", false)),
		v("pane.handoff.refresh", "Bring a pane's rolling handoff document (pane --handoff--> document) up to date now.",
			p("pane", "string", "pane ID", true), p("by", "string", "agent ID on the change set", false)),
		v("pane.rotate", "Replace a pane with a fresh one: refresh handoff, deprecate it, spawn successor inheriting task/lanes/cwd, and link continues/handoff.",
			p("pane", "string", "ID of the pane to rotate out", true), p("harness", "string", "harness of the new pane", false), p("title", "string", "title of the new pane", false),
			p("prompt", "string", "extra continuation instruction", false), p("noRefresh", "bool", "skip summarizing handoff first", false), p("noLaunch", "bool", "create record without starting a PTY", false),
			p("cols", "int", "initial terminal columns", false), p("rows", "int", "initial terminal rows", false), p("onDone", "object", "optional pane.spawn onDone callback", false), p("by", "string", "agent ID on the change set", false)),
		v("agent.profiles", "List standard agent profiles (role, harness, provider, model, reasoning level, prompts); id returns one profile.",
			p("id", "string", "one profile ID", false), p("role", "string", "only profiles of this role", false), p("includeDisabled", "bool", "include disabled profiles", false)),
		v("agent.segments", "List prompt segments: base types by goal and composable tweaks.",
			p("id", "string", "one segment ID", false), p("kind", "string", "only this kind", false, "type", "tweak")),
		v("agent.compose", "Resolve a prompt segment plus tags over a raw prompt to a ComposedDispatch.",
			p("segment", "string", "segment ID (default: catalog default)", false), p("tags", "list", "tweak or type IDs layered in order", false), p("prompt", "string", "the raw prompt", false)),
		v("context.official", "Promote or demote a context record as official curated project context, optionally updating pinned and notes.",
			p("id", "string", "context record ID", true), p("official", "bool", "official flag; default true", false), p("pinned", "bool", "pinned on the Project Page", false),
			p("notes", "string", "why this context item matters", false), p("by", "string", "agent ID on the change set", false)),
		v("context.project", "List a project's official curated context items, optional full context, worktrees, and formatted Markdown.",
			p("project", "string", "project or task ID (walked to root)", false), p("pane", "string", "pane ID to resolve task's root project", false),
			p("includeAll", "bool", "also return all active project context items", false), p("includeMarkdown", "bool", "include Markdown; default true", false)),
		v("context.add_official", "Add or promote an official curated context item on a project so agents automatically receive it.",
			p("project", "string", "project or task ID (walked to root)", false), p("pane", "string", "pane ID to resolve task's root project", false), p("value", "string", "URL, Google Doc/Sheet URL, PR ref, file path, or code", true),
			p("title", "string", "display title", false), p("contextKind", "string", "context kind; inferred when omitted", false, contextKindEnum...), p("language", "string", "language tag for code", false),
			p("notes", "string", "why this context item matters", false), p("pinned", "bool", "pin on Project Page; default true", false), p("by", "string", "agent ID on the change set", false)),
		v("data.extract", "Preview or apply schema-driven content extraction", p("target", "string", "record ref kind:id", true), p("dryRun", "bool", "preview without writes; default true", false), p("depth", "int", "recursive depth 1 to 3; default 2", false), p("forceHydrate", "bool", "fetch even when fields are populated", false), p("selectedKeys", "list", "candidate keys; omitted selects all, empty selects none", false), p("tagContext", "bool", "tag applied records as context", false), p("task", "string", "active task", false), p("project", "string", "active project", false), p("pane", "string", "active pane", false), p("preview", "object", "apply a previously displayed preview", false), p("by", "string", "actor", false)),
		v("context.extract", "Run context extraction rules over a target (clipboard, record ref kind:id, file, directory, or text) and store deduplicated context records.",
			p("target", "string", "clipboard, record ref (kind:id), or file/dir path", true), p("pane", "string", "pane ID to relate results to", false),
			p("task", "string", "task ID to relate results to", false), p("dryRun", "bool", "report without writing", false), p("by", "string", "agent ID on the change set", false)),
	}
}

// --- Panes (3): pane.search, pane.handoff.refresh, pane.rotate ---------------

type paneSearchChunk struct {
	badge, label string
	weight       int
	lines        []string
}

func (p *Prototype) stepPaneSearch(rs values.RunState, args values.Args) values.RunState {
	src := cmp.Or(strings.ToLower(strings.TrimSpace(args.String("source", ""))), "all")
	if !slices.Contains(paneSearchSources, src) {
		return rs.Fail(fmt.Errorf("invalid source %q (want all, scrollback, chat, or records)", args.String("source", "")))
	}
	mode := cmp.Or(strings.ToLower(strings.TrimSpace(args.String("mode", ""))), "substring")
	if !slices.Contains(paneSearchModes, mode) {
		return rs.Fail(fmt.Errorf("invalid mode %q (want substring, fuzzy, or regex)", args.String("mode", "")))
	}
	req := PaneSearchRequest{
		Query: args.String("query", ""), Source: src, Mode: mode,
		IncludeArchived: args.Bool("includeArchived", false), IncludeTranscripts: args.Bool("includeTranscripts", true),
		Limit: max(0, args.Int("limit", 0)),
	}
	res, err := p.runPaneSearch(req)
	res.Results = nonNilSlice(res.Results)
	return rs.WithValue("", toValuesMap(res)).Fail(err)
}

func (p *Prototype) runPaneSearch(req PaneSearchRequest) (PaneSearchResult, error) {
	if bridge := p.paneOpsBridge(); bridge != nil {
		return bridge.SearchPanes(context.Background(), req)
	}
	panesSet, err := p.records.Query(values.QuerySpec{Kind: data.KindPane, IncludeArchived: req.IncludeArchived})
	if err != nil {
		return PaneSearchResult{}, err
	}
	tasksByID, linked := map[string]values.Record{}, map[string][]paneSearchChunk{}
	if taskSet, terr := p.records.Query(values.QuerySpec{Kind: data.KindTask, IncludeArchived: true}); terr == nil {
		for _, t := range taskSet.Items() {
			tasksByID[t.Ref().ID] = t
		}
	}
	if req.Source == "all" || req.Source == "records" {
		for _, pair := range []string{"question:qa", "ui.page:page", "context:context", "command:cmd", "note:note", "document:doc"} {
			kind, badge, _ := strings.Cut(pair, ":")
			if set, qerr := p.records.Query(values.QuerySpec{Kind: kind, IncludeArchived: req.IncludeArchived}); qerr == nil {
				for _, rec := range set.Items() {
					if pRef, ok := rec.Field("pane").AsRef(); ok && pRef.Kind == data.KindPane && pRef.ID != "" {
						if lines := collectRecordLines(rec); len(lines) > 0 {
							linked[pRef.ID] = append(linked[pRef.ID], paneSearchChunk{badge: badge, label: rec.Title(), weight: 600, lines: lines})
						}
					}
				}
			}
		}
	}
	matchFn, filterErr := compilePaneMatcher(req.Query, req.Mode)
	out := PaneSearchResult{Query: req.Query, Source: req.Source, MatchMode: req.Mode, FilterErr: filterErr, Results: []PaneSearchMatch{}}
	if filterErr != "" {
		return out, nil
	}
	emptyQuery, matched := strings.TrimSpace(req.Query) == "", []PaneSearchMatch{}
	for _, pane := range panesSet.Items() {
		paneID, title, taskTitle, projTitle := pane.Ref().ID, cmp.Or(strings.TrimSpace(pane.Title()), pane.Ref().ID), "", ""
		if tRef, ok := pane.Field("task").AsRef(); ok && tRef.ID != "" {
			if t, exists := tasksByID[tRef.ID]; exists {
				taskTitle, projTitle = t.Title(), t.Title()
				if p.store != nil {
					if root, ok := tasksByID[p.store.RootProjectID(tRef.ID)]; ok {
						projTitle = root.Title()
					}
				}
			}
		}
		var chunks []paneSearchChunk
		if req.Source == "all" || req.Source == "records" {
			if meta := slices.DeleteFunc([]string{title, projTitle, taskTitle, pane.Field("harness").DisplayText(), pane.Field("cwd").DisplayText(), pane.Field("command").DisplayText()}, func(s string) bool { return strings.TrimSpace(s) == "" }); len(meta) > 0 {
				chunks = append(chunks, paneSearchChunk{badge: "meta", label: title, weight: 1000, lines: meta})
			}
			chunks = append(chunks, linked[paneID]...)
		}
		if p.paneCtrl != nil && (req.Source == "all" || req.Source == "scrollback") {
			if snap, serr := p.paneCtrl.SnapshotPane(context.Background(), paneID, 0); serr == nil && snap.Found && len(snap.Lines) > 0 {
				chunks = append(chunks, paneSearchChunk{badge: "scrollback", label: "live", weight: 400, lines: snap.Lines})
			}
		}
		if m, ok := matchPaneChunks(pane, title, projTitle, taskTitle, chunks, matchFn, emptyQuery); ok {
			matched = append(matched, m)
		}
	}
	if !emptyQuery {
		slices.SortStableFunc(matched, func(a, b PaneSearchMatch) int { return cmp.Compare(b.Score, a.Score) })
	}
	out.Total = len(matched)
	if req.Limit > 0 && len(matched) > req.Limit {
		matched = matched[:req.Limit]
	}
	out.Results = matched
	return out, nil
}

func compilePaneMatcher(query, mode string) (func(string) bool, string) {
	q := strings.TrimSpace(query)
	if q == "" {
		return func(string) bool { return true }, ""
	}
	switch mode {
	case "regex":
		re, err := regexp.Compile("(?i)" + q)
		if err != nil {
			return nil, err.Error()
		}
		return re.MatchString, ""
	case "fuzzy":
		needle := []rune(strings.ToLower(q))
		return func(line string) bool {
			i := 0
			for _, r := range strings.ToLower(line) {
				if r == needle[i] {
					if i++; i == len(needle) {
						return true
					}
				}
			}
			return false
		}, ""
	default:
		lower := strings.ToLower(q)
		return func(line string) bool { return strings.Contains(strings.ToLower(line), lower) }, ""
	}
}

func matchPaneChunks(pane values.Record, title, project, taskTitle string, chunks []paneSearchChunk, match func(string) bool, emptyQuery bool) (PaneSearchMatch, bool) {
	var snippets []PaneSearchSnippet
	var badges []string
	seen, score, count := map[string]bool{}, 0, 0
	for _, ch := range chunks {
		for _, line := range ch.lines {
			if trimmed := strings.TrimSpace(line); trimmed != "" && match(trimmed) {
				count, score = count+1, max(score, ch.weight)
				if !seen[ch.badge] {
					seen[ch.badge], badges = true, append(badges, ch.badge)
				}
				if len(snippets) < 6 {
					snippets = append(snippets, PaneSearchSnippet{Badge: ch.badge, Label: ch.label, Line: trimmed, Score: ch.weight})
				}
				if emptyQuery && len(snippets) >= 2 {
					break
				}
			}
		}
	}
	if !emptyQuery && count == 0 {
		return PaneSearchMatch{}, false
	}
	if emptyQuery {
		count = 0
	}
	return PaneSearchMatch{PaneID: pane.Ref().ID, Title: title, Project: project, TaskTitle: taskTitle, Harness: pane.Field("harness").DisplayText(), Cwd: pane.Field("cwd").DisplayText(), RunStatus: pane.Field("runStatus").DisplayText(), Archived: pane.Field("archiveStatus").DisplayText() == "archived", Score: score, MatchCount: count, Badges: badges, Snippets: snippets}, true
}

func collectRecordLines(rec values.Record) []string {
	var out []string
	for _, key := range []string{"title", "summary", "prompt", "answer", "value", "command", "body", "notes", "filePath"} {
		for _, line := range strings.Split(rec.Field(key).DisplayText(), "\n") {
			if trimmed := strings.TrimSpace(line); trimmed != "" {
				out = append(out, trimmed)
			}
		}
	}
	return out
}

func (p *Prototype) stepPaneHandoffRefresh(rs values.RunState, args values.Args) values.RunState {
	paneID, err := resolvePaneRef(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	res, err := p.refreshPaneHandoff(paneID, callActorID(rs, args), PaneHandoffIfStale)
	return rs.WithValue("", toValuesMap(res)).Fail(err)
}

func (p *Prototype) refreshPaneHandoff(paneID, actor string, mode PaneHandoffMode) (PaneHandoffResult, error) {
	if bridge := p.paneOpsBridge(); bridge != nil {
		return bridge.RefreshHandoff(context.Background(), PaneHandoffRequest{PaneID: paneID, ActorID: actor, Mode: mode})
	}
	paneRef := values.Ref{Kind: data.KindPane, ID: paneID}
	paneRec, err := p.records.Load(paneRef)
	if err != nil {
		return PaneHandoffResult{}, err
	}
	if related, rerr := p.records.RelatedEdges(paneRef, data.RelHandoff, data.DirectionOutgoing); rerr == nil {
		recs, _ := related["records"].([]data.Record)
		for _, r := range recs {
			if r.Kind == data.KindDocument {
				if doc, derr := p.records.Load(values.Ref{Kind: data.KindDocument, ID: r.ID}); derr == nil {
					return PaneHandoffResult{PaneID: paneID, Document: mcpRecord(doc), DocumentID: doc.Ref().ID, Path: cmp.Or(doc.Field("filePath").DisplayText(), doc.Ref().String()), Notice: "no live handoff summarizer configured; returning existing handoff document"}, nil
				}
			}
		}
	}
	title := cmp.Or(paneRec.Title(), paneID)
	body := fmt.Sprintf("# Handoff: %s\n\n- Pane: `%s`\n- Harness: `%s`\n- Working directory: `%s`\n", title, paneID, paneRec.Field("harness").DisplayText(), paneRec.Field("cwd").DisplayText())
	if p.paneCtrl != nil {
		if snap, serr := p.paneCtrl.SnapshotPane(context.Background(), paneID, 40); serr == nil && snap.Found && len(snap.Lines) > 0 {
			body += "\n## Recent Screen\n\n```\n" + strings.Join(snap.Lines, "\n") + "\n```\n"
		}
	}
	docFields := values.Map{"title": "Handoff: " + title, "summary": "Rolling handoff document for pane " + paneID, "body": body, "pane": paneRef}
	if taskRef, ok := paneRec.Field("task").AsRef(); ok && taskRef.ID != "" {
		docFields["task"] = taskRef
	}
	doc, err := p.records.CreateWithOptions(records.CreateSpec{Kind: data.KindDocument, Fields: docFields, ActorID: actor})
	if err != nil {
		return PaneHandoffResult{}, err
	}
	if _, err := p.records.RelateEdge(paneRef, data.RelHandoff, doc.Ref(), actor); err != nil {
		return PaneHandoffResult{}, err
	}
	_, _ = p.records.PatchWithOptions(records.PatchSpec{Ref: paneRef, Fields: values.Map{data.FieldHandoffAt: time.Now().UTC().Format(data.TimeFormat)}, ActorID: actor})
	return PaneHandoffResult{PaneID: paneID, Document: mcpRecord(doc), DocumentID: doc.Ref().ID, Path: cmp.Or(doc.Field("filePath").DisplayText(), doc.Ref().String()), Refreshed: true, Notice: "created baseline handoff document without live summarizer"}, nil
}

func (p *Prototype) stepPaneRotate(rs values.RunState, args values.Args) values.RunState {
	oldID, err := resolvePaneRef(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	old, err := p.records.Load(values.Ref{Kind: data.KindPane, ID: oldID})
	if err != nil {
		return rs.Fail(err)
	}
	actor, mode := callActorID(rs, args), PaneHandoffIfStale
	if args.Bool("noRefresh", false) {
		mode = PaneHandoffEnsure
	}
	handoff, err := p.refreshPaneHandoff(oldID, actor, mode)
	if err != nil {
		return rs.Fail(err)
	}
	wasDeprecated := old.Field(data.FieldPaneState).DisplayText() == data.PaneStateDeprecated
	depOld, err := p.records.PatchWithOptions(records.PatchSpec{Ref: old.Ref(), Fields: values.Map{data.FieldPaneState: data.PaneStateDeprecated}, ActorID: actor})
	if err != nil {
		return rs.Fail(err)
	}
	lanes := p.openClaimingLanes(old.Ref())
	docID, _ := handoff.Document["id"].(string)
	docID = cmp.Or(strings.TrimSpace(handoff.DocumentID), strings.TrimSpace(docID))
	prompt := buildRotatePrompt(old, cmp.Or(strings.TrimSpace(handoff.Path), docID), args.String("prompt", ""))
	spawnArgs := values.Args{
		"title": cmp.Or(strings.TrimSpace(args.String("title", "")), old.Title()), "prompt": prompt,
		"harness": cmp.Or(strings.TrimSpace(args.String("harness", "")), old.Field("harness").DisplayText()),
		"cwd":     old.Field("cwd").DisplayText(), "noLaunch": args.Bool("noLaunch", false), "by": actor,
		"cols": args.Int("cols", 0), "rows": args.Int("rows", 0), "onDone": args["onDone"],
		"topLevel": true,
	}
	if taskRef, ok := old.Field("task").AsRef(); ok && taskRef.ID != "" {
		spawnArgs["task"] = taskRef.ID
	}
	if len(lanes) > 0 {
		spawnArgs["lane"] = lanes[0].ID
	}
	spawnState := p.stepPaneSpawn(rs, spawnArgs)
	spawnVal, _ := spawnState.Value("$prev")
	spawnMap, _ := spawnVal.(values.Map)
	newPaneMap, _ := spawnMap["pane"].(values.Map)
	newPaneID, _ := newPaneMap["id"].(string)
	if newPaneID == "" {
		if !wasDeprecated {
			_, _ = p.records.PatchWithOptions(records.PatchSpec{Ref: old.Ref(), Fields: values.Map{data.FieldPaneState: ""}, ActorID: actor})
		}
		return rs.Fail(cmp.Or(spawnState.Err(), errors.New("pane.rotate: failed to create replacement pane")))
	}
	newRef := values.Ref{Kind: data.KindPane, ID: newPaneID}
	for _, lane := range lanes[min(1, len(lanes)):] {
		_, _ = p.records.RelateEdge(lane, data.RelClaim, newRef, actor)
	}
	contRes, err := p.records.RelateEdge(newRef, data.RelContinues, old.Ref(), actor)
	if err != nil {
		return rs.Fail(err)
	}
	out := values.Map{"oldPane": mcpRecord(depOld), "newPane": newPaneMap, "handoff": toValuesMap(handoff), "prompt": prompt, "spawn": spawnMap, "continues": contRes["relation"]}
	if docID != "" {
		docRes, err := p.records.RelateEdge(newRef, data.RelHandoff, values.Ref{Kind: data.KindDocument, ID: docID}, actor)
		if err != nil {
			return rs.Fail(err)
		}
		out["handoffRelation"] = docRes["relation"]
	}
	return rs.WithValue("", out).Fail(spawnState.Err())
}

func (p *Prototype) openClaimingLanes(paneRef values.Ref) (open []values.Ref) {
	if related, err := p.records.RelatedEdges(paneRef, data.RelClaim, data.DirectionIncoming); err == nil {
		if recs, ok := related["records"].([]data.Record); ok {
			for _, rec := range recs {
				if rec.Kind == data.KindLane && data.LaneProgressOf(rec).IsOpen() {
					open = append(open, values.Ref{Kind: data.KindLane, ID: rec.ID})
				}
			}
		}
	}
	return open
}

func buildRotatePrompt(old values.Record, handoffPath, extra string) string {
	titlePart := pickIf(strings.TrimSpace(old.Title()) != "", fmt.Sprintf(" (%q)", strings.TrimSpace(old.Title())))
	msg := fmt.Sprintf("You are continuing the work of pane %s%s, which has been retired. Read its handoff document first: %s . It holds the goal, the current state, the decisions made and the next steps. Then carry on from its next steps; ask only if the handoff leaves something undecided.", old.Ref().ID, titlePart, handoffPath)
	return msg + pickIf(strings.TrimSpace(extra) != "", "\n\n"+strings.TrimSpace(extra))
}

// --- Agent Catalogs (3): agent.profiles, agent.segments, agent.compose -------

func (p *Prototype) stepAgentProfiles(rs values.RunState, args values.Args) values.RunState {
	q := AgentProfilesQuery{ID: strings.TrimSpace(args.String("id", "")), Role: strings.TrimSpace(args.String("role", "")), IncludeDisabled: args.Bool("includeDisabled", false)}
	if bridge := p.agentCatalogBridge(); bridge != nil {
		res, err := bridge.ListProfiles(context.Background(), q)
		res.Profiles = nonNilSlice(res.Profiles)
		return rs.WithValue("", toValuesMap(res)).Fail(err)
	}
	profiles, defaultID, err := p.loadAgentProfileRecords()
	if err != nil {
		return rs.Fail(err)
	}
	res := AgentProfilesResult{Default: defaultID, Roles: slices.Clone(standardAgentRoles), Levels: slices.Clone(standardReasoningLevels), Profiles: []AgentProfileItem{}}
	if q.ID != "" {
		item, ok := profiles[q.ID]
		if !ok {
			return rs.Fail(fmt.Errorf("unknown agent profile %q", q.ID))
		}
		res.Profiles = []AgentProfileItem{item}
		return rs.WithValue("", toValuesMap(res))
	}
	for _, item := range profiles {
		if (!item.Disabled || q.IncludeDisabled) && (q.Role == "" || item.Role == q.Role) {
			res.Profiles = append(res.Profiles, item)
		}
	}
	slices.SortFunc(res.Profiles, func(a, b AgentProfileItem) int { return cmp.Compare(a.ID, b.ID) })
	return rs.WithValue("", toValuesMap(res))
}

func (p *Prototype) stepAgentSegments(rs values.RunState, args values.Args) values.RunState {
	q := AgentSegmentsQuery{ID: strings.TrimSpace(args.String("id", "")), Kind: strings.TrimSpace(args.String("kind", ""))}
	if bridge := p.agentCatalogBridge(); bridge != nil {
		res, err := bridge.ListSegments(context.Background(), q)
		res.Segments = nonNilSlice(res.Segments)
		return rs.WithValue("", toValuesMap(res)).Fail(err)
	}
	segments, defaultID, err := p.loadPromptSegmentRecords()
	if err != nil {
		return rs.Fail(err)
	}
	res := AgentSegmentsResult{Default: defaultID, Segments: []PromptSegmentItem{}}
	if q.ID != "" {
		item, ok := segments[q.ID]
		if !ok {
			return rs.Fail(fmt.Errorf("unknown prompt segment %q", q.ID))
		}
		res.Segments = []PromptSegmentItem{item}
		return rs.WithValue("", toValuesMap(res))
	}
	for _, item := range segments {
		if !item.Disabled && (q.Kind == "" || item.Kind == q.Kind) {
			res.Segments = append(res.Segments, item)
		}
	}
	rank := map[string]int{"tweak": 1}
	slices.SortFunc(res.Segments, func(a, b PromptSegmentItem) int {
		return cmp.Or(cmp.Compare(rank[a.Kind], rank[b.Kind]), cmp.Compare(a.ID, b.ID))
	})
	return rs.WithValue("", toValuesMap(res))
}

func (p *Prototype) stepAgentCompose(rs values.RunState, args values.Args) values.RunState {
	req := AgentComposeRequest{Segment: strings.TrimSpace(args.String("segment", "")), Tags: stringListArg(args, "tags"), Prompt: args.String("prompt", "")}
	if bridge := p.agentCatalogBridge(); bridge != nil {
		res, err := bridge.ComposeDispatch(context.Background(), req)
		return rs.WithValue("", toValuesMap(res)).Fail(err)
	}
	profiles, defProf, err := p.loadAgentProfileRecords()
	if err != nil {
		return rs.Fail(err)
	}
	segments, defSeg, err := p.loadPromptSegmentRecords()
	return rs.WithValue("", toValuesMap(composeAgentFromRecords(req, segments, defSeg, profiles, defProf))).Fail(err)
}

func (p *Prototype) loadAgentProfileRecords() (map[string]AgentProfileItem, string, error) {
	set, err := p.reader.Query(values.QuerySpec{Kind: "agent.profile"})
	if err != nil {
		return nil, "", err
	}
	out, defaultID := make(map[string]AgentProfileItem, set.Len()), ""
	for _, rec := range set.Items() {
		item := AgentProfileItem{
			ID: rec.Ref().ID, Name: rec.Field("name").DisplayText(), Role: recordRefOrText(rec, "role"), Harness: recordRefOrText(rec, "harness"),
			Provider: rec.Field("provider").DisplayText(), Model: recordRefOrText(rec, "model"), ReasoningLevel: rec.Field("reasoningLevel").DisplayText(),
			SystemPrompt: rec.Field("systemPrompt").DisplayText(), PromptPrefix: rec.Field("promptPrefix").DisplayText(), PromptSuffix: rec.Field("promptSuffix").DisplayText(),
			Tags: stringListArg(values.Args{"t": rec.Field("tags").Value}, "t"), DefaultCwd: rec.Field("defaultCwd").DisplayText(),
			Notes: rec.Field("notes").DisplayText(), Disabled: recordBool(rec, "disabled"), BuiltIn: recordBool(rec, "builtIn"),
		}
		if recordBool(rec, "default") {
			defaultID = item.ID
		}
		out[item.ID] = item
	}
	return out, defaultID, nil
}

func (p *Prototype) loadPromptSegmentRecords() (map[string]PromptSegmentItem, string, error) {
	set, err := p.reader.Query(values.QuerySpec{Kind: "prompt.segment"})
	if err != nil {
		return nil, "", err
	}
	out, defaultID := make(map[string]PromptSegmentItem, set.Len()), ""
	for _, rec := range set.Items() {
		item := PromptSegmentItem{
			ID: rec.Ref().ID, Name: rec.Field("name").DisplayText(), Kind: cmp.Or(rec.Field("kind").DisplayText(), "type"),
			Goal: rec.Field("goal").DisplayText(), ProfileID: recordRefOrText(rec, "profileId"), Harness: recordRefOrText(rec, "harness"),
			Model: rec.Field("model").DisplayText(), ReasoningLevel: rec.Field("reasoningLevel").DisplayText(), Instructions: rec.Field("instructions").DisplayText(),
			PromptTemplate: rec.Field("promptTemplate").DisplayText(), BudgetHint: rec.Field("budgetHint").DisplayText(),
			Tags: stringListArg(values.Args{"t": rec.Field("tags").Value}, "t"), Disabled: recordBool(rec, "disabled"), BuiltIn: recordBool(rec, "builtIn"),
		}
		if recordBool(rec, "default") {
			defaultID = item.ID
		}
		out[item.ID] = item
	}
	return out, defaultID, nil
}

func composeAgentFromRecords(req AgentComposeRequest, segments map[string]PromptSegmentItem, defSeg string, profiles map[string]AgentProfileItem, defProf string) AgentComposedDispatch {
	var d AgentComposedDispatch
	segKey := cmp.Or(strings.TrimSpace(req.Segment), defSeg)
	seg, ok := segments[segKey]
	if !ok && segKey != "" {
		d.Warnings, seg = append(d.Warnings, fmt.Sprintf("unknown prompt segment %q", segKey)), segments[defSeg]
	}
	d.SegmentID = seg.ID
	if prof, has := profiles[defProf]; has && !prof.Disabled {
		d.Profile, d.ProfileSource = prof, "default"
	}
	layers, seen := []PromptSegmentItem{seg}, map[string]bool{seg.ID: true}
	for _, raw := range append(slices.Clone(seg.Tags), req.Tags...) {
		if id := strings.TrimSpace(raw); id != "" && !seen[id] {
			seen[id] = true
			if tag, exists := segments[id]; exists && !tag.Disabled {
				d.Tags, layers = append(d.Tags, id), append(layers, tag)
			} else {
				d.Warnings = append(d.Warnings, fmt.Sprintf("unknown prompt tag %q ignored", id))
			}
		}
	}
	var instructions []string
	for _, layer := range layers {
		if pid := strings.TrimSpace(layer.ProfileID); pid != "" {
			if prof, exists := profiles[pid]; exists && !prof.Disabled {
				d.Profile, d.ProfileSource = prof, layer.ID
			} else {
				d.Warnings = append(d.Warnings, fmt.Sprintf("%s: unknown agent profile %q kept %q", layer.ID, pid, d.Profile.ID))
			}
		}
	}
	for _, layer := range layers {
		d.Profile.Harness, d.Profile.Model = cmp.Or(layer.Harness, d.Profile.Harness), cmp.Or(layer.Model, d.Profile.Model)
		d.Profile.ReasoningLevel, d.BudgetHint = cmp.Or(layer.ReasoningLevel, d.Profile.ReasoningLevel), cmp.Or(layer.BudgetHint, d.BudgetHint)
		if s := strings.TrimSpace(layer.Instructions); s != "" {
			instructions = append(instructions, s)
		}
	}
	d.Instructions, d.SystemPrompt = strings.Join(instructions, "\n\n"), d.Profile.SystemPrompt
	body, lead := strings.TrimSpace(req.Prompt), d.Instructions
	if tmpl := strings.TrimSpace(seg.PromptTemplate); tmpl != "" {
		body = strings.TrimSpace(strings.NewReplacer("{{prompt}}", body, "{{instructions}}", d.Instructions, "{{segment}}", d.SegmentID, "{{tags}}", strings.Join(d.Tags, ", "), "{{budget}}", d.BudgetHint).Replace(tmpl))
		if strings.Contains(seg.PromptTemplate, "{{instructions}}") {
			lead = ""
		}
	}
	d.Prompt = strings.Join(slices.DeleteFunc([]string{d.Profile.PromptPrefix, lead, body, d.Profile.PromptSuffix}, func(s string) bool { return strings.TrimSpace(s) == "" }), "\n\n")
	return d
}

func recordRefOrText(rec values.Record, field string) string {
	if ref, ok := rec.Field(field).AsRef(); ok && ref.ID != "" {
		return ref.ID
	}
	return strings.TrimSpace(rec.Field(field).DisplayText())
}

func recordBool(rec values.Record, field string) bool {
	if b, ok := rec.Field(field).Value.(bool); ok {
		return b
	}
	return strings.EqualFold(strings.TrimSpace(rec.Field(field).DisplayText()), "true")
}

// --- Context (4): context.official, context.project, context.add_official, context.extract ---

func (p *Prototype) resolveContextProjectID(rs values.RunState, args values.Args) (string, error) {
	id := cmp.Or(strings.TrimPrefix(strings.TrimSpace(args.String("project", "")), data.KindTask+":"), callTaskID(rs, nil), p.inheritPaneTask(callPaneID(rs, args, "pane"), ""))
	if id == "" {
		return "", errors.New("project is required (or set MTM_TASK_ID / MTM_PANE_ID)")
	}
	if p.store != nil {
		return p.store.RootProjectID(id), nil
	}
	return id, nil
}

func (p *Prototype) stepContextOfficial(rs values.RunState, args values.Args) values.RunState {
	id := strings.TrimSpace(args.String("id", ""))
	if id == "" {
		return rs.Fail(errors.New("id is required"))
	}
	if p.store == nil {
		return rs.Fail(errors.New("context.official: no store configured"))
	}
	existing, err := p.store.GetContextRecord(id)
	if err != nil {
		return rs.Fail(err)
	}
	ref := values.Ref{Kind: existing.Kind, ID: existing.ID}
	official := args.Bool("official", true)
	fields := values.Map{}
	if _, legacy := existing.Value("official"); legacy || existing.Kind == data.KindContext {
		fields["official"] = official
	}
	if official && strings.TrimSpace(existing.Text("source")) == "" {
		fields["source"] = "curated"
	}
	if pinned, ok := args["pinned"].(bool); ok {
		status := data.PinUnpinned
		if pinned {
			status = data.PinPinned
		}
		fields[data.ColPinStatus] = status
		if _, legacy := existing.Value("pinned"); legacy {
			fields["pinned"] = pinned
		}
	}
	if notes, ok := args["notes"].(string); ok {
		fields["notes"] = notes
	}
	if !official {
		if tags, _ := existing.Value("tags"); tags != nil {
			fields["tags"] = data.WithoutCuratedContextTag(tags)
		}
	}
	actor := callActorID(rs, args)
	if len(fields) > 0 {
		if _, err := p.records.PatchWithOptions(records.PatchSpec{Ref: ref, Fields: fields, ActorID: actor}); err != nil {
			return rs.Fail(err)
		}
	}
	var add, remove []string
	if official {
		add = []string{"context"}
	} else {
		remove = []string{"context"}
	}
	if err := p.records.Retag([]values.Ref{ref}, add, remove, actor); err != nil {
		return rs.Fail(err)
	}
	updated, err := p.records.Load(ref)
	return rs.WithValue("", values.Map{"context": mcpRecord(updated)}).Fail(err)
}

func (p *Prototype) stepContextProject(rs values.RunState, args values.Args) values.RunState {
	projectID, err := p.resolveContextProjectID(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	if p.store == nil {
		return rs.Fail(errors.New("context.project: no store configured"))
	}
	official, err := p.store.OfficialProjectContext(projectID)
	if err != nil {
		return rs.Fail(err)
	}
	worktrees, err := p.store.ProjectWorktrees(projectID)
	if err != nil {
		return rs.Fail(err)
	}
	out := values.Map{"projectId": projectID, "official": nonNilSlice(official), "worktrees": nonNilSlice(worktrees)}
	if args.Bool("includeAll", false) {
		all, aerr := p.store.ProjectContextAll(projectID)
		if aerr != nil {
			return rs.Fail(aerr)
		}
		out["all"] = nonNilSlice(all)
	}
	if args.Bool("includeMarkdown", true) {
		if md := p.store.FormatProjectContextMarkdown(official); md != "" {
			out["markdown"] = md
		}
	}
	return rs.WithValue("", out)
}

func (p *Prototype) stepContextAddOfficial(rs values.RunState, args values.Args) values.RunState {
	rawVal := args.String("value", "")
	if strings.TrimSpace(rawVal) == "" {
		return rs.Fail(errors.New("value is required"))
	}
	projectID, err := p.resolveContextProjectID(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	rootRef := values.Ref{Kind: data.KindTask, ID: projectID}
	if _, err := p.records.Load(rootRef); err != nil {
		return rs.Fail(err)
	}
	explicitKind, explicitTitle := strings.TrimSpace(args.String("contextKind", "")), args.String("title", "")
	kind, val := data.ContextKindAsGiven(rawVal, explicitKind), strings.TrimSpace(rawVal)
	if kind == "code" {
		val = strings.Trim(strings.ReplaceAll(rawVal, "\r\n", "\n"), "\n")
	}
	lang := contextLangStripRe.ReplaceAllString(strings.ToLower(strings.TrimSpace(args.String("language", ""))), "")
	title, canonKey := data.DeriveContextTitleAndCanon(val, kind, explicitTitle, lang)
	notes, actor := strings.TrimSpace(args.String("notes", "")), callActorID(rs, args)
	fields := map[string]any{
		"title": title, "value": val, "contextKind": kind, "source": "curated", "canonKey": canonKey,
		"task": data.RecordRef{Kind: rootRef.Kind, ID: rootRef.ID},
	}
	if lang != "" {
		fields["language"] = lang
	}
	if notes != "" {
		fields["notes"] = notes
	}
	if args.Bool("pinned", true) {
		fields[data.ColPinStatus] = data.PinPinned
	}
	input, err := data.SpecificContextInput(data.CreateInput{Kind: data.KindContext, Fields: fields})
	if err != nil {
		return rs.Fail(err)
	}
	if p.store == nil {
		return rs.Fail(errors.New("context.add_official: no store configured"))
	}
	existing, err := p.store.FindSpecificContext(input, true)
	if err != nil {
		return rs.Fail(err)
	}
	var saved values.Record
	if existing != nil {
		patch := values.Map{}
		for field, value := range map[string]string{"title": strings.TrimSpace(explicitTitle), "notes": notes} {
			if value != "" {
				patch[field] = value
			}
		}
		for _, field := range []string{"language", "source", "canonKey"} {
			if value, ok := input.Fields[field]; ok && existing.Text(field) == "" {
				patch[field] = value
			}
		}
		if args.Bool("pinned", true) {
			patch[data.ColPinStatus] = data.PinPinned
		}
		ref := values.Ref{Kind: existing.Kind, ID: existing.ID}
		if len(patch) > 0 {
			saved, err = p.records.PatchWithOptions(records.PatchSpec{Ref: ref, Fields: patch, ActorID: actor})
		} else {
			saved, err = p.records.Load(ref)
		}
	} else {
		saved, err = p.records.CreateWithOptions(records.CreateSpec{Kind: input.Kind, Fields: values.Map(input.Fields), ActorID: actor})
	}
	if err != nil {
		return rs.Fail(err)
	}
	if _, err := p.records.RelateEdge(rootRef, data.RelContext, saved.Ref(), actor); err != nil {
		return rs.Fail(err)
	}
	if err := p.records.Retag([]values.Ref{saved.Ref()}, []string{"context"}, nil, actor); err != nil {
		return rs.Fail(err)
	}
	out := values.Map{"projectId": projectID, "context": mcpRecord(saved)}
	if existing != nil {
		out["deduplicated"] = true
	}
	return rs.WithValue("", out)
}

func pickIf(cond bool, val string) string {
	if cond {
		return val
	}
	return ""
}

func (p *Prototype) stepContextExtract(rs values.RunState, args values.Args) values.RunState {
	target := strings.TrimSpace(args.String("target", ""))
	if target == "" {
		return rs.Fail(errors.New("target is required"))
	}
	pane := callPaneID(rs, args, "pane")
	req := ContextExtractRequest{Target: target, Pane: pane, Task: p.inheritPaneTask(pane, callTaskID(rs, args, "task")), DryRun: args.Bool("dryRun", false), ActorID: callActorID(rs, args)}
	res, err := p.runContextExtract(req)
	res.Items = nonNilSlice(res.Items)
	return rs.WithValue("", toValuesMap(res)).Fail(err)
}

func (p *Prototype) runContextExtract(req ContextExtractRequest) (ContextExtractResult, error) {
	if bridge := p.contextBridge(); bridge != nil {
		return bridge.ExtractContext(context.Background(), req)
	}
	if strings.EqualFold(req.Target, "clipboard") {
		return ContextExtractResult{}, errors.New("context.extract: clipboard target requires ContextBridge")
	}
	targetKind, sourceRef, text, err := p.readExtractTarget(req.Target)
	if err != nil {
		return ContextExtractResult{}, err
	}
	candidates := scanFallbackContextCandidates(text)
	res := ContextExtractResult{
		Target: req.Target, TargetKind: targetKind, Source: sourceRef, Task: req.Task, Pane: req.Pane,
		DryRun: req.DryRun, Items: make([]ContextExtractedItem, 0, len(candidates)), Found: len(candidates),
	}
	if req.DryRun {
		for _, c := range candidates {
			res.Items = append(res.Items, ContextExtractedItem{Kind: c.kind, Value: c.value, Rule: c.rule})
		}
		return res, nil
	}
	if p.store == nil {
		return res, errors.New("context.extract: no store configured")
	}
	var linkFrom []values.Ref
	if sourceRef != nil {
		linkFrom = append(linkFrom, *sourceRef)
	}
	for _, r := range []values.Ref{{Kind: data.KindTask, ID: req.Task}, {Kind: data.KindPane, ID: req.Pane}} {
		if r.ID != "" {
			linkFrom = append(linkFrom, r)
		}
	}
	for _, cand := range candidates {
		item := ContextExtractedItem{Kind: cand.kind, Value: cand.value, Rule: cand.rule}
		fields := map[string]any{"title": cand.title, "value": cand.value, "contextKind": cand.kind, "source": targetKind, "canonKey": cand.canonKey}
		if req.Pane != "" {
			fields["pane"] = data.RecordRef{Kind: data.KindPane, ID: req.Pane}
		}
		if req.Task != "" {
			fields["task"] = data.RecordRef{Kind: data.KindTask, ID: req.Task}
		}
		input, err := data.SpecificContextInput(data.CreateInput{Kind: data.KindContext, Fields: fields})
		if err != nil {
			return res, err
		}
		duplicate, err := p.store.FindSpecificContext(input, false)
		if err != nil {
			return res, err
		}
		var rec values.Record
		if duplicate == nil {
			rec, err = p.records.CreateWithOptions(records.CreateSpec{Kind: input.Kind, Fields: values.Map(input.Fields), ActorID: req.ActorID})
			item.Created = true
			res.Created++
		} else {
			rec, err = p.records.Load(values.Ref{Kind: duplicate.Kind, ID: duplicate.ID})
		}
		if err != nil {
			return res, err
		}

		item.Context = mcpRecord(rec)
		for _, from := range linkFrom {
			if !from.IsZero() && from != rec.Ref() {
				if _, rerr := p.records.RelateEdge(from, data.RelContext, rec.Ref(), req.ActorID); rerr == nil {
					res.Related++
				}
			}
		}
		res.Items = append(res.Items, item)
	}
	return res, nil
}

func readBoundedText(path string, maxBytes int64) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxBytes))
	return string(b), err
}

func (p *Prototype) readExtractTarget(target string) (string, *values.Ref, string, error) {
	if ref, ok := values.ParseRef(target); ok {
		if rec, lerr := p.records.Load(ref); lerr == nil {
			lines := collectRecordLines(rec)
			if ref.Kind == data.KindPane && p.paneCtrl != nil {
				if snap, serr := p.paneCtrl.SnapshotPane(context.Background(), ref.ID, 0); serr == nil && snap.Found {
					lines = append(lines, snap.Lines...)
				}
			}
			return "record", &ref, strings.Join(lines, "\n"), nil
		}
	}
	if info, serr := os.Stat(target); serr == nil {
		if !info.IsDir() {
			text, rerr := readBoundedText(target, 1<<20)
			return "file", nil, text, rerr
		}
		entries, rerr := os.ReadDir(target)
		if rerr != nil {
			return "dir", nil, "", rerr
		}
		var parts []string
		for filesRead, totalBytes, i := 0, 0, 0; i < len(entries); i++ {
			full := filepath.Join(target, entries[i].Name())
			parts = append(parts, full)
			if !entries[i].IsDir() && filesRead < 64 && totalBytes < 4<<20 {
				if text, ferr := readBoundedText(full, 1<<20); ferr == nil {
					parts, filesRead, totalBytes = append(parts, text), filesRead+1, totalBytes+len(text)
				}
			}
		}
		return "dir", nil, strings.Join(parts, "\n"), nil
	}
	return "text", nil, target, nil
}

type fallbackContextCandidate struct{ kind, value, rule, title, canonKey string }

func scanFallbackContextCandidates(text string) []fallbackContextCandidate {
	var out []fallbackContextCandidate
	seen := map[string]bool{}
	for _, rule := range []struct {
		re         *regexp.Regexp
		kind, name string
	}{{fallbackURLRe, "", "builtin.url"}, {fallbackPRRe, "pr", "builtin.pr"}} {
		for _, m := range rule.re.FindAllString(text, -1) {
			if val := strings.TrimRight(strings.TrimSpace(m), ".,;:"); val != "" {
				kind := data.ClassifyContextKind(val, rule.kind)
				title, canonKey := data.DeriveContextTitleAndCanon(val, kind, "", "")
				if !seen[canonKey] {
					seen[canonKey], out = true, append(out, fallbackContextCandidate{kind: kind, value: val, rule: rule.name, title: title, canonKey: canonKey})
				}
			}
		}
	}
	return out
}
