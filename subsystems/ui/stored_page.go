package ui

import (
	"encoding/json"
	"maps"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

type storedPageAdapter struct {
	AdapterFunc
	views *ViewRegistry
}

func (r *ViewRegistry) registerStoredPage() {
	r.Register(storedPageAdapter{
		AdapterFunc: AdapterFunc{Name: "stored_page", Fn: r.buildStoredPage, ReadsGraph: true},
		views:       r,
	})
}

func (a storedPageAdapter) buildPrepared(in values.ViewInput, prep *viewPreparation) (ochazukeui.ViewNode, error) {
	return a.views.buildStoredPageWithPreparation(in, prep)
}

func (a storedPageAdapter) MarkdownText(in values.ViewInput) (string, error) {
	rec, err := inputRecord(in)
	if err != nil {
		return "", err
	}
	text, root, err := storedPageContent(in, rec)
	if err != nil || root.Kind == "" || !sectionConfigured(in) {
		return text, err
	}
	expanded, err := a.views.expandAuthoredNode(root, in, "source", func(key string, leaf values.ViewInput, _ bool) (ochazukeui.ViewNode, error) {
		if key != "markdown" && !strings.HasPrefix(key, "md.") {
			return ochazukeui.ViewNode{}, nil
		}
		return a.views.Build(key, leaf)
	})
	if err != nil {
		return "", err
	}
	chunks := []string{text}
	visitMarkdownNodes(&expanded, func(node *ochazukeui.ViewNode, source string) {
		chunks = append(chunks, source)
	})
	return strings.Join(chunks, "\n\n"), nil
}

// buildStoredPage projects an authored tree through the ordinary ViewNode renderer.
func (r *ViewRegistry) buildStoredPage(in values.ViewInput) (ochazukeui.ViewNode, error) {
	return r.buildStoredPageWithPreparation(in, nil)
}

func (r *ViewRegistry) buildStoredPageWithPreparation(in values.ViewInput, prep *viewPreparation) (ochazukeui.ViewNode, error) {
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
	text, root, err := storedPageContent(in, rec)
	if err != nil {
		return ochazukeui.ViewNode{}, err
	}
	if text == "" && root.Kind == "" {
		return r.buildShow(in)
	}
	node, err := buildStoredMarkdown(in, text)
	if err != nil || root.Kind == "" {
		return node, err
	}
	if base := rec.Field("baseDir").DisplayText(); base != "" {
		in.Params = maps.Clone(in.Params)
		in.Params["baseDir"] = base
	}
	root, err = r.buildAuthoredNode(root, in, prep, node.ID+"/authored")
	if err != nil {
		return node, err
	}
	if sectionConfigured(in) {
		applyAuthoredMarkdownScope(&node, &root, in.ScopeTarget, strings.Count(text, "\n")+2)
	}
	node.Children = append(node.Children, root)
	return node, nil
}

// storedPageContent provides the exact Markdown source and optional authored
// children to both the assembler and the renderer.
func storedPageContent(in values.ViewInput, rec values.Record) (string, ochazukeui.ViewNode, error) {
	if source := param(in, "sourceContent", ""); source != "" {
		// The source already starts with its provenance.
		return source, ochazukeui.ViewNode{}, nil
	}
	var root ochazukeui.ViewNode
	params := values.Args(in.Params)
	sections, err := values.DecodePageSections(rec.Field(params.String("sectionsField", "")).Value)
	if err != nil {
		return "", root, err
	}
	if len(sections) > 0 {
		return storedPageSection(in, rec, sections)
	}
	if raw := rec.Field("root").Value; raw != nil {
		payload, err := recordJSONBytes(raw)
		if err != nil {
			return "", root, err
		}
		if err := json.Unmarshal(payload, &root); err != nil {
			root = ochazukeui.ViewNode{}
		}
	}
	heading := strings.Join([]string{"# " + rec.Title(), rec.Field("summary").DisplayText()}, "\n\n")
	if root.Kind != "" {
		return heading, root, nil
	}
	text := rec.Field("markdown").DisplayText()
	if text == "" {
		text = rec.Field("body").DisplayText()
	}
	if content, prepared := in.Params["content"].(string); prepared {
		text = content
	}
	if text == "" {
		return "", root, nil
	}
	return heading + "\n\n" + text, root, nil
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
