package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"ofam.dev/mtm-next/subsystems/values"
)

const nounPresentationsFile = "noun_presentations.json"

type presentationSink interface {
	SetPresentations(map[string]*values.NounPresentation)
}

type presentationStore struct {
	mu    sync.RWMutex
	items map[string]*values.NounPresentation
	sinks []presentationSink
}

func newPresentationStore() *presentationStore {
	return &presentationStore{items: map[string]*values.NounPresentation{}}
}

func (p *presentationStore) get(kind string) *values.NounPresentation {
	if p == nil {
		return nil
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.items[kind].Clone()
}

func (p *presentationStore) shared(kind string) *values.NounPresentation {
	if p == nil {
		return nil
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.items[kind]
}

func (p *presentationStore) all() map[string]*values.NounPresentation {
	if p == nil {
		return nil
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	return clonePresentationMap(p.items)
}

func (p *presentationStore) replaceOwned(next map[string]*values.NounPresentation) {
	p.mu.Lock()
	p.items = next
	sinks := append([]presentationSink(nil), p.sinks...)
	p.mu.Unlock()
	for _, sink := range sinks {
		sink.SetPresentations(clonePresentationMap(next))
	}
}

func (p *presentationStore) registerSink(sink presentationSink) {
	if sink == nil {
		return
	}
	p.mu.Lock()
	p.sinks = append(p.sinks, sink)
	snapshot := clonePresentationMap(p.items)
	p.mu.Unlock()
	sink.SetPresentations(snapshot)
}

func clonePresentationMap(src map[string]*values.NounPresentation) map[string]*values.NounPresentation {
	out := make(map[string]*values.NounPresentation, len(src))
	for kind, pres := range src {
		if pres != nil {
			out[kind] = pres.Clone()
		}
	}
	return out
}

// embeddedPresentationFile parses defaults/noun_presentations.json once per process.
var embeddedPresentationFile = sync.OnceValues(loadEmbeddedPresentationFile)

// embeddedDefaultPresentations holds defaults/noun_presentations.json overlaid
// with any inline "presentation" declared on embedded noun records, parsed once.
var embeddedDefaultPresentations = sync.OnceValues(loadEmbeddedDefaultPresentations)

func loadEmbeddedPresentationFile() (map[string]*values.NounPresentation, error) {
	body, err := kindFiles.ReadFile("defaults/" + nounPresentationsFile)
	if err != nil {
		return nil, fmt.Errorf("config: defaults/%s: %w", nounPresentationsFile, err)
	}
	out := map[string]*values.NounPresentation{}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("config: defaults/%s: %w", nounPresentationsFile, err)
	}
	return out, nil
}

func loadEmbeddedDefaultPresentations() (map[string]*values.NounPresentation, error) {
	base, err := embeddedPresentationFile()
	if err != nil {
		return nil, err
	}
	out := clonePresentationMap(base)
	layers, err := embeddedLayers()
	if err != nil {
		return nil, err
	}
	if nouns, ok := layers["noun"]; ok {
		for _, id := range nouns.order {
			row, exists := nouns.base[id]
			if !exists {
				continue
			}
			rawPres, has := row["presentation"]
			if !has || rawPres == nil {
				continue
			}
			if pres, ok := decodePresentation(rawPres); ok {
				out[id] = pres
			}
		}
	}
	return out, nil
}

// LoadNounPresentations loads declarative NounPresentation specs from the
// embedded defaults/noun_presentations.json overlaid by optional user
// overrides in <dir>/noun_presentations.json.
func LoadNounPresentations(dir string) (map[string]*values.NounPresentation, error) {
	base, err := embeddedPresentationFile()
	if err != nil {
		return nil, err
	}
	out := clonePresentationMap(base)
	if dir != "" {
		path := filepath.Join(dir, nounPresentationsFile)
		raw, err := os.ReadFile(path)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("config: %s: %w", path, err)
		}
		if err == nil {
			var overrides map[string]*values.NounPresentation
			if err := json.Unmarshal(raw, &overrides); err != nil {
				return nil, fmt.Errorf("config: %s: %w", path, err)
			}
			for kind, pres := range overrides {
				if pres == nil {
					delete(out, kind)
					continue
				}
				out[kind] = pres.Clone()
			}
		}
	}
	return out, nil
}

func newConfig(dir string) (*Config, error) {
	e, err := newEngine(dir)
	if err != nil {
		return nil, err
	}
	c := &Config{engine: e}
	if err := c.initPresentations(); err != nil {
		return nil, err
	}
	return c, nil
}

func (c *Config) reloadConfig() error {
	if err := c.engine.Reload(); err != nil {
		return err
	}
	return c.syncPresentations()
}

func (c *Config) overReader(primary values.GraphReader) values.GraphReader {
	if sink, ok := primary.(presentationSink); ok && c.presentations != nil {
		c.presentations.registerSink(sink)
	}
	return newPresentationReader(newUnion(primary, c.engine), c)
}

func (c *Config) initPresentations() error {
	c.presentations = newPresentationStore()
	if err := c.syncPresentations(); err != nil {
		return err
	}
	c.engine.OnReload(func(ch Change) {
		if ch.Kind() == "noun" {
			_ = c.syncPresentations()
		}
	})
	return nil
}

func (c *Config) syncPresentations() error {
	c.engine.mu.RLock()
	nouns := c.engine.tables["noun"]
	useEmbeddedOnly := c.Dir() == "" && len(c.engine.contributions) == 0 && (nouns == nil || len(nouns.overrides) == 0)
	c.engine.mu.RUnlock()

	var loaded map[string]*values.NounPresentation
	if useEmbeddedOnly {
		base, err := embeddedDefaultPresentations()
		if err != nil {
			return err
		}
		loaded = clonePresentationMap(base)
	} else {
		var err error
		loaded, err = LoadNounPresentations(c.Dir())
		if err != nil {
			return err
		}
		// Overlay any "presentation" declared directly on noun config records
		// through the exact same universal pipeline (built-in and user/extension).
		c.engine.mu.RLock()
		if nouns, ok := c.engine.tables["noun"]; ok {
			for _, id := range nouns.IDs() {
				row, exists := nouns.Merge(id)
				if !exists {
					continue
				}
				rawPres, has := row["presentation"]
				if !has || rawPres == nil {
					continue
				}
				if pres, ok := decodePresentation(rawPres); ok {
					loaded[id] = pres
				}
			}
		}
		c.engine.mu.RUnlock()
	}

	c.engine.mu.Lock()
	for kind, table := range c.engine.tables {
		if pres, ok := loaded[kind]; ok {
			table.spec.Schema.Presentation = pres.Clone()
		} else {
			table.spec.Schema.Presentation = nil
		}
	}
	c.engine.mu.Unlock()

	c.presentations.replaceOwned(loaded)
	return nil
}

func decodePresentation(raw any) (*values.NounPresentation, bool) {
	b, err := json.Marshal(raw)
	if err != nil {
		return nil, false
	}
	var pres values.NounPresentation
	if err := json.Unmarshal(b, &pres); err != nil {
		return nil, false
	}
	return &pres, true
}

// Presentation returns the declarative NounPresentation for kind (or nil).
func (c *Config) Presentation(kind string) *values.NounPresentation {
	return c.presentations.get(kind)
}

// Presentations returns all loaded declarative NounPresentations keyed by kind.
func (c *Config) Presentations() map[string]*values.NounPresentation {
	return c.presentations.all()
}

// presentationReader wraps a GraphReader so every Schema, Load, Query, and
// Related call carries the live declarative NounPresentation from Config.
type presentationReader struct {
	base values.GraphReader
	cfg  *Config
}

var (
	_ values.GraphReader      = (*presentationReader)(nil)
	_ values.BatchGraphReader = (*presentationReader)(nil)
)

func newPresentationReader(base values.GraphReader, cfg *Config) *presentationReader {
	return &presentationReader{base: base, cfg: cfg}
}

func (r *presentationReader) Load(ref values.Ref) (values.Record, error) {
	rec, err := r.base.Load(ref)
	if err != nil {
		return values.Record{}, err
	}
	rec = rec.WithReader(r)
	if rec.Schema().Presentation != nil {
		return rec, nil
	}
	return rec.WithPresentation(r.cfg.presentations.shared(rec.Kind())), nil
}

func (r *presentationReader) Query(spec values.QuerySpec) (values.RecordSet, error) {
	set, err := r.base.Query(spec)
	if err != nil {
		return values.RecordSet{}, err
	}
	set = set.Project(r, func(rec values.Record) values.Record { return rec.WithReader(r) })
	if spec.Kind != "" && r.cfg.presentations.shared(spec.Kind) == nil {
		return set, nil
	}
	return set.WithPresentations(r.cfg.presentations.shared), nil
}

func (r *presentationReader) Related(from values.Ref, hop string) ([]values.Record, error) {
	items, err := r.base.Related(from, hop)
	if err != nil {
		return nil, err
	}
	return r.wrapRelated(items), nil
}

func (r *presentationReader) RelatedBatch(from []values.Ref, hops []string) (map[values.Ref]map[string][]values.Record, error) {
	batch, err := values.ReadRelatedBatch(r.base, from, hops)
	if err != nil {
		return nil, err
	}
	out := make(map[values.Ref]map[string][]values.Record, len(batch))
	for ref, byHop := range batch {
		wrappedHops := make(map[string][]values.Record, len(byHop))
		for hop, items := range byHop {
			wrappedHops[hop] = r.wrapRelated(items)
		}
		out[ref] = wrappedHops
	}
	return out, nil
}

func (r *presentationReader) wrapRelated(items []values.Record) []values.Record {
	if len(items) == 0 {
		return items
	}
	wrapped := make([]values.Record, len(items))
	for i, rec := range items {
		rec = rec.WithReader(r)
		if rec.Schema().Presentation == nil {
			rec = rec.WithPresentation(r.cfg.presentations.shared(rec.Kind()))
		}
		wrapped[i] = rec
	}
	return wrapped
}

func (r *presentationReader) QueryListingFields(kind string) []string {
	return values.QueryListingFields(r.base, kind)
}

func (r *presentationReader) Schema(kind string) (values.Schema, bool) {
	schema, ok := r.base.Schema(kind)
	if schema.Presentation == nil {
		if pres := r.cfg.presentations.get(kind); pres != nil {
			schema.Presentation = pres
		}
	}
	return schema, ok
}

// SchemaKinds preserves kind enumeration through the presentation wrapper.
func (r *presentationReader) SchemaKinds() []string {
	if base, ok := r.base.(interface{ SchemaKinds() []string }); ok {
		return base.SchemaKinds()
	}
	return nil
}

func (r *presentationReader) Rev() int64 { return r.base.Rev() }

// NonIndexedRev forwards non-DependencyIndex revisions (config records) from base.
func (r *presentationReader) NonIndexedRev() int64 {
	if nr, ok := r.base.(interface{ NonIndexedRev() int64 }); ok {
		return nr.NonIndexedRev()
	}
	return 0
}

// Relations forwards immediate edges through the wrapped reader (e.g. union/records).
func (r *presentationReader) Relations(ref values.Ref) ([]values.RelativeRelation, error) {
	if rels, ok := r.base.(interface {
		Relations(values.Ref) ([]values.RelativeRelation, error)
	}); ok {
		return rels.Relations(ref)
	}
	return nil, nil
}

func (r *presentationReader) QueryChangeSource() values.QueryChangeReader {
	return values.QueryChangeSource(r.base)
}
