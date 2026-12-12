package mcpui

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/internal/config"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
)

// ToolMap is data.map: the graph of relations around any record, as JSON,
// linked Markdown, a Mermaid flowchart or a text tree, optionally published
// as a markdown ui.page.
const ToolMap = "data.map"

// Record map output formats.
const (
	MapFormatJSON    = "json"
	MapFormatMD      = "md"
	MapFormatMermaid = "mermaid"
	MapFormatTree    = "tree"
)

// MapFormats are the formats data.map renders.
var MapFormats = []string{MapFormatJSON, MapFormatMD, MapFormatMermaid, MapFormatTree}

// MapArgs are the arguments of data.map. The root is ref ("kind:id" or
// {kind, id}), or kind and id.
type MapArgs struct {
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

// MapResult is what data.map returns: the map, its text in the asked
// format (none for json) and the page it was published to.
type MapResult struct {
	Map    data.RecordMap `json:"map"`
	Format string         `json:"format"`
	Text   string         `json:"text,omitempty"`
	Page   *PageResult    `json:"page,omitempty"`
}

// RenderRecordMap is m in format: "" for json, else its text.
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

// Map builds the map args name, renders it and, with PublishPage, writes it
// to a page. getenv (nil is no environment) gives the default pane and task.
func (b *Toolbox) Map(actor core.Actor, args MapArgs, getenv func(string) string) (*MapResult, error) {
	if getenv == nil {
		getenv = func(string) string { return "" }
	}
	root, err := mapRoot(args)
	if err != nil {
		return nil, err
	}
	store := b.Data.store
	m, err := store.BuildRecordMap(root, data.RecordMapOptions{
		Depth: args.Depth, Direction: args.Dir, MaxNodes: args.MaxNodes, IncludeArchived: args.IncludeArchived,
	})
	if err != nil {
		return nil, err
	}
	out := &MapResult{Map: m, Format: cmp.Or(args.Format, MapFormatJSON)}
	if out.Text, err = RenderRecordMap(m, args.Format); err != nil {
		return nil, err
	}
	if !args.PublishPage {
		return out, nil
	}
	pane := cmp.Or(strings.TrimSpace(args.Pane), getenv(EnvPaneID))
	task := strings.TrimSpace(args.Task)
	if task == "" {
		if rec, err := store.Get(root); err == nil {
			if ref, ok := rec.RefField("task"); ok {
				task = ref.ID
			}
		}
	}
	task = cmp.Or(task, getenv(EnvTaskID))
	rootNode, _ := m.Node(root)
	title := cmp.Or(strings.TrimSpace(args.Title), fmt.Sprintf("Map: %s — %s", data.RefText(root), rootNode.Title))
	slug := cmp.Or(strings.TrimSpace(args.Slug), config.PageDefinition{Title: "map " + root.Kind + " " + root.ID}.Route())
	body := ui.ViewNode{ID: "map", Kind: ui.KindMarkdown, Props: map[string]any{"markdown": RecordMapMarkdown(m)}}
	page, err := b.Router.findPage(pane, slug)
	switch {
	case err == nil:
		saved, err := b.Router.savePage(page, body, map[string]any{"title": title}, actor)
		if err != nil {
			return nil, err
		}
		out.Page = result(saved)
	case errors.Is(err, data.ErrNotFound):
		if out.Page, err = b.Router.CreatePage(actor, CreatePageArgs{Pane: pane, Task: task, Title: title, Slug: slug, Root: body}); err != nil {
			return nil, err
		}
	default:
		return nil, err
	}
	return out, nil
}

// mapRoot is the root record data.map names.
func mapRoot(args MapArgs) (core.Ref, error) {
	if len(bytes.TrimSpace(args.Ref)) > 0 {
		return parseFlexibleRef(args.Ref)
	}
	if args.Kind == "" || args.ID == "" {
		return core.Ref{}, errors.New("ref is required: \"kind:id\", {kind, id}, or kind and id")
	}
	return core.Ref{Kind: args.Kind, ID: args.ID}, nil
}
