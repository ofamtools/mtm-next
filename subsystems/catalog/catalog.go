// Package catalog is the clean-room catalog subsystem: one Catalog holding
// every verb, binding rule and route, read as values.NounProfile and
// values.Catalog aggregates. Instances are data: the bundled verbs
// (defaults/verbs), the bundled routes (defaults/routes) and this package's
// own verbs.json and bindings.json.
package catalog

import "ofam.dev/mtm-next/subsystems/values"

// Catalog is the catalog subsystem's entry point: verbs, bindings and routes
// by noun kind.
type Catalog struct {
	engine *engine
}

// New loads the bundled verbs and routes and the default bindings.
func New() *Catalog { return &Catalog{engine: mustLoad()} }

// ForNoun returns one noun kind's verbs, bindings and routes.
func (c *Catalog) ForNoun(kind string) values.NounProfile { return c.engine.ForNoun(kind) }

// Open returns the whole catalog.
func (c *Catalog) Open() values.Catalog { return c.engine.Open() }

// Reader returns the catalog as the reader other subsystems take.
func (c *Catalog) Reader() values.CatalogReader { return c.engine }

// Writer returns the catalog's mutation API without building a read snapshot.
func (c *Catalog) Writer() values.CatalogWriter { return c.engine }

// Rev returns the catalog revision: it grows by one with every change.
func (c *Catalog) Rev() int64 { return c.engine.Rev() }

// Fork starts an independent catalog at the current revision.
func (c *Catalog) Fork() *Catalog { return &Catalog{engine: c.engine.fork()} }
