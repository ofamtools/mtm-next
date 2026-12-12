package ui

import (
	"encoding/json"
	"maps"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

// buildStoredPage projects an authored tree through the ordinary ViewNode renderer.
func (r *ViewRegistry) buildStoredPage(in values.ViewInput) (ochazukeui.ViewNode, error) {
	if in.Nav != nil && !in.Nav.Items().Empty() && in.Nav.VisibleItems().Empty() {
		return textNode(nodeID(in, "stored_page"), "No matching content.", "muted"), nil
	}
	rec, err := inputRecord(in)
	if err != nil {
		return ochazukeui.ViewNode{}, err
	}
	if param(in, "view", "rendered") == "show" {
		return r.buildShow(in)
	}
	if source := param(in, "sourceContent", ""); source != "" {
		// The source already starts with its provenance. A heading made from the
		// subject's title could contain the term ahead of the source passage.
		return buildStoredMarkdown(in, source)
	}
	var root ochazukeui.ViewNode
	if raw := rec.Field("root").Value; raw != nil {
		payload, err := recordJSONBytes(raw)
		if err != nil {
			return ochazukeui.ViewNode{}, err
		}
		if err := json.Unmarshal(payload, &root); err != nil {
			root = ochazukeui.ViewNode{}
		}
	}
	text := rec.Field("markdown").DisplayText()
	if text == "" {
		text = rec.Field("body").DisplayText()
	}
	if content, prepared := in.Params["content"].(string); prepared {
		text = content
	}
	if root.Kind == "" && text == "" {
		return r.buildShow(in)
	}
	heading := strings.Join([]string{"# " + rec.Title(), rec.Field("summary").DisplayText()}, "\n\n")
	if root.Kind == "" {
		return buildStoredMarkdown(in, heading+"\n\n"+text)
	}
	node, err := buildStoredMarkdown(in, heading)
	// Keep the authored node verbatim; the shared scroll owns its viewport.
	node.Children = append(node.Children, root)
	return node, err
}

func buildStoredMarkdown(in values.ViewInput, text string) (ochazukeui.ViewNode, error) {
	in.Params = maps.Clone(in.Params)
	if in.Params == nil {
		in.Params = values.Map{}
	}
	in.Params["markdown"] = text
	node, err := buildMarkdown(in)
	node.Traits = append(node.Traits, "nav", "filter")
	node.Filter = &ochazukeui.FilterSpec{ID: node.ID}
	return node, err
}

// buildRecordMarkdown renders configured record properties as Markdown sections.
func buildRecordMarkdown(in values.ViewInput) (ochazukeui.ViewNode, error) {
	rec, err := inputRecord(in)
	if err != nil {
		return ochazukeui.ViewNode{}, err
	}
	var sections []string
	for _, field := range values.Args(in.Params).Strings("fields") {
		value := rec.Field(field).DisplayText()
		if value != "" {
			sections = append(sections, "## "+fieldLabel(rec.Field(field))+"\n\n"+value)
		}
	}
	in.Params = maps.Clone(in.Params)
	if in.Params == nil {
		in.Params = values.Map{}
	}
	in.Params["markdown"] = strings.Join(sections, "\n\n")
	return buildMarkdown(in)
}
