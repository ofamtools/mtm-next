package rendering

import (
	"slices"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	"ofam.dev/ochazuke/ui"
)

// renderThemeSamples gives each declared sample its own theme and focus.
// The outer frame sees the sample as a raw leaf with no focus or key targets.
func (e *engine) renderThemeSamples(root ui.ViewNode, base ui.Theme, focusID string, size values.Size) ui.ViewNode {
	if !containsThemeSample(root) {
		return root
	}
	// Use the outer renderer's scroll state in both passes so the measured
	// viewport and the final frame agree after a cursor move or resize.
	_, geometry := e.renderer.Render(root, base, focusID, size.Width, size.Height)
	return e.paintThemeSamples(root, base, geometry.InnerRects)
}

func containsThemeSample(node ui.ViewNode) bool {
	_, isSample := node.Props["themeSample"].(ui.ViewNode)
	return node.Kind == ui.KindRaw && isSample || slices.ContainsFunc(node.Children, containsThemeSample)
}

func (e *engine) paintThemeSamples(node ui.ViewNode, base ui.Theme, rects map[string]layout.Rect) ui.ViewNode {
	if sample, ok := node.Props["themeSample"].(ui.ViewNode); node.Kind == ui.KindRaw && ok {
		rect := rects[node.ID]
		focus, _ := node.Props["sampleFocus"].(string)
		preset, _ := node.Props["sampleFocusColor"].(string)
		if preset == "" && e.settings != nil {
			preset = e.settings.String("focus.color", "theme")
		}
		if name, _ := node.Props["sampleTheme"].(string); name != "" {
			base = e.resolveTheme(name)
		}
		if rect.W > 0 && rect.H > 0 {
			palette := e.withFocusColor(base, preset)
			sample, palette = e.scopeRecordThemes(sample, palette, palette)
			frame, _ := ui.Render(sample, palette, focus, rect.W, rect.H)
			node.Props = map[string]any{"ansi": frame.ANSI}
			node.CacheKey = 0
		}
		return node
	}
	node.Children = slices.Clone(node.Children)
	for i, child := range node.Children {
		node.Children[i] = e.paintThemeSamples(child, base, rects)
	}
	return node
}
