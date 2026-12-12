package rendering

import (
	"slices"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	"ofam.dev/ochazuke/ui"
)

// renderThemeSamples gives each declared sample its own theme and focus.
// The outer frame sees the sample as a raw leaf with no focus or key targets.
func (e *engine) renderThemeSamples(root ui.ViewNode, snap themeSnapshot, baseName string, focusID string, size values.Size, screen values.Screen) ui.ViewNode {
	if !containsThemeSample(root) {
		return root
	}
	rects, ok := themeSampleRects(root, screen, size)
	if !ok {
		base := e.resolveCachedTheme(snap, baseName, "", false, true)
		// Use the outer renderer's scroll state in both passes so the measured
		// viewport and the final frame agree after a cursor move or resize.
		_, geometry := e.render(root, base, focusID, size.Width, size.Height)
		rects = geometry.InnerRects
	}
	return e.paintThemeSamples(root, snap, baseName, rects)
}

func containsThemeSample(node ui.ViewNode) bool {
	_, isSample := node.Props["themeSample"].(ui.ViewNode)
	return node.Kind == ui.KindRaw && isSample || slices.ContainsFunc(node.Children, containsThemeSample)
}

func themeSampleRects(root ui.ViewNode, screen values.Screen, size values.Size) (map[string]layout.Rect, bool) {
	if screen.Size() != size || !screen.Layout().Solved() {
		return nil, false
	}
	rects := map[string]layout.Rect{}
	if !collectThemeSampleRects(root, screen.Layout(), rects) || len(rects) == 0 {
		return nil, false
	}
	return rects, true
}

func collectThemeSampleRects(node ui.ViewNode, solved values.Layout, out map[string]layout.Rect) bool {
	if _, isSample := node.Props["themeSample"].(ui.ViewNode); node.Kind == ui.KindRaw && isSample {
		r, ok := solved.InnerRectOf(node.ID)
		if !ok || r.W <= 0 || r.H <= 0 {
			return false
		}
		out[node.ID] = layout.Rect{X: r.X, Y: r.Y, W: r.W, H: r.H}
		return true
	}
	for _, child := range node.Children {
		if !collectThemeSampleRects(child, solved, out) {
			return false
		}
	}
	return true
}

func (e *engine) paintThemeSamples(node ui.ViewNode, snap themeSnapshot, baseName string, rects map[string]layout.Rect) ui.ViewNode {
	if sample, ok := node.Props["themeSample"].(ui.ViewNode); node.Kind == ui.KindRaw && ok {
		rect := rects[node.ID]
		focus, _ := node.Props["sampleFocus"].(string)
		preset, _ := node.Props["sampleFocusColor"].(string)
		if preset == "" && e.settings != nil {
			preset = e.settings.String("focus.color", "theme")
		}
		themeName := baseName
		if name, _ := node.Props["sampleTheme"].(string); name != "" {
			themeName = name
		}
		if rect.W > 0 && rect.H > 0 {
			palette := e.resolveCachedTheme(snap, themeName, preset, true, true)
			sample, palette = e.scopeRecordThemes(sample, snap, palette, palette)
			frame, _ := ui.Render(sample, palette, focus, rect.W, rect.H)
			node.Props = map[string]any{"ansi": frame.ANSI}
			node.CacheKey = 0
		}
		return node
	}
	node.Children = slices.Clone(node.Children)
	for i, child := range node.Children {
		node.Children[i] = e.paintThemeSamples(child, snap, baseName, rects)
	}
	return node
}
