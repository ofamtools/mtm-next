package rendering

import "container/list"

const (
	maxCardCacheEntries       = 512
	maxCardScrollOverflowKeys = 128
)

type cardCacheKey struct {
	cardCacheKey         uint64
	style                string
	borderStyle          string
	cardW                int
	isFocused            bool
	prevIsCard           bool
	nextIsCard           bool
	prevFocused          bool
	prevBg               string
	themeName            string
	themeVersion         uint64
	focusColor           string
	focusBg              bool
	recordPaletteVersion uint64
	cardIndexOdd         bool
}

type cardCacheEntry struct {
	key    cardCacheKey
	ansi   string
	height int
	usedBg string
	rawKey uint64
}

type cardScrollOverflow struct {
	width       int
	height      int
	overflowing bool
}

type cardCache struct {
	lru        *list.List
	entries    map[cardCacheKey]*list.Element
	lastHits   int
	lastMisses int
}

func (c *cardCache) beginPass() {
	c.lastHits = 0
	c.lastMisses = 0
}

func (c *cardCache) get(key cardCacheKey) (cardCacheEntry, bool) {
	if c.entries == nil {
		return cardCacheEntry{}, false
	}
	elem, ok := c.entries[key]
	if !ok {
		return cardCacheEntry{}, false
	}
	c.lru.MoveToFront(elem)
	c.lastHits++
	return elem.Value.(cardCacheEntry), true
}

func (c *cardCache) put(entry cardCacheEntry) {
	if c.entries == nil {
		c.lru = list.New()
		c.entries = make(map[cardCacheKey]*list.Element, 64)
	}
	if elem, ok := c.entries[entry.key]; ok {
		elem.Value = entry
		c.lru.MoveToFront(elem)
		return
	}
	if c.lru.Len() >= maxCardCacheEntries {
		oldest := c.lru.Back()
		if oldest != nil {
			old := oldest.Value.(cardCacheEntry)
			delete(c.entries, old.key)
			c.lru.Remove(oldest)
		}
	}
	c.entries[entry.key] = c.lru.PushFront(entry)
}

func (c *cardCache) len() int {
	return len(c.entries)
}

func hashCardCacheKey(k cardCacheKey) uint64 {
	h := fnvOffset64
	h = fnvUint64(h, k.cardCacheKey)
	h = fnvString(h, k.style)
	h = fnvString(h, k.borderStyle)
	h = fnvUint64(h, uint64(k.cardW))
	h = fnvBool(h, k.isFocused)
	h = fnvBool(h, k.prevIsCard)
	h = fnvBool(h, k.nextIsCard)
	h = fnvBool(h, k.prevFocused)
	h = fnvString(h, k.prevBg)
	h = fnvString(h, k.themeName)
	h = fnvUint64(h, k.themeVersion)
	h = fnvString(h, k.focusColor)
	h = fnvBool(h, k.focusBg)
	h = fnvUint64(h, k.recordPaletteVersion)
	h = fnvBool(h, k.cardIndexOdd)
	out := splitMix64(h)
	if out == 0 {
		return 1
	}
	return out
}
