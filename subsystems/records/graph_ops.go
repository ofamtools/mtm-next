package records

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/core"
)

const (
	defaultHistoryLimit       = 50
	defaultClipboardListLimit = 50

	// MapFormatJSON returns only the structured RecordMap without rendered text.
	MapFormatJSON = "json"
	// MapFormatMD renders a RecordMap as linked Markdown with a Mermaid flowchart.
	MapFormatMD = "md"
	// MapFormatMermaid renders a RecordMap as a Mermaid flowchart.
	MapFormatMermaid = "mermaid"
	// MapFormatTree renders a RecordMap as an indented Unicode tree.
	MapFormatTree = "tree"
	// RecordMapBackRef marks a back-reference in RecordMapTree output.
	RecordMapBackRef = "↩"
)

// MapFormats lists the supported RecordMap text output formats.
var MapFormats = []string{MapFormatJSON, MapFormatMD, MapFormatMermaid, MapFormatTree}

var (
	mermaidEscapes = strings.NewReplacer(
		`"`, "#quot;", "<", "#lt;", ">", "#gt;",
		"[", "#91;", "]", "#93;", "{", "#123;", "}", "#125;", "|", "#124;",
		"\r\n", " ", "\n", " ", "\r", " ", "\t", " ",
	)
	markdownEscapes = strings.NewReplacer(
		`\`, `\\`, "*", `\*`, "_", `\_`, "`", "\\`",
		"[", `\[`, "]", `\]`, "<", `\<`, ">", `\>`, "#", `\#`, "|", `\|`,
		"\r\n", " ", "\n", " ", "\r", " ",
	)
)

// RecordMapSpec configures a record relation graph walk and optional page publish.
type RecordMapSpec struct {
	Root            values.Ref
	Depth           int
	Direction       string
	MaxNodes        int
	IncludeArchived bool
	Format          string
	PublishPage     bool
	Pane            string
	Task            string
	FallbackTask    string
	Slug            string
	Title           string
	ActorID         string
}

// GitSyncSpec configures branch.sync, pr.sync, or branch.dedupe.
type GitSyncSpec struct {
	Mode    string
	Repos   []string
	DryRun  bool
	Limit   int
	ActorID string
	Run     data.CommandRunner
}

// --- Thin *Records entry-point delegates (<= 3 statements each) --------------

// TaskTree returns the recursive task tree (root projects at depth 0).
func (r *Records) TaskTree(includeArchived bool) ([]data.TaskNode, error) {
	return r.engine.taskTree(includeArchived)
}

// History returns recent change sets, optionally filtered by kind or kind+id.
func (r *Records) History(kind, id string, limit int) (values.Map, error) {
	return r.engine.history(kind, id, limit)
}

// RedoChangeSet replays an undone change set and invalidates affected caches.
func (r *Records) RedoChangeSet(changeSet int64, onLater, actorID string) ([]data.UndoResult, error) {
	return r.engine.redoChangeSet(changeSet, onLater, actorID)
}

// RetypeRecord changes a record's kind in one undoable change set.
func (r *Records) RetypeRecord(ref values.Ref, kind, actorID string) (values.Map, error) {
	return r.engine.retypeRecord(ref, kind, actorID)
}

// DuplicateRecord copies a record and its selected relations in one change set.
func (r *Records) DuplicateRecord(ref values.Ref, id, relations, actorID string) (values.Map, error) {
	return r.engine.duplicateRecord(ref, id, relations, actorID)
}

// MoveRelation reorders a relation edge among its siblings.
func (r *Records) MoveRelation(from values.Ref, relation string, to values.Ref, where string, position int, actorID string) (data.RelationMoveResult, error) {
	return r.engine.moveRelation(from, relation, to, where, position, actorID)
}

// InheritFrom copies relations (and optional ref fields) from source to target.
func (r *Records) InheritFrom(target, source values.Ref, opts data.InheritOptions, actorID string) (values.Map, error) {
	return r.engine.inheritFrom(target, source, opts, actorID)
}

// DeriveLinks runs declarative noun link rules over stored records.
func (r *Records) DeriveLinks(opts data.DeriveLinksOptions, list bool, actorID string) (values.Map, error) {
	return r.engine.deriveLinks(opts, list, actorID)
}

// BuildRecordMap walks relations around spec.Root, renders text, and optionally publishes a ui.page.
func (r *Records) BuildRecordMap(spec RecordMapSpec) (values.Map, error) {
	return r.engine.buildRecordMap(spec)
}

// GitSync runs branch.sync, pr.sync, or branch.dedupe and syncs local cache state.
func (r *Records) GitSync(ctx context.Context, spec GitSyncSpec) (values.Map, error) {
	return r.engine.gitSync(ctx, spec)
}

// PutClip records a shared clipboard entry, inheriting fromPane and project defaults.
func (r *Records) PutClip(in data.ClipInput, fallbackPane, fallbackTask, actorID string) (values.Map, error) {
	return r.engine.putClip(in, fallbackPane, fallbackTask, actorID)
}

// ListClips lists active shared clipboard entries matching filter, newest first.
func (r *Records) ListClips(filter data.ClipFilter) (values.Map, error) {
	return r.engine.listClips(filter)
}

// GetClip loads one shared clipboard entry by ID.
func (r *Records) GetClip(id string) (values.Map, error) {
	return r.engine.getClip(id)
}

// --- *engine implementations -------------------------------------------------

func (e *engine) invalidateChangeSet(cs *data.ChangeSet) {
	if cs == nil {
		return
	}
	e.recordOwnWrite(cs)
	refSet := map[values.Ref]struct{}{}
	kindSet := map[string]struct{}{}
	relSet := map[values.DepKey]struct{}{}
	collectChangeSetEffects(*cs, refSet, kindSet, relSet)
	for ref := range refSet {
		e.entities.Delete(ref)
	}
	if len(refSet) > 0 || len(kindSet) > 0 || len(relSet) > 0 {
		refs, kinds, rels := sortedDeltaSlices(refSet, kindSet, relSet)
		e.invalidateWithDerived(refs, kinds, rels)
	}
}

func (e *engine) taskTree(includeArchived bool) ([]data.TaskNode, error) {
	tree, err := e.store.TaskTree(includeArchived)
	if err != nil {
		return nil, err
	}
	if tree == nil {
		tree = []data.TaskNode{}
	}
	return tree, nil
}

func (e *engine) history(kind, id string, limit int) (values.Map, error) {
	kind = strings.TrimSpace(kind)
	id = strings.TrimSpace(id)
	var ref *core.Ref
	if kind != "" {
		ref = &core.Ref{Kind: kind, ID: id}
	} else if id != "" {
		return nil, errors.New("id needs a kind")
	}
	sets, err := e.store.History(ref, cmp.Or(limit, defaultHistoryLimit))
	if err != nil {
		return nil, err
	}
	latest, err := e.store.LatestChangeSetNumber()
	if err != nil {
		return nil, err
	}
	if sets == nil {
		sets = []data.ChangeSet{}
	}
	return values.Map{"changeSets": sets, "latest": latest}, nil
}

func (e *engine) redoChangeSet(changeSet int64, onLater, actorID string) ([]data.UndoResult, error) {
	if changeSet <= 0 {
		return nil, errors.New("changeSet is required")
	}
	actor := actorOf(actorID, e.actor)
	res, err := e.store.RedoChangeSetWith(changeSet, actor, onLater)
	if err != nil {
		return nil, err
	}
	results := []data.UndoResult{res}
	e.invalidateAllFromUndo(results)
	return results, nil
}

func (e *engine) retypeRecord(ref values.Ref, kind, actorID string) (values.Map, error) {
	if ref.IsZero() {
		return nil, errors.New("ref is required")
	}
	actor := actorOf(actorID, e.actor)
	res, cs, err := e.store.Retype(coreRef(ref), kind, actor)
	if err != nil {
		return nil, err
	}
	if cs != nil {
		e.invalidateChangeSet(cs)
	}
	return values.Map{"result": res, "changeSet": cs}, nil
}

func (e *engine) duplicateRecord(ref values.Ref, id, relations, actorID string) (values.Map, error) {
	if ref.IsZero() {
		return nil, errors.New("ref is required")
	}
	actor := actorOf(actorID, e.actor)
	res, cs, err := e.store.Duplicate(data.DuplicateInput{
		Ref:       coreRef(ref),
		ID:        strings.TrimSpace(id),
		Relations: strings.TrimSpace(relations),
	}, actor)
	if err != nil {
		return nil, err
	}
	if cs != nil {
		e.invalidateChangeSet(cs)
	}
	return values.Map{"result": res, "changeSet": cs}, nil
}

func (e *engine) moveRelation(from values.Ref, relation string, to values.Ref, where string, position int, actorID string) (data.RelationMoveResult, error) {
	relation = strings.TrimSpace(relation)
	if from.IsZero() || to.IsZero() || relation == "" {
		return data.RelationMoveResult{}, errors.New("from, relation, and to are required")
	}
	actor := actorOf(actorID, e.actor)
	res, err := e.store.MoveRelation(data.MoveRelationInput{
		From:     coreRef(from),
		Kind:     relation,
		To:       coreRef(to),
		Where:    where,
		Position: position,
	}, actor)
	if err != nil {
		return data.RelationMoveResult{}, err
	}
	if res.ChangeSet != nil {
		e.invalidateChangeSet(res.ChangeSet)
	}
	return res, nil
}

func (e *engine) inheritFrom(target, source values.Ref, opts data.InheritOptions, actorID string) (values.Map, error) {
	if target.IsZero() || source.IsZero() {
		return nil, errors.New("target and source are required")
	}
	actor := actorOf(actorID, e.actor)
	res, cs, err := e.store.InheritFrom(coreRef(target), coreRef(source), opts, actor)
	if err != nil {
		return nil, err
	}
	if cs != nil {
		e.invalidateChangeSet(cs)
	}
	return values.Map{"result": res, "changeSet": cs}, nil
}

func (e *engine) deriveLinks(opts data.DeriveLinksOptions, list bool, actorID string) (values.Map, error) {
	actor := actorOf(actorID, e.actor)
	res, err := e.store.DeriveLinks(opts, actor)
	if err != nil {
		return nil, err
	}
	if !list {
		res.Relations, res.Records = nil, nil
	}
	if res.ChangeSet > 0 {
		e.SyncLocalWrites()
	}
	return values.Map{"result": res}, nil
}

// RenderRecordMap formats m into json (empty string), md, mermaid, or tree.
func RenderRecordMap(m data.RecordMap, format string) (string, error) {
	switch cmp.Or(strings.TrimSpace(format), MapFormatJSON) {
	case MapFormatJSON:
		return "", nil
	case MapFormatMD:
		return RecordMapMarkdown(m), nil
	case MapFormatMermaid:
		return RecordMapMermaid(m), nil
	case MapFormatTree:
		return RecordMapTree(m), nil
	}
	return "", fmt.Errorf("format %q is not one of %s", format, strings.Join(MapFormats, ", "))
}

func (e *engine) buildRecordMap(spec RecordMapSpec) (values.Map, error) {
	if spec.Root.IsZero() {
		return nil, errors.New(`ref is required: "kind:id", {kind, id}, or kind and id`)
	}
	root := coreRef(spec.Root)
	m, err := e.store.BuildRecordMap(root, data.RecordMapOptions{
		Depth:           spec.Depth,
		Direction:       spec.Direction,
		MaxNodes:        spec.MaxNodes,
		IncludeArchived: spec.IncludeArchived,
	})
	if err != nil {
		return nil, err
	}
	format := cmp.Or(strings.TrimSpace(spec.Format), MapFormatJSON)
	text, err := RenderRecordMap(m, format)
	if err != nil {
		return nil, err
	}
	out := values.Map{"map": m, "format": format}
	if text != "" {
		out["text"] = text
	}
	if !spec.PublishPage {
		return out, nil
	}
	page, err := e.publishRecordMapPage(m, spec)
	if err != nil {
		return nil, err
	}
	out["page"] = page
	return out, nil
}

func (e *engine) publishRecordMapPage(m data.RecordMap, spec RecordMapSpec) (values.Map, error) {
	root := coreRef(spec.Root)
	paneID := trimKindPrefix(spec.Pane, data.KindPane)
	taskID := trimKindPrefix(spec.Task, data.KindTask)
	if taskID == "" {
		if rec, err := e.store.Get(root); err == nil {
			taskID = refFieldID(rec, "task")
		}
	}
	taskID = cmp.Or(taskID, trimKindPrefix(spec.FallbackTask, data.KindTask))

	rootNode, _ := m.Node(root)
	title := cmp.Or(strings.TrimSpace(spec.Title), fmt.Sprintf("Map: %s — %s", data.RefText(root), rootNode.Title))
	slug := cmp.Or(strings.TrimSpace(spec.Slug), deriveRouteSlug("map "+root.Kind+" "+root.ID))
	body := map[string]any{
		"id":    "map",
		"kind":  "markdown",
		"props": map[string]any{"markdown": RecordMapMarkdown(m)},
	}
	actor := actorOf(spec.ActorID, e.actor)

	existing, err := e.findPageBySlugOrID(paneID, slug)
	switch {
	case err == nil:
		saved, cs, perr := e.store.Patch(data.PatchInput{
			Ref:    existing.Ref(),
			Fields: map[string]any{"root": body, "title": title},
		}, actor)
		if perr != nil {
			return nil, perr
		}
		e.invalidateChangeSet(cs)
		return pageSummaryMap(saved), nil
	case errors.Is(err, data.ErrNotFound):
		return e.createPublishedPage(paneID, taskID, title, slug, body, actor)
	default:
		return nil, err
	}
}

func (e *engine) panePages(paneID string, includeArchived bool) ([]data.Record, error) {
	q := data.Query{Kind: data.KindPage, IncludeArchived: includeArchived}
	if paneID != "" {
		ref := core.Ref{Kind: data.KindPane, ID: paneID}
		q.Parent, q.ParentField = &ref, "pane"
	}
	res, err := e.store.Query(q)
	return res.Items, err
}

func (e *engine) findPageBySlugOrID(paneID, page string) (*data.Record, error) {
	if page == "" {
		return nil, errors.New("page is required: a page id, or a slug with pane")
	}
	if rec, err := e.store.Get(core.Ref{Kind: data.KindPage, ID: page}); err == nil || !errors.Is(err, data.ErrNotFound) {
		return rec, err
	}
	pages, err := e.panePages(paneID, true)
	if err != nil {
		return nil, err
	}
	for _, p := range pages {
		if p.Text("slug") == page && (paneID != "" || !p.IsArchived()) {
			return &p, nil
		}
	}
	return nil, fmt.Errorf("%w: no page with id or slug %q", data.ErrNotFound, page)
}

func (e *engine) createPublishedPage(paneID, taskID, title, slug string, root map[string]any, actor core.Actor) (values.Map, error) {
	pane := e.lookupPaneRecord(paneID)
	taskID = cmp.Or(taskID, refFieldID(pane, "task"))
	siblings, err := e.panePages(paneID, true)
	if err != nil {
		return nil, err
	}
	fields := map[string]any{
		"title":    title,
		"slug":     uniquePageSlug(slug, siblings),
		"pageKind": "custom",
		"pinned":   false,
		"root":     root,
	}
	setContentBaseDir(fields, "", "", "", pane)
	setScopeRefFields(fields, paneID, taskID)
	saved, cs, err := e.store.Create(data.CreateInput{Kind: data.KindPage, Fields: fields}, actor)
	if err != nil {
		return nil, err
	}
	e.invalidateChangeSet(cs)
	if _, err := relateFromScope(e, paneID, taskID, data.RelPage, saved.Ref(), actor); err != nil {
		return nil, err
	}
	return pageSummaryMap(saved), nil
}

func pageSummaryMap(rec *data.Record) values.Map {
	return values.Map{
		"id":        rec.ID,
		"ref":       rec.Ref(),
		"slug":      rec.Text("slug"),
		"updatedAt": rec.UpdatedAt,
	}
}

func deriveRouteSlug(title string) string {
	var b strings.Builder
	dash := false
	for _, ch := range strings.ToLower(title) {
		switch {
		case ch >= 'a' && ch <= 'z', ch >= '0' && ch <= '9':
			b.WriteRune(ch)
			dash = false
		case b.Len() > 0 && !dash:
			b.WriteByte('-')
			dash = true
		}
	}
	if slug := strings.TrimSuffix(b.String(), "-"); slug != "" {
		return slug
	}
	return "page"
}

func uniquePageSlug(base string, siblings []data.Record) string {
	slug := base
	for n := 2; slices.ContainsFunc(siblings, func(p data.Record) bool { return p.Text("slug") == slug }); n++ {
		slug = fmt.Sprintf("%s-%d", base, n)
	}
	return slug
}

// RecordMapMermaid renders m as a Mermaid left-to-right flowchart.
func RecordMapMermaid(m data.RecordMap) string {
	ids := make(map[core.Ref]string, len(m.Nodes))
	var b strings.Builder
	b.WriteString("flowchart LR\n")
	for i, n := range m.Nodes {
		ids[n.Ref] = fmt.Sprintf("n%d", i)
		label := n.Ref.Kind + ": " + n.Title
		if n.Status != "" {
			label += " (" + n.Status + ")"
		}
		fmt.Fprintf(&b, "  %s[\"%s\"]\n", ids[n.Ref], mermaidEscapes.Replace(label))
	}
	for _, e := range m.Edges {
		if from, to := ids[e.From], ids[e.To]; from != "" && to != "" {
			fmt.Fprintf(&b, "  %s -->|%s| %s\n", from, mermaidEscapes.Replace(e.Kind), to)
		}
	}
	return b.String()
}

// RecordMapMarkdown renders m as a Markdown document with an embedded Mermaid diagram.
func RecordMapMarkdown(m data.RecordMap) string {
	root, _ := m.Node(m.Root)
	var b strings.Builder
	fmt.Fprintf(&b, "# Map: %s — %s\n\n%d records · %d relations · depth %d · direction %s\n\n```mermaid\n%s```\n",
		data.RefText(m.Root), markdownEscapes.Replace(cmp.Or(root.Title, m.Root.ID)),
		len(m.Nodes), len(m.Edges), m.Depth, m.Direction, RecordMapMermaid(m))
	for hop := 1; hop <= m.Depth; hop++ {
		var lines []string
		for _, n := range m.Nodes {
			if n.Depth != hop {
				continue
			}
			line := fmt.Sprintf("- `%s` **%s**", data.RefText(n.Ref), markdownEscapes.Replace(n.Title))
			if n.Status != "" {
				line += " `" + n.Status + "`"
			}
			if n.Archived {
				line += " _archived_"
			}
			var via []string
			for _, e := range m.Edges {
				other, arrow := core.Ref{}, ""
				if n.Ref == e.To {
					other, arrow = e.From, "--"+e.Kind+"-->"
				} else if n.Ref == e.From {
					other, arrow = e.To, "<--"+e.Kind+"--"
				}
				if o, ok := m.Node(other); arrow != "" && ok && o.Depth == n.Depth-1 {
					via = append(via, fmt.Sprintf("`%s %s`", data.RefText(other), arrow))
				}
			}
			if len(via) > 0 {
				line += " — " + strings.Join(via, ", ")
			}
			lines = append(lines, line)
		}
		if len(lines) > 0 {
			fmt.Fprintf(&b, "\n## Hop %d\n\n%s\n", hop, strings.Join(lines, "\n"))
		}
	}
	if m.Truncated {
		fmt.Fprintf(&b, "\n> Truncated at %d records: raise maxNodes or lower depth to see the rest.\n", len(m.Nodes))
	}
	return b.String()
}

// RecordMapTree renders m as an indented Unicode tree with back-reference markers for cycles.
func RecordMapTree(m data.RecordMap) string {
	type child struct {
		edge  data.RecordMapEdge
		other data.RecordMapNode
		out   bool
	}
	order := make(map[core.Ref]int, len(m.Nodes))
	for i, n := range m.Nodes {
		order[n.Ref] = i
	}
	label := func(n data.RecordMapNode) string {
		line := data.RefText(n.Ref) + "  " + strings.Join(strings.Fields(n.Title), " ")
		if n.Status != "" {
			line += "  [" + n.Status + "]"
		}
		if n.Archived {
			line += "  (archived)"
		}
		return line
	}
	shown := map[core.Ref]bool{m.Root: true}
	var b strings.Builder
	var walk func(at data.RecordMapNode, via *data.RecordMapEdge, prefix string)
	walk = func(at data.RecordMapNode, via *data.RecordMapEdge, prefix string) {
		var kids []child
		for _, e := range m.Edges {
			if via != nil && e == *via {
				continue
			}
			if at.Ref == e.From {
				o, _ := m.Node(e.To)
				kids = append(kids, child{e, o, true})
			} else if at.Ref == e.To {
				o, _ := m.Node(e.From)
				kids = append(kids, child{e, o, false})
			}
		}
		slices.SortStableFunc(kids, func(a, b child) int {
			return cmp.Or(cmp.Compare(order[a.other.Ref], order[b.other.Ref]), cmp.Compare(a.edge.Kind, b.edge.Kind))
		})
		expand := make([]bool, len(kids))
		for i, c := range kids {
			if !shown[c.other.Ref] && c.other.Depth == at.Depth+1 {
				shown[c.other.Ref], expand[i] = true, true
			}
		}
		for i, c := range kids {
			branch, next, arrow := "├─ ", "│  ", "←"
			if i == len(kids)-1 {
				branch, next = "└─ ", "   "
			}
			if c.out {
				arrow = "→"
			}
			tail := data.RefText(c.other.Ref) + " " + RecordMapBackRef
			if expand[i] {
				tail = label(c.other)
			}
			b.WriteString(prefix + branch + c.edge.Kind + " " + arrow + " " + tail + "\n")
			if expand[i] {
				walk(c.other, &c.edge, prefix+next)
			}
		}
	}
	root, _ := m.Node(m.Root)
	b.WriteString(label(root) + "\n")
	walk(root, nil, "")
	if m.Truncated {
		fmt.Fprintf(&b, "… truncated at %d records\n", len(m.Nodes))
	}
	return b.String()
}

func (e *engine) gitSync(ctx context.Context, spec GitSyncSpec) (values.Map, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	opts := data.GitSyncOptions{
		Repos:  spec.Repos,
		DryRun: spec.DryRun,
		Limit:  spec.Limit,
		Run:    spec.Run,
	}
	actor := actorOf(spec.ActorID, e.actor)
	var (
		res any
		err error
	)
	switch strings.TrimSpace(spec.Mode) {
	case "branch.dedupe":
		res, err = e.store.DedupeBranches(ctx, opts, actor)
	case "pr.sync":
		res, err = e.store.SyncPRs(ctx, opts, actor)
	case "branch.sync", "":
		res, err = e.store.SyncBranches(ctx, opts, actor)
	default:
		return nil, fmt.Errorf("unknown git sync mode %q", spec.Mode)
	}
	if err != nil {
		return nil, err
	}
	if !spec.DryRun {
		e.SyncLocalWrites()
	}
	return values.Map{"result": res}, nil
}

func (e *engine) putClip(in data.ClipInput, fallbackPane, fallbackTask, actorID string) (values.Map, error) {
	in.FromPane = trimKindPrefix(cmp.Or(strings.TrimSpace(in.FromPane), strings.TrimSpace(fallbackPane)), data.KindPane)
	if strings.TrimSpace(in.Project) == "" {
		in.Project = cmp.Or(
			trimKindPrefix(fallbackTask, data.KindTask),
			e.paneTaskID(in.FromPane),
		)
	}
	in.AuthorKind = cmp.Or(strings.TrimSpace(in.AuthorKind), data.ClipAuthorAgent)
	actor := actorOf(actorID, e.actor)
	rec, err := e.store.PutClip(in, actor)
	if err != nil {
		return nil, err
	}
	e.SyncLocalWrites()
	return values.Map{"clip": *rec}, nil
}

func (e *engine) listClips(filter data.ClipFilter) (values.Map, error) {
	filter.Limit = cmp.Or(filter.Limit, defaultClipboardListLimit)
	clips, err := e.store.ListClips(filter)
	if err != nil {
		return nil, err
	}
	if clips == nil {
		clips = []data.Record{}
	}
	return values.Map{"clips": clips}, nil
}

func (e *engine) getClip(id string) (values.Map, error) {
	rec, err := e.store.GetClip(id)
	if err != nil {
		return nil, err
	}
	return values.Map{"clip": *rec}, nil
}
