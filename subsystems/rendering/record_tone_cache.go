package rendering

import (
	"maps"
	"reflect"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/ui"
)

type recordToneInputs struct {
	theme, global       ui.Theme
	glyphs, colors      values.Map
	icons, statusColors bool
	overrides           bool
	focusColor, signals string
	themesRevision      uint64
}

type toneLeafKey struct {
	id, parentScope string
	parentTheme     string
	parentVersion   uint64
	key             uint64
	width           int
}

type toneLeaf struct {
	node  ui.ViewNode
	tones map[string]ui.ToneStyle
}

type recordToneCache struct {
	inputs            recordToneInputs
	previous, current map[toneLeafKey]toneLeaf
	version           uint64
}

func (c *recordToneCache) begin(e *engine, theme, global ui.Theme, glyphs values.Map, icons bool) {
	in := recordToneInputs{
		theme: theme, global: global, glyphs: glyphs, icons: icons,
		statusColors: true, overrides: true, themesRevision: e.themesRevision,
	}
	if e.settings != nil {
		in.statusColors = e.settings.Bool("status.colors.enabled", true)
		in.overrides = e.settings.Bool("theme.recordOverrides", true)
		in.focusColor = e.settings.String("focus.color", "theme")
		in.signals = e.settings.String("theme.signals", "default")
	}
	if objects, ok := e.settings.(interface{ Map(string) values.Map }); ok {
		in.colors = objects.Map("status.colors")
	}
	if c.current == nil {
		c.current, c.previous = make(map[toneLeafKey]toneLeaf), make(map[toneLeafKey]toneLeaf)
	}
	if !reflect.DeepEqual(in, c.inputs) {
		in.glyphs, in.colors = values.CopyJSONMap(in.glyphs), values.CopyJSONMap(in.colors)
		c.inputs = in
		c.version++
		clear(c.previous)
	}
}

func (c *recordToneCache) finish() {
	c.previous, c.current = c.current, c.previous
	clear(c.current)
}

func (c *recordToneCompiler) cachedLeaf(node ui.ViewNode, parent ui.Theme, parentScope string) ui.ViewNode {
	key := toneLeafKey{
		id: node.ID, parentScope: parentScope, parentTheme: parent.Name, parentVersion: parent.Version,
		key: node.CacheKey, width: node.Box.FixedW,
	}
	entry, ok := c.cache.previous[key]
	if !ok {
		// Replay the tokens on a hit so removed leaves leave no palette entries.
		tones := c.frame.Tones
		c.frame.Tones = map[string]ui.ToneStyle{}
		entry.node = c.compileNode(node, parent, parentScope)
		entry.tones = c.frame.Tones
		c.frame.Tones = tones
	}
	maps.Copy(c.frame.Tones, entry.tones)
	c.cache.current[key] = entry
	// Placement and responder metadata come from the current tree.
	node.Props, node.Tone, node.Badges = entry.node.Props, entry.node.Tone, entry.node.Badges
	node.Box.FixedW = entry.node.Box.FixedW
	return node
}
