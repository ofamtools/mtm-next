package config

import (
	"slices"

	"ofam.dev/mtm-next/subsystems/values"
)

// union is one values.GraphReader over the record store and a engine:
// a config kind reads from the configs, every other kind from primary. The
// UI reads both through it, so a config record opens, pages and previews
// like any other record.
type union struct {
	primary values.GraphReader
	configs *engine
}

var (
	_ values.GraphReader      = (*union)(nil)
	_ values.BatchGraphReader = (*union)(nil)
)

// newUnion returns the reader over primary and configs.
func newUnion(primary values.GraphReader, configs *engine) *union {
	return &union{primary: primary, configs: configs}
}

func (u *union) reader(kind string) values.GraphReader {
	if u.configs.Owns(kind) || u.primary == nil {
		return u.configs
	}
	return u.primary
}

// Load reads ref from the reader owning its kind.
func (u *union) Load(ref values.Ref) (values.Record, error) { return u.reader(ref.Kind).Load(ref) }

// Query reads spec from the reader owning its kind.
func (u *union) Query(spec values.QuerySpec) (values.RecordSet, error) {
	return u.reader(spec.Kind).Query(spec)
}

func (u *union) QueryListingFields(kind string) []string {
	return values.QueryListingFields(u.reader(kind), kind)
}

// Related reads from's relations from the reader owning from's kind.
func (u *union) Related(from values.Ref, targetKind string) ([]values.Record, error) {
	if u.primary == nil || !u.configs.Owns(from.Kind) {
		return u.reader(from.Kind).Related(from, targetKind)
	}
	// A config record names others in its properties; its attachments and tags
	// are edges in the record store.
	var rows []values.Record
	if u.configs.Owns(targetKind) {
		var err error
		if rows, err = u.configs.Related(from, targetKind); err != nil {
			return nil, err
		}
	}
	stored, err := u.primary.Related(from, targetKind)
	if err != nil {
		return nil, err
	}
	for _, rec := range stored {
		if !slices.ContainsFunc(rows, func(row values.Record) bool { return row.Ref() == rec.Ref() }) {
			rows = append(rows, rec)
		}
	}
	return rows, nil
}

// RelatedBatch preserves batching for primary records while keeping config
// record merges identical to Related.
func (u *union) RelatedBatch(from []values.Ref, hops []string) (map[values.Ref]map[string][]values.Record, error) {
	if len(from) == 0 || len(hops) == 0 {
		return map[values.Ref]map[string][]values.Record{}, nil
	}
	out := make(map[values.Ref]map[string][]values.Record, len(from))
	var primaryRefs, configRefs []values.Ref
	seen := make(map[values.Ref]bool, len(from))
	for _, ref := range from {
		if seen[ref] {
			continue
		}
		seen[ref] = true
		if u.primary != nil && !u.configs.Owns(ref.Kind) {
			primaryRefs = append(primaryRefs, ref)
		} else {
			configRefs = append(configRefs, ref)
		}
	}
	if len(primaryRefs) > 0 {
		batch, err := values.ReadRelatedBatch(u.primary, primaryRefs, hops)
		if err != nil {
			return nil, err
		}
		for ref, byHop := range batch {
			out[ref] = byHop
		}
	}
	for _, ref := range configRefs {
		byHop := make(map[string][]values.Record, len(hops))
		for _, hop := range hops {
			if _, exists := byHop[hop]; exists {
				continue
			}
			rows, err := u.Related(ref, hop)
			if err != nil {
				return nil, err
			}
			byHop[hop] = rows
		}
		out[ref] = byHop
	}
	return out, nil
}

// Schema returns kind's schema from the reader owning it.
func (u *union) Schema(kind string) (values.Schema, bool) { return u.reader(kind).Schema(kind) }

// Rev grows with a change on either side.
func (u *union) Rev() int64 {
	if u.primary == nil {
		return u.configs.Rev()
	}
	return u.primary.Rev() + u.configs.Rev()
}

// NonIndexedRev returns the revision of config records not tracked by the
// primary store's DependencyIndex.
func (u *union) NonIndexedRev() int64 {
	return u.configs.Rev()
}

// Relations forwards immediate edges through the same owner selection as Load.
func (u *union) Relations(ref values.Ref) ([]values.RelativeRelation, error) {
	readers := []values.GraphReader{u.reader(ref.Kind)}
	if u.primary != nil && readers[0] != u.primary {
		readers = append(readers, u.primary)
	}
	var out []values.RelativeRelation
	for _, reader := range readers {
		edges, ok := reader.(interface {
			Relations(values.Ref) ([]values.RelativeRelation, error)
		})
		if !ok {
			continue
		}
		found, err := edges.Relations(ref)
		if err != nil {
			return nil, err
		}
		out = append(out, found...)
	}
	return out, nil
}

// SchemaKinds returns known schema kinds from both primary and config stores.
func (u *union) SchemaKinds() []string {
	var kinds []string
	if primary, ok := u.primary.(interface{ SchemaKinds() []string }); ok {
		kinds = append(kinds, primary.SchemaKinds()...)
	}
	for _, k := range u.configs.Kinds() {
		kinds = append(kinds, k)
	}
	return kinds
}

func (u *union) QueryChangeSource() values.QueryChangeReader {
	return values.QueryChangeSource(u.primary)
}
