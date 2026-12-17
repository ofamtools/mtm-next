package webproto

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed web/*
var embeddedWebAssets embed.FS

type serviceConfig struct {
	specPath string
}

func (c *serviceConfig) setSpecPath(path string) { c.specPath = path }

func (c *serviceConfig) path() string { return c.specPath }

// Option configures a Service at construction time.
type Option func(*serviceConfig)

// WithSpecPath enables JSON persistence for live UI spec edits.
func WithSpecPath(path string) Option {
	return func(cfg *serviceConfig) {
		cfg.setSpecPath(path)
	}
}

// Service is the sealed entry point for the web workspace prototype and live spec API.
type Service struct {
	engine *engine
}

// New constructs a sealed webproto Service wired strictly through narrow port interfaces.
func New(ports Ports, opts ...Option) *Service {
	cfg := &serviceConfig{}
	for _, opt := range opts {
		if opt != nil {
			opt(cfg)
		}
	}
	return &Service{engine: newEngine(ports, cfg.path())}
}

// Handler mounts /prototype/ and /prototype/api/... while forwarding all other paths to fallback.
func (s *Service) Handler(fallback http.Handler) http.Handler {
	sub, err := fs.Sub(embeddedWebAssets, "web")
	if err != nil {
		panic(err)
	}
	api := newHTTPAPI(s.engine, sub)
	return api.handler(fallback)
}

// Spec returns an immutable snapshot of the current 5-layer UI element spec tree.
func (s *Service) Spec() SpecSnapshot {
	return s.engine.spec()
}

// UpdateElement applies a partial update to an existing UI element spec.
func (s *Service) UpdateElement(id string, patch ElementPatch) (SpecSnapshot, error) {
	return s.engine.updateElement(id, patch)
}

// AddElement inserts a new UI element under parentID and returns the updated spec snapshot.
func (s *Service) AddElement(parentID string, spec ElementSpec) (SpecSnapshot, error) {
	return s.engine.addElement(parentID, spec)
}

// RemoveElement removes an element (and its descendants) from the UI spec tree.
func (s *Service) RemoveElement(id string) (SpecSnapshot, error) {
	return s.engine.removeElement(id)
}

// ResetSpec restores the default 5-layer UI element spec tree.
func (s *Service) ResetSpec() (SpecSnapshot, error) {
	return s.engine.resetSpec()
}

// ExportMarkdownMap renders the complete 5-layer Layered UI Map Markdown document.
func (s *Service) ExportMarkdownMap() string {
	return s.engine.exportMarkdownMap()
}
