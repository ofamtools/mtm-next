package config

import "ofam.dev/mtm-next/subsystems/events"

// Rev returns the config revision: it grows by one with every change.
func (c *Config) Rev() int64 { return c.engine.Rev() }

// Snapshot returns a detached config holding the records of this moment.
// Tables replace their layers on every write, so the two configs share the
// rows neither has changed. An edit of the snapshot stays in memory and
// tells none of this config's hooks.
func (c *Config) Snapshot() *Config {
	return &Config{engine: c.engine.snapshot(), presentations: c.presentations.snapshot()}
}

func (s *engine) snapshot() *engine {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := &engine{
		files: newKindFileStore(""), kinds: s.kinds, contributions: s.contributions,
		tables: make(map[string]*KindTable, len(s.tables)), rev: s.rev, changes: events.New(),
	}
	for kind, table := range s.tables {
		shared := *table
		out.tables[kind] = &shared
	}
	return out
}

func (p *presentationStore) snapshot() *presentationStore {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return &presentationStore{items: p.items}
}
