package mcpui

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/internal/config"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
)

const (
	ToolMap          = "data.map"
	MapFormatJSON    = "json"
	MapFormatMD      = "md"
	MapFormatMermaid = "mermaid"
	MapFormatTree    = "tree"
	RecordMapBackRef = "↩"
)

var (
	MapFormats      = []string{MapFormatJSON, MapFormatMD, MapFormatMermaid, MapFormatTree}
	mermaidEscapes  = strings.NewReplacer(`"`, "#quot;", "<", "#lt;", ">", "#gt;", "[", "#91;", "]", "#93;", "{", "#123;", "}", "#125;", "|", "#124;", "\r\n", " ", "\n", " ", "\r", " ", "\t", " ")
	markdownEscapes = strings.NewReplacer(`\`, `\\`, "*", `\*`, "_", `\_`, "`", "\\`", "[", `\[`, "]", `\]`, "<", `\<`, ">", `\>`, "#", `\#`, "|", `\|`, "\r\n", " ", "\n", " ", "\r", " ")
)

type (
	RelatedArgs struct {
		Kind      string `json:"kind"`
		ID        string `json:"id"`
		Relation  string `json:"relation,omitempty"`
		Direction string `json:"direction,omitempty"`
	}
	RelateArgs struct {
		From     json.RawMessage `json:"from"`
		Relation string          `json:"relation"`
		To       json.RawMessage `json:"to"`
		By       string          `json:"by,omitempty"`
	}
	relateOpArgs struct {
		RelateArgs
		Op string `json:"op,omitempty"`
	}
	RelationMoveArgs struct {
		From     json.RawMessage `json:"from"`
		Relation string          `json:"relation"`
		To       json.RawMessage `json:"to"`
		Where    string          `json:"where,omitempty"`
		Position int             `json:"position,omitempty"`
		By       string          `json:"by,omitempty"`
	}
	InheritFromArgs struct {
		Target       json.RawMessage `json:"target"`
		Source       json.RawMessage `json:"source"`
		Kinds        []string        `json:"kinds,omitempty"`
		ExcludeKinds []string        `json:"excludeKinds,omitempty"`
		Direction    string          `json:"direction,omitempty"`
		IncludeRefs  bool            `json:"includeRefs,omitempty"`
		Recursive    bool            `json:"recursive,omitempty"`
		Depth        int             `json:"depth,omitempty"`
		By           string          `json:"by,omitempty"`
	}
	DeriveLinksArgs struct {
		Kinds           []string `json:"kinds,omitempty"`
		IncludeArchived bool     `json:"includeArchived,omitempty"`
		DryRun          bool     `json:"dryRun,omitempty"`
		List            bool     `json:"list,omitempty"`
		By              string   `json:"by,omitempty"`
	}
	MapArgs struct {
		Ref             json.RawMessage `json:"ref,omitempty"`
		Kind            string          `json:"kind,omitempty"`
		ID              string          `json:"id,omitempty"`
		Depth           int             `json:"depth,omitempty"`
		Dir             string          `json:"dir,omitempty"`
		MaxNodes        int             `json:"maxNodes,omitempty"`
		IncludeArchived bool            `json:"includeArchived,omitempty"`
		Format          string          `json:"format,omitempty"`
		PublishPage     bool            `json:"publishPage,omitempty"`
		Pane            string          `json:"pane,omitempty"`
		Task            string          `json:"task,omitempty"`
		Slug            string          `json:"slug,omitempty"`
		Title           string          `json:"title,omitempty"`
		By              string          `json:"by,omitempty"`
	}
	MapResult struct {
		Map    data.RecordMap `json:"map"`
		Format string         `json:"format"`
		Text   string         `json:"text,omitempty"`
		Page   *PageResult    `json:"page,omitempty"`
	}
)

func parseFlexibleRef(raw json.RawMessage) (core.Ref, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return core.Ref{}, errors.New("ref is required")
	}
	if raw[0] == '"' {
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return core.Ref{}, err
		}
		k, id, ok := strings.Cut(strings.TrimSpace(s), ":")
		if k, id = strings.TrimSpace(k), strings.TrimSpace(id); !ok || k == "" || id == "" {
			return core.Ref{}, fmt.Errorf("invalid ref %q (want kind:id)", s)
		}
		return core.Ref{Kind: k, ID: id}, nil
	}
	var ref core.Ref
	if err := json.Unmarshal(raw, &ref); err != nil {
		return core.Ref{}, err
	}
	if strings.TrimSpace(ref.Kind) == "" || strings.TrimSpace(ref.ID) == "" {
		return core.Ref{}, fmt.Errorf("ref requires kind and id, got %+v", ref)
	}
	return ref, nil
}

func parseRelationEdge(rawFrom, rawTo json.RawMessage, rel string) (core.Ref, core.Ref, string, error) {
	from, err := parseFlexibleRef(rawFrom)
	if err != nil {
		return core.Ref{}, core.Ref{}, "", fmt.Errorf("from: %w", err)
	}
	to, err := parseFlexibleRef(rawTo)
	if err != nil {
		return core.Ref{}, core.Ref{}, "", fmt.Errorf("to: %w", err)
	}
	if rel = strings.TrimSpace(rel); rel == "" {
		return core.Ref{}, core.Ref{}, "", errors.New("relation is required")
	}
	return from, to, rel, nil
}

func (d *DataTools) Related(args RelatedArgs) (map[string]any, error) {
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
	rels, err := d.store.Related(ref, args.Relation, dir)
	if err != nil {
		return nil, err
	}
	recs, err := d.store.RelatedRecords(ref, args.Relation, dir)
	return map[string]any{"relations": nonNil(rels), "records": nonNil(recs)}, err
}

func (d *DataTools) applyRelate(actor core.Actor, args relateOpArgs) (map[string]any, error) {
	from, to, relKind, err := parseRelationEdge(args.From, args.To, args.Relation)
	if err != nil {
		return nil, err
	}
	if args.Op == "unrelate" {
		cs, err := d.store.Unrelate(from, relKind, to, actor)
		return map[string]any{"removed": true, "changeSet": cs}, err
	}
	rel, cs, err := d.store.Relate(data.RelateInput{From: from, Kind: relKind, To: to}, actor)
	return map[string]any{"relation": rel, "changeSet": cs}, err
}

func (d *DataTools) RelationMove(actor core.Actor, args RelationMoveArgs) (data.RelationMoveResult, error) {
	from, to, relKind, err := parseRelationEdge(args.From, args.To, args.Relation)
	if err != nil {
		return data.RelationMoveResult{}, err
	}
	return d.store.MoveRelation(data.MoveRelationInput{From: from, Kind: relKind, To: to, Where: args.Where, Position: args.Position}, actor)
}

func (d *DataTools) InheritFrom(actor core.Actor, args InheritFromArgs) (map[string]any, error) {
	target, err := parseFlexibleRef(args.Target)
	if err != nil {
		return nil, fmt.Errorf("target: %w", err)
	}
	source, err := parseFlexibleRef(args.Source)
	if err != nil {
		return nil, fmt.Errorf("source: %w", err)
	}
	return resultCS(d.store.InheritFrom(target, source, data.InheritOptions{
		Kinds: args.Kinds, ExcludeKinds: args.ExcludeKinds, Direction: args.Direction,
		IncludeRefs: args.IncludeRefs, Recursive: args.Recursive, Depth: args.Depth,
	}, actor))
}

func (d *DataTools) DeriveLinks(actor core.Actor, args DeriveLinksArgs) (map[string]any, error) {
	res, err := d.store.DeriveLinks(data.DeriveLinksOptions{Kinds: args.Kinds, IncludeArchived: args.IncludeArchived, DryRun: args.DryRun}, actor)
	if !args.List {
		res.Relations, res.Records = nil, nil
	}
	return map[string]any{"result": res}, err
}

func RenderRecordMap(m data.RecordMap, format string) (string, error) {
	switch cmp.Or(format, MapFormatJSON) {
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

func (b *Toolbox) mapCtx(ctx context.Context, actor core.Actor, args MapArgs) (*MapResult, error) {
	return b.Map(actor, args, getCallState(ctx).getenv)
}

func (b *Toolbox) Map(actor core.Actor, args MapArgs, getenv func(string) string) (*MapResult, error) {
	if getenv == nil {
		getenv = func(string) string { return "" }
	}
	var root core.Ref
	var err error
	if len(bytes.TrimSpace(args.Ref)) > 0 {
		root, err = parseFlexibleRef(args.Ref)
	} else if args.Kind != "" && args.ID != "" {
		root = core.Ref{Kind: args.Kind, ID: args.ID}
	} else {
		err = errors.New(`ref is required: "kind:id", {kind, id}, or kind and id`)
	}
	if err != nil {
		return nil, err
	}
	m, err := b.Data.store.BuildRecordMap(root, data.RecordMapOptions{
		Depth: args.Depth, Direction: args.Dir, MaxNodes: args.MaxNodes, IncludeArchived: args.IncludeArchived,
	})
	if err != nil {
		return nil, err
	}
	out := &MapResult{Map: m, Format: cmp.Or(args.Format, MapFormatJSON)}
	if out.Text, err = RenderRecordMap(m, args.Format); err != nil || !args.PublishPage {
		return out, err
	}
	pane, task := firstTrim(args.Pane, getenv(EnvPaneID)), strings.TrimSpace(args.Task)
	if task == "" {
		if rec, gerr := b.Data.store.Get(root); gerr == nil {
			task = refFieldID(rec, "task")
		}
	}
	task = cmp.Or(task, getenv(EnvTaskID))
	rootNode, _ := m.Node(root)
	title := cmp.Or(strings.TrimSpace(args.Title), fmt.Sprintf("Map: %s — %s", data.RefText(root), rootNode.Title))
	slug := cmp.Or(strings.TrimSpace(args.Slug), config.PageDefinition{Title: "map " + root.Kind + " " + root.ID}.Route())
	body := ui.ViewNode{ID: "map", Kind: ui.KindMarkdown, Props: map[string]any{"markdown": RecordMapMarkdown(m)}}
	page, err := b.Router.findPage(pane, slug)
	if err == nil {
		saved, serr := b.Router.savePage(page, body, map[string]any{"title": title}, actor)
		if serr != nil {
			return nil, serr
		}
		out.Page = result(saved)
	} else if errors.Is(err, data.ErrNotFound) {
		out.Page, err = b.Router.CreatePage(actor, CreatePageArgs{Pane: pane, Task: task, Title: title, Slug: slug, Root: body})
		return out, err
	} else {
		return nil, err
	}
	return out, nil
}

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
