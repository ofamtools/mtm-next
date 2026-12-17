package values

import (
	"maps"
	"slices"
	"strings"
	"time"
)

const (
	// TerminalBrowseMode is the terminal viewport's navigation mode.
	TerminalBrowseMode = "terminal-browse"
	// TerminalInputMode forwards unclaimed keys to the pane.
	TerminalInputMode = "terminal"
	// TerminalLeaderMode handles a chord after the terminal leader.
	TerminalLeaderMode = "terminal-leader"
)

// TerminalBuffer is an immutable PTY frame and its local scroll position.
type TerminalBuffer struct {
	paneID     string
	lines      []string
	styled     []string
	scrollback []string
	size       Size
	x, y       int
	visible    bool
	title      string
	running    bool
	hookState  string
	offset     int
	errorText  string
}

func NewTerminalBuffer(paneID string, lines, styled, scrollback []string, size Size) TerminalBuffer {
	return TerminalBuffer{
		paneID: paneID, size: size, lines: slices.Clone(lines),
		styled: slices.Clone(styled), scrollback: slices.Clone(scrollback),
	}
}

func (b TerminalBuffer) PaneID() string                   { return b.paneID }
func (b TerminalBuffer) Lines() []string                  { return slices.Clone(b.lines) }
func (b TerminalBuffer) Styled() []string                 { return slices.Clone(b.styled) }
func (b TerminalBuffer) Scrollback() []string             { return slices.Clone(b.scrollback) }
func (b TerminalBuffer) Size() Size                       { return b.size }
func (b TerminalBuffer) Cursor() (x, y int, visible bool) { return b.x, b.y, b.visible }
func (b TerminalBuffer) Title() string                    { return b.title }
func (b TerminalBuffer) Running() bool                    { return b.running }
func (b TerminalBuffer) HookState() string                { return b.hookState }
func (b TerminalBuffer) ScrollOffset() int                { return b.offset }
func (b TerminalBuffer) Error() string                    { return b.errorText }

func (b TerminalBuffer) WithCursor(x, y int, visible bool) TerminalBuffer {
	b.x, b.y, b.visible = x, y, visible
	return b
}

func (b TerminalBuffer) WithStatus(title string, running bool, hookState, errorText string) TerminalBuffer {
	b.title, b.running, b.hookState, b.errorText = title, running, hookState, errorText
	return b
}

func (b TerminalBuffer) viewport() []string {
	if len(b.styled) > 0 {
		return b.styled
	}
	return b.lines
}

func (b TerminalBuffer) VisibleLines(height int) []string {
	if height <= 0 {
		return nil
	}
	rows := b.viewport()
	start, end := b.lineWindow(height)
	out := make([]string, 0, end-start)
	if start < len(b.scrollback) {
		out = append(out, b.scrollback[start:min(end, len(b.scrollback))]...)
	}
	if end > len(b.scrollback) {
		out = append(out, rows[max(0, start-len(b.scrollback)):end-len(b.scrollback)]...)
	}
	return out
}

func (b TerminalBuffer) lineWindow(height int) (start, end int) {
	end = len(b.scrollback) + len(b.viewport()) - b.offset
	return max(0, end-height), end
}

// VisibleCursor maps the physical cursor into the projected line window.
func (b TerminalBuffer) VisibleCursor(height int) (x, y int, visible bool) {
	x, y, visible = b.Cursor()
	start, _ := b.lineWindow(height)
	y += len(b.scrollback) - start
	return x, y, visible && b.offset == 0 && y >= 0 && y < height
}

// HasContent reports whether the frame has any nonblank rows.
func (b TerminalBuffer) HasContent() bool {
	rows := b.lines
	if len(rows) == 0 {
		rows = b.styled
	}
	return slices.ContainsFunc(rows, hasTerminalText) || slices.ContainsFunc(b.scrollback, hasTerminalText)
}

func hasTerminalText(line string) bool { return strings.TrimSpace(line) != "" }

// WithScroll moves the viewport delta rows towards older output.
func (b TerminalBuffer) WithScroll(delta int) TerminalBuffer {
	b.offset += max(-b.offset, min(delta, len(b.scrollback)-b.offset))
	return b
}

func (b TerminalBuffer) JumpBottom() TerminalBuffer {
	b.offset = 0
	return b
}

// SameFrame compares daemon state independently of the viewport offset.
func (b TerminalBuffer) SameFrame(other TerminalBuffer) bool {
	return b.paneID == other.paneID && b.size == other.size &&
		b.x == other.x && b.y == other.y && b.visible == other.visible &&
		b.title == other.title && b.running == other.running &&
		b.hookState == other.hookState && b.errorText == other.errorText &&
		slices.Equal(b.lines, other.lines) && slices.Equal(b.styled, other.styled) &&
		slices.Equal(b.scrollback, other.scrollback)
}

// TerminalFrameEvent carries a frame from the host through the input pipeline.
type TerminalFrameEvent struct{ buffer TerminalBuffer }

func NewTerminalFrameEvent(buffer TerminalBuffer) TerminalFrameEvent {
	return TerminalFrameEvent{buffer: buffer}
}

func (e TerminalFrameEvent) TerminalBuffer() TerminalBuffer { return e.buffer }
func (TerminalFrameEvent) isInputEvent()                    {}

// PaneLivenessEvent carries confirmed process observations. An omitted pane
// has no new observation. At also advances the clock when a grace timer fires.
type PaneLivenessEvent struct {
	At      time.Time
	Running map[string]bool
}

func (PaneLivenessEvent) isInputEvent() {}

// TerminalSpawnEvent delivers the daemon launch and record creation outcome.
type TerminalSpawnEvent struct {
	ref         Ref
	errorText   string
	tabTarget   string
	focusHost   bool
	originFocus string
}

func NewTerminalSpawnEvent(ref Ref, errorText string) TerminalSpawnEvent {
	return TerminalSpawnEvent{ref: ref, errorText: errorText}
}

func (e TerminalSpawnEvent) WithTabTarget(target string) TerminalSpawnEvent {
	e.tabTarget = target
	return e
}

// WithFocusedHost makes the originating tab host active on completion.
func (e TerminalSpawnEvent) WithFocusedHost() TerminalSpawnEvent {
	e.focusHost = true
	return e
}

// WithOriginFocus preserves navigation changes made while a terminal launches.
func (e TerminalSpawnEvent) WithOriginFocus(id string) TerminalSpawnEvent {
	e.originFocus = id
	return e
}

func (e TerminalSpawnEvent) Ref() Ref            { return e.ref }
func (e TerminalSpawnEvent) Error() string       { return e.errorText }
func (e TerminalSpawnEvent) TabTarget() string   { return e.tabTarget }
func (e TerminalSpawnEvent) FocusHost() bool     { return e.focusHost }
func (e TerminalSpawnEvent) OriginFocus() string { return e.originFocus }
func (TerminalSpawnEvent) isInputEvent()         {}

// LayoutEvent requests a paint after mounting or changing the render target.
type LayoutEvent struct{}

func (LayoutEvent) isInputEvent() {}

func (s Screen) WithTerminalBuffer(buffer TerminalBuffer) Screen {
	if prior, ok := s.TerminalBuffer(buffer.PaneID()); ok && prior.ScrollOffset() > 0 {
		growth := max(0, len(buffer.scrollback)-len(prior.scrollback))
		buffer = buffer.JumpBottom().WithScroll(prior.ScrollOffset() + growth)
	}
	return s.setTerminalBuffer(buffer)
}

func (s Screen) TerminalBuffer(paneID string) (TerminalBuffer, bool) {
	buffer, ok := s.terminals[paneID]
	return buffer, ok
}

func (s Screen) UpdateTerminalBuffer(paneID string, fn func(TerminalBuffer) TerminalBuffer) Screen {
	buffer, ok := s.TerminalBuffer(paneID)
	if !ok {
		return s
	}
	return s.setTerminalBuffer(fn(buffer))
}

func (s Screen) setTerminalBuffer(buffer TerminalBuffer) Screen {
	if buffer.PaneID() == "" {
		return s
	}
	s.terminals = maps.Clone(s.terminals)
	if s.terminals == nil {
		s.terminals = make(map[string]TerminalBuffer)
	}
	s.terminals[buffer.PaneID()] = buffer
	return s
}

// AllowsTerminalSend is the single gate for PTY input: only the live terminal
// focused on the top layer may receive keys. A pane behind an overlay never does.
func (s Screen) AllowsTerminalSend(paneID string) bool {
	if paneID == "" || s.layers.Depth() == 0 {
		return false
	}
	page, focus := s.Top().Page().FocusedLeaf()
	r, ok := page.TerminalRegion(focus)
	return ok && r.PaneID() == paneID
}

// AdmitTerminalSends drops every pty.send that AllowsTerminalSend refuses: a
// turn's postcondition that no key reaches a pane behind an overlay.
func (s Screen) AdmitTerminalSends(effects []Effect) []Effect {
	return slices.DeleteFunc(effects, func(fx Effect) bool {
		return fx.Kind == "pty.send" && !s.AllowsTerminalSend(fx.PaneID)
	})
}

// TerminalInputPane identifies the focused pane in typing or leader mode.
func (s Screen) TerminalInputPane() string {
	page, focus := s.Top().Page().FocusedLeaf()
	if _, ok := focus.Input(); ok {
		return ""
	}
	r, ok := page.TerminalRegion(focus)
	if !ok || !r.terminalInputActive() || !s.AllowsTerminalSend(r.PaneID()) {
		return ""
	}
	return r.PaneID()
}

// disarmTerminals returns every terminal on every layer to browse mode.
func (s Screen) disarmTerminals() Screen {
	layers := s.Layers()
	for i, layer := range layers {
		next, changed := layer.Page().disarmTerminals()
		if !changed {
			continue
		}
		layers[i] = layer.withPage(next)
		if i == 0 {
			s.tabs = s.tabs.withActivePage(next)
		}
	}
	s.layers.layers = layers
	return s
}

func (p Page) disarmTerminals() (Page, bool) {
	changed := false
	for _, region := range p.Regions() {
		if term, ok := p.terminalRegion(region); ok && term.terminalInputActive() {
			p = p.UpdateRegion(region.ID(), func(r Region) Region {
				r.terminalPane, r.terminalMode = term.PaneID(), TerminalBrowseMode
				return r
			})
			changed = true
		}
		if child, ok := region.InnerTabs().ActivePage(); ok {
			if next, updated := child.disarmTerminals(); updated {
				host, _ := p.RegionByID(region.ID())
				p = p.withChildPage(host, next)
				changed = true
			}
		}
	}
	return p, changed
}

func (r Region) toggleLiveTab(rs RunState, _ Args) RunState {
	targetID := r.tabTarget
	if targetID == "" && r.HasInnerTabs() {
		targetID = r.ID()
	}
	var failed error
	var attach bool
	screen := rs.Screen().updateContainingPage(r.ID(), func(page Page) Page {
		host, ok := page.RegionByID(targetID)
		if !ok || !host.HasInnerTabs() {
			return page
		}
		active, ok := host.InnerTabs().ActivePage()
		if !ok || active.tabSubject.Kind != "pane" {
			return page
		}
		ref := active.tabSubject
		route := Route{View: host.scopeViewFor("pane"), Ref: &ref}
		if active.Route().View != "terminal" {
			route = Route{View: "terminal", Ref: &ref}
			attach = true
		}
		next, err := page.openScopedTab(host, Record{}, route, false)
		failed = err
		return next.Focus(host.ID())
	})
	if failed != nil {
		return rs.Fail(failed)
	}
	rs = rs.WithScreen(screen)
	if attach {
		return rs.Invoke(Command{Verb: "terminal.enterInput"})
	}
	return rs
}

// withTerminalActivation releases typing when focus arrives at a terminal.
func (s Screen) withTerminalActivation(before Screen) Screen {
	top := s.Top()
	page, focus := top.Page().FocusedLeaf()
	term, ok := page.TerminalRegion(focus)
	if !ok || !term.terminalInputActive() {
		return s
	}
	settings := page.Settings()
	if settings != nil && !settings.Bool("panes.neverAutoLiveOnCycle", true) {
		return s
	}
	priorTop := before.Top()
	priorPage, priorFocus := priorTop.Page().FocusedLeaf()
	priorTerm, wasTerminal := priorPage.TerminalRegion(priorFocus)
	if wasTerminal && term.PaneID() == priorTerm.PaneID() && top.Z() == priorTop.Z() &&
		top.Page().Route().Key() == priorTop.Page().Route().Key() &&
		page.Route().Key() == priorPage.Route().Key() &&
		top.Page().jumpFocusID("") == priorTop.Page().jumpFocusID("") {
		return s
	}
	return s.withFocusedTerminalMode(term.PaneID(), TerminalBrowseMode)
}

// EnterFocusedTerminal enters live input only when the named pane owns focus.
func (s Screen) EnterFocusedTerminal(paneID string) Screen {
	if !s.AllowsTerminalSend(paneID) {
		return s
	}
	page, focus := s.Top().Page().FocusedLeaf()
	if terminal, ok := page.TerminalRegion(focus); ok && terminal.PaneID() == paneID {
		return s.withFocusedTerminalMode(paneID, TerminalInputMode)
	}
	return s
}

func (s Screen) withFocusedTerminalMode(paneID, mode string) Screen {
	_, focus := s.Top().Page().FocusedLeaf()
	return s.withTerminalMode(focus.ID(), paneID, mode)
}

func (s Screen) withTerminalMode(regionID, paneID, mode string) Screen {
	s = s.UpdateRegion(regionID, func(current Region) Region {
		current.terminalPane, current.terminalMode = paneID, mode
		return current
	})
	if mode == TerminalInputMode {
		s = s.UpdateTerminalBuffer(paneID, TerminalBuffer.JumpBottom)
	}
	return s.WithChord(s.Chord().Clear())
}

// TerminalRegion resolves a region displaying a pane directly or through its
// sibling's selection. The same derived responder drives input and projection.
func (p Page) TerminalRegion(r Region) (Region, bool) {
	terminal, ok := p.terminalRegion(r)
	if ok && p.paneExited(terminal.PaneID()) {
		return Region{}, false
	}
	return terminal, ok
}

func (p Page) terminalRegion(r Region) (Region, bool) {
	paneID := r.PaneID()
	switch {
	case r.Follows() != "" && r.FollowMode() != FollowDebounced && !r.IsCollectionFollower():
		record, ok := p.FollowedRecord(r)
		if !ok {
			return Region{}, false
		}
		view := r.ViewKey()
		if view == "" {
			view = record.DefaultRoute().View
		}
		if view == "screen" {
			paneID = record.Ref().ID
		}
	case r.Kind() == RegionTerminal || r.ViewKey() == "screen":
		if record, ok := r.Selected(); ok {
			paneID = record.Ref().ID
		} else if r.Kind() == RegionTerminal && r.IsLoading() && p.route.Ref != nil && p.route.Ref.Kind == "pane" {
			paneID = p.route.Ref.ID
		}
	}

	if paneID == "" {
		return Region{}, false
	}
	r.paneID = paneID
	r.kind = RegionTerminal
	return r, true
}

func (p Page) paneExited(id string) bool {
	lifecycle, ok := p.reader.(interface{ PaneExited(string) bool })
	return ok && lifecycle.PaneExited(id)
}

func (p Page) exitedTerminal() bool {
	if len(p.regions) != 1 {
		return false
	}
	region := p.regions[0]
	term, ok := p.terminalRegion(region)
	if ok {
		return p.paneExited(term.PaneID())
	}
	return region.kind == RegionTerminal && p.route.Ref != nil && p.paneExited(p.route.Ref.ID)
}

func (s Screen) releaseTerminalFocus() Screen {
	page, focus := s.Top().Page().FocusedLeaf()
	terminal, ok := page.terminalRegion(focus)
	if !ok {
		return s
	}
	s = s.UpdateFocusedRegion(func(r Region) Region {
		r.terminalPane, r.terminalMode = terminal.PaneID(), TerminalBrowseMode
		return r
	})
	top := s.Top()
	if left, ok := top.Page().focusTabReturn(); ok {
		return s.withTop(left)
	}
	left, _ := top.Page().focusNeighbor(s.layout, DirLeft, LayerNodePrefix(top.Z()))
	return s.withTop(left)
}

func (p Page) closeExitedInnerTabs(layout Layout, prefix string) (Page, bool) {
	changed := false
	for _, region := range p.regions {
		if child, ok := region.InnerTabs().ActivePage(); ok {
			if child.exitedTerminal() {
				if p.FocusID() == region.ID() {
					if left, ok := p.RegionByID(region.tabReturn); ok {
						p = p.Focus(left.ID())
					} else {
						p, _ = p.focusNeighbor(layout, DirLeft, prefix)
					}
				}
				p = p.UpdateRegion(region.ID(), func(r Region) Region {
					return r.clearPendingLoad().keepTab(child.Route().Key()).closeActiveInnerTab()
				})
				changed = true
			} else if child, updated := child.closeExitedInnerTabs(layout, InnerRegionPrefix(prefix+region.ID())); updated {
				p = p.withChildPage(region, child)
				changed = true
			}
		}
	}
	if focus, ok := p.FocusedRegion(); ok {
		if term, ok := p.terminalRegion(focus); ok && p.paneExited(term.PaneID()) && term.LocalMode() != TerminalBrowseMode {
			p = p.UpdateRegion(focus.ID(), func(r Region) Region {
				r.terminalPane, r.terminalMode = term.PaneID(), TerminalBrowseMode
				return r
			})
			p, _ = p.focusNeighbor(layout, DirLeft, prefix)
			changed = true
		}
	}
	return p, changed
}

// terminalLocalMode respects a stored mode only for the same pane it was set on.
func (r Region) terminalLocalMode() string {
	if r.terminalPane == r.PaneID() && r.terminalMode != "" {
		return r.terminalMode
	}
	if r.mode != "" {
		return r.mode
	}
	return TerminalBrowseMode
}

// ExclusiveKeys restricts key dispatch to applicable captures and this region.
func (r Region) ExclusiveKeys() bool {
	mode := r.LocalMode()
	switch mode {
	case "query-input", "query-pattern", "multi-select":
		return true
	}
	if r.viewKey == "paint" && (mode == PaintTextMode || mode == PaintPaletteMode) {
		return true
	}
	return r.terminalInputActive()
}

func (r Region) terminalInputActive() bool {
	mode := r.LocalMode()
	return r.kind == RegionTerminal && (mode == TerminalInputMode || mode == TerminalLeaderMode)
}

// PassThroughKeys forwards unmatched input to the PTY during live typing.
func (r Region) PassThroughKeys() bool {
	return r.kind == RegionTerminal && r.LocalMode() == TerminalInputMode
}

func (r Region) terminalModeCapability(name, hint, mode string) Capability {
	return Capability{
		Name: name, Hint: hint, Owner: r.Ref(),
		Apply: func(rs RunState, args Args) RunState {
			if p, _ := rs.Screen().Top().Page().FocusedLeaf(); p.paneExited(r.PaneID()) {
				return rs
			}
			s := rs.Screen().withTerminalMode(r.ID(), r.PaneID(), mode)
			if mode == TerminalBrowseMode && args.Bool("returnToTabRegion", false) {
				if page, moved := s.Top().Page().focusTabReturn(); moved {
					s = s.withTop(page)
				}
			}
			return rs.WithScreen(s)
		},
	}
}

func (r Region) terminalScroll(rs RunState, args Args) RunState {
	return rs.WithScreen(rs.Screen().UpdateTerminalBuffer(r.PaneID(), func(buffer TerminalBuffer) TerminalBuffer {
		if args.Bool("bottom", false) {
			return buffer.JumpBottom()
		}
		return buffer.WithScroll(args.Int("lines", 0))
	}))
}

func (r Region) terminalSend(rs RunState, args Args) RunState {
	if !rs.Screen().AllowsTerminalSend(r.PaneID()) {
		return rs
	}
	key := KeyEvent{Key: args.String("key", ""), Text: args.String("text", "")}
	return rs.WithEffect(Effect{Kind: "pty.send", PaneID: r.PaneID(), Key: key})
}

func (r Region) terminalCapabilities() []Capability {
	return []Capability{
		r.terminalModeCapability("terminal.enterInput", "type", TerminalInputMode),
		r.terminalModeCapability("terminal.exitInput", "browse", TerminalBrowseMode),
		r.terminalModeCapability("terminal.leader", "leader", TerminalLeaderMode),
		{Name: "terminal.scroll", Hint: "scroll history", Owner: r.Ref(), Apply: r.terminalScroll},
		{Name: "terminal.send", Hint: "send key", Owner: r.Ref(), Apply: r.terminalSend},
	}
}
