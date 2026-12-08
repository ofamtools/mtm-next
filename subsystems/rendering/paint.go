// Package rendering paints a compiled viewtree.ViewTree onto a RenderTarget
// surface (terminal, text, html or json) and returns a values.Frame that
// carries the output bytes and the solved layout geometry.
package rendering

import (
	"fmt"
	"slices"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/mtm-next/subsystems/viewtree"
	"ofam.dev/ochazuke/buffer"
	"ofam.dev/ochazuke/layout"
	"ofam.dev/ochazuke/ui"
)

// DefaultSize is the viewport used for any RenderTarget dimension left at zero.
var DefaultSize = values.Size{Width: 80, Height: 24}

// Painted is what every surface adapter receives: the tree, the resolved
// theme and size, the terminal frame ochazuke drew, and the solved layout.
type Painted struct {
	Tree   viewtree.ViewTree
	Theme  ui.Theme
	Size   values.Size
	ANSI   string
	Layout values.Layout
}

// SurfaceAdapter turns one Painted pass into the output bytes of a surface.
type SurfaceAdapter func(p Painted) ([]byte, error)

// engine paints ViewTrees. It owns one ochazuke renderer (subtree cache and
// remembered scroll offsets) and the surface adapter map.
type engine struct {
	renderer         *ui.Renderer
	settings         values.SettingsReader
	themes           map[string]themeDefinition
	scopePalettes    map[string]string
	themeError       error
	adapters         map[values.Surface]SurfaceAdapter
	markdownGeometry map[string]markdownGeometryEntry
}

// newEngine builds an engine with the four built-in surface adapters.
func newEngine() *engine {
	return &engine{
		renderer: ui.NewRenderer(ui.DefaultCacheEntries),
		adapters: map[values.Surface]SurfaceAdapter{
			values.SurfaceTerminal: paintTerminal,
			values.SurfaceText:     paintText,
			values.SurfaceHTML:     paintHTML,
			values.SurfaceJSON:     paintJSON,
		},
	}
}

// Surfaces lists the surfaces this engine can paint, sorted by name.
func (e *engine) Surfaces() []values.Surface {
	out := make([]values.Surface, 0, len(e.adapters))
	for s := range e.adapters {
		out = append(out, s)
	}
	slices.Sort(out)
	return out
}

// Paint renders tree onto target and returns the Frame with its solved Layout.
func (e *engine) Paint(tree viewtree.ViewTree, target values.RenderTarget) (values.Frame, error) {
	if e.themeError != nil {
		return values.Frame{}, e.themeError
	}
	adapter, ok := e.adapters[target.Surface]
	if !ok {
		return values.Frame{}, fmt.Errorf("rendering: unknown surface %q (have %v)", target.Surface, e.Surfaces())
	}
	size, err := resolveSize(target.Size)
	if err != nil {
		return values.Frame{}, err
	}
	baseTheme := e.resolveTheme(e.scopedTheme(tree, target.Theme))
	choice := "theme"
	focusBg := false
	if e.settings != nil {
		choice = e.settings.String("focus.color", choice)
		focusBg = e.settings.Bool("cards.focusBg", false)
	}
	theme := e.withFocusColor(baseTheme, choice)
	if !focusBg {
		if theme.Tones == nil {
			theme.Tones = map[string]ui.ToneStyle{}
		}
		theme.Tones["focus.bg"] = ui.ToneStyle{}
		delete(theme.Roles, "focusBg")
		theme.Version++
	}
	root := styleTableHeaders(e.renderThemeSamples(tree.Root(), baseTheme, tree.FocusID(), size), theme)
	frame, solved := e.renderer.Render(root, theme, tree.FocusID(), size.Width, size.Height)
	painted := Painted{Tree: tree, Theme: theme, Size: size, ANSI: frame.ANSI, Layout: e.measuredLayout(solved, root, theme)}
	out, err := adapter(painted)
	if err != nil {
		return values.Frame{}, fmt.Errorf("rendering: %s surface: %w", target.Surface, err)
	}
	result := values.NewFrame(target.Surface, out, painted.Layout, tree.FocusID(), size)
	return result.WithCursor(frame.Cursor.X, frame.Cursor.Y, cursorShape(frame.Cursor.Shape)), nil
}

func cursorShape(shape buffer.CursorShape) string {
	switch shape {
	case buffer.CursorBlock:
		return "block"
	case buffer.CursorBar:
		return "bar"
	case buffer.CursorUnderline:
		return "underline"
	default:
		return "hidden"
	}
}

// ResolveTheme returns the ochazuke theme preset called name, or the default
// dark theme when no preset has that name.
func ResolveTheme(name string) ui.Theme {
	theme := ui.DefaultDarkTheme()
	for _, preset := range ui.ThemePresets() {
		if preset.Name == name {
			theme = preset
			break
		}
	}
	// The focused row uses selected; other selections use selected.inactive.
	selected := theme.Tones["selected"]
	selected.Fg = "focus"
	theme.Tones["selected"] = selected
	return theme
}

func resolveSize(size values.Size) (values.Size, error) {
	if size.Width < 0 || size.Height < 0 {
		return values.Size{}, fmt.Errorf("rendering: negative size %dx%d", size.Width, size.Height)
	}
	if size.Width == 0 {
		size.Width = DefaultSize.Width
	}
	if size.Height == 0 {
		size.Height = DefaultSize.Height
	}
	return size, nil
}

func layoutOf(solved layout.Solved, root ui.ViewNode) values.Layout {
	rects := frameRects(solved.Rects)
	inner := frameRects(solved.InnerRects)
	tables := make(map[string]values.TableViewport)
	indexRegionViewports(root, rects, inner, tables)
	return values.NewLayout(rects).WithInnerRects(inner).WithTableViewports(tables)
}

func frameRects(solved map[string]layout.Rect) map[string]values.Rect {
	rects := make(map[string]values.Rect, len(solved))
	for id, r := range solved {
		rects[id] = values.Rect{X: r.X, Y: r.Y, W: r.W, H: r.H}
	}
	return rects
}

// indexRegionViewports gives domain regions the solved rectangle of their
// scrollable content. The existing subject and focus metadata provide identity;
// renderer node IDs remain opaque to the values package.
func indexRegionViewports(node ui.ViewNode, rects, inner map[string]values.Rect, tables map[string]values.TableViewport) {
	if focusRegion, _ := node.Facts["focusRegion"].(bool); focusRegion && node.Ref != nil {
		for _, child := range node.Children {
			if slices.Contains(child.Traits, "scroll") {
				if rect, ok := rects[child.ID]; ok {
					rects[node.Ref.ID] = rect
				}
				if table, ok := child.Facts["tableViewport"].(values.TableViewport); ok && inner[child.ID].W > 0 {
					table.Width = inner[child.ID].W
					tables[node.Ref.ID] = table
				}
				break
			}
		}
	}
	for _, child := range node.Children {
		indexRegionViewports(child, rects, inner, tables)
	}
}

func paintTerminal(p Painted) ([]byte, error) { return []byte(p.ANSI), nil }
