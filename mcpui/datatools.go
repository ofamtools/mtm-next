package mcpui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
)

// Data tool names. Reads are open: they are never refused and carry no
// rights check. Writes are open and prefer archive over delete.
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
)

// DefaultAgentID is the actor ID of writes made over MCP without a "by".
const DefaultAgentID = "mcp"

// defaultHistoryLimit bounds data.history when no limit is given.
const defaultHistoryLimit = 50

// DataTools serves the data.* tools over a store. Getenv reads the
// environment (nil falls back to os.Getenv).
type DataTools struct {
	store  *data.Store
	Getenv func(string) string
	// Run runs git and gh for branch.sync and pr.sync (nil: data.ExecRunner).
	Run data.CommandRunner
}

// NewDataTools returns the data tools over store.
func NewDataTools(store *data.Store) *DataTools { return &DataTools{store: store} }

func (d *DataTools) env(name string) string {
	if d.Getenv != nil {
		return d.Getenv(name)
	}
	return os.Getenv(name)
}

// --- arguments and results ----------------------------------------------------

// SchemasArgs are the arguments of data.schemas.
type SchemasArgs struct {
	Kind string `json:"kind,omitempty"`
}

// SchemasResult is what data.schemas returns. Each schema's StatusColumns
// include the universal ones every record has.
type SchemasResult struct {
	Schemas []data.Schema `json:"schemas"`
}

// GetArgs are the arguments of data.get.
type GetArgs struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

// RelatedArgs are the arguments of data.related.
type RelatedArgs struct {
	Kind      string `json:"kind"`
	ID        string `json:"id"`
	Relation  string `json:"relation,omitempty"`
	Direction string `json:"direction,omitempty"`
}

// RelatedResult is what data.related returns: the relations on the ref and
// the stored records at their other ends.
type RelatedResult struct {
	Relations []data.Relation `json:"relations"`
	Records   []data.Record   `json:"records"`
}

// TaskTreeArgs are the arguments of data.task_tree.
type TaskTreeArgs struct {
	IncludeArchived bool `json:"includeArchived,omitempty"`
}

// TaskTreeResult is what data.task_tree returns.
type TaskTreeResult struct {
	Tasks []data.TaskNode `json:"tasks"`
}

// HistoryArgs are the arguments of data.history. Kind alone selects the
// change sets that touched a noun; kind and id, one record.
type HistoryArgs struct {
	Kind  string `json:"kind,omitempty"`
	ID    string `json:"id,omitempty"`
	Limit int    `json:"limit,omitempty"`
}

// HistoryResult is what data.history returns, newest first.
type HistoryResult struct {
	ChangeSets []data.ChangeSet `json:"changeSets"`
	Latest     int64            `json:"latest"`
}

// CreateNoteArgs are the arguments of data.create_note.
type CreateNoteArgs struct {
	ID    string    `json:"id,omitempty"`
	Title string    `json:"title,omitempty"`
	Body  string    `json:"body,omitempty"`
	Task  string    `json:"task,omitempty"`
	About *core.Ref `json:"about,omitempty"`
	By    string    `json:"by,omitempty"`
}

// CreateNoteResult is what data.create_note returns.
type CreateNoteResult struct {
	Note     *data.Record   `json:"note"`
	Relation *data.Relation `json:"relation,omitempty"`
}

// RecordAgentInputArgs are the arguments of data.record_agent_input.
type RecordAgentInputArgs struct {
	Pane string `json:"pane"`
	By   string `json:"by,omitempty"`
}

// SuggestCommandArgs are the arguments of data.suggest_command.
type SuggestCommandArgs struct {
	ID         string `json:"id,omitempty"`
	Title      string `json:"title"`
	Command    string `json:"command"`
	ScriptPath string `json:"scriptPath,omitempty"`
	Cwd        string `json:"cwd,omitempty"`
	Notes      string `json:"notes,omitempty"`
	Pane       string `json:"pane,omitempty"`
	Task       string `json:"task,omitempty"`
	By         string `json:"by,omitempty"`
}

// SuggestCommandResult is what data.suggest_command returns.
type SuggestCommandResult struct {
	Command *data.Record `json:"command"`
}

// AddContextArgs are the arguments of data.add_context.
type AddContextArgs struct {
	ID          string `json:"id,omitempty"`
	Title       string `json:"title,omitempty"`
	Value       string `json:"value"`
	ContextKind string `json:"contextKind,omitempty"`
	Language    string `json:"language,omitempty"`
	Source      string `json:"source,omitempty"`
	Line        int    `json:"line,omitempty"`
	Col         int    `json:"col,omitempty"`
	Pane        string `json:"pane,omitempty"`
	Task        string `json:"task,omitempty"`
	By          string `json:"by,omitempty"`
}

// AddContextResult is what data.add_context returns.
type AddContextResult struct {
	Context      *data.Record   `json:"context"`
	Relation     *data.Relation `json:"relation,omitempty"`
	Deduplicated bool           `json:"deduplicated,omitempty"`
}

// LogQAArgs are the arguments of data.log_qa.
type LogQAArgs struct {
	ID      string `json:"id,omitempty"`
	Prompt  string `json:"prompt"`
	Answer  string `json:"answer"`
	Details string `json:"details,omitempty"`
	Page    string `json:"page,omitempty"`
	Pane    string `json:"pane,omitempty"`
	Task    string `json:"task,omitempty"`
	By      string `json:"by,omitempty"`
}

// LogQAResult is what data.log_qa returns.
type LogQAResult struct {
	Question *data.Record `json:"question"`
	Page     *data.Record `json:"page,omitempty"`
	CardID   string       `json:"cardId,omitempty"`
}

// CreateRecordArgs are the arguments of schema-driven data.create.
type CreateRecordArgs struct {
	Kind   string         `json:"kind"`
	ID     string         `json:"id,omitempty"`
	Fields map[string]any `json:"fields,omitempty"`
	By     string         `json:"by,omitempty"`
}

// UpdateRecordArgs are the arguments of schema-driven data.update.
type UpdateRecordArgs struct {
	Kind       string         `json:"kind"`
	ID         string         `json:"id"`
	Fields     map[string]any `json:"fields"`
	IfRevision int64          `json:"ifRevision,omitempty"`
	By         string         `json:"by,omitempty"`
}

// ToolSpecs returns the data tool schemas from tools.json.
func (d *DataTools) ToolSpecs() []ToolSpec {
	var st *data.Store
	if d != nil {
		st = d.store
	}
	return toolSpecsForGroup("data", st)
}

// agentActor is the actor of a data write: always an agent, so a write over
// MCP never passes for the owner's own (RecordPaneInput moves promptedAt only
// for a user).
func agentActor(base core.Actor, by string) core.Actor {
	actor := core.Actor{Kind: "agent", ID: base.ID, Label: base.Label}
	if by != "" {
		actor.ID = by
	}
	if actor.ID == "" {
		actor.ID = DefaultAgentID
	}
	return actor
}

// Call runs one data tool with JSON arguments via the unified Dispatcher.
func (d *DataTools) Call(ctx context.Context, actor core.Actor, toolName string, rawArgs json.RawMessage) (any, error) {
	return (&Toolbox{Data: d, Getenv: d.Getenv}).Call(ctx, actor, toolName, rawArgs)
}

// --- reads ----------------------------------------------------------------------

// Schemas is data.schemas.
func (d *DataTools) Schemas(args SchemasArgs) (*SchemasResult, error) {
	out := &SchemasResult{Schemas: []data.Schema{}}
	for _, s := range d.store.Registry().List() {
		if args.Kind != "" && s.Kind != args.Kind {
			continue
		}
		s.StatusColumns = s.AllStatusColumns()
		out.Schemas = append(out.Schemas, s)
	}
	return out, nil
}

func needRef(kind, id string) (core.Ref, error) {
	if kind == "" || id == "" {
		return core.Ref{}, errors.New("kind and id are required")
	}
	return core.Ref{Kind: kind, ID: id}, nil
}

// Get is data.get; a served record is read as its source serves it now
// (GetCurrent).
func (d *DataTools) Get(args GetArgs) (*data.Record, error) {
	ref, err := needRef(args.Kind, args.ID)
	if err != nil {
		return nil, err
	}
	return d.store.GetCurrent(ref)
}

// Related is data.related.
func (d *DataTools) Related(args RelatedArgs) (*RelatedResult, error) {
	ref, err := needRef(args.Kind, args.ID)
	if err != nil {
		return nil, err
	}
	dir := data.Both
	switch strings.ToLower(args.Direction) {
	case "", data.DirectionBoth:
	case data.DirectionOutgoing, "out":
		dir = data.Outgoing
	case data.DirectionIncoming, "in":
		dir = data.Incoming
	default:
		return nil, fmt.Errorf("direction %q is not one of outgoing (out), incoming (in), both", args.Direction)
	}
	out := &RelatedResult{Relations: []data.Relation{}, Records: []data.Record{}}
	rels, err := d.store.Related(ref, args.Relation, dir)
	if err != nil {
		return nil, err
	}
	recs, err := d.store.RelatedRecords(ref, args.Relation, dir)
	if err != nil {
		return nil, err
	}
	out.Relations = append(out.Relations, rels...)
	out.Records = append(out.Records, recs...)
	return out, nil
}

// TaskTree is data.task_tree.
func (d *DataTools) TaskTree(args TaskTreeArgs) (*TaskTreeResult, error) {
	tree, err := d.store.TaskTree(args.IncludeArchived)
	if err != nil {
		return nil, err
	}
	if tree == nil {
		tree = []data.TaskNode{}
	}
	return &TaskTreeResult{Tasks: tree}, nil
}

// History is data.history.
func (d *DataTools) History(args HistoryArgs) (*HistoryResult, error) {
	var ref *core.Ref
	switch {
	case args.Kind != "":
		ref = &core.Ref{Kind: args.Kind, ID: args.ID}
	case args.ID != "":
		return nil, errors.New("id needs a kind")
	}
	limit := args.Limit
	if limit <= 0 {
		limit = defaultHistoryLimit
	}
	sets, err := d.store.History(ref, limit)
	if err != nil {
		return nil, err
	}
	latest, err := d.store.LatestChangeSetNumber()
	if err != nil {
		return nil, err
	}
	if sets == nil {
		sets = []data.ChangeSet{}
	}
	return &HistoryResult{ChangeSets: sets, Latest: latest}, nil
}

// --- safe writes ------------------------------------------------------------------

// CreateNote is data.create_note: it stores a note and relates it to the
// record it is about. The record does not have to exist: the relation keeps
// the reference.
func (d *DataTools) CreateNote(actor core.Actor, args CreateNoteArgs) (*CreateNoteResult, error) {
	fields := map[string]any{}
	if args.Title != "" {
		fields["title"] = args.Title
	}
	if args.Body != "" {
		fields["body"] = args.Body
	}
	if args.Task != "" {
		fields["task"] = taskRef(args.Task)
	}
	note, _, err := d.store.Create(data.CreateInput{Kind: data.KindNote, ID: args.ID, Fields: fields}, actor)
	if err != nil {
		return nil, err
	}
	if root := d.store.FilesRoot(); root != "" && args.Body != "" {
		managedPath, werr := data.WriteManagedFile(root, data.CategoryNotes, note.ID, args.Title, ".md", args.Body)
		if werr != nil {
			return nil, werr
		}
		if updated, _, perr := d.store.Patch(data.PatchInput{
			Ref:     note.Ref(),
			Fields:  map[string]any{"filePath": managedPath, "path": managedPath},
			Summary: "record managed file path",
		}, actor); perr == nil && updated != nil {
			note = updated
		}
	}
	out := &CreateNoteResult{Note: note}
	if args.About != nil && args.About.Kind != "" && args.About.ID != "" {
		if out.Relation, _, err = d.store.Relate(data.RelateInput{From: note.Ref(), Kind: data.RelAbout, To: *args.About}, actor); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// RecordAgentInput is data.record_agent_input. The actor is always an agent,
// so the pane's promptedAt does not move.
func (d *DataTools) RecordAgentInput(actor core.Actor, args RecordAgentInputArgs) (*data.Record, error) {
	if args.Pane == "" {
		return nil, errors.New("pane is required")
	}
	rec, _, err := d.store.RecordPaneInput(paneRef(args.Pane), agentActor(actor, ""))
	return rec, err
}

func (d *DataTools) inheritPaneTask(paneID, taskID string) string {
	if taskID != "" || paneID == "" {
		return taskID
	}
	return contentPaneTask(lookupContentPane(d.store, paneID), taskID)
}

// SuggestCommand is data.suggest_command: it creates a KindCommand record
// bound to the pane and inheriting its task when omitted.
func (d *DataTools) SuggestCommand(actor core.Actor, args SuggestCommandArgs) (*SuggestCommandResult, error) {
	if strings.TrimSpace(args.Title) == "" {
		return nil, errors.New("title is required")
	}
	if strings.TrimSpace(args.Command) == "" {
		return nil, errors.New("command is required")
	}
	taskID := d.inheritPaneTask(args.Pane, args.Task)
	fields := map[string]any{
		"title":   strings.TrimSpace(args.Title),
		"command": args.Command,
		"status":  "pending",
	}
	if args.ScriptPath != "" {
		fields["scriptPath"] = args.ScriptPath
	}
	if args.Cwd != "" {
		fields["cwd"] = args.Cwd
	}
	if args.Notes != "" {
		fields["notes"] = args.Notes
	}
	if args.Pane != "" {
		fields["pane"] = paneRef(args.Pane)
	}
	if taskID != "" {
		fields["task"] = taskRef(taskID)
	}
	rec, _, err := d.store.Create(data.CreateInput{Kind: data.KindCommand, ID: args.ID, Fields: fields}, actor)
	if err != nil {
		return nil, err
	}
	return &SuggestCommandResult{Command: rec}, nil
}

var validContextSources = []string{"prompt", "response", "screen", "tool", "curated"}

func classifyContext(value, explicitKind, explicitTitle, language string) (kind, title, canonKey string) {
	kind = data.ContextKindAsGiven(value, explicitKind)
	val := strings.TrimSpace(value)
	if kind == "code" {
		val = strings.Trim(strings.ReplaceAll(value, "\r\n", "\n"), "\n")
	}
	title, canonKey = data.DeriveContextTitleAndCanon(val, kind, explicitTitle, language)
	return kind, title, canonKey
}

// AddContext is data.add_context: it creates or deduplicates a KindContext
// record bound to the pane and its task (plus RelContext relations).
func (d *DataTools) AddContext(actor core.Actor, args AddContextArgs) (*AddContextResult, error) {
	if strings.TrimSpace(args.Value) == "" {
		return nil, errors.New("value is required")
	}
	source := strings.ToLower(strings.TrimSpace(args.Source))
	if source == "" {
		source = "tool"
	}
	if !slices.Contains(validContextSources, source) {
		return nil, fmt.Errorf("source %q is not one of %s", args.Source, strings.Join(validContextSources, ", "))
	}
	taskID := d.inheritPaneTask(args.Pane, args.Task)
	lang := strings.TrimSpace(args.Language)
	kind, title, canonKey := classifyContext(args.Value, args.ContextKind, args.Title, lang)
	val := strings.TrimSpace(args.Value)
	if kind == "code" {
		val = strings.Trim(strings.ReplaceAll(args.Value, "\r\n", "\n"), "\n")
	}

	// Dedupe against existing active KindContext records with the same canonKey
	// within the same task (or same pane when no task is set).
	existing, _ := d.store.FindContextInScope(canonKey, taskID, args.Pane)

	var rec *data.Record
	deduped := false
	if existing != nil {
		deduped = true
		rec = existing
		patchFields := map[string]any{}
		if taskID != "" {
			if _, ok := rec.RefField("task"); !ok {
				patchFields["task"] = taskRef(taskID)
			}
		}
		if args.Pane != "" {
			if _, ok := rec.RefField("pane"); !ok {
				patchFields["pane"] = paneRef(args.Pane)
			}
		}
		if args.Line > 0 && rec.Text("line") == "" {
			patchFields["line"] = args.Line
		}
		if args.Col > 0 && rec.Text("col") == "" {
			patchFields["col"] = args.Col
		}
		if lang != "" && rec.Text("language") == "" {
			patchFields["language"] = lang
		}
		// Upgrade bare PR ref to full URL if provided.
		if kind != "code" && strings.HasPrefix(strings.ToLower(val), "http") && !strings.HasPrefix(strings.ToLower(rec.Text("value")), "http") {
			patchFields["value"] = val
		}
		if len(patchFields) > 0 {
			updated, _, err := d.store.Patch(data.PatchInput{Ref: rec.Ref(), Fields: patchFields, Summary: "update deduplicated context"}, actor)
			if err != nil {
				return nil, err
			}
			rec = updated
		}
	} else {
		fields := map[string]any{
			"title":       title,
			"value":       val,
			"contextKind": kind,
			"source":      source,
			"canonKey":    canonKey,
		}
		if lang != "" {
			fields["language"] = lang
		}
		if args.Line > 0 {
			fields["line"] = args.Line
		}
		if args.Col > 0 {
			fields["col"] = args.Col
		}
		if args.Pane != "" {
			fields["pane"] = paneRef(args.Pane)
		}
		if taskID != "" {
			fields["task"] = taskRef(taskID)
		}
		var err error
		rec, _, err = d.store.Create(data.CreateInput{Kind: data.KindContext, ID: args.ID, Fields: fields}, actor)
		if err != nil {
			return nil, err
		}
	}

	out := &AddContextResult{Context: rec, Deduplicated: deduped}
	if args.Pane != "" {
		rel, _, err := d.store.Relate(data.RelateInput{From: paneRef(args.Pane), Kind: data.RelContext, To: rec.Ref()}, actor)
		if err != nil {
			return nil, err
		}
		out.Relation = rel
	}
	if taskID != "" {
		rel, _, err := d.store.Relate(data.RelateInput{From: taskRef(taskID), Kind: data.RelContext, To: rec.Ref()}, actor)
		if err != nil {
			return nil, err
		}
		if out.Relation == nil {
			out.Relation = rel
		}
	}
	return out, nil
}

// LogQA is data.log_qa: it records an owner-asked Q&A pair as a KindQuestion
// with questionKind "qa" and status "answered" (never triggering attention),
// and optionally appends a read Q&A card to the named page without unread nagging.
func (d *DataTools) LogQA(actor core.Actor, args LogQAArgs) (*LogQAResult, error) {
	prompt := strings.TrimSpace(args.Prompt)
	if prompt == "" {
		return nil, errors.New("prompt is required")
	}
	answer := strings.TrimSpace(args.Answer)
	if answer == "" {
		return nil, errors.New("answer is required")
	}
	taskID := d.inheritPaneTask(args.Pane, args.Task)
	now := time.Now().UTC().Format(data.TimeFormat)

	out := &LogQAResult{}
	qFields := map[string]any{
		"prompt":       prompt,
		"questionKind": "qa",
		"answer":       answer,
		"status":       badgeAnswered,
		"answeredAt":   now,
	}
	if args.Details != "" {
		qFields["details"] = args.Details
	}
	if args.Pane != "" {
		qFields["pane"] = paneRef(args.Pane)
	}
	if taskID != "" {
		qFields["task"] = taskRef(taskID)
	}

	if slug := strings.TrimSpace(args.Page); slug != "" {
		r := New(d.store)
		page, err := r.findPage(args.Pane, slug)
		switch {
		case errors.Is(err, data.ErrNotFound):
			kind, title := "custom", "Q&A"
			if slices.Contains(pageKinds, slug) {
				kind, title = slug, strings.ToUpper(slug[:1])+slug[1:]
			} else if !strings.EqualFold(slug, "qa") {
				title = slug
			}
			created, cerr := r.CreatePage(actor, CreatePageArgs{
				Pane:     args.Pane,
				Task:     taskID,
				Title:    title,
				Slug:     slug,
				PageKind: kind,
				Root:     ui.ViewNode{Kind: ui.KindVStack, Gap: 1},
			})
			if cerr != nil {
				return nil, cerr
			}
			if page, err = d.store.Get(created.Ref); err != nil {
				return nil, err
			}
		case err != nil:
			return nil, err
		case page.IsArchived():
			if page, _, err = d.store.Restore(page.Ref(), actor); err != nil {
				return nil, err
			}
		}
		root, err := PageRoot(*page)
		if err != nil {
			return nil, err
		}
		cardID := "qa-" + fmt.Sprintf("%x", time.Now().UnixNano())
		body := answer
		if args.Details != "" {
			body = args.Details + "\n\n" + answer
		}
		card := ui.ViewNode{
			ID:        cardID,
			Kind:      ui.KindCard,
			Title:     prompt,
			Scope:     ScopeQuestion,
			Focusable: true,
			Unread:    false,
			Border:    true,
			Tone:      "success",
			Badges:    []ui.Badge{{Text: "qa", Tone: "muted"}},
			Facts:     map[string]any{"answered": true, "questionKind": "qa"},
			Props: map[string]any{
				propAnswer:     map[string]any{"answer": answer},
				propAnsweredAt: now,
				propAnsweredBy: actor,
			},
			Children: []ui.ViewNode{{
				ID:    cardID + ".body",
				Kind:  ui.KindMarkdown,
				Props: map[string]any{"markdown": body},
			}},
		}
		if err := insert(&root, card, ModeAppend, ""); err != nil {
			return nil, err
		}
		savedPage, err := r.savePage(page, root, map[string]any{"viewedAt": data.WriteTime{}}, actor)
		if err != nil {
			return nil, err
		}
		out.Page = savedPage
		out.CardID = cardID
		qFields["page"] = savedPage.Ref()
		qFields["cardId"] = cardID
	}

	qRec, _, err := d.store.Create(data.CreateInput{Kind: data.KindQuestion, ID: args.ID, Fields: qFields}, actor)
	if err != nil {
		return nil, err
	}
	out.Question = qRec
	return out, nil
}

func coerceSchemaFields(schema data.Schema, raw map[string]any, forUpdate bool) map[string]any {
	out := make(map[string]any, len(raw))
	for k, v := range raw {
		if f, ok := schema.Field(k); ok && f.Type == core.ParamRef && len(f.RefKinds) == 1 {
			if s, isStr := v.(string); isStr {
				s = strings.TrimSpace(s)
				if s == "" {
					if forUpdate {
						out[k] = nil
					}
					continue
				}
				out[k] = core.Ref{Kind: f.RefKinds[0], ID: s}
				continue
			}
		}
		out[k] = v
	}
	return out
}

// CreateRecord is data.create: schema-driven record creation over data.Registry,
// auto-binding pane from context/env and inheriting task from the pane when the
// schema declares those fields.
func (d *DataTools) CreateRecord(actor core.Actor, args CreateRecordArgs) (*data.Record, error) {
	if strings.TrimSpace(args.Kind) == "" {
		return nil, errors.New("kind is required")
	}
	schema, registered := d.store.Registry().Get(args.Kind)
	if !registered {
		return nil, fmt.Errorf("unknown schema kind %q (see data.schemas)", args.Kind)
	}
	fields := coerceSchemaFields(schema, args.Fields, false)

	envPane := strings.TrimSpace(d.env(EnvPaneID))
	envTask := strings.TrimSpace(d.env(EnvTaskID))

	if f, hasPane := schema.Field("pane"); hasPane && f.Type == core.ParamRef {
		if _, set := fields["pane"]; !set && envPane != "" {
			fields["pane"] = paneRef(envPane)
		}
	}
	if f, hasTask := schema.Field("task"); hasTask && f.Type == core.ParamRef {
		if _, set := fields["task"]; !set {
			paneID := envPane
			if ref, ok := data.AsRef(fields["pane"]); ok && ref.Kind == data.KindPane {
				paneID = ref.ID
			}
			taskID := envTask
			if taskID == "" {
				taskID = d.inheritPaneTask(paneID, "")
			}
			if taskID != "" {
				fields["task"] = taskRef(taskID)
			}
		}
	}

	for _, f := range schema.Fields {
		if !f.Required || f.Default != nil {
			continue
		}
		v, ok := fields[f.Name]
		if !ok || v == nil || strings.TrimSpace(data.Text(v)) == "" {
			return nil, fmt.Errorf("field %q is required for %s", f.Name, args.Kind)
		}
	}

	rec, _, err := d.store.Create(data.CreateInput{Kind: args.Kind, ID: args.ID, Fields: fields}, actor)
	if err != nil {
		return rec, err
	}
	// A schema that declares an outgoing claim of panes is claimed by the pane
	// that created the record.
	if envPane != "" {
		for _, rel := range schema.Relations {
			if rel.Kind != data.RelClaim || (rel.Direction != "" && rel.Direction != "outgoing") || !slices.Contains(rel.TargetKinds, data.KindPane) {
				continue
			}
			if _, _, err := d.store.Relate(data.RelateInput{From: rec.Ref(), Kind: data.RelClaim, To: paneRef(envPane)}, actor); err != nil {
				return rec, err
			}
		}
	}
	return rec, nil
}

// UpdateRecord is data.update: schema-driven partial patch of any record.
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
	rec, _, err := d.store.Patch(data.PatchInput{
		Ref:        ref,
		Fields:     fields,
		IfRevision: args.IfRevision,
	}, actor)
	return rec, err
}
