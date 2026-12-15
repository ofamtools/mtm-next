package subsystems

import (
	"fmt"
	"slices"
	"sync"
	"time"

	"ofam.dev/mtm-next/subsystems/activity"
	"ofam.dev/mtm-next/subsystems/aitools"
	"ofam.dev/mtm-next/subsystems/catalog"
	"ofam.dev/mtm-next/subsystems/config"
	"ofam.dev/mtm-next/subsystems/extensions"
	"ofam.dev/mtm-next/subsystems/filesystem"
	"ofam.dev/mtm-next/subsystems/ui"
	"ofam.dev/mtm-next/subsystems/values"
)

// FrameHistory keeps the newest Frames, up to the frames.historyDepth
// setting. Frames share the parts of the state a transition left alone.
type FrameHistory struct {
	mu      sync.RWMutex
	frames  []Frame // a ring once it is full; numbers in it are consecutive
	oldest  int     // where the ring starts
	last    int64
	live    Frame // newest high-frequency tick frame (not kept in the transition ring)
	hasLive bool
}

// FrameStats measures what a history holds.
type FrameStats struct {
	Frames     int // entries kept
	Revisions  int // config and catalog snapshots they share
	PaintBytes int // painted output they hold
}

// Frames lists the kept Frames, oldest first.
func (h *FrameHistory) Frames() []Frame {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.ordered()
}

func (h *FrameHistory) ordered() []Frame {
	return slices.Concat(h.frames[h.oldest:], h.frames[:h.oldest])
}

// Frame returns the kept Frame with number.
func (h *FrameHistory) Frame(number int64) (Frame, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.at(number)
}

// Latest returns the newest kept transition Frame.
func (h *FrameHistory) Latest() (Frame, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.at(h.last)
}

// LatestLive returns the newest frame observed, including non-transition
// heartbeat tick frames kept outside the transition ring.
func (h *FrameHistory) LatestLive() (Frame, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	latest, hasRing := h.at(h.last)
	if h.hasLive && (!hasRing || !h.live.at.Before(latest.at)) {
		return h.live, true
	}
	return latest, hasRing
}

func (h *FrameHistory) recordLive(frame Frame) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.live = frame
	h.hasLive = true
}

func (h *FrameHistory) at(number int64) (Frame, bool) {
	age := h.last - number
	if age < 0 || age >= int64(len(h.frames)) {
		return Frame{}, false
	}
	return h.frames[(h.oldest+len(h.frames)-1-int(age))%len(h.frames)], true
}

// Stats measures the history.
func (h *FrameHistory) Stats() FrameStats {
	h.mu.RLock()
	defer h.mu.RUnlock()
	configs := map[*config.Config]bool{}
	catalogs := map[*catalog.Catalog]bool{}
	stats := FrameStats{Frames: len(h.frames)}
	for _, frame := range h.frames {
		configs[frame.revision.config], catalogs[frame.revision.catalog] = true, true
		stats.PaintBytes += len(frame.paint.String())
	}
	stats.Revisions = max(len(configs), len(catalogs))
	return stats
}

// record numbers frame and, once depth are kept, puts it in the oldest's place.
func (h *FrameHistory) record(frame Frame, depth int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.keep(depth)
	h.last++
	frame.number = h.last
	if len(h.frames) < depth {
		h.frames = append(h.frames, frame)
		return
	}
	h.frames[h.oldest] = frame
	h.oldest = (h.oldest + 1) % depth
}

// keep drops the Frames past depth. It moves the rest only when the depth
// setting changed.
func (h *FrameHistory) keep(depth int) {
	if len(h.frames) <= depth && h.oldest == 0 || len(h.frames) == depth {
		return
	}
	kept := h.ordered()
	h.frames, h.oldest = slices.Clone(kept[max(0, len(kept)-depth):]), 0
}

func (h *FrameHistory) clear() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.frames, h.oldest = nil, 0
	h.live, h.hasLive = Frame{}, false
}

func isTickEvent(ev values.InputEvent) bool {
	switch ev.(type) {
	case values.LayoutEvent, values.TerminalFrameEvent, values.PaneLivenessEvent, values.StoreRevEvent:
		return true
	default:
		return false
	}
}

// frameRevision is everything a Frame's state was read from: one stored
// change set, and the config and catalog records of that moment.
type frameRevision struct {
	store   int64
	config  *config.Config
	catalog *catalog.Catalog
	err     error // why the change set is unknown
}

// Frames returns the history of UI transitions.
func (p *Prototype) Frames() *FrameHistory { return &p.frames }

// beginFrame starts the capture of one transition. Its input resolves with
// the catalog of this moment, which the action may go on to change.
func (p *Prototype) beginFrame(before values.Screen, event values.InputEvent, target values.RenderTarget) *Frame {
	frame := newFrame(before, event, target)
	if p.frameDepth() > 0 && !isTickEvent(event) {
		latest, _ := p.frames.Latest()
		frame.bindings = p.captureCatalog(latest.revision.catalog)
	}
	return frame
}

func (p *Prototype) frameDepth() int { return p.settings.Int("frames.historyDepth", 60) }

func (p *Prototype) recordFrame(frame Frame) {
	depth := p.frameDepth()
	if depth <= 0 {
		p.frames.clear()
		return
	}
	if isTickEvent(frame.event) && frame.err == nil {
		latest, _ := p.frames.Latest()
		frame.revision = p.captureLiveRevision(latest.revision)
		p.frames.recordLive(frame)
		return
	}
	if frame.bindings == nil { // history was off when the turn began
		if !isTickEvent(frame.event) {
			return
		}
		latest, _ := p.frames.Latest()
		frame.bindings = p.captureCatalog(latest.revision.catalog)
	}
	latest, _ := p.frames.Latest()
	latest.revision.catalog = frame.bindings
	frame.revision = p.captureLiveRevision(latest.revision)
	p.frames.record(frame, depth)
}

// captureLiveRevision notes the current revision without querying SQLite.
func (p *Prototype) captureLiveRevision(prior frameRevision) frameRevision {
	next := prior
	next.store = p.records.Reader().Rev()
	next.err = nil
	if next.config == nil || next.config.Rev() != p.config.Rev() {
		next.config = p.config.Snapshot()
	}
	next.catalog = p.captureCatalog(prior.catalog)
	return next
}

// captureRevision notes the current revision. The config and catalog of
// prior are shared while neither has changed.
func (p *Prototype) captureRevision(prior frameRevision) frameRevision {
	next := prior
	next.store, next.err = p.store.LatestChangeSetNumber()
	if next.config == nil || next.config.Rev() != p.config.Rev() {
		next.config = p.config.Snapshot()
	}
	next.catalog = p.captureCatalog(prior.catalog)
	return next
}

func (p *Prototype) captureCatalog(prior *catalog.Catalog) *catalog.Catalog {
	if prior == nil || prior.Rev() != p.catalog.Rev() {
		return p.catalog.Fork()
	}
	return prior
}

// sampleSource is what a sandbox reads and previews with: the live graph, or
// the graph of one Frame.
type sampleSource struct {
	reader  values.GraphReader
	pages   values.PageSource
	catalog *catalog.Catalog
	at      time.Time // the clock a preview shows; zero is the running one
}

// preview opens cfg over the sandbox, whose setting drafts it reads like
// every other record, at the source's clock.
func (p *Prototype) preview(source sampleSource, sandbox designSandbox, cfg values.PageConfig, route values.Route) (values.Page, error) {
	settings := layeredSettings{first: p.hostSettings, then: config.SettingsIn(sandbox)}
	page, err := ui.NewConfigured(sandbox, settings, source.pages).Preview(sandbox, cfg, route)
	if err != nil || source.at.IsZero() {
		return page, err
	}
	return page.WithRegions(func(r values.Region) values.Region {
		return r.WithViewParams(values.Map{"now": source.at})
	}), nil
}

func (p *Prototype) liveSource() sampleSource {
	return sampleSource{reader: p.reader, pages: p.config.Pages(), catalog: p.catalog}
}

// frameSource reads every record, page and setting at f's revision. Files,
// AI tools and extension tools keep no revisions, so they read as they are.
func (p *Prototype) frameSource(f Frame) (sampleSource, error) {
	if err := f.revision.err; err != nil {
		return sampleSource{}, fmt.Errorf("frame %d has no known revision: %w", f.number, err)
	}
	stored := newRevisionReader(p.store, p.records.Reader(), f.revision.store)
	reader := newPeerReader(f.revision.config.Over(stored))
	reader.pages = f.revision.config.Pages()
	reader.serve(p.records.Reader(), p.filesystem.Reader(), filesystem.Kind)
	reader.serve(p.records.Reader(), p.aiTools.Reader(), aitools.Kinds()...)
	reader.serve(p.records.Reader(), p.activity.Reader(), activity.Kind)
	reader.add(p.extensions.OFAMReader(), extensions.ToolKind)
	mounted := ui.NewRuntime(reader)
	mounted.Sync(withoutDesigns(f.after))
	reader.addSubjects(mounted)
	return sampleSource{reader: reader, pages: reader.pages, catalog: f.revision.catalog, at: f.at}, nil
}

// withoutDesigns lets go of the sessions designers on screen hold. Each
// reads a Frame of its own, so keeping them would chain a source to every
// Frame ever opened from another.
func withoutDesigns(screen values.Screen) values.Screen {
	return screen.WithRegions(func(r values.Region) values.Region {
		held := values.Map{}
		for _, name := range []string{"design", "samplePage", "canvas"} {
			if _, ok := r.ViewParams()[name]; ok {
				held[name] = nil
			}
		}
		if len(held) == 0 {
			return r
		}
		if _, hadDesign := held["design"]; hadDesign && r.InnerTabs().Len() > 0 {
			r = r.WithInnerTabs(values.TabBar{})
		}
		return r.WithViewParams(held)
	})
}

// FrameReader reads the graph as it was when f ended.
func (p *Prototype) FrameReader(f Frame) (values.GraphReader, error) {
	source, err := p.frameSource(f)
	return source.reader, err
}
