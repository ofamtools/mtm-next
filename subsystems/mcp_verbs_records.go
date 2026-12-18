package subsystems

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/values"
)

func (p *Prototype) registerRecordMCPPhase2Steps(steps map[string]func(values.RunState, values.Args) values.RunState) {
	steps["data.task_tree"] = p.stepDataTaskTree
	steps["data.history"] = p.stepDataHistory
	steps["data.redo"] = p.stepDataRedo
	steps["data.retype"] = p.stepDataRetype
	steps["data.duplicate"] = p.stepDataDuplicate
	steps["data.derive"] = p.stepDataDerive
	steps["data.share_context"] = p.stepDataShareContext
	steps["record.purge"] = p.stepRecordPurge
	steps["data.purge_archived"] = p.stepDataPurgeArchived
	steps["data.migrate_context"] = p.stepDataMigrateContext
	steps["record.derive"] = p.stepDataDerive
	steps["data.relation.move"] = p.stepDataRelationMove
	steps["data.inherit_from"] = p.stepDataInheritFrom
	steps["data.derive_links"] = p.stepDataDeriveLinks
	steps["data.map"] = p.stepDataMap
	steps["data.create_note"] = p.stepDataCreateNote
	steps["data.create_document"] = p.stepDataCreateDocument
	steps["data.add_context"] = p.stepDataAddContext
	steps["data.record_agent_input"] = p.stepDataRecordAgentInput
	steps["branch.sync"] = p.stepBranchSync
	steps["pr.sync"] = p.stepPRSync
	steps["branch.dedupe"] = p.stepBranchDedupe
	steps["clipboard.put"] = p.stepClipboardPut
	steps["clipboard.list"] = p.stepClipboardList
	steps["clipboard.get"] = p.stepClipboardGet
}

func int64Arg(args values.Args, key string) int64 {
	if args == nil {
		return 0
	}
	switch v := args[key].(type) {
	case int64:
		return v
	case int:
		return int64(v)
	case float64:
		return int64(v)
	}
	return 0
}

func parseRequiredRefArg(args values.Args, key string) (values.Ref, error) {
	raw, ok := args[key]
	if !ok || raw == nil {
		return values.Ref{}, fmt.Errorf("%s: ref is required", key)
	}
	if s, isStr := raw.(string); isStr && strings.TrimSpace(s) == "" {
		return values.Ref{}, fmt.Errorf("%s: ref is required", key)
	}
	ref, ok := args.Ref(key)
	if !ok {
		return values.Ref{}, fmt.Errorf("%s: invalid ref (want kind:id or {kind, id})", key)
	}
	return ref, nil
}

func parseOptionalRefArg(args values.Args, key string) (*values.Ref, error) {
	raw, ok := args[key]
	if !ok || raw == nil {
		return nil, nil
	}
	if s, isStr := raw.(string); isStr && strings.TrimSpace(s) == "" {
		return nil, nil
	}
	ref, ok := args.Ref(key)
	if !ok {
		return nil, fmt.Errorf("%s: invalid ref (want kind:id or {kind, id})", key)
	}
	return &ref, nil
}

func (p *Prototype) stepRecordPurge(rs values.RunState, args values.Args) values.RunState {
	ref, err := parseRequiredRefArg(args, "ref")
	if err != nil {
		return rs.Fail(err)
	}
	if p.store == nil {
		return rs.Fail(errors.New("record.purge: data store is unavailable"))
	}
	err = p.store.PurgeRecord(data.RecordRef{Kind: ref.Kind, ID: ref.ID}, data.NewActor("agent", callActorID(rs, args), "mtm"))
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", values.Map{"ref": ref, "purged": true})
}

func (p *Prototype) stepDataPurgeArchived(rs values.RunState, args values.Args) values.RunState {
	if p.store == nil {
		return rs.Fail(errors.New("data.purge_archived: data store is unavailable"))
	}
	raw := strings.TrimSpace(args.String("olderThan", ""))
	age := data.DefaultArchivedPurgeAge
	if raw != "" {
		parsed, err := time.ParseDuration(raw)
		if err != nil {
			return rs.Fail(fmt.Errorf("olderThan: %w", err))
		}
		age = parsed
	}
	opts := data.PurgeOptions{SkipStarred: args.Bool("skipStarred", true), DryRun: args.Bool("dryRun", false)}
	result, err := p.store.PurgeArchivedPurgeable(age, time.Now(), opts, data.NewActor("agent", callActorID(rs, args), "mtm"))
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", toValuesMap(result))
}

func (p *Prototype) stepDataMigrateContext(rs values.RunState, args values.Args) values.RunState {
	if p.store == nil {
		return rs.Fail(errors.New("data.migrate_context: data store is unavailable"))
	}
	if args.Bool("dryRun", false) {
		result, err := p.store.PreviewLegacyContext()
		if err != nil {
			return rs.Fail(err)
		}
		return rs.WithValue("", toValuesMap(result))
	}
	result, err := p.store.MigrateLegacyContext(data.NewActor("agent", callActorID(rs, args), "mtm"))
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", toValuesMap(result))
}

// --- Records, Graph & History (9) --------------------------------------------

func (p *Prototype) stepDataTaskTree(rs values.RunState, args values.Args) values.RunState {
	tree, err := p.records.TaskTree(args.Bool("includeArchived", false))
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", values.Map{"tasks": tree})
}

func (p *Prototype) stepDataHistory(rs values.RunState, args values.Args) values.RunState {
	kind := strings.TrimSpace(args.String("kind", ""))
	id := strings.TrimSpace(args.String("id", ""))
	if kind == "" && id == "" {
		if ref, ok := args.Ref("ref"); ok {
			kind, id = ref.Kind, ref.ID
		}
	}
	res, err := p.records.History(kind, id, args.Int("limit", 0))
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", res)
}

func (p *Prototype) stepDataRedo(rs values.RunState, args values.Args) values.RunState {
	results, err := p.records.RedoChangeSet(int64Arg(args, "changeSet"), args.String("onLater", ""), callActorID(rs, args))
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", values.Map{"results": results})
}

func (p *Prototype) stepDataRetype(rs values.RunState, args values.Args) values.RunState {
	ref, err := parseRequiredRefArg(args, "ref")
	if err != nil {
		return rs.Fail(err)
	}
	res, err := p.records.RetypeRecord(ref, strings.TrimSpace(args.String("kind", "")), callActorID(rs, args))
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", res)
}

func (p *Prototype) stepDataDuplicate(rs values.RunState, args values.Args) values.RunState {
	ref, err := parseRequiredRefArg(args, "ref")
	if err != nil {
		return rs.Fail(err)
	}
	res, err := p.records.DuplicateRecord(ref, args.String("id", ""), args.String("relations", ""), callActorID(rs, args))
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", res)
}

func (p *Prototype) stepDataDerive(rs values.RunState, args values.Args) values.RunState {
	b, err := json.Marshal(args["sources"])
	if err != nil {
		return rs.Fail(err)
	}
	var raw []any
	if err = json.Unmarshal(b, &raw); err != nil {
		return rs.Fail(err)
	}
	var sources []values.Ref
	for _, v := range raw {
		ref, err := parseRequiredRefArg(values.Args{"ref": v}, "ref")
		if err != nil {
			return rs.Fail(err)
		}
		sources = append(sources, ref)
	}
	fields := values.Map{}
	if v, ok := args["fields"]; ok {
		b, err = json.Marshal(v)
		if err != nil {
			return rs.Fail(err)
		}
		if err = json.Unmarshal(b, &fields); err != nil {
			return rs.Fail(err)
		}
	}
	out, err := p.records.DeriveRecord(sources, args.String("targetKind", ""), args.Bool("inline", false), fields, callActorID(rs, args))
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", out)
}

func (p *Prototype) stepDataShareContext(rs values.RunState, args values.Args) values.RunState {
	if p.store == nil {
		return rs.Fail(errors.New("record store unavailable"))
	}
	format := args.String("format", "json")
	if format != "json" && format != "markdown" {
		return rs.Fail(fmt.Errorf("format: want json or markdown, got %q", format))
	}
	var refs []data.RecordRef
	addRef := func(ref values.Ref) error {
		if ref.Kind == "" || ref.ID == "" {
			return errors.New("reference needs a kind and id")
		}
		refs = append(refs, data.RecordRef{Kind: ref.Kind, ID: ref.ID})
		return nil
	}
	ref, err := parseOptionalRefArg(args, "ref")
	if err != nil {
		return rs.Fail(err)
	}
	if ref != nil {
		if err := addRef(*ref); err != nil {
			return rs.Fail(err)
		}
	}
	if raw, ok := args["refs"]; ok {
		encoded, err := json.Marshal(raw)
		if err != nil {
			return rs.Fail(err)
		}
		var items []any
		if err := json.Unmarshal(encoded, &items); err != nil {
			return rs.Fail(fmt.Errorf("refs: %w", err))
		}
		for _, item := range items {
			ref, err := parseRequiredRefArg(values.Args{"refs": item}, "refs")
			if err != nil {
				return rs.Fail(err)
			}
			if err := addRef(ref); err != nil {
				return rs.Fail(err)
			}
		}
	}
	if len(refs) == 0 {
		return rs.Fail(errors.New("provide ref or refs"))
	}
	bundle, err := p.store.ShareableContextBundleWithReader(refs, args.Bool("includeRelated", false), p.shareableContextRecord)
	if err != nil {
		return rs.Fail(err)
	}
	if format == "markdown" {
		return rs.WithValue("", values.Map{"markdown": bundle.Markdown})
	}
	return rs.WithValue("", values.Map{"records": bundle.Records, "related": bundle.Related})
}

func (p *Prototype) shareableContextRecord(ref data.RecordRef) (*data.Record, error) {
	if !p.config.Owns(ref.Kind) {
		rec, err := p.store.GetCurrent(ref)
		if !errors.Is(err, data.ErrNotFound) {
			return rec, err
		}
	}
	configured, err := p.reader.Load(values.Ref{Kind: ref.Kind, ID: ref.ID})
	if err != nil {
		return nil, err
	}
	return &data.Record{Kind: configured.Kind(), ID: configured.Ref().ID, Fields: configured.Raw()}, nil
}

func (p *Prototype) stepDataRelationMove(rs values.RunState, args values.Args) values.RunState {
	from, err := parseRequiredRefArg(args, "from")
	if err != nil {
		return rs.Fail(err)
	}
	to, err := parseRequiredRefArg(args, "to")
	if err != nil {
		return rs.Fail(err)
	}
	relation := strings.TrimSpace(args.String("relation", ""))
	if relation == "" {
		return rs.Fail(errors.New("relation is required"))
	}
	res, err := p.records.MoveRelation(from, relation, to, args.String("where", ""), args.Int("position", 0), callActorID(rs, args))
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", toValuesMap(res))
}

func (p *Prototype) stepDataInheritFrom(rs values.RunState, args values.Args) values.RunState {
	target, err := parseRequiredRefArg(args, "target")
	if err != nil {
		return rs.Fail(err)
	}
	source, err := parseRequiredRefArg(args, "source")
	if err != nil {
		return rs.Fail(err)
	}
	opts := data.InheritOptions{
		Kinds:        stringListArg(args, "kinds"),
		ExcludeKinds: stringListArg(args, "excludeKinds"),
		Direction:    args.String("direction", ""),
		IncludeRefs:  args.Bool("includeRefs", false),
		Recursive:    args.Bool("recursive", false),
		Depth:        args.Int("depth", 0),
	}
	res, err := p.records.InheritFrom(target, source, opts, callActorID(rs, args))
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", res)
}

func (p *Prototype) stepDataDeriveLinks(rs values.RunState, args values.Args) values.RunState {
	opts := data.DeriveLinksOptions{
		Kinds:           stringListArg(args, "kinds"),
		IncludeArchived: args.Bool("includeArchived", false),
		DryRun:          args.Bool("dryRun", false),
	}
	res, err := p.records.DeriveLinks(opts, args.Bool("list", false), callActorID(rs, args))
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", res)
}

func (p *Prototype) stepDataMap(rs values.RunState, args values.Args) values.RunState {
	var (
		root values.Ref
		err  error
	)
	if raw, present := args["ref"]; present && raw != nil {
		if s, isStr := raw.(string); !isStr || strings.TrimSpace(s) != "" {
			root, err = parseRequiredRefArg(args, "ref")
		}
	}
	if err == nil && root.IsZero() {
		kind, id := strings.TrimSpace(args.String("kind", "")), strings.TrimSpace(args.String("id", ""))
		if kind != "" && id != "" {
			root = values.Ref{Kind: kind, ID: id}
		} else {
			err = errors.New(`ref is required: "kind:id", {kind, id}, or kind and id`)
		}
	}
	if err != nil {
		return rs.Fail(err)
	}
	res, err := p.records.BuildRecordMap(records.RecordMapSpec{
		Root:            root,
		Depth:           args.Int("depth", 0),
		Direction:       cmp.Or(args.String("dir", ""), args.String("direction", "")),
		MaxNodes:        args.Int("maxNodes", 0),
		IncludeArchived: args.Bool("includeArchived", false),
		Format:          args.String("format", ""),
		PublishPage:     args.Bool("publishPage", false),
		Pane:            callPaneID(rs, args, "pane"),
		Task:            strings.TrimPrefix(strings.TrimSpace(args.String("task", "")), data.KindTask+":"),
		FallbackTask:    callTaskID(rs, nil),
		Slug:            args.String("slug", ""),
		Title:           args.String("title", ""),
		ActorID:         callActorID(rs, args),
	})
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", res)
}

// --- Content & Provenance (4) ------------------------------------------------

func (p *Prototype) stepDataCreateNote(rs values.RunState, args values.Args) values.RunState {
	about, err := parseOptionalRefArg(args, "about")
	if err != nil {
		return rs.Fail(err)
	}
	res, err := p.records.CreateNote(records.CreateNoteSpec{
		ID:      args.String("id", ""),
		Title:   args.String("title", ""),
		Body:    args.String("body", ""),
		Task:    args.String("task", ""),
		About:   about,
		ActorID: callActorID(rs, args),
	})
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", res)
}

func (p *Prototype) stepDataCreateDocument(rs values.RunState, args values.Args) values.RunState {
	pane := callPaneID(rs, args, "pane")
	task := p.inheritPaneTask(pane, callTaskID(rs, args, "task"))
	res, err := p.records.CreateDocument(records.CreateDocumentSpec{
		ID:       args.String("id", ""),
		Title:    args.String("title", ""),
		FilePath: args.String("filePath", ""),
		BaseDir:  args.String("baseDir", ""),
		Cwd:      args.String("cwd", ""),
		Summary:  args.String("summary", ""),
		Body:     args.String("body", ""),
		Pane:     pane,
		Task:     task,
		Turn:     p.resolveTurnArg(args, pane),
		ActorID:  callActorID(rs, args),
	})
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", res)
}

func (p *Prototype) stepDataAddContext(rs values.RunState, args values.Args) values.RunState {
	pane := callPaneID(rs, args, "pane")
	task := p.inheritPaneTask(pane, callTaskID(rs, args, "task"))
	res, err := p.records.AddContext(records.AddContextSpec{
		ID:          args.String("id", ""),
		Title:       args.String("title", ""),
		Value:       args.String("value", ""),
		ContextKind: args.String("contextKind", ""),
		Language:    args.String("language", ""),
		Source:      args.String("source", ""),
		Line:        args.Int("line", 0),
		Col:         args.Int("col", 0),
		Pane:        pane,
		Task:        task,
		Turn:        p.resolveTurnArg(args, pane),
		ActorID:     callActorID(rs, args),
	})
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", res)
}

func (p *Prototype) stepDataRecordAgentInput(rs values.RunState, args values.Args) values.RunState {
	pane := callPaneID(rs, args, "pane")
	if pane == "" {
		if id, err := resolvePaneRef(rs, args); err == nil {
			pane = id
		}
	}
	rec, err := p.records.RecordAgentInput(pane, callActorID(rs, args))
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", mcpRecord(rec))
}

// --- Git Sync (3) ------------------------------------------------------------

func (p *Prototype) stepBranchSync(rs values.RunState, args values.Args) values.RunState {
	return p.stepGitSync(rs, args, "branch.sync")
}

func (p *Prototype) stepPRSync(rs values.RunState, args values.Args) values.RunState {
	return p.stepGitSync(rs, args, "pr.sync")
}

func (p *Prototype) stepBranchDedupe(rs values.RunState, args values.Args) values.RunState {
	return p.stepGitSync(rs, args, "branch.dedupe")
}

func (p *Prototype) stepGitSync(rs values.RunState, args values.Args, mode string) values.RunState {
	res, err := p.records.GitSync(context.Background(), records.GitSyncSpec{
		Mode:    mode,
		Repos:   stringListArg(args, "repos"),
		DryRun:  args.Bool("dryRun", false),
		Limit:   args.Int("limit", 0),
		ActorID: callActorID(rs, args),
	})
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", res)
}

// --- Clipboard (3) -----------------------------------------------------------

func (p *Prototype) stepClipboardPut(rs values.RunState, args values.Args) values.RunState {
	in := data.ClipInput{
		Title:      args.String("title", ""),
		Content:    args.String("content", ""),
		Kind:       args.String("clipKind", ""),
		AuthorKind: args.String("authorKind", ""),
		FromPane:   args.String("fromPane", ""),
		Project:    args.String("project", ""),
	}
	res, err := p.records.PutClip(in, callPaneID(rs, nil), callTaskID(rs, nil), callActorID(rs, args))
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", res)
}

func (p *Prototype) stepClipboardList(rs values.RunState, args values.Args) values.RunState {
	res, err := p.records.ListClips(data.ClipFilter{
		Project:    args.String("project", ""),
		AuthorKind: args.String("authorKind", ""),
		ClipKind:   args.String("clipKind", ""),
		Limit:      args.Int("limit", 0),
	})
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", res)
}

func (p *Prototype) stepClipboardGet(rs values.RunState, args values.Args) values.RunState {
	res, err := p.records.GetClip(args.String("id", ""))
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", res)
}

// --- VerbSpecs for catalog/verbs.json integration ----------------------------

func recordMCPPhase2VerbSpecs() []values.VerbSpec {
	gitSyncParams := func(limitDesc string) []values.ParamSpec {
		return []values.ParamSpec{
			{Name: "repos", Type: "list", Description: "repo records to read (name, path or ID); empty reads every repo"},
			{Name: "dryRun", Type: "bool", Description: "report what would be created and updated; write nothing"},
			{Name: "limit", Type: "int", Description: limitDesc},
			{Name: "by", Type: "string", Description: "who is writing: an agent ID recorded on the change set; default mcp"},
		}
	}
	clipAuthorEnum := []string{"owner", "agent"}
	clipKindEnum := []string{"text", "path", "url", "code", "ref"}
	contextKindEnum := []string{"url", "pr", "file", "doc", "gdoc", "sheet", "code", "ref", "issue", "commit", "branch", "repo", "error", "image", "command", "dir"}

	return []values.VerbSpec{
		{ID: "data.derive", NounKind: "data", Method: "derive", Description: "Create a record from ordered source records in one undoable change set.", Params: deriveParams()},
		{ID: "data.share_context", NounKind: "data", Method: "share_context",
			Description: "Read compact shareable context for records and optionally their direct neighbors.",
			Params: []values.ParamSpec{
				{Name: "ref", Type: "ref", Description: "one record reference"},
				{Name: "refs", Type: "list", Description: "ordered record references"},
				{Name: "includeRelated", Type: "bool", Description: "include records one relation away"},
				{Name: "format", Type: "string", Enum: []string{"json", "markdown"}, Description: "output format, defaults to json"},
			}},
		{ID: "record.derive", NounKind: "record", Method: "derive", Description: "Create a record from ordered source records in one undoable change set.", Params: deriveParams()},
		{
			ID:          "data.task_tree",
			NounKind:    "data",
			Method:      "task_tree",
			Description: "The recursive task tree: root tasks (projects) at depth 0, each with its subtasks.",
			Params: []values.ParamSpec{
				{Name: "includeArchived", Type: "bool", Description: "also include archived tasks and their subtrees"},
			},
		},
		{
			ID:          "data.history",
			NounKind:    "data",
			Method:      "history",
			Description: "Recent change sets, newest first: every one, those that touched a kind, or those that touched one record. Returns {changeSets, latest}.",
			Params: []values.ParamSpec{
				{Name: "kind", Type: "string", Description: "only change sets that touched this kind"},
				{Name: "id", Type: "string", Description: "with kind: only change sets that touched this record"},
				{Name: "limit", Type: "int", Description: "at most this many; default 50, 0 for the default"},
			},
		},
		{
			ID:          "data.redo",
			NounKind:    "data",
			Method:      "redo",
			Description: "Redo what an undo took back: changeSet is the undo's number or the number of the change set it undid. Returns {results: [{changeSet, kept}]}.",
			Params: []values.ParamSpec{
				{Name: "changeSet", Type: "int", Required: true, Description: "undo change set number, or the change set it undid"},
				{Name: "onLater", Type: "string", Enum: []string{"keep", "overwrite", "refuse"}, Description: "what to do with a field a later change set also wrote; default keep (keep the later value and report it)"},
				{Name: "by", Type: "string", Description: "who is writing: an agent ID recorded on the change set; default mcp"},
			},
		},
		{
			ID:          "data.retype",
			NounKind:    "data",
			Method:      "retype",
			Description: "Change a record's type (kind) in one undoable change set. The record keeps its ID, values (props the new kind does not declare stay), local overrides, star/archive/snooze and creation time; declared props of the new kind it lacks get their default. Relations in both directions and references in other records' fields follow it. Records of a served kind (config-file or registry nouns) cannot change type. Returns {result: {from, to, defaulted, relations, inbound}, changeSet}.",
			Params: []values.ParamSpec{
				{Name: "ref", Type: "ref", Required: true, Description: `record to retype: {kind, id} object or "kind:id" string`},
				{Name: "kind", Type: "string", Required: true, Description: "the record's new kind (data.schemas lists them)"},
				{Name: "by", Type: "string", Description: "who is writing: an agent ID recorded on the change set; default mcp"},
			},
		},
		{
			ID:          "data.duplicate",
			NounKind:    "data",
			Method:      "duplicate",
			Description: "Copy a record of any noun into a new record of the same noun, in one undoable change set: its values and, by relations, its relations (outgoing: the ones it points from, the default; all: both directions; none). A record a config file serves is copied into that file. Returns {result: {from, to, relations}, changeSet}.",
			Params: []values.ParamSpec{
				{Name: "ref", Type: "ref", Required: true, Description: `record to copy: {kind, id} object or "kind:id" string`},
				{Name: "id", Type: "string", Description: "ID of the copy (default: a new ID, or <id>-copy for a noun whose ID is one of its fields)"},
				{Name: "relations", Type: "string", Enum: []string{"outgoing", "all", "none"}, Description: "relations the copy gets"},
				{Name: "by", Type: "string", Description: "who is writing: an agent ID recorded on the change set; default mcp"},
			},
		},
		{
			ID:          "data.relation.move",
			NounKind:    "data",
			Method:      "relation.move",
			Description: `Move a relation among its siblings (the relations of the same kind from the same record, read in position order): up, down, top or bottom, or to a 1-based position. Every sibling is renumbered in one change set, which data.undo takes back. A move to where the relation already is changes nothing (moved: false). Accepts from/to as either {kind, id} objects or "kind:id" strings.`,
			Params: []values.ParamSpec{
				{Name: "from", Type: "ref", Required: true, Description: `source ref: {kind, id} object or "kind:id" string`},
				{Name: "relation", Type: "string", Required: true, Description: "relation kind"},
				{Name: "to", Type: "ref", Required: true, Description: `target ref: {kind, id} object or "kind:id" string`},
				{Name: "where", Type: "string", Enum: []string{"up", "down", "top", "bottom"}, Description: "where the relation goes among its siblings"},
				{Name: "position", Type: "int", Description: "1-based place to move to when where is empty"},
				{Name: "by", Type: "string", Description: "who is writing: an agent ID recorded on the change set; default mcp"},
			},
		},
		{
			ID:          "data.inherit_from",
			NounKind:    "data",
			Method:      "inherit_from",
			Description: `Give target the relations of source in one undoable change set: source --kind--> X becomes target --kind--> X and X --kind--> source becomes X --kind--> target. Existing relations are skipped (idempotent); lineage kinds (derived_from, split_from, joined_from) are left out unless kinds names them. Accepts target/source as {kind, id} objects or "kind:id" strings.`,
			Params: []values.ParamSpec{
				{Name: "target", Type: "ref", Required: true, Description: `record that receives the relations: {kind, id} object or "kind:id" string`},
				{Name: "source", Type: "ref", Required: true, Description: `record whose relations are copied: {kind, id} object or "kind:id" string`},
				{Name: "kinds", Type: "list", Description: "optional allowlist of relation kinds to copy (empty: every kind but lineage)"},
				{Name: "excludeKinds", Type: "list", Description: "optional relation kinds never to copy"},
				{Name: "direction", Type: "string", Enum: []string{"both", "out", "in"}, Description: "which of the source's relations to copy (default both)"},
				{Name: "includeRefs", Type: "bool", Description: "also copy the source's single-valued ref fields (task, project, queue...) the target has not set; parent fields are never copied"},
				{Name: "recursive", Type: "bool", Description: "also copy relations of records reached through the source's relations"},
				{Name: "depth", Type: "int", Description: "hops to walk when recursive (default 2, max 8)"},
				{Name: "by", Type: "string", Description: "who is writing: an agent ID recorded on the change set; default mcp"},
			},
		},
		{
			ID:          "data.derive_links",
			NounKind:    "data",
			Method:      "derive_links",
			Description: "Run the nouns' link rules (linkFrom on a relation in a noun file) over the stored records: relate each record to the record its fields name (a lane to the worktree its worktree path names, a pane to the worktree and repo its cwd is in), creating targets the rules say to create, in one undoable change set. Idempotent; dryRun reports the counts and writes nothing. Runs even when relations.autoLink is off.",
			Params: []values.ParamSpec{
				{Name: "kinds", Type: "list", Description: "source nouns whose rules run (empty: every noun with link rules)"},
				{Name: "includeArchived", Type: "bool", Description: "also run the rules of archived records"},
				{Name: "dryRun", Type: "bool", Description: "report what would be related and created; write nothing"},
				{Name: "list", Type: "bool", Description: "return every relation and record, not only the counts"},
				{Name: "by", Type: "string", Description: "who is writing: an agent ID recorded on the change set; default mcp"},
			},
		},
		{
			ID:          "data.map",
			NounKind:    "data",
			Method:      "map",
			Description: "Map the relations around any record, several hops deep, in either or both directions: every record it reaches once (cycles end there), every relation once. format json (the default) returns {map}; md, mermaid and tree also return the rendering as text (md is a linked Markdown report with a Mermaid flowchart). publishPage writes the Markdown map to a ui.page (updated in place when its slug exists) linked to the pane and to the task given, or the root's task. Returns {map, format, text, page}.",
			Params: []values.ParamSpec{
				{Name: "ref", Type: "ref", Description: `root record: "kind:id" string or {kind, id} object (or give kind and id)`},
				{Name: "kind", Type: "string", Description: "root record kind (with id)"},
				{Name: "id", Type: "string", Description: "root record ID (with kind)"},
				{Name: "depth", Type: "int", Description: "hops to follow (default 2, at most 5)"},
				{Name: "dir", Type: "string", Enum: []string{"both", "out", "in"}, Description: "relations to follow from each record (default both)"},
				{Name: "maxNodes", Type: "int", Description: "most records on the map (default 80, at most 500)"},
				{Name: "includeArchived", Type: "bool", Description: "map archived records too"},
				{Name: "format", Type: "string", Enum: []string{"json", "md", "mermaid", "tree"}, Description: "rendering returned as text (default json: none)"},
				{Name: "publishPage", Type: "bool", Description: "publish the Markdown map as a ui.page"},
				{Name: "pane", Type: "string", Description: "pane the page belongs to; default $MTM_PANE_ID"},
				{Name: "task", Type: "string", Description: "task the page is linked to; default the root record's task, else $MTM_TASK_ID"},
				{Name: "slug", Type: "string", Description: "page slug (default map-<kind>-<id>); an existing page with it is updated"},
				{Name: "title", Type: "string", Description: "page title (default Map: <kind>:<id> — <title>)"},
				{Name: "by", Type: "string", Description: "agent ID recorded as the page's writer"},
			},
		},
		{
			ID:          "data.create_note",
			NounKind:    "data",
			Method:      "create_note",
			Description: "Create a note and attach it to any record with an about relation. Returns {note, relation}.",
			Params: []values.ParamSpec{
				{Name: "id", Type: "string", Description: "note ID; generated when omitted"},
				{Name: "title", Type: "string", Description: "note title"},
				{Name: "body", Type: "string", Description: "the note"},
				{Name: "task", Type: "string", Description: "task ID the note belongs to"},
				{Name: "about", Type: "ref", Description: "the record the note is about"},
				{Name: "by", Type: "string", Description: "who is writing: an agent ID recorded on the change set; default mcp"},
			},
		},
		{
			ID:          "data.create_document",
			NounKind:    "data",
			Method:      "create_document",
			Description: "Create a document record so Markdown docs or reports appear in Documents. Auto-binds pane via a created relation and inherits task from the pane when omitted. Prefer archive over delete when retiring documents. Returns {document, relation}.",
			Params: []values.ParamSpec{
				{Name: "id", Type: "string", Description: "document ID; generated when omitted"},
				{Name: "title", Type: "string", Description: "document title; defaults to the filePath basename when omitted"},
				{Name: "filePath", Type: "string", Description: "path to the document file on disk"},
				{Name: "baseDir", Type: "string", Description: "base directory for relative Markdown links; defaults to the file or pane directory"},
				{Name: "cwd", Type: "string", Description: "alias for baseDir"},
				{Name: "summary", Type: "string", Description: "short summary of what the document covers"},
				{Name: "body", Type: "string", Description: "inline Markdown body"},
				{Name: "pane", Type: "string", Description: "pane ID that created the document; linked via created relation"},
				{Name: "task", Type: "string", Description: "task ID; inherits the pane's task when omitted"},
				{Name: "turn", Type: "string", Description: "optional turn ID linked via spawnedBy; defaults to the pane's active turn"},
				{Name: "by", Type: "string", Description: "who is writing: an agent ID recorded on the change set; default mcp"},
			},
		},
		{
			ID:          "data.add_context",
			NounKind:    "data",
			Method:      "add_context",
			Description: "Create or deduplicate a context item (URL, PR ref, file, doc, or code snippet) linked to the pane and its task via context relations. Prefer archive over delete when retiring context items. Returns {context, relation, deduplicated}.",
			Params: []values.ParamSpec{
				{Name: "id", Type: "string", Description: "context ID; generated when omitted"},
				{Name: "title", Type: "string", Description: "display title; derived from value when omitted"},
				{Name: "value", Type: "string", Required: true, Description: "URL, PR reference (owner/repo#123), file path, or code snippet"},
				{Name: "contextKind", Type: "string", Enum: contextKindEnum, Description: "kind of context item; inferred from value when omitted"},
				{Name: "language", Type: "string", Description: "optional language tag for code blocks/snippets"},
				{Name: "source", Type: "string", Enum: []string{"prompt", "response", "screen", "tool", "curated"}, Description: "where the context item came from; default tool"},
				{Name: "line", Type: "int", Description: "optional 1-based line number"},
				{Name: "col", Type: "int", Description: "optional 1-based column number"},
				{Name: "pane", Type: "string", Description: "pane ID; auto-bound when omitted"},
				{Name: "task", Type: "string", Description: "task ID; inherits the pane's task when omitted"},
				{Name: "turn", Type: "string", Description: "optional turn ID linked via spawnedBy; defaults to the pane's active turn"},
				{Name: "by", Type: "string", Description: "who is writing: an agent ID recorded on the change set; default mcp"},
			},
		},
		{
			ID:          "data.record_agent_input",
			NounKind:    "data",
			Method:      "record_agent_input",
			Description: "Record that an agent sent input to a pane: sets lastAgentInputAt and lastAgentBy. The owner's promptedAt, which orders the pane rail, does not move.",
			Params: []values.ParamSpec{
				{Name: "pane", Type: "string", Required: true, Description: "pane ID"},
				{Name: "by", Type: "string", Description: "who is writing: an agent ID recorded on the change set; default mcp"},
			},
		},
		{
			ID:          "branch.sync",
			NounKind:    "branch",
			Method:      "sync",
			Description: "Read each repo record's local branches (git for-each-ref, merged into the default branch) into branch records keyed by repo and name, related to the repo, in one undoable change set. Idempotent; dryRun writes nothing.",
			Params:      gitSyncParams("unused by branch.sync"),
		},
		{
			ID:          "pr.sync",
			NounKind:    "pr",
			Method:      "sync",
			Description: "Read each GitHub repo record's pull requests (gh pr list --state all) into pr records keyed by URL (state, draft, checks, head and base branch), related to the repo and head branch, in one undoable change set. Idempotent; dryRun writes nothing.",
			Params:      gitSyncParams("pull requests read per repo (default 100)"),
		},
		{
			ID:          "branch.dedupe",
			NounKind:    "branch",
			Method:      "dedupe",
			Description: "Fold the branch and pr records of worktree-folder repo records (same git common dir) into the main repo record: relate the folder to the main repo (worktreeOf), move a duplicate branch's relations to the main repo's branch and archive it (never delete), move other branches' and prs' repo relation. One undoable change set; idempotent; dryRun writes nothing.",
			Params:      gitSyncParams("unused by branch.sync"),
		},
		{
			ID:          "clipboard.put",
			NounKind:    "clipboard",
			Method:      "put",
			Description: "Put text, a path, a URL, code or a kind:id reference on the shared clipboard so the owner can copy it from the Shared Clipboard picker (and other agents can read it). authorKind defaults to agent, fromPane to $MTM_PANE_ID and project to the root project of $MTM_TASK_ID or the pane's task. Returns {clip}.",
			Params: []values.ParamSpec{
				{Name: "content", Type: "string", Required: true, Description: "the payload to share"},
				{Name: "title", Type: "string", Description: "one-line label; derived from content when omitted"},
				{Name: "clipKind", Type: "string", Enum: clipKindEnum, Description: "what the content is"},
				{Name: "authorKind", Type: "string", Enum: clipAuthorEnum, Description: "who shared the clip"},
				{Name: "fromPane", Type: "string", Description: "pane the clip is shared from; default $MTM_PANE_ID"},
				{Name: "project", Type: "string", Description: "project or task ID (walked to its root project); default $MTM_TASK_ID or the pane's task"},
				{Name: "by", Type: "string", Description: "optional agent identifier recorded on the change set"},
			},
		},
		{
			ID:          "clipboard.list",
			NounKind:    "clipboard",
			Method:      "list",
			Description: "List the active clips of the shared clipboard, newest first: what the owner pushed for agents and what agents shared. Returns {clips}.",
			Params: []values.ParamSpec{
				{Name: "project", Type: "string", Description: "only clips of this project (a project or task ID, walked to its root project)"},
				{Name: "authorKind", Type: "string", Enum: clipAuthorEnum, Description: "who shared the clip"},
				{Name: "clipKind", Type: "string", Enum: clipKindEnum, Description: "what the content is"},
				{Name: "limit", Type: "int", Description: "keep the newest N clips (default 50)"},
			},
		},
		{
			ID:          "clipboard.get",
			NounKind:    "clipboard",
			Method:      "get",
			Description: "Get one shared clipboard clip by ID with its full content. Returns {clip}.",
			Params: []values.ParamSpec{
				{Name: "id", Type: "string", Required: true, Description: "clip ID"},
			},
		},
	}
}

func deriveParams() []values.ParamSpec {
	return []values.ParamSpec{
		{Name: "sources", Type: "list", Required: true, Description: "Ordered source refs: kind:id strings or {kind,id} objects"},
		{Name: "targetKind", Type: "string", Required: true, Description: "Kind of record to create"},
		{Name: "inline", Type: "bool", Description: "Copy source bodies instead of intent references"},
		{Name: "fields", Type: "object", Description: "Explicit fields override derived values"},
		{Name: "by", Type: "string", Description: "Actor identifier"},
	}
}
