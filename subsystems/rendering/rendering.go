package rendering

import (
	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/mtm-next/subsystems/viewtree"
)

// Rendering is the rendering subsystem's entry point: Paint.
type Rendering struct {
	engine *engine
}

// New builds the rendering subsystem with the built-in surface adapters.
func New() *Rendering { return NewWithSettings(nil) }

// NewWithSettings reads the live settings on each paint.
func NewWithSettings(settings values.SettingsReader) *Rendering {
	engine := newEngine()
	engine.settings = settings
	return &Rendering{engine: engine}
}

// PaintCacheStats reports cache hit and miss counts from the most recent Paint pass.
type PaintCacheStats struct {
	RecordToneHits   int
	RecordToneMisses int
	CardHits         int
	CardMisses       int
	MarkdownHits     int
	MarkdownMisses   int
	RendererHits     int
	RendererMisses   int
	RenderPasses     int
}

// Paint renders tree onto target and returns the Frame with its solved Layout.
func (r *Rendering) Paint(tree viewtree.ViewTree, target values.RenderTarget) (values.Frame, error) {
	return r.engine.Paint(tree, target)
}

// CacheStats returns the cache telemetry recorded during the most recent Paint.
func (r *Rendering) CacheStats() PaintCacheStats {
	return PaintCacheStats{
		RecordToneHits:   r.engine.recordTones.lastHits,
		RecordToneMisses: r.engine.recordTones.lastMisses,
		CardHits:         r.engine.cardCache.lastHits,
		CardMisses:       r.engine.cardCache.lastMisses,
		MarkdownHits:     r.engine.markdownGeometryHits,
		MarkdownMisses:   r.engine.markdownGeometryMisses,
		RendererHits:     r.engine.renderer.Stats.CacheHits,
		RendererMisses:   r.engine.renderer.Stats.CacheMisses,
		RenderPasses:     r.engine.lastRenderPasses,
	}
}
