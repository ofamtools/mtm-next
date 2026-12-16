package ui

import (
	"maps"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

// segmentedControl draws a region's "segments" view param as one button of
// clickable segments, [ ● Turns │ Tasks │ Lanes ]  More ▾, above its
// content. The active segment takes the accent; every segment sets the
// route parameter in place.
func (p RegionProjector) segmentedControl(r values.Region, id string) []ochazukeui.ViewNode {
	control, ok := values.DecodeSegmentedControl(r.ViewParams())
	if !ok {
		return nil
	}
	return []ochazukeui.ViewNode{projectSegmentedControl(id+"/segments", control, p.page.Route())}
}

func projectSegmentedControl(id string, control values.SegmentedControl, route values.Route) ochazukeui.ViewNode {
	active := control.Active(route)
	runs := []ochazukeui.InlineRun{{Text: "[ ", Tone: "muted"}}
	hints := make([]ochazukeui.ActionHint, 0, len(control.Items)+1)
	for i, segment := range control.Items {
		if i > 0 {
			runs = append(runs, ochazukeui.InlineRun{Text: " │ ", Tone: "muted"})
		}
		command := control.Command(segment)
		args := maps.Clone(map[string]any(command.Args))
		run := ochazukeui.InlineRun{Kind: "link", Label: segment.Label, Tone: "text", Command: command.Verb, Args: args}
		if i == active {
			run.Label, run.Tone, run.Bg = "● "+segment.Label, "swatch.glyph", "accent"
		}
		runs = append(runs, run)
		hints = append(hints, ochazukeui.ActionHint{Label: segment.Label, Key: segment.Key, Command: command.Verb, Args: args})
	}
	runs = append(runs, ochazukeui.InlineRun{Text: " ]", Tone: "muted"})
	if more := control.More; more != nil {
		args := maps.Clone(map[string]any(more.Args))
		label := more.Label
		if active < 0 {
			label = "● " + control.Value(route) + " · " + label
		}
		runs = append(runs, ochazukeui.InlineRun{Text: "  "}, ochazukeui.InlineRun{Kind: "link", Label: label, Tone: "accent", Command: more.Command, Args: args})
		hints = append(hints, ochazukeui.ActionHint{Label: more.Label, Key: more.Key, Command: more.Command, Args: args})
	}
	node := outlineHeaderRow(id, runs, hints)
	node.Facts = map[string]any{"segments": len(control.Items), "segmentActive": active, "segmentValue": control.Value(route)}
	return node
}
