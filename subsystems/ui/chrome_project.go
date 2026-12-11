package ui

import (
	"strings"

	ochazukeui "ofam.dev/ochazuke/ui"
)

func withActiveProjectBadge(trail ochazukeui.ViewNode, label string) ochazukeui.ViewNode {
	if label == "" {
		return trail
	}
	text, _ := trail.Props["text"].(string)
	trail.Props["runs"] = []ochazukeui.InlineRun{
		{Kind: "badge", Label: "Project · " + strings.Join(strings.Fields(label), " "), Tone: "accent"},
		{Text: "  " + text, Tone: trail.Tone},
	}
	return trail
}
