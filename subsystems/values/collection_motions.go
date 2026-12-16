package values

import "slices"

// viewportIntent retains a relative viewport target across geometry changes.
// An explicit movement or collection edit replaces this positioning intent.
type viewportIntent struct{ operation, anchor string }

func (n Nav) reapplyViewportIntent() Nav {
	if n.viewportIntent == nil {
		return n
	}
	switch n.viewportIntent.operation {
	case "anchor":
		n = n.withWindow(n.window.AnchorViewport(n.viewportIntent.anchor).Window)
	case "jump":
		n = n.withWindow(n.window.JumpViewport(n.viewportIntent.anchor).Window)
	}
	return n
}

// WithViewport sets the collection's viewport dimensions and scroll margin.
func (n Nav) WithViewport(height, scrollOff int) Nav {
	window := n.window
	window.Height, window.ScrollOff = height, max(0, scrollOff)
	window.Total = n.visible.Len()
	if window.Total == 0 {
		window.Cursor, window.Offset = 0, 0
		return n.withWindow(window)
	}
	window.Cursor = min(max(0, window.Cursor), window.Total-1)
	if height <= 0 {
		window.Offset = 0
		return n.withWindow(window)
	}
	window.Offset = min(max(0, window.Offset), max(0, window.Total-height))
	if window.Cursor < window.Offset {
		window.Offset = window.Cursor
	}
	if window.Cursor >= window.Offset+height {
		window.Offset = window.Cursor - height + 1
	}
	return n.withWindow(window).reapplyViewportIntent()
}

// ScrollViewport shifts the viewport while retaining the visible selected item.
func (n Nav) ScrollViewport(delta int) Nav {
	n.viewportIntent = nil
	return n.withWindow(n.window.ScrollViewport(delta).Window)
}

// AnchorViewport places the selected item within the viewport.
func (n Nav) AnchorViewport(anchor string) Nav {
	n.viewportIntent = &viewportIntent{operation: "anchor", anchor: anchor}
	return n.withWindow(n.window.AnchorViewport(anchor).Window)
}

// JumpViewport selects an item within the visible viewport.
func (n Nav) JumpViewport(anchor string) Nav {
	n.viewportIntent = &viewportIntent{operation: "jump", anchor: anchor}
	return n.withWindow(n.window.JumpViewport(anchor).Window)
}

// FindChar searches visible titles, recording the immutable search descriptor.
func (n Nav) FindChar(fc FindChar) Nav {
	n.viewportIntent = nil
	n.lastFind = &fc
	if index, found := FindInTitles(n.titles(), n.window.Cursor, fc); found {
		n = n.atIndex(index)
	}
	return n
}

// RepeatFind repeats the last search, optionally in the opposite direction.
func (n Nav) RepeatFind(reverse bool) Nav {
	n.viewportIntent = nil
	if n.lastFind == nil {
		return n
	}
	fc := *n.lastFind
	if reverse {
		fc.Forward = !fc.Forward
	}
	if index, found := RepeatFindInTitles(n.titles(), n.window.Cursor, fc); found {
		n = n.atIndex(index)
	}
	return n
}

func (n Nav) titles() []string {
	titles := make([]string, 0, n.visible.Len())
	for _, rec := range n.visible.Items() {
		titles = append(titles, rec.Title())
	}
	return titles
}

func (n Nav) atIndex(index int) Nav {
	n.viewportIntent = nil
	window := n.window
	window.Cursor = index
	return n.withWindow(window).normalizeWindow()
}

// LineBoundary selects the first or last sibling, group member, or flat row.
func (n Nav) LineBoundary(end bool) Nav {
	n.viewportIntent = nil
	indices := n.blockIndices()
	if len(indices) == 0 {
		return n
	}
	index := 0
	if end {
		index = len(indices) - 1
	}
	return n.atIndex(indices[index])
}

// MoveBlock selects a sibling or group boundary, or moves a flat half page.
func (n Nav) MoveBlock(forward bool) Nav {
	n.viewportIntent = nil
	if n.outline != nil {
		return n.adjacentIndex(n.blockIndices(), forward)
	}
	if len(n.visibleGroups) > 0 {
		var starts []int
		start := 0
		for _, group := range n.visibleGroups {
			if group.Items.Len() > 0 {
				starts = append(starts, start)
			}
			start += group.Items.Len()
		}
		if !forward {
			for i := len(starts) - 1; i >= 0; i-- {
				if starts[i] <= n.window.Cursor {
					if i > 0 {
						return n.atIndex(starts[i-1])
					}
					return n
				}
			}
		}
		return n.adjacentIndex(starts, forward)
	}
	direction := DirUp
	if forward {
		direction = DirDown
	}
	n, _ = n.ApplyMotion(Motion{Direction: direction, Unit: UnitHalfPage})
	return n
}

func (n Nav) adjacentIndex(indices []int, forward bool) Nav {
	if forward {
		for _, i := range indices {
			if i > n.window.Cursor {
				return n.atIndex(i)
			}
		}
	} else {
		for i := len(indices) - 1; i >= 0; i-- {
			if indices[i] < n.window.Cursor {
				return n.atIndex(indices[i])
			}
		}
	}
	return n
}

func (n Nav) blockIndices() []int {
	selected, ok := n.Selected()
	if !ok {
		return nil
	}
	var indices []int
	if outline, ok := n.Outline(); ok {
		parent := outline.Parent(selected.Ref())
		for i, rec := range n.visible.Items() {
			if outline.Parent(rec.Ref()) == parent {
				indices = append(indices, i)
			}
		}
		return indices
	}
	start, end := 0, n.visible.Len()
	for _, group := range n.visibleGroups {
		end = start + group.Items.Len()
		if n.window.Cursor >= start && n.window.Cursor < end {
			break
		}
		start = end
	}
	for i := start; i < end; i++ {
		indices = append(indices, i)
	}
	return indices
}

// CanHorizontal reports whether Horizontal(right) would move or toggle a fold,
// without speculatively folding or reading lazy drawers.
func (n Nav) CanHorizontal(right bool) bool {
	outline, ok := n.Outline()
	selected, selectedOK := n.Selected()
	if !ok || !selectedOK {
		return false
	}
	ref := selected.Ref()
	if right {
		if !outline.HasChildren(ref) {
			return false
		}
		if outline.Folded(ref) {
			return true
		}
		return slices.ContainsFunc(n.visible.Items(), func(rec Record) bool { return outline.Parent(rec.Ref()) == ref })
	}
	if outline.HasChildren(ref) && !outline.Folded(ref) {
		return true
	}
	parent := outline.Parent(ref)
	return !parent.IsZero() && slices.ContainsFunc(n.visible.Items(), func(rec Record) bool { return rec.Ref() == parent })
}

// Horizontal moves within an outline, reporting false at its spatial boundary.
// A collection without an outline leaves horizontal focus movement to its page.
func (n Nav) Horizontal(right bool) (Nav, bool) {
	n.viewportIntent = nil
	outline, ok := n.Outline()
	selected, selectedOK := n.Selected()
	if !ok || !selectedOK {
		return n, false
	}
	ref := selected.Ref()
	if right {
		if !outline.HasChildren(ref) {
			return n, false
		}
		if outline.Folded(ref) {
			return n.changeOutline(func(o Outline, ref Ref) Outline { return o.Fold(ref, "open") }), true
		}
		for i, rec := range n.visible.Items() {
			if outline.Parent(rec.Ref()) == ref {
				return n.atIndex(i), true
			}
		}
		return n, false
	}
	if outline.HasChildren(ref) && !outline.Folded(ref) {
		return n.changeOutline(func(o Outline, ref Ref) Outline { return o.Fold(ref, "close") }), true
	}
	parent := outline.Parent(ref)
	if index := slices.IndexFunc(n.visible.Items(), func(rec Record) bool { return rec.Ref() == parent }); !parent.IsZero() && index >= 0 {
		return n.atIndex(index), true
	}
	return n, false
}

func (r Region) viewportCapability(name, hint, operation, anchor string, delta int) Capability {
	return r.collectionCapability(name, hint, func(cur Region, args Args) Region {
		if cur.kind == RegionMarkdown {
			return cur.markdownViewport(operation, anchor, delta*args.Int("count", 1))
		}
		switch operation {
		case "scroll":
			lines := delta * args.Int("count", 1)
			if selected, ok := cur.nav.Selected(); ok && cur.CardPagingEnabled() && cur.nav.CardPage(selected.Ref()) > 0 {
				cur.nav = cur.nav.scrollCardDetails(selected.Ref(), lines)
			} else {
				cur.nav = cur.nav.ScrollViewport(lines)
			}
		case "anchor":
			cur.nav = cur.nav.AnchorViewport(anchor)
		case "jump":
			cur.nav = cur.nav.JumpViewport(anchor)
		}
		return cur
	})
}

func (r Region) motionCapabilities() []Capability {
	return []Capability{
		r.motionCapability("list.halfDown", "half page down", DirDown, UnitHalfPage),
		r.motionCapability("list.halfUp", "half page up", DirUp, UnitHalfPage),
		r.motionCapability("list.pageDown", "page down", DirDown, UnitPage),
		r.motionCapability("list.pageUp", "page up", DirUp, UnitPage),
		r.viewportCapability("list.scrollDown", "scroll down", "scroll", "", 1),
		r.viewportCapability("list.scrollUp", "scroll up", "scroll", "", -1),
		r.viewportCapability("list.viewTop", "viewport top", "jump", "top", 0),
		r.viewportCapability("list.viewMid", "viewport middle", "jump", "middle", 0),
		r.viewportCapability("list.viewBottom", "viewport bottom", "jump", "bottom", 0),
		r.viewportCapability("list.center", "center cursor", "anchor", "center", 0),
		r.viewportCapability("list.scrollTop", "cursor at top", "anchor", "top", 0),
		r.viewportCapability("list.scrollBottom", "cursor at bottom", "anchor", "bottom", 0),
		r.collectionCapability("list.lineStart", "first in block", func(cur Region, _ Args) Region { return cur.lineBoundary(false) }),
		r.collectionCapability("list.lineEnd", "last in block", func(cur Region, _ Args) Region { return cur.lineBoundary(true) }),
		r.collectionCapability("list.prevBlock", "previous block", func(cur Region, _ Args) Region { return cur.moveBlock(false) }),
		r.collectionCapability("list.nextBlock", "next block", func(cur Region, _ Args) Region { return cur.moveBlock(true) }),
	}
}

func (r Region) findCapabilities() []Capability {
	return []Capability{
		r.collectionCapability("list.findChar", "find character", func(cur Region, args Args) Region {
			chars := []rune(args.String("char", ""))
			if len(chars) > 0 {
				cur.nav = cur.nav.FindChar(FindChar{Char: chars[0], Forward: args.Bool("forward", true), Till: args.Bool("till", false)})
			}
			return cur
		}),
		r.collectionCapability("list.repeatFind", "repeat find", func(cur Region, _ Args) Region { cur.nav = cur.nav.RepeatFind(false); return cur }),
		r.collectionCapability("list.repeatFindReverse", "reverse find", func(cur Region, _ Args) Region { cur.nav = cur.nav.RepeatFind(true); return cur }),
	}
}

func (r Region) horizontalCapabilities() []Capability {
	var caps []Capability
	if r.nav.CanHorizontal(false) {
		caps = append(caps, r.navCapability("list.left", "close fold or parent", func(n Nav) Nav { n, _ = n.Horizontal(false); return n }))
	}
	if r.nav.CanHorizontal(true) {
		caps = append(caps, r.navCapability("list.right", "open fold or child", func(n Nav) Nav { n, _ = n.Horizontal(true); return n }))
	}
	return caps
}
