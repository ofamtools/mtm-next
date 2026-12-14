package rendering

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/ui"
)

// recordPalette resolves only registered record assignments. Empty, unknown or
// disabled assignments inherit the surrounding palette without changing it.
func (e *engine) recordPalette(snap themeSnapshot, name string, parent ui.Theme) ui.Theme {
	if e.settings != nil && !e.settings.Bool("theme.recordOverrides", true) {
		return parent
	}
	if _, ok := snap.themes[name]; name == "" || !ok {
		return parent
	}
	return e.resolveCachedTheme(snap, name, "", true, true)
}

// scopeRecordThemes compiles record-local tone names into one frame palette.
// The same nodes, row data, focus targets and geometry reach the shared renderer.
// The frame palette includes only tokens contributed by its mounted nodes.
func (e *engine) scopeRecordThemes(root ui.ViewNode, snap themeSnapshot, theme ui.Theme, global ui.Theme) (ui.ViewNode, ui.Theme) {
	return e.compileRecordThemes(root, snap, theme, global, nil)
}

func (e *engine) compileRecordThemes(root ui.ViewNode, snap themeSnapshot, theme ui.Theme, global ui.Theme, cache *recordToneCache) (ui.ViewNode, ui.Theme) {
	glyphs, icons := statusGlyphSettings(e.settings)
	if cache != nil {
		cache.begin(snap, e.settings, theme, global, glyphs, icons)
	}
	// Glyph changes can alter the cells even when their colors stay the same.
	theme.Version = mixVersion(theme.Version, versionTagGlyphs, hashGlyphConfig(glyphs, icons))
	baseParent := theme
	frameTheme := theme
	frameTheme.Tones = maps.Clone(theme.Tones)
	if frameTheme.Tones == nil {
		frameTheme.Tones = map[string]ui.ToneStyle{}
	}
	compiler := recordToneCompiler{
		engine:      e,
		snap:        snap,
		frame:       &frameTheme,
		scopes:      map[string]ui.Theme{},
		global:      global,
		glyphs:      glyphs,
		statusIcons: icons,
		widths:      map[string]int{},
		cache:       cache,
	}
	root = compiler.node(root, baseParent, "")
	return root, withToneVersion(frameTheme)
}

type recordToneCompiler struct {
	engine      *engine
	snap        themeSnapshot
	frame       *ui.Theme
	global      ui.Theme
	scopes      map[string]ui.Theme
	glyphs      values.Map
	statusIcons bool
	widths      map[string]int
	cache       *recordToneCache
}

func (c *recordToneCompiler) palette(name string, parent ui.Theme, scope string) (ui.Theme, string) {
	if name == "" || c.engine.settings != nil && !c.engine.settings.Bool("theme.recordOverrides", true) {
		if scope != "" {
			return c.global, "global"
		}
		return c.global, ""
	}
	if _, ok := c.snap.themes[name]; !ok {
		if scope != "" {
			return c.global, "global"
		}
		return c.global, ""
	}
	if cached, ok := c.scopes[name]; ok {
		return cached, "theme:" + name
	}
	palette := c.engine.recordPalette(c.snap, name, parent)
	c.scopes[name] = palette
	return palette, "theme:" + name
}

func (c *recordToneCompiler) tone(token string, palette ui.Theme, scope string) string {
	if token == "" {
		token = "text"
	}
	var style ui.ToneStyle
	if status, ok := strings.CutPrefix(token, "status."); ok {
		style = ResolveStatusTone(palette, c.engine.settings, status)
	} else {
		style = palette.Tone(token)
	}
	if scope == "" {
		if strings.HasPrefix(token, "status.") {
			c.frame.Tones[token] = style
		}
		return token
	}
	key := fmt.Sprintf("record[%s].%s", scope, token)
	c.frame.Tones[key] = style
	return key
}

func (c *recordToneCompiler) badges(badges []ui.Badge, palette ui.Theme, scope string) []ui.Badge {
	badges = slices.Clone(badges)
	for i := range badges {
		badges[i].Text = statusLabel(badges[i].Text, badges[i].Tone, c.glyphs, c.statusIcons)
		badges[i].Tone = c.tone(badges[i].Tone, palette, scope)
	}
	return badges
}
func (c *recordToneCompiler) spans(spans []ui.ToneSpan, palette ui.Theme, scope string) []ui.ToneSpan {
	spans = slices.Clone(spans)
	for i := range spans {
		spans[i].Tone = c.tone(spans[i].Tone, palette, scope)
	}
	return spans
}
func (c *recordToneCompiler) runs(runs []ui.InlineRun, palette ui.Theme, scope string) []ui.InlineRun {
	runs = slices.Clone(runs)
	for i := range runs {
		if runs[i].Label != "" {
			runs[i].Label = statusLabel(runs[i].Label, runs[i].Tone, c.glyphs, c.statusIcons)
		} else {
			runs[i].Text = statusLabel(runs[i].Text, runs[i].Tone, c.glyphs, c.statusIcons)
		}
		runs[i].Tone = c.tone(runs[i].Tone, palette, scope)
	}
	return runs
}
func (c *recordToneCompiler) tree(rows []ui.TreeNode, parent ui.Theme, parentScope string) []ui.TreeNode {
	rows = slices.Clone(rows)
	for i := range rows {
		row := &rows[i]
		name := themeProperty(row.Fields["theme"])
		palette, scope := c.palette(name, parent, parentScope)
		row.Label, row.LabelSpans = c.glyphText(row.Label, row.Tone, row.LabelSpans)
		row.Tone = c.tone(row.Tone, palette, scope)
		row.RowToken = c.rowTone(row.RowToken, palette, scope)
		row.IconTone = c.tone(row.IconTone, palette, scope)
		row.GutterTone = c.tone(row.GutterTone, palette, scope)
		row.LabelSpans = c.spans(row.LabelSpans, palette, scope)
		if scope != "" && len(row.LabelSpans) == 0 {
			row.LabelSpans = []ui.ToneSpan{{From: 0, Tone: row.Tone}}
		}
		row.LabelRuns = c.runs(row.LabelRuns, palette, scope)
		row.Badges = c.badges(row.Badges, palette, scope)
		row.Meta = slices.Clone(row.Meta)
		for j := range row.Meta {
			row.Meta[j].Text = statusLabel(row.Meta[j].Text, row.Meta[j].Tone, c.glyphs, c.statusIcons)
			row.Meta[j].Tone = c.tone(row.Meta[j].Tone, palette, scope)
		}
		row.Gutters = slices.Clone(row.Gutters)
		for j := range row.Gutters {
			row.Gutters[j].Glyph = statusLabel(row.Gutters[j].Glyph, row.Gutters[j].Tone, c.glyphs, c.statusIcons)
			row.Gutters[j].Tone = c.tone(row.Gutters[j].Tone, palette, scope)
		}
		row.Children = c.tree(row.Children, palette, scope)
	}
	return rows
}
func themeProperty(value any) string {
	if ref, ok := (values.Field{Value: value, RefKind: "theme"}).AsRef(); ok {
		return ref.ID
	}
	return ""
}
func (c *recordToneCompiler) rowTone(token string, palette ui.Theme, scope string) string {
	if scope == "" {
		return token
	}
	if token != "" {
		return c.tone(token, palette, scope)
	}
	key := fmt.Sprintf("record[%s].surface", scope)
	c.frame.Tones[key] = ui.ToneStyle{Bg: palette.Color("surface")}
	return key
}
func (c *recordToneCompiler) node(node ui.ViewNode, parent ui.Theme, parentScope string) ui.ViewNode {
	if c.cache == nil || node.CacheKey == 0 {
		return c.compileNode(node, parent, parentScope)
	}
	return c.cachedNode(node, parent, parentScope)
}

func (c *recordToneCompiler) compileNode(node ui.ViewNode, parent ui.Theme, parentScope string) ui.ViewNode {
	name, _ := node.Props["recordTheme"].(string)
	palette, scope := parent, parentScope
	if _, boundary := node.Props["recordTheme"]; boundary {
		palette, scope = c.palette(name, parent, parentScope)
	}
	node.Props = maps.Clone(node.Props)
	if node.Props == nil {
		node.Props = map[string]any{}
	}

	oldText, hasText := node.Props["text"].(string)
	if hasText {
		spans, _ := node.Props["spans"].([]ui.ToneSpan)
		next, spans := c.glyphText(oldText, node.Tone, spans)
		node.Props["text"] = next
		if spans != nil {
			node.Props["spans"] = spans
		}
		if node.Box.FixedW > 0 && next != oldText {
			node.Box.FixedW = max(1, node.Box.FixedW+c.textCells(next)-c.textCells(oldText))
		}
	}
	if scope != "" || strings.HasPrefix(node.Tone, "status.") {
		node.Tone = c.tone(node.Tone, palette, scope)
	}
	if node.Kind == ui.KindText {
		node.Tone = c.textAttributes(node.Tone, values.Args(node.Props))
	}
	node.Badges = c.badges(node.Badges, palette, scope)
	for _, key := range []string{"borderToken", "rowToken", "cardAccent", "cardBg", "tone", "labelTone", "valueTone", "titleTone"} {
		if token, ok := node.Props[key].(string); ok && token != "" {
			node.Props[key] = c.tone(token, palette, scope)
		}
	}
	if scope != "" {
		if _, ok := node.Props["rowToken"]; !ok {
			node.Props["rowToken"] = c.rowTone("", palette, scope)
		}
		if _, ok := node.Props["borderToken"]; !ok {
			node.Props["borderToken"] = c.tone("border", palette, scope)
		}
	}
	for key, value := range node.Props {
		if runs, ok := value.([]ui.InlineRun); ok {
			node.Props[key] = c.runs(runs, palette, scope)
		}
	}
	if spans, ok := node.Props["spans"].([]ui.ToneSpan); ok {
		node.Props["spans"] = c.spans(spans, palette, scope)
	}
	if rows, ok := node.Props["nodes"].([]ui.TreeNode); ok {
		node.Props["nodes"] = c.tree(rows, palette, scope)
	}
	if rows, ok := node.Props["rows"].([]ui.TableRowSpec); ok {
		rows = slices.Clone(rows)
		names, _ := node.Props["rowThemes"].([]string)
		for i := range rows {
			row := &rows[i]
			rowPalette, rowScope := palette, scope
			if i < len(names) {
				rowPalette, rowScope = c.palette(names[i], palette, scope)
			}

			row.Cells = slices.Clone(row.Cells)
			row.CellSpans = slices.Clone(row.CellSpans)
			for len(row.CellSpans) < len(row.Cells) {
				row.CellSpans = append(row.CellSpans, nil)
			}
			for j, raw := range row.Cells {
				text, ok := raw.(string)
				if !ok {
					continue
				}
				token := row.Tone
				if j < len(row.CellTones) && row.CellTones[j] != "" {
					token = row.CellTones[j]
				}
				row.Cells[j], row.CellSpans[j] = c.glyphText(text, token, row.CellSpans[j])
			}
			row.Tone = c.tone(row.Tone, rowPalette, rowScope)
			row.RowToken = c.rowTone(row.RowToken, rowPalette, rowScope)
			row.CellTones = slices.Clone(row.CellTones)
			for j := range row.CellTones {
				row.CellTones[j] = c.tone(row.CellTones[j], rowPalette, rowScope)
			}
			row.IconTones = slices.Clone(row.IconTones)
			for j := range row.IconTones {
				row.IconTones[j] = c.tone(row.IconTones[j], rowPalette, rowScope)
			}
			row.CellSpans = slices.Clone(row.CellSpans)
			for len(row.CellSpans) < len(row.Cells) {
				row.CellSpans = append(row.CellSpans, nil)
			}
			for j := range row.CellSpans {
				row.CellSpans[j] = c.spans(row.CellSpans[j], rowPalette, rowScope)
				token := row.Tone
				if j < len(row.CellTones) && row.CellTones[j] != "" {
					token = row.CellTones[j]
				}
				if (rowScope != "" || strings.Contains(token, "status.")) && len(row.CellSpans[j]) == 0 {
					row.CellSpans[j] = []ui.ToneSpan{{From: 0, Tone: token}}
				}
			}
		}
		node.Props["rows"] = rows
	}
	node.Children = slices.Clone(node.Children)
	for i, child := range node.Children {
		node.Children[i] = c.node(child, palette, scope)
	}
	if scope != "" && node.Kind == ui.KindCard {
		// Card framing is another geometry of the same card renderer. Its palette
		// shares the compiled tokens while retaining record-local default colors.
		cardPalette := palette
		cardPalette.Tones = maps.Clone(c.frame.Tones)
		for token, tone := range palette.Tones {
			cardPalette.Tones[token] = tone
		}
		cardPalette.Version = mixVersion(palette.Version, versionTagCardTheme, hashTones(c.frame.Tones))
		if cardPalette.Version == 0 {
			cardPalette.Version = 1
		}
		node.Props["recordPalette"] = cardPalette
	}
	return node
}
