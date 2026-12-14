package ui

import (
	"fmt"
	"strings"

	"ofam.dev/mtm-next/ext/files"
	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/ui"
)

type markdownBlock func(values.ViewInput, ui.ViewNode) (ui.ViewNode, error)

func (r *ViewRegistry) registerMarkdownPrimitives() {
	blocks := []struct {
		kind string
		make markdownBlock
	}{
		{"heading", markdownHeading},
		{"bullet", markdownBullet},
		{"numbered", markdownNumbered},
		{"paragraph", markdownParagraph},
		{"checklistItem", markdownChecklistItem},
		{"link", markdownLink},
		{"code", markdownCode},
		{"quote", markdownQuote},
		{"divider", markdownDivider},
	}
	for _, block := range blocks {
		key := "md." + block.kind
		a := AdapterFunc{Name: key, Fn: func(in values.ViewInput) (ui.ViewNode, error) {
			return block.make(in, ui.ViewNode{ID: nodeID(in, key), Kind: ui.KindMarkdown,
				Props: values.Map{"markdownBlock": key},
			})
		}}
		if block.kind == "checklistItem" {
			a.prepareInput = prepareMarkdownChecklist
		}
		r.Register(a)
	}
}

func withMarkdown(node ui.ViewNode, text string) (ui.ViewNode, error) {
	node.Props["markdown"] = text
	return node, nil
}

func markdownHeading(in values.ViewInput, node ui.ViewNode) (ui.ViewNode, error) {
	level := max(1, min(6, values.Args(in.Params).Int("level", 1)))
	return withMarkdown(node, strings.Repeat("#", level)+" "+primitiveText(in, "text"))
}

func markdownIndent(in values.ViewInput) string {
	return strings.Repeat("  ", max(0, values.Args(in.Params).Int("nestingLevel", 0)))
}

func markdownBullet(in values.ViewInput, node ui.ViewNode) (ui.ViewNode, error) {
	return withMarkdown(node, markdownIndent(in)+"- "+primitiveText(in, "text"))
}

func markdownNumbered(in values.ViewInput, node ui.ViewNode) (ui.ViewNode, error) {
	index := max(0, values.Args(in.Params).Int("index", 1))
	return withMarkdown(node, fmt.Sprintf("%s%d. %s", markdownIndent(in), index, primitiveText(in, "text")))
}

func markdownParagraph(in values.ViewInput, node ui.ViewNode) (ui.ViewNode, error) {
	return withMarkdown(node, primitiveText(in, "text"))
}

func markdownCode(in values.ViewInput, node ui.ViewNode) (ui.ViewNode, error) {
	return withMarkdown(node, fencedContent(primitiveText(in, "text"), param(in, "language", "")))
}

func markdownQuote(in values.ViewInput, node ui.ViewNode) (ui.ViewNode, error) {
	return withMarkdown(node, "> "+strings.ReplaceAll(primitiveText(in, "text"), "\n", "\n> "))
}

func markdownDivider(_ values.ViewInput, node ui.ViewNode) (ui.ViewNode, error) {
	return withMarkdown(node, "---")
}

func markdownLink(in values.ViewInput, node ui.ViewNode) (ui.ViewNode, error) {
	target := primitiveText(in, "href")
	label := primitiveText(in, "text")
	if label == "" {
		label = target
	}
	node.Focusable = target != ""
	node.Props["href"] = target
	base := primitiveText(in, "baseDir")
	node.Actions = []ui.ActionHint{
		{Label: "Open", Command: "markdown.followLink", Args: values.Map{"target": target, "baseDir": base, "follow": false}},
		{Label: "Yank", Command: "yank.copy", Args: values.Map{"text": target, "valueKind": "url"}},
		{Label: "Follow", Command: "markdown.followLink", Args: values.Map{"target": target, "baseDir": base, "follow": true}},
	}
	return withMarkdown(node, fmt.Sprintf("[%s](%s)", label, target))
}

func prepareMarkdownChecklist(in *values.ViewInput, _ *values.Region, _ *viewPreparation) {
	path := primitiveText(*in, "path")
	if path == "" {
		return
	}
	base := primitiveText(*in, "baseDir")
	text, err := files.ReadText(path, base)
	if err != nil {
		in.MarkdownCheckbox = &values.MarkdownCheckbox{Error: err.Error()}
		return
	}
	index := values.Args(in.Params).Int("index", 0)
	checks := ui.MarkdownCheckboxes(text)
	if index < 0 || index >= len(checks) {
		in.MarkdownCheckbox = &values.MarkdownCheckbox{Error: fmt.Sprintf("checkbox %d not found in %s", index, path)}
		return
	}
	in.MarkdownCheckbox = &values.MarkdownCheckbox{Text: checks[index].Text, Checked: checks[index].Checked}
}

func markdownChecklistItem(in values.ViewInput, node ui.ViewNode) (ui.ViewNode, error) {
	params := values.Args(in.Params)
	label := primitiveText(in, "text")
	path, base := primitiveText(in, "path"), primitiveText(in, "baseDir")
	index := params.Int("index", 0)
	checked := params.Bool("checked", false)
	if path != "" {
		if source := in.MarkdownCheckbox; source != nil {
			if source.Error != "" {
				return withMarkdown(node, source.Error)
			}
			checked = source.Checked
			if label == "" {
				label = source.Text
			}
		}
		node.Focusable = true
		node.Actions = []ui.ActionHint{{Label: "Toggle", Key: "space", Command: "markdown.toggleCheckbox",
			Args: values.Map{"path": path, "baseDir": base, "index": index},
		}}
	} else if ref, ok := params.Ref("item"); ok {
		node.Focusable = true
		node.Actions = []ui.ActionHint{{Label: "Toggle", Key: "space", Command: "checklist.toggleItem",
			Args: values.Map{"item": ref, "checklist": params["checklist"]},
		}}
	}
	box := " "
	if checked {
		box = "x"
	}
	node.Props["checked"] = checked
	return withMarkdown(node, markdownIndent(in)+"- ["+box+"] "+label)
}
