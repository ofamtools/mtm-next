package records

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/core"
)

var validContextSources = []string{"prompt", "response", "screen", "tool", "curated"}

// CreateNoteSpec configures managed note creation and optional about-link attachment.
type CreateNoteSpec struct {
	ID      string
	Title   string
	Body    string
	Task    string
	About   *values.Ref
	ActorID string
}

// CreateDocumentSpec configures managed document creation and pane/task linking.
type CreateDocumentSpec struct {
	ID       string
	Title    string
	FilePath string
	BaseDir  string
	Cwd      string
	Summary  string
	Body     string
	Pane     string
	Task     string
	Turn     string
	ActorID  string
}

// AddContextSpec configures canonical context item creation or deduplication.
type AddContextSpec struct {
	ID          string
	Title       string
	Value       string
	ContextKind string
	Language    string
	Source      string
	Line        int
	Col         int
	Pane        string
	Task        string
	Turn        string
	ActorID     string
}

// --- Thin *Records entry-point delegates (<= 3 statements each) --------------

// CreateNote creates a note record, writes its managed Markdown file when configured,
// and optionally attaches it via an about relation.
func (r *Records) CreateNote(spec CreateNoteSpec) (values.Map, error) {
	return r.engine.createNote(spec)
}

// CreateDocument creates a document record, writes a managed Markdown file when no
// filePath is given, and links the creating pane via a created relation.
func (r *Records) CreateDocument(spec CreateDocumentSpec) (values.Map, error) {
	return r.engine.createDocument(spec)
}

// AddContext creates or deduplicates a canonical context record in pane/task scope
// and links it via context relations.
func (r *Records) AddContext(spec AddContextSpec) (values.Map, error) {
	return r.engine.addContext(spec)
}

// RecordAgentInput stamps lastAgentInputAt and lastAgentBy on pane without moving promptedAt.
func (r *Records) RecordAgentInput(paneID, actorID string) (values.Record, error) {
	return r.engine.recordAgentInput(paneID, actorID)
}

// --- *engine implementations -------------------------------------------------

func trimKindPrefix(raw, kind string) string {
	return strings.TrimPrefix(strings.TrimSpace(raw), kind+":")
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func setNonEmptyStrings(fields map[string]any, pairs ...string) {
	for i := 0; i+1 < len(pairs); i += 2 {
		if pairs[i+1] != "" {
			fields[pairs[i]] = pairs[i+1]
		}
	}
}

func setScopeRefFields(fields map[string]any, paneID, taskID string) {
	if paneID != "" {
		fields["pane"] = core.Ref{Kind: data.KindPane, ID: paneID}
	}
	if taskID != "" {
		fields["task"] = core.Ref{Kind: data.KindTask, ID: taskID}
	}
}

func refFieldID(rec *data.Record, field string) string {
	if rec != nil {
		if ref, ok := rec.RefField(field); ok {
			return ref.ID
		}
	}
	return ""
}

func (e *engine) lookupPaneRecord(paneID string) *data.Record {
	paneID = trimKindPrefix(paneID, data.KindPane)
	if paneID == "" {
		return nil
	}
	rec, _ := e.store.Get(core.Ref{Kind: data.KindPane, ID: paneID})
	return rec
}

func (e *engine) paneTaskID(paneID string) string {
	return refFieldID(e.lookupPaneRecord(paneID), "task")
}

func setContentBaseDir(fields map[string]any, baseDir, cwd, filePath string, pane *data.Record) {
	dir := firstNonEmpty(baseDir, cwd, data.MarkdownFileDir(filePath))
	if dir == "" && pane != nil {
		dir = strings.TrimSpace(pane.Text("cwd"))
	}
	setNonEmptyStrings(fields, "baseDir", dir)
}

func writeManagedMarkdown(e *engine, category string, rec *data.Record, title, body string, includePath bool, actor core.Actor) (*data.Record, error) {
	root := e.store.FilesRoot()
	if root == "" || body == "" {
		return rec, nil
	}
	managedPath, err := data.WriteManagedFile(root, category, rec.ID, title, ".md", body)
	if err != nil {
		return nil, err
	}
	patch := map[string]any{"filePath": managedPath}
	if includePath {
		patch["path"] = managedPath
	} else if rec.Text("baseDir") == "" {
		patch["baseDir"] = filepath.Dir(managedPath)
	}
	if updated, cs, perr := e.store.Patch(data.PatchInput{
		Ref:     rec.Ref(),
		Fields:  patch,
		Summary: "record managed file path",
	}, actor); perr == nil && updated != nil {
		e.invalidateChangeSet(cs)
		return updated, nil
	}
	return rec, nil
}

func relateFromScope(e *engine, paneID, taskID, relKind string, to core.Ref, actor core.Actor) (*data.Relation, error) {
	var first *data.Relation
	for _, from := range []core.Ref{{Kind: data.KindPane, ID: paneID}, {Kind: data.KindTask, ID: taskID}} {
		if from.ID == "" {
			continue
		}
		rel, cs, err := e.store.Relate(data.RelateInput{From: from, Kind: relKind, To: to}, actor)
		if err != nil {
			return nil, err
		}
		e.invalidateChangeSet(cs)
		if first == nil {
			first = rel
		}
	}
	return first, nil
}

func (e *engine) linkToTurn(target core.Ref, turn string, actor core.Actor) error {
	turnID := trimKindPrefix(turn, data.KindTurn)
	if turnID == "" || target.Kind == "" || target.ID == "" || target.Kind == data.KindTurn {
		return nil
	}
	if err := data.LinkToTurn(e.store, target, turnID, actor); err != nil {
		return err
	}
	from := valueRef(target)
	to := values.Ref{Kind: data.KindTurn, ID: turnID}
	e.entities.Delete(from)
	e.entities.Delete(to)
	e.invalidateWithDerived([]values.Ref{from, to}, []string{from.Kind, to.Kind}, []values.DepKey{
		values.RelationDep(from, data.RelSpawnedBy), values.RelationDep(to, data.RelSpawnedBy),
	})
	return nil
}

func (e *engine) createNote(spec CreateNoteSpec) (values.Map, error) {
	actor := actorOf(spec.ActorID, e.actor)
	fields := map[string]any{}
	setNonEmptyStrings(fields, "title", spec.Title, "body", spec.Body)
	setScopeRefFields(fields, "", trimKindPrefix(spec.Task, data.KindTask))

	note, cs, err := e.store.Create(data.CreateInput{
		Kind:   data.KindNote,
		ID:     strings.TrimSpace(spec.ID),
		Fields: fields,
	}, actor)
	if err != nil {
		return nil, err
	}
	e.invalidateChangeSet(cs)

	if note, err = writeManagedMarkdown(e, data.CategoryNotes, note, spec.Title, spec.Body, true, actor); err != nil {
		return nil, err
	}

	out := values.Map{"note": note}
	if spec.About != nil && !spec.About.IsZero() {
		rel, relCS, err := e.store.Relate(data.RelateInput{
			From: note.Ref(),
			Kind: data.RelAbout,
			To:   coreRef(*spec.About),
		}, actor)
		if err != nil {
			return nil, err
		}
		e.invalidateChangeSet(relCS)
		out["relation"] = rel
	}
	return out, nil
}

func (e *engine) createDocument(spec CreateDocumentSpec) (values.Map, error) {
	title := strings.TrimSpace(spec.Title)
	if title == "" && spec.FilePath != "" {
		title = filepath.Base(spec.FilePath)
	}
	if title == "" {
		return nil, errors.New("title or filePath is required")
	}

	paneID := trimKindPrefix(spec.Pane, data.KindPane)
	taskID := trimKindPrefix(spec.Task, data.KindTask)
	pane := e.lookupPaneRecord(paneID)
	resolvedTask := cmp.Or(taskID, refFieldID(pane, "task"))

	fields := map[string]any{"title": title}
	setContentBaseDir(fields, spec.BaseDir, spec.Cwd, spec.FilePath, pane)
	setNonEmptyStrings(fields, "filePath", spec.FilePath, "summary", spec.Summary, "body", spec.Body)
	setScopeRefFields(fields, "", resolvedTask)

	actor := actorOf(spec.ActorID, e.actor)
	doc, cs, err := e.store.Create(data.CreateInput{
		Kind:   data.KindDocument,
		ID:     strings.TrimSpace(spec.ID),
		Fields: fields,
	}, actor)
	if err != nil {
		return nil, err
	}
	e.invalidateChangeSet(cs)

	if spec.FilePath == "" {
		if doc, err = writeManagedMarkdown(e, data.CategoryDocuments, doc, title, spec.Body, false, actor); err != nil {
			return nil, err
		}
	}

	rel, err := relateFromScope(e, paneID, "", data.RelCreated, doc.Ref(), actor)
	if err != nil {
		return nil, err
	}
	if err := e.linkToTurn(doc.Ref(), spec.Turn, actor); err != nil {
		return nil, err
	}
	out := values.Map{"document": doc}
	if rel != nil {
		out["relation"] = rel
	}
	return out, nil
}

func (e *engine) addContext(spec AddContextSpec) (values.Map, error) {
	if strings.TrimSpace(spec.Value) == "" {
		return nil, errors.New("value is required")
	}
	source := cmp.Or(strings.ToLower(strings.TrimSpace(spec.Source)), "tool")
	if !slices.Contains(validContextSources, source) {
		return nil, fmt.Errorf("source %q is not one of %s", spec.Source, strings.Join(validContextSources, ", "))
	}

	paneID := trimKindPrefix(spec.Pane, data.KindPane)
	taskID := cmp.Or(trimKindPrefix(spec.Task, data.KindTask), e.paneTaskID(paneID))
	lang := strings.TrimSpace(spec.Language)
	kind := data.ContextKindAsGiven(spec.Value, spec.ContextKind)
	val := strings.TrimSpace(spec.Value)
	if kind == "code" {
		val = strings.Trim(strings.ReplaceAll(spec.Value, "\r\n", "\n"), "\n")
	}
	title, canonKey := data.DeriveContextTitleAndCanon(val, kind, spec.Title, lang)

	opt := map[string]any{}
	setNonEmptyStrings(opt, "language", lang)
	if spec.Line > 0 {
		opt["line"] = spec.Line
	}
	if spec.Col > 0 {
		opt["col"] = spec.Col
	}
	setScopeRefFields(opt, paneID, taskID)

	actor := actorOf(spec.ActorID, e.actor)
	rec, _ := e.store.FindContextInScope(canonKey, taskID, paneID)
	deduped := rec != nil
	if deduped {
		patch := map[string]any{}
		for k, v := range opt {
			if rec.Text(k) == "" && refFieldID(rec, k) == "" {
				patch[k] = v
			}
		}
		if kind != "code" && strings.HasPrefix(strings.ToLower(val), "http") && !strings.HasPrefix(strings.ToLower(rec.Text("value")), "http") {
			patch["value"] = val
		}
		if len(patch) > 0 {
			updated, cs, err := e.store.Patch(data.PatchInput{
				Ref:     rec.Ref(),
				Fields:  patch,
				Summary: "update deduplicated context",
			}, actor)
			if err != nil {
				return nil, err
			}
			e.invalidateChangeSet(cs)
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
		maps.Copy(fields, opt)
		created, cs, err := e.store.Create(data.CreateInput{
			Kind:   data.KindContext,
			ID:     strings.TrimSpace(spec.ID),
			Fields: fields,
		}, actor)
		if err != nil {
			return nil, err
		}
		e.invalidateChangeSet(cs)
		rec = created
	}

	rel, err := relateFromScope(e, paneID, taskID, data.RelContext, rec.Ref(), actor)
	if err != nil {
		return nil, err
	}
	if err := e.linkToTurn(rec.Ref(), spec.Turn, actor); err != nil {
		return nil, err
	}
	out := values.Map{"context": rec}
	if rel != nil {
		out["relation"] = rel
	}
	if deduped {
		out["deduplicated"] = true
	}
	return out, nil
}

func (e *engine) recordAgentInput(paneID, actorID string) (values.Record, error) {
	paneID = trimKindPrefix(paneID, data.KindPane)
	if paneID == "" {
		return values.Record{}, errors.New("pane is required")
	}
	actor := actorOf(actorID, e.actor)
	rec, cs, err := e.store.RecordPaneInput(core.Ref{Kind: data.KindPane, ID: paneID}, actor)
	if err != nil {
		return values.Record{}, err
	}
	e.invalidateChangeSet(cs)
	projected := e.projector().record(*rec)
	if e.canUseEntityCache(projected.Kind()) {
		e.entities.Put(projected)
	}
	return projected, nil
}
