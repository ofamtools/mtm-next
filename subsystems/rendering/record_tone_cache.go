package rendering

import (
	"container/list"
	"maps"
	"reflect"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/ui"
)

const maxRecordToneCacheEntries = 2048

type recordToneInputs struct {
	themeName      string
	themeVersion   uint64
	themeDark      bool
	themeFocus     string
	globalName     string
	globalVersion  uint64
	globalDark     bool
	globalFocus    string
	glyphs, colors values.Map
	icons          bool
	statusColors   bool
	overrides      bool
	focusColor     string
	signals        string
	themesRevision uint64
}

func (a recordToneInputs) equal(b recordToneInputs) bool {
	return a.themeName == b.themeName &&
		a.themeVersion == b.themeVersion &&
		a.themeDark == b.themeDark &&
		a.themeFocus == b.themeFocus &&
		a.globalName == b.globalName &&
		a.globalVersion == b.globalVersion &&
		a.globalDark == b.globalDark &&
		a.globalFocus == b.globalFocus &&
		a.icons == b.icons &&
		a.statusColors == b.statusColors &&
		a.overrides == b.overrides &&
		a.focusColor == b.focusColor &&
		a.signals == b.signals &&
		a.themesRevision == b.themesRevision &&
		valuesMapEqual(a.glyphs, b.glyphs) &&
		valuesMapEqual(a.colors, b.colors)
}

func valuesMapEqual(a, b values.Map) bool {
	if len(a) != len(b) {
		return false
	}
	for k, va := range a {
		vb, ok := b[k]
		if !ok {
			return false
		}
		if sa, okA := va.(string); okA {
			if sb, okB := vb.(string); okB {
				if sa != sb {
					return false
				}
				continue
			}
			return false
		}
		if !reflect.DeepEqual(va, vb) {
			return false
		}
	}
	return true
}

type toneNodeKey struct {
	id, kind, parentScope string
	parentTheme           string
	parentVersion         uint64
	parentFocus           string
	key                   uint64
	width                 int
}

type toneNodeEntry struct {
	key   toneNodeKey
	node  ui.ViewNode
	tones map[string]ui.ToneStyle
}

type recordToneCache struct {
	inputs      recordToneInputs
	initialized bool
	lru         *list.List
	entries     map[toneNodeKey]*list.Element
	lastHits    int
	lastMisses  int
}

func (c *recordToneCache) begin(snap themeSnapshot, settings values.SettingsReader, theme, global ui.Theme, glyphs values.Map, icons bool) {
	c.lastHits = 0
	c.lastMisses = 0
	in := recordToneInputs{
		themeName:      theme.Name,
		themeVersion:   theme.Version,
		themeDark:      theme.Dark,
		themeFocus:     theme.Color("focus"),
		globalName:     global.Name,
		globalVersion:  global.Version,
		globalDark:     global.Dark,
		globalFocus:    global.Color("focus"),
		glyphs:         glyphs,
		icons:          icons,
		statusColors:   true,
		overrides:      true,
		themesRevision: snap.revision,
	}
	if settings != nil {
		in.statusColors = settings.Bool("status.colors.enabled", true)
		in.overrides = settings.Bool("theme.recordOverrides", true)
		in.focusColor = settings.String("focus.color", "theme")
		in.signals = settings.String("theme.signals", "default")
	}
	if objects, ok := settings.(interface{ Map(string) values.Map }); ok {
		in.colors = objects.Map("status.colors")
	}
	if c.entries == nil {
		c.lru = list.New()
		c.entries = make(map[toneNodeKey]*list.Element)
	}
	if !c.initialized || !in.equal(c.inputs) {
		in.glyphs, in.colors = values.CopyJSONMap(in.glyphs), values.CopyJSONMap(in.colors)
		c.inputs = in
		c.initialized = true
		c.clear()
	}
}

func (c *recordToneCache) clear() {
	if c.lru != nil {
		c.lru.Init()
	}
	clear(c.entries)
}

func (c *recordToneCache) get(key toneNodeKey) (toneNodeEntry, bool) {
	elem, ok := c.entries[key]
	if !ok {
		return toneNodeEntry{}, false
	}
	c.lru.MoveToFront(elem)
	return elem.Value.(toneNodeEntry), true
}

func (c *recordToneCache) put(entry toneNodeEntry) {
	if elem, ok := c.entries[entry.key]; ok {
		elem.Value = entry
		c.lru.MoveToFront(elem)
		return
	}
	if c.lru.Len() >= maxRecordToneCacheEntries {
		oldest := c.lru.Back()
		if oldest != nil {
			old := oldest.Value.(toneNodeEntry)
			delete(c.entries, old.key)
			c.lru.Remove(oldest)
		}
	}
	c.entries[entry.key] = c.lru.PushFront(entry)
}

func (c *recordToneCompiler) cachedNode(node ui.ViewNode, parent ui.Theme, parentScope string) ui.ViewNode {
	key := toneNodeKey{
		id:            node.ID,
		kind:          node.Kind,
		parentScope:   parentScope,
		parentTheme:   parent.Name,
		parentVersion: parent.Version,
		parentFocus:   parent.Color("focus"),
		key:           node.CacheKey,
		width:         node.Box.FixedW,
	}
	entry, ok := c.cache.get(key)
	if ok {
		c.cache.lastHits++
	} else {
		c.cache.lastMisses++
		// Isolate tone writes so cached composite subtrees and cards replay
		// the exact palette entries generated during their compilation.
		saved := c.frame.Tones
		c.frame.Tones = map[string]ui.ToneStyle{}
		compiled := c.compileNode(node, parent, parentScope)
		entry = toneNodeEntry{
			key:   key,
			node:  compiled,
			tones: c.frame.Tones,
		}
		c.frame.Tones = saved
		c.cache.put(entry)
	}
	if len(entry.tones) > 0 {
		maps.Copy(c.frame.Tones, entry.tones)
	}
	// Placement and responder metadata come from the current tree without
	// mutating the cached ViewNode entry.
	node.Props = entry.node.Props
	node.Tone = entry.node.Tone
	node.Badges = entry.node.Badges
	node.Children = entry.node.Children
	node.Box.FixedW = entry.node.Box.FixedW
	return node
}
