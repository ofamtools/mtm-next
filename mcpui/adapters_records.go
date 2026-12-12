package mcpui

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"ofam.dev/mtm-next/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/traits"
)

const (
	ToolSchemas          = "data.schemas"
	ToolQuery            = "data.query"
	ToolGet              = "data.get"
	ToolRelated          = "data.related"
	ToolTaskTree         = "data.task_tree"
	ToolHistory          = "data.history"
	ToolCreateNote       = "data.create_note"
	ToolRecordAgentInput = "data.record_agent_input"
	ToolSuggestCommand   = "data.suggest_command"
	ToolCreateDocument   = "data.create_document"
	ToolAddContext       = "data.add_context"
	ToolLogQA            = "data.log_qa"
	ToolCreate           = "data.create"
	ToolUpdate           = "data.update"
	ToolRelate           = "data.relate"
	ToolUnrelate         = "data.unrelate"
	ToolRelationMove     = "data.relation.move"
	ToolInheritFrom      = "data.inherit_from"
	ToolDeriveLinks      = "data.derive_links"
	ToolRetype           = "data.retype"
	ToolDuplicate        = "data.duplicate"
	ToolBranchSync       = "branch.sync"
	ToolPRSync           = "pr.sync"
	ToolBranchDedupe     = "branch.dedupe"
	ToolUndo             = "data.undo"
	ToolRedo             = "data.redo"
	ToolPropSet          = "data.prop.set"
	ToolPropToggle       = "data.prop.toggle"
	ToolPropCycle        = "data.prop.cycle"
	DefaultAgentID       = "mcp"
	defaultHistoryLimit  = 50
)

type DataTools struct {
	store  *data.Store
	Getenv func(string) string
	Run    data.CommandRunner
}

func NewDataTools(store *data.Store) *DataTools { return &DataTools{store: store} }
func (d *DataTools) ToolSpecs() []ToolSpec      { return toolSpecsForGroup("data", storeOf(d)) }
func (d *DataTools) Call(ctx context.Context, actor core.Actor, toolName string, rawArgs json.RawMessage) (any, error) {
	return (&Toolbox{Data: d, Getenv: d.Getenv}).Call(ctx, actor, toolName, rawArgs)
}

func agentActor(base core.Actor, by string) core.Actor {
	return core.Actor{Kind: "agent", ID: cmp.Or(by, base.ID, DefaultAgentID), Label: base.Label}
}

func needRef(kind, id string) (core.Ref, error) {
	if kind == "" || id == "" {
		return core.Ref{}, errors.New("kind and id are required")
	}
	return core.Ref{Kind: kind, ID: id}, nil
}

func refFieldID(rec *data.Record, field string) string {
	if rec != nil {
		if ref, ok := rec.RefField(field); ok {
			return ref.ID
		}
	}
	return ""
}

func setIfNonEmpty(fields map[string]any, pairs ...string) {
	for i := 0; i+1 < len(pairs); i += 2 {
		if pairs[i+1] != "" {
			fields[pairs[i]] = pairs[i+1]
		}
	}
}

func setRefFields(fields map[string]any, paneID, taskID string) {
	if paneID != "" {
		fields["pane"] = paneRef(paneID)
	}
	if taskID != "" {
		fields["task"] = taskRef(taskID)
	}
}

func relateFromScope(store *data.Store, paneID, taskID, relKind string, to core.Ref, actor core.Actor) (*data.Relation, error) {
	var first *data.Relation
	for _, from := range []core.Ref{{Kind: data.KindPane, ID: paneID}, {Kind: data.KindTask, ID: taskID}} {
		if from.ID == "" {
			continue
		}
		rel, _, err := store.Relate(data.RelateInput{From: from, Kind: relKind, To: to}, actor)
		if err != nil {
			return nil, err
		}
		if first == nil {
			first = rel
		}
	}
	return first, nil
}

func resultCS(res any, cs *data.ChangeSet, err error) (map[string]any, error) {
	if err != nil {
		return nil, err
	}
	return map[string]any{"result": res, "changeSet": cs}, nil
}

func coerceSchemaFields(schema data.Schema, raw map[string]any, forUpdate bool) map[string]any {
	out := make(map[string]any, len(raw))
	for k, v := range raw {
		if f, ok := schema.Field(k); ok && f.Type == core.ParamRef && len(f.RefKinds) == 1 {
			if s, isStr := v.(string); isStr {
				if s = strings.TrimSpace(s); s == "" {
					if forUpdate {
						out[k] = nil
					}
				} else {
					out[k] = core.Ref{Kind: f.RefKinds[0], ID: s}
				}
				continue
			}
		}
		out[k] = v
	}
	return out
}

func extractSchemaFields(schema data.Schema, raw map[string]any, aliases map[string]string, skip map[string]bool, forUpdate bool) (map[string]any, error) {
	fields := make(map[string]any, len(raw))
	for k, v := range raw {
		if skip[k] {
			continue
		}
		target := cmp.Or(aliases[k], k)
		if _, ok := schema.Field(target); !ok {
			return nil, fmt.Errorf("invalid arguments: unknown field %q", k)
		}
		if s, ok := v.(string); ok && s == "" {
			if forUpdate {
				fields[target] = nil
			}
			continue
		} else if v == nil && !forUpdate {
			continue
		}
		fields[target] = v
	}
	return coerceSchemaFields(schema, fields, forUpdate), nil
}

type (
	SchemasArgs struct {
		Kind string `json:"kind,omitempty"`
	}
	GetArgs struct {
		Kind string `json:"kind"`
		ID   string `json:"id"`
	}
	TaskTreeArgs struct {
		IncludeArchived bool `json:"includeArchived,omitempty"`
	}
	HistoryArgs struct {
		Kind  string `json:"kind,omitempty"`
		ID    string `json:"id,omitempty"`
		Limit int    `json:"limit,omitempty"`
	}
	QueryArgs struct {
		Q               string    `json:"q,omitempty"`
		Saved           string    `json:"saved,omitempty"`
		Project         string    `json:"project,omitempty"`
		Kind            string    `json:"kind,omitempty"`
		Query           string    `json:"query,omitempty"`
		FilterField     string    `json:"filterField,omitempty"`
		MatchMode       string    `json:"matchMode,omitempty"`
		StarredOnly     bool      `json:"starredOnly,omitempty"`
		PinnedOnly      bool      `json:"pinnedOnly,omitempty"`
		MarkedOnly      bool      `json:"markedOnly,omitempty"`
		Tag             string    `json:"tag,omitempty"`
		IncludeArchived bool      `json:"includeArchived,omitempty"`
		Parent          *core.Ref `json:"parent,omitempty"`
		ParentField     string    `json:"parentField,omitempty"`
		Roots           bool      `json:"roots,omitempty"`
		Sort            string    `json:"sort,omitempty"`
		SortDesc        bool      `json:"sortDesc,omitempty"`
		Limit           int       `json:"limit,omitempty"`
		Offset          int       `json:"offset,omitempty"`
	}
	QueryResult struct {
		data.QueryResult
		Hits []data.SearchHit `json:"hits,omitempty"`
	}
	CreateRecordArgs struct {
		Kind   string         `json:"kind"`
		ID     string         `json:"id,omitempty"`
		Fields map[string]any `json:"fields,omitempty"`
		By     string         `json:"by,omitempty"`
	}
	UpdateRecordArgs struct {
		Kind       string         `json:"kind"`
		ID         string         `json:"id"`
		Fields     map[string]any `json:"fields"`
		IfRevision int64          `json:"ifRevision,omitempty"`
		By         string         `json:"by,omitempty"`
	}
	RetypeArgs struct {
		Ref  json.RawMessage `json:"ref"`
		Kind string          `json:"kind"`
		By   string          `json:"by,omitempty"`
	}
	DuplicateArgs struct {
		Ref       json.RawMessage `json:"ref"`
		ID        string          `json:"id,omitempty"`
		Relations string          `json:"relations,omitempty"`
		By        string          `json:"by,omitempty"`
	}
	GitSyncArgs struct {
		Repos  []string `json:"repos,omitempty"`
		DryRun bool     `json:"dryRun,omitempty"`
		Limit  int      `json:"limit,omitempty"`
		By     string   `json:"by,omitempty"`
	}
	gitSyncOpArgs struct {
		GitSyncArgs
		Mode string `json:"mode,omitempty"`
	}
	UndoArgs struct {
		ChangeSet int64  `json:"changeSet"`
		To        bool   `json:"to,omitempty"`
		OnLater   string `json:"onLater,omitempty"`
		By        string `json:"by,omitempty"`
	}
	RedoArgs struct {
		ChangeSet int64  `json:"changeSet"`
		OnLater   string `json:"onLater,omitempty"`
		By        string `json:"by,omitempty"`
	}
	UndoToolResult struct {
		Results []data.UndoResult `json:"results"`
	}
	undoOpArgs struct {
		UndoArgs
		Op string `json:"op,omitempty"`
	}
	PropSetArgs struct {
		Kind  string `json:"kind"`
		ID    string `json:"id"`
		Prop  string `json:"prop,omitempty"`
		Value any    `json:"value,omitempty"`
		By    string `json:"by,omitempty"`
	}
	PropToggleArgs struct {
		Kind string `json:"kind"`
		ID   string `json:"id"`
		Prop string `json:"prop,omitempty"`
		By   string `json:"by,omitempty"`
	}
	PropCycleArgs struct {
		Kind   string `json:"kind"`
		ID     string `json:"id"`
		Prop   string `json:"prop,omitempty"`
		Values []any  `json:"values,omitempty"`
		Dir    int    `json:"dir,omitempty"`
		By     string `json:"by,omitempty"`
	}
	propOpArgs struct {
		PropSetArgs
		Values []any  `json:"values,omitempty"`
		Dir    int    `json:"dir,omitempty"`
		Op     string `json:"op,omitempty"`
	}
)

func (d *DataTools) Schemas(args SchemasArgs) (map[string]any, error) {
	schemas := []data.Schema{}
	for _, s := range d.store.Registry().List() {
		if args.Kind == "" || s.Kind == args.Kind {
			s.StatusColumns = s.AllStatusColumns()
			schemas = append(schemas, s)
		}
	}
	return map[string]any{"schemas": schemas}, nil
}

func (d *DataTools) Get(args GetArgs) (*data.Record, error) {
	ref, err := needRef(args.Kind, args.ID)
	if err != nil {
		return nil, err
	}
	return d.store.GetCurrent(ref)
}

func (d *DataTools) TaskTree(args TaskTreeArgs) (map[string]any, error) {
	tree, err := d.store.TaskTree(args.IncludeArchived)
	return map[string]any{"tasks": nonNil(tree)}, err
}

func (d *DataTools) History(args HistoryArgs) (map[string]any, error) {
	var ref *core.Ref
	if args.Kind != "" {
		ref = &core.Ref{Kind: args.Kind, ID: args.ID}
	} else if args.ID != "" {
		return nil, errors.New("id needs a kind")
	}
	sets, err := d.store.History(ref, cmp.Or(args.Limit, defaultHistoryLimit))
	if err != nil {
		return nil, err
	}
	latest, err := d.store.LatestChangeSetNumber()
	return map[string]any{"changeSets": nonNil(sets), "latest": latest}, err
}

func (d *DataTools) Query(args QueryArgs) (*QueryResult, error) {
	if strings.TrimSpace(args.Q) != "" || strings.TrimSpace(args.Saved) != "" {
		return d.search(args)
	}
	res, err := d.store.QueryCurrent(data.Query{
		Kind: args.Kind, Parent: args.Parent, ParentField: args.ParentField, Roots: args.Roots,
		Query: args.Query, FilterField: args.FilterField, MatchMode: data.MatchMode(args.MatchMode),
		IncludeArchived: args.IncludeArchived, StarredOnly: args.StarredOnly, PinnedOnly: args.PinnedOnly,
		MarkedOnly: args.MarkedOnly, Tag: args.Tag, SortField: args.Sort, SortDesc: args.SortDesc,
		Limit: args.Limit, Offset: args.Offset,
	})
	if err != nil {
		return nil, err
	}
	res.Items = nonNil(res.Items)
	return &QueryResult{QueryResult: res}, nil
}

func (d *DataTools) search(args QueryArgs) (*QueryResult, error) {
	words := []string{args.Q}
	var opt data.SearchOptions
	if strings.TrimSpace(args.Saved) != "" {
		refs, err := data.ParseRefs(args.Saved)
		if err != nil || len(refs) != 1 {
			return nil, fmt.Errorf("saved %q: write one record as kind:id", args.Saved)
		}
		text, saved, ok := d.store.SavedSearch(refs[0])
		if !ok {
			return nil, fmt.Errorf("saved %s: no saved query there (a record of a noun whose collection names a query field, with query text)", args.Saved)
		}
		words, opt = []string{text, args.Q}, saved
	}
	pf := cmp.Or(args.ParentField, "parent")
	for _, c := range []struct {
		on bool
		s  string
	}{
		{args.StarredOnly, data.EqClause(data.ColStarStatus, data.StarStarred)},
		{args.PinnedOnly, data.EqClause(data.ColPinStatus, data.PinPinned)},
		{args.MarkedOnly, data.EqClause(data.ColMarkStatus, data.MarkMarked)},
		{args.Tag != "", data.InClause(data.RelTag, args.Tag)},
		{args.Roots, data.EmptyClause(pf)},
		{args.Query != "" && args.FilterField != "", "@field:" + args.FilterField},
		{args.Query != "", args.Query},
	} {
		if c.on {
			words = append(words, c.s)
		}
	}
	if args.Parent != nil {
		words = append(words, data.EqClause(pf, data.RefText(*args.Parent)))
	}
	if args.Sort != "" {
		p := ""
		if args.SortDesc {
			p = "-"
		}
		words = append(words, "@sort:"+p+args.Sort)
	}
	spec := d.store.ParseSearch(strings.Join(words, " "))
	if mode := traits.MatchMode(args.MatchMode); spec.Text.Mode == "" && mode != "" && mode != traits.MatchSubstring {
		spec.Text.Mode = mode
	}
	opt.IncludeArchived, opt.Limit = opt.IncludeArchived || args.IncludeArchived, -1
	if args.Kind != "" {
		opt.Kinds = []string{args.Kind}
	}
	if args.Project != "" {
		opt.Project = d.store.RootProjectID(strings.TrimPrefix(args.Project, data.KindTask+":"))
	}
	res, err := d.store.Search(spec, opt)
	if err != nil {
		return nil, err
	}
	hits := res.Hits
	if args.Offset > 0 {
		hits = hits[min(args.Offset, len(hits)):]
	}
	if args.Limit > 0 && len(hits) > args.Limit {
		hits = hits[:args.Limit]
	}
	items := make([]data.Record, len(hits))
	for i, h := range hits {
		items[i] = h.Record
	}
	return &QueryResult{QueryResult: data.QueryResult{Items: items, Total: res.Total, FilterErr: res.TextErr}, Hits: nonNil(hits)}, nil
}

func (d *DataTools) createRecordCtx(ctx context.Context, actor core.Actor, args CreateRecordArgs) (*data.Record, error) {
	if strings.TrimSpace(args.Kind) == "" {
		return nil, errors.New("kind is required")
	}
	schema, ok := d.store.Registry().Get(args.Kind)
	if !ok {
		return nil, fmt.Errorf("unknown schema kind %q (see data.schemas)", args.Kind)
	}
	fields := coerceSchemaFields(schema, args.Fields, false)
	envPane, envTask := strings.TrimSpace(resolveEnv(ctx, d.Getenv, EnvPaneID)), strings.TrimSpace(resolveEnv(ctx, d.Getenv, EnvTaskID))
	if f, has := schema.Field("pane"); has && f.Type == core.ParamRef && fields["pane"] == nil && envPane != "" {
		fields["pane"] = paneRef(envPane)
	}
	if f, has := schema.Field("task"); has && f.Type == core.ParamRef && fields["task"] == nil {
		paneID := envPane
		if ref, ok := data.AsRef(fields["pane"]); ok && ref.Kind == data.KindPane {
			paneID = ref.ID
		}
		if taskID := cmp.Or(envTask, d.inheritPaneTask(paneID, "")); taskID != "" {
			fields["task"] = taskRef(taskID)
		}
	}
	for _, f := range schema.Fields {
		if f.Required && f.Default == nil && strings.TrimSpace(data.Text(fields[f.Name])) == "" {
			return nil, fmt.Errorf("field %q is required for %s", f.Name, args.Kind)
		}
	}
	rec, _, err := d.store.Create(data.CreateInput{Kind: args.Kind, ID: args.ID, Fields: fields}, actor)
	if err != nil || envPane == "" {
		return rec, err
	}
	for _, rel := range schema.Relations {
		if rel.Kind == data.RelClaim && (rel.Direction == "" || rel.Direction == "outgoing") && slices.Contains(rel.TargetKinds, data.KindPane) {
			if _, _, err := d.store.Relate(data.RelateInput{From: rec.Ref(), Kind: data.RelClaim, To: paneRef(envPane)}, actor); err != nil {
				return rec, err
			}
		}
	}
	return rec, nil
}

func (d *DataTools) UpdateRecord(actor core.Actor, args UpdateRecordArgs) (*data.Record, error) {
	ref, err := needRef(args.Kind, args.ID)
	if err != nil {
		return nil, err
	}
	if len(args.Fields) == 0 {
		return nil, errors.New("fields is required")
	}
	fields := args.Fields
	if schema, ok := d.store.Registry().Get(args.Kind); ok {
		fields = coerceSchemaFields(schema, args.Fields, true)
	}
	rec, _, err := d.store.Patch(data.PatchInput{Ref: ref, Fields: fields, IfRevision: args.IfRevision}, actor)
	return rec, err
}

func (d *DataTools) Retype(actor core.Actor, args RetypeArgs) (map[string]any, error) {
	ref, err := parseFlexibleRef(args.Ref)
	if err != nil {
		return nil, fmt.Errorf("ref: %w", err)
	}
	return resultCS(d.store.Retype(ref, args.Kind, actor))
}

func (d *DataTools) Duplicate(actor core.Actor, args DuplicateArgs) (map[string]any, error) {
	ref, err := parseFlexibleRef(args.Ref)
	if err != nil {
		return nil, fmt.Errorf("ref: %w", err)
	}
	return resultCS(d.store.Duplicate(data.DuplicateInput{Ref: ref, ID: args.ID, Relations: args.Relations}, actor))
}

func (d *DataTools) applyGitSync(ctx context.Context, actor core.Actor, args gitSyncOpArgs) (map[string]any, error) {
	opts := data.GitSyncOptions{Repos: args.Repos, DryRun: args.DryRun, Limit: args.Limit, Run: d.Run}
	var res any
	var err error
	switch args.Mode {
	case ToolBranchDedupe:
		res, err = d.store.DedupeBranches(ctx, opts, actor)
	case ToolPRSync:
		res, err = d.store.SyncPRs(ctx, opts, actor)
	default:
		res, err = d.store.SyncBranches(ctx, opts, actor)
	}
	return map[string]any{"result": res}, err
}

func (d *DataTools) applyUndo(actor core.Actor, args undoOpArgs) (*UndoToolResult, error) {
	if args.ChangeSet <= 0 {
		return nil, errors.New("changeSet is required")
	}
	who := agentActor(actor, args.By)
	if args.Op != "redo" && args.To {
		out, err := d.store.UndoTo(args.ChangeSet, who, args.OnLater)
		return &UndoToolResult{Results: out}, err
	}
	fn := d.store.UndoChangeSetWith
	if args.Op == "redo" {
		fn = d.store.RedoChangeSetWith
	}
	r, err := fn(args.ChangeSet, who, args.OnLater)
	return &UndoToolResult{Results: []data.UndoResult{r}}, err
}

func (d *DataTools) applyProp(actor core.Actor, args propOpArgs) (map[string]any, error) {
	ref, err := needRef(args.Kind, args.ID)
	if err != nil {
		return nil, err
	}
	op := data.PropOp{Op: args.Op, Prop: strings.TrimSpace(args.Prop), Value: args.Value, Values: args.Values, Dir: args.Dir, Action: "record.prop." + args.Op}
	cs, changes, err := d.store.ApplyPropOp([]core.Ref{ref}, op, agentActor(actor, args.By))
	if err != nil {
		return nil, err
	}
	rec, err := d.store.Get(changes[0].Ref)
	if err != nil {
		return nil, fmt.Errorf("read back: %w", err)
	}
	return map[string]any{"record": rec, "changes": changes, "changeSet": cs}, nil
}
