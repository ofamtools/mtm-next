package mcpui

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/internal/pageview"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
)

type (
	CreateNoteArgs struct {
		ID    string    `json:"id,omitempty"`
		Title string    `json:"title,omitempty"`
		Body  string    `json:"body,omitempty"`
		Task  string    `json:"task,omitempty"`
		About *core.Ref `json:"about,omitempty"`
		By    string    `json:"by,omitempty"`
	}
	RecordAgentInputArgs struct {
		Pane string `json:"pane"`
		By   string `json:"by,omitempty"`
	}
	SuggestCommandArgs struct {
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
	SuggestCommandResult struct {
		Command *data.Record `json:"command"`
	}
	CreateDocumentArgs struct {
		ID       string `json:"id,omitempty"`
		Title    string `json:"title,omitempty"`
		FilePath string `json:"filePath,omitempty"`
		BaseDir  string `json:"baseDir,omitempty"`
		Cwd      string `json:"cwd,omitempty"`
		Summary  string `json:"summary,omitempty"`
		Body     string `json:"body,omitempty"`
		Pane     string `json:"pane,omitempty"`
		Task     string `json:"task,omitempty"`
		By       string `json:"by,omitempty"`
	}
	CreateDocumentResult struct {
		Document *data.Record   `json:"document"`
		Relation *data.Relation `json:"relation,omitempty"`
	}
	AddContextArgs struct {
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
	AddContextResult struct {
		Context      *data.Record   `json:"context"`
		Relation     *data.Relation `json:"relation,omitempty"`
		Deduplicated bool           `json:"deduplicated,omitempty"`
	}
	LogQAArgs struct {
		ID      string `json:"id,omitempty"`
		Prompt  string `json:"prompt"`
		Answer  string `json:"answer"`
		Details string `json:"details,omitempty"`
		Page    string `json:"page,omitempty"`
		Pane    string `json:"pane,omitempty"`
		Task    string `json:"task,omitempty"`
		By      string `json:"by,omitempty"`
	}
	LogQAResult struct {
		Question *data.Record `json:"question"`
		Page     *data.Record `json:"page,omitempty"`
		CardID   string       `json:"cardId,omitempty"`
	}
)

var validContextSources = []string{"prompt", "response", "screen", "tool", "curated"}

func lookupContentPane(store *data.Store, id string) *data.Record {
	if store == nil || id == "" {
		return nil
	}
	pane, _ := store.Get(paneRef(id))
	return pane
}

func contentPaneTask(pane *data.Record, taskID string) string {
	return cmp.Or(taskID, refFieldID(pane, "task"))
}

func setContentBaseDir(fields map[string]any, baseDir, cwd, filePath string, pane *data.Record) {
	dir := firstTrim(baseDir, cwd, data.MarkdownFileDir(filePath))
	if dir == "" && pane != nil {
		dir = strings.TrimSpace(pane.Text("cwd"))
	}
	setIfNonEmpty(fields, "baseDir", dir)
}

func writeManagedMarkdown(store *data.Store, category string, rec *data.Record, title, body string, includePath bool, actor core.Actor) (*data.Record, error) {
	root := store.FilesRoot()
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
	if updated, _, perr := store.Patch(data.PatchInput{Ref: rec.Ref(), Fields: patch, Summary: "record managed file path"}, actor); perr == nil && updated != nil {
		return updated, nil
	}
	return rec, nil
}

func (d *DataTools) inheritPaneTask(paneID, taskID string) string {
	return contentPaneTask(lookupContentPane(d.store, paneID), taskID)
}

func (d *DataTools) CreateNote(actor core.Actor, args CreateNoteArgs) (map[string]any, error) {
	fields := map[string]any{}
	setIfNonEmpty(fields, "title", args.Title, "body", args.Body)
	setRefFields(fields, "", args.Task)
	note, _, err := d.store.Create(data.CreateInput{Kind: data.KindNote, ID: args.ID, Fields: fields}, actor)
	if err != nil {
		return nil, err
	}
	if note, err = writeManagedMarkdown(d.store, data.CategoryNotes, note, args.Title, args.Body, true, actor); err != nil {
		return nil, err
	}
	out := map[string]any{"note": note}
	if args.About != nil && args.About.Kind != "" && args.About.ID != "" {
		rel, _, err := d.store.Relate(data.RelateInput{From: note.Ref(), Kind: data.RelAbout, To: *args.About}, actor)
		if err != nil {
			return nil, err
		}
		out["relation"] = rel
	}
	return out, nil
}

func (d *DataTools) CreateDocument(actor core.Actor, args CreateDocumentArgs) (*CreateDocumentResult, error) {
	title := strings.TrimSpace(args.Title)
	if title == "" && args.FilePath != "" {
		title = filepath.Base(args.FilePath)
	}
	if title == "" {
		return nil, errors.New("title or filePath is required")
	}
	pane := lookupContentPane(d.store, args.Pane)
	fields := map[string]any{"title": title}
	setContentBaseDir(fields, args.BaseDir, args.Cwd, args.FilePath, pane)
	setIfNonEmpty(fields, "filePath", args.FilePath, "summary", args.Summary, "body", args.Body)
	setRefFields(fields, "", contentPaneTask(pane, args.Task))
	doc, _, err := d.store.Create(data.CreateInput{Kind: data.KindDocument, ID: args.ID, Fields: fields}, actor)
	if err != nil {
		return nil, err
	}
	if args.FilePath == "" {
		if doc, err = writeManagedMarkdown(d.store, data.CategoryDocuments, doc, title, args.Body, false, actor); err != nil {
			return nil, err
		}
	}
	rel, err := relateFromScope(d.store, args.Pane, "", data.RelCreated, doc.Ref(), actor)
	if err != nil {
		return nil, err
	}
	return &CreateDocumentResult{Document: doc, Relation: rel}, nil
}

func (d *DataTools) RecordAgentInput(actor core.Actor, args RecordAgentInputArgs) (*data.Record, error) {
	if args.Pane == "" {
		return nil, errors.New("pane is required")
	}
	rec, _, err := d.store.RecordPaneInput(paneRef(args.Pane), agentActor(actor, ""))
	return rec, err
}

func (d *DataTools) SuggestCommand(actor core.Actor, args SuggestCommandArgs) (*SuggestCommandResult, error) {
	if strings.TrimSpace(args.Title) == "" || strings.TrimSpace(args.Command) == "" {
		return nil, errors.New("title and command are required")
	}
	fields := map[string]any{"title": strings.TrimSpace(args.Title), "command": args.Command, "status": "pending"}
	setIfNonEmpty(fields, "scriptPath", args.ScriptPath, "cwd", args.Cwd, "notes", args.Notes)
	setRefFields(fields, args.Pane, d.inheritPaneTask(args.Pane, args.Task))
	rec, _, err := d.store.Create(data.CreateInput{Kind: data.KindCommand, ID: args.ID, Fields: fields}, actor)
	if err != nil {
		return nil, err
	}
	return &SuggestCommandResult{Command: rec}, nil
}

func (d *DataTools) AddContext(actor core.Actor, args AddContextArgs) (*AddContextResult, error) {
	if strings.TrimSpace(args.Value) == "" {
		return nil, errors.New("value is required")
	}
	source := cmp.Or(strings.ToLower(strings.TrimSpace(args.Source)), "tool")
	if !slices.Contains(validContextSources, source) {
		return nil, fmt.Errorf("source %q is not one of %s", args.Source, strings.Join(validContextSources, ", "))
	}
	taskID, lang := d.inheritPaneTask(args.Pane, args.Task), strings.TrimSpace(args.Language)
	kind, val := data.ContextKindAsGiven(args.Value, args.ContextKind), strings.TrimSpace(args.Value)
	if kind == "code" {
		val = strings.Trim(strings.ReplaceAll(args.Value, "\r\n", "\n"), "\n")
	}
	title, canonKey := data.DeriveContextTitleAndCanon(val, kind, args.Title, lang)

	opt := map[string]any{}
	setIfNonEmpty(opt, "language", lang)
	if args.Line > 0 {
		opt["line"] = args.Line
	}
	if args.Col > 0 {
		opt["col"] = args.Col
	}
	setRefFields(opt, args.Pane, taskID)

	rec, _ := d.store.FindContextInScope(canonKey, taskID, args.Pane)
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
			updated, _, err := d.store.Patch(data.PatchInput{Ref: rec.Ref(), Fields: patch, Summary: "update deduplicated context"}, actor)
			if err != nil {
				return nil, err
			}
			rec = updated
		}
	} else {
		fields := map[string]any{"title": title, "value": val, "contextKind": kind, "source": source, "canonKey": canonKey}
		maps.Copy(fields, opt)
		var err error
		if rec, _, err = d.store.Create(data.CreateInput{Kind: data.KindContext, ID: args.ID, Fields: fields}, actor); err != nil {
			return nil, err
		}
	}
	rel, err := relateFromScope(d.store, args.Pane, taskID, data.RelContext, rec.Ref(), actor)
	if err != nil {
		return nil, err
	}
	return &AddContextResult{Context: rec, Relation: rel, Deduplicated: deduped}, nil
}

func (d *DataTools) LogQA(actor core.Actor, args LogQAArgs) (*LogQAResult, error) {
	prompt, answer := strings.TrimSpace(args.Prompt), strings.TrimSpace(args.Answer)
	if prompt == "" || answer == "" {
		return nil, errors.New("prompt and answer are required")
	}
	taskID, now := d.inheritPaneTask(args.Pane, args.Task), time.Now().UTC().Format(data.TimeFormat)
	out := &LogQAResult{}
	qf := map[string]any{"prompt": prompt, "questionKind": "qa", "answer": answer, "status": badgeAnswered, "answeredAt": now}
	setIfNonEmpty(qf, "details", args.Details)
	setRefFields(qf, args.Pane, taskID)
	if slug := strings.TrimSpace(args.Page); slug != "" {
		fallback := slug
		if strings.EqualFold(slug, "qa") {
			fallback = "Q&A"
		}
		r := New(d.store)
		page, err := r.ensurePage(actor, args.Pane, taskID, slug, fallback, false)
		if err != nil {
			return nil, err
		}
		root, err := PageRoot(*page)
		if err != nil {
			return nil, err
		}
		cardID, body := fmt.Sprintf("qa-%x", time.Now().UnixNano()), answer
		if args.Details != "" {
			body = args.Details + "\n\n" + answer
		}
		card := ui.ViewNode{
			ID: cardID, Kind: ui.KindCard, Title: prompt, Scope: ScopeQuestion,
			Focusable: true, Border: true, Tone: "success",
			Badges:   []ui.Badge{{Text: "qa", Tone: "muted"}},
			Facts:    map[string]any{"answered": true, "questionKind": "qa"},
			Props:    map[string]any{propAnswer: map[string]any{"answer": answer}, propAnsweredAt: now, propAnsweredBy: actor},
			Children: []ui.ViewNode{{ID: cardID + ".body", Kind: ui.KindMarkdown, Props: map[string]any{"markdown": body}}},
		}
		if err := pageview.Insert(&root, card, ModeAppend, ""); err != nil {
			return nil, err
		}
		savedPage, err := r.savePage(page, root, map[string]any{"viewedAt": data.WriteTime{}}, actor)
		if err != nil {
			return nil, err
		}
		out.Page, out.CardID, qf["page"], qf["cardId"] = savedPage, cardID, savedPage.Ref(), cardID
	}
	qRec, _, err := d.store.Create(data.CreateInput{Kind: data.KindQuestion, ID: args.ID, Fields: qf}, actor)
	if err != nil {
		return nil, err
	}
	out.Question = qRec
	return out, nil
}
