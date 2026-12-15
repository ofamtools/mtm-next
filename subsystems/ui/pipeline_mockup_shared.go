package ui

import (
	"fmt"
	"maps"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func (r *ViewRegistry) registerPipelineMockupViews() {
	r.Register(AdapterFunc{Name: "mockup_neon_a", Fn: buildPipelineMockupNeonA})
	r.Register(AdapterFunc{Name: "mockup_neon_b", Fn: buildPipelineMockupNeonB})
	r.Register(AdapterFunc{Name: "mockup_opus", Fn: buildPipelineMockupOpus})
	r.Register(AdapterFunc{Name: "mockup_fable", Fn: buildPipelineMockupFable})
}

type pipelineWorkspaceItem struct {
	NavIndex       int
	ID             string
	Screen         string
	ItemKind       string
	Section        string
	Title          string
	Subtitle       string
	Badge          string
	BadgeTone      string
	SecondaryBadge string
	Checked        bool
	HasCheck       bool
	Meta           string
	Stepper        string
	Detail         string
	Verb           string
	VerbArgs       values.Args
	Record         values.Record
}

type pipelineSectionGroup struct {
	Name  string
	Items []pipelineWorkspaceItem
}

type pipelineWorkspaceData struct {
	Screen         string
	ScreenTitle    string
	ScreenSubtitle string
	Cursor         int
	Focused        bool
	Width          int
	Items          []pipelineWorkspaceItem
}

func decodePipelineWorkspace(in values.ViewInput) pipelineWorkspaceData {
	args := values.Args(in.Params)
	set := inputSet(in)
	cur := cursor(in)
	data := pipelineWorkspaceData{
		Screen:         args.String("screen", "runs"),
		ScreenTitle:    args.String("title", ""),
		ScreenSubtitle: args.String("subtitle", ""),
		Cursor:         cur,
		Focused:        args.Bool("focused", true),
		Width:          args.Int("width", 100),
		Items:          make([]pipelineWorkspaceItem, 0, set.Len()),
	}
	for i, rec := range set.Items() {
		item := pipelineWorkspaceItem{
			NavIndex:       i,
			ID:             rec.Ref().ID,
			Screen:         rec.Field("screen").DisplayText(),
			ItemKind:       rec.Field("itemKind").DisplayText(),
			Section:        rec.Field("section").DisplayText(),
			Title:          rec.Title(),
			Subtitle:       rec.Field("subtitle").DisplayText(),
			Badge:          rec.Field("badge").DisplayText(),
			BadgeTone:      rec.Field("badgeTone").DisplayText(),
			SecondaryBadge: rec.Field("secondaryBadge").DisplayText(),
			Meta:           rec.Field("meta").DisplayText(),
			Stepper:        rec.Field("stepper").DisplayText(),
			Detail:         rec.Field("detail").DisplayText(),
			Record:         rec,
		}
		if checked, ok := rec.Field("checked").AsBool(); ok {
			item.Checked = checked
		}
		if hasCheck, ok := rec.Field("hasCheck").AsBool(); ok {
			item.HasCheck = hasCheck
		}
		if cmd, ok := rec.RouteAction(); ok {
			item.Verb = cmd.Verb
			item.VerbArgs = cmd.Args
		}
		if data.Screen == "" && item.Screen != "" {
			data.Screen = item.Screen
		}
		if data.ScreenTitle == "" {
			if st := rec.Field("screenTitle").DisplayText(); st != "" {
				data.ScreenTitle = st
			}
		}
		if data.ScreenSubtitle == "" {
			if ss := rec.Field("screenSubtitle").DisplayText(); ss != "" {
				data.ScreenSubtitle = ss
			}
		}
		data.Items = append(data.Items, item)
	}
	if data.ScreenTitle == "" {
		data.ScreenTitle = pipelineScreenLabel(data.Screen)
	}
	return data
}

func pipelineScreenLabel(screen string) string {
	switch screen {
	case "runs":
		return "Live & Completed Runs"
	case "qa":
		return "Pre-Merge 1-by-1 QA Checklists"
	case "ideas":
		return "Unrefined Ideas & Tasks"
	case "queues":
		return "Queues & Schedules"
	case "kits":
		return "Launch Kits (Pipeline Configs)"
	case "pipelines":
		return "Pipelines (Pure Phase Flows)"
	case "phases":
		return "Reusable Phases"
	case "agents":
		return "Agent Presets"
	case "contexts":
		return "Context & Directory Presets"
	case "providers":
		return "Providers, Harnesses & Models"
	case "playground":
		return "Interactive Playground"
	case "settings":
		return "Settings & Resource Gates"
	default:
		return "Pipeline Workspace"
	}
}

func (d pipelineWorkspaceData) isFocused(item pipelineWorkspaceItem) bool {
	return d.Focused && d.Cursor == item.NavIndex
}

func (d pipelineWorkspaceData) byKinds(kinds ...string) []pipelineWorkspaceItem {
	set := make(map[string]bool, len(kinds))
	for _, k := range kinds {
		set[k] = true
	}
	var out []pipelineWorkspaceItem
	for _, item := range d.Items {
		if set[item.ItemKind] {
			out = append(out, item)
		}
	}
	return out
}

func (d pipelineWorkspaceData) bodySections(excludeKinds ...string) []pipelineSectionGroup {
	skip := make(map[string]bool, len(excludeKinds))
	for _, k := range excludeKinds {
		skip[k] = true
	}
	indexByName := map[string]int{}
	var groups []pipelineSectionGroup
	for _, item := range d.Items {
		if skip[item.ItemKind] {
			continue
		}
		sec := item.Section
		if sec == "" {
			sec = "Items"
		}
		idx, exists := indexByName[sec]
		if !exists {
			idx = len(groups)
			indexByName[sec] = idx
			groups = append(groups, pipelineSectionGroup{Name: sec})
		}
		groups[idx].Items = append(groups[idx].Items, item)
	}
	return groups
}

func pipelineItemActionHint(item pipelineWorkspaceItem) ochazukeui.ActionHint {
	if item.Verb == "" {
		return ochazukeui.ActionHint{}
	}
	var args map[string]any
	if item.VerbArgs != nil {
		args = maps.Clone(map[string]any(item.VerbArgs))
	}
	key := "enter"
	if item.HasCheck {
		key = "enter/space"
	}
	return ochazukeui.ActionHint{
		Label:   item.Title,
		Key:     key,
		Command: item.Verb,
		Args:    args,
	}
}

func pipelineButtonNode(id, label, tone string, focused bool, action ochazukeui.ActionHint) ochazukeui.ViewNode {
	if tone == "" {
		tone = "accent"
	}
	display := " [ " + label + " ] "
	bg := ""
	fg := tone
	if focused {
		bg = "focus.bg"
		fg = "focus.fg"
		display = "▶ [ " + label + " ] "
	}
	node := ochazukeui.ViewNode{
		ID:        id,
		Kind:      ochazukeui.KindText,
		Tone:      fg,
		Focusable: true,
		Box:       layout.Constraints{FixedH: 1},
		Props: map[string]any{
			"text":  display,
			"runs":  []ochazukeui.InlineRun{{Kind: "badge", Label: display, Tone: fg, Bg: bg}},
			"label": label,
		},
		Facts: map[string]any{
			"primitive": "button",
			"focused":   focused,
		},
	}
	if action.Command != "" {
		node.Actions = []ochazukeui.ActionHint{action}
	}
	return node
}

func pipelineCheckNode(id, label string, checked, focused bool, badge, badgeTone string, action ochazukeui.ActionHint) ochazukeui.ViewNode {
	sq := "☐"
	sqTone := "muted"
	if checked {
		sq = "☑"
		sqTone = "success"
	}
	prefix := "  "
	bg := ""
	textTone := "text"
	if focused {
		prefix = "▸ "
		bg = "focus.bg"
		textTone = "focus.fg"
		sqTone = "focus.fg"
	}
	runs := []ochazukeui.InlineRun{
		{Text: prefix, Tone: textTone, Bg: bg},
		{Text: sq + " ", Tone: sqTone, Bg: bg},
		{Text: label, Tone: textTone, Bg: bg},
	}
	if badge != "" {
		bt := badgeTone
		if bt == "" {
			bt = "badge.off"
		}
		runs = append(runs,
			ochazukeui.InlineRun{Text: "  ", Bg: bg},
			ochazukeui.InlineRun{Kind: "badge", Label: " " + badge + " ", Tone: bt},
		)
	}
	plain := prefix + sq + " " + label
	if badge != "" {
		plain += "  [" + badge + "]"
	}
	node := ochazukeui.ViewNode{
		ID:        id,
		Kind:      ochazukeui.KindText,
		Tone:      textTone,
		Focusable: true,
		Box:       layout.Constraints{FixedH: 1},
		Props: map[string]any{
			"text":    plain,
			"runs":    runs,
			"checked": checked,
			"label":   label,
		},
		Facts: map[string]any{
			"primitive": "check",
			"checked":   checked,
			"focused":   focused,
		},
	}
	if action.Command != "" {
		node.Actions = []ochazukeui.ActionHint{action}
	}
	return node
}

func pipelineLinkNode(id, label, tone string, focused bool, action ochazukeui.ActionHint) ochazukeui.ViewNode {
	if tone == "" {
		tone = "accent"
	}
	prefix := ""
	bg := ""
	if focused {
		prefix = "▸ "
		bg = "focus.bg"
		tone = "focus.fg"
	}
	text := prefix + label
	node := ochazukeui.ViewNode{
		ID:        id,
		Kind:      ochazukeui.KindText,
		Tone:      tone,
		Focusable: true,
		Box:       layout.Constraints{FixedH: 1},
		Props: map[string]any{
			"text": text,
			"runs": []ochazukeui.InlineRun{{Kind: "link", Label: text, Tone: tone, Bg: bg, Command: action.Command, Args: action.Args}},
		},
		Facts: map[string]any{
			"primitive": "link",
			"focused":   focused,
		},
	}
	if action.Command != "" {
		node.Actions = []ochazukeui.ActionHint{action}
	}
	return node
}

func pipelineTextLine(id string, runs []ochazukeui.InlineRun) ochazukeui.ViewNode {
	var plain strings.Builder
	for _, run := range runs {
		if run.Label != "" {
			plain.WriteString(run.Label)
		} else {
			plain.WriteString(run.Text)
		}
	}
	return ochazukeui.ViewNode{
		ID:   id,
		Kind: ochazukeui.KindText,
		Box:  layout.Constraints{FixedH: 1},
		Props: map[string]any{
			"text": plain.String(),
			"runs": runs,
		},
	}
}

func pipelineSectionHeading(id, title string, count int, tone string) ochazukeui.ViewNode {
	if tone == "" {
		tone = "accent"
	}
	label := strings.ToUpper(title)
	if count >= 0 {
		label = fmt.Sprintf("%s (%d)", label, count)
	}
	return pipelineTextLine(id, []ochazukeui.InlineRun{
		{Text: "── " + label + " ", Tone: tone},
	})
}

func pipelineScrollRoot(id string, children []ochazukeui.ViewNode, focusID string, data pipelineWorkspaceData, mockupID string, in values.ViewInput) ochazukeui.ViewNode {
	if len(children) == 0 {
		children = append(children, textNode(id+"/empty", "No items on this screen yet. Press Enter on an action above to create or seed defaults.", "muted"))
	}
	props := map[string]any{
		"mockupView": mockupID,
		"screen":     data.Screen,
	}
	if focusID != "" {
		props["focusTarget"] = focusID
	}
	facts := map[string]any{
		"empty":      len(data.Items) == 0,
		"rows":       len(data.Items),
		"cursor":     data.Cursor,
		"screen":     data.Screen,
		"mockupView": mockupID,
	}
	return withPageFacts(ochazukeui.ViewNode{
		ID:        id,
		Kind:      ochazukeui.KindScroll,
		Focusable: true,
		Traits:    []string{"scroll", "nav"},
		Children:  children,
		Props:     props,
		Facts:     facts,
	}, in)
}
