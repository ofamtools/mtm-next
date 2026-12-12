package values

// QueryChangeReader can prove that stored query dependencies did not change.
type QueryChangeReader interface {
	QueryChangeRevision() (store, schema int64, ok bool)
	QueryKindsUnchanged(since, through int64, kinds []string) bool
}

// QueryChangeSource finds the store's change feed through graph reader adapters.
func QueryChangeSource(reader GraphReader) QueryChangeReader {
	if source, ok := reader.(QueryChangeReader); ok {
		return source
	}
	if adapter, ok := reader.(interface{ QueryChangeSource() QueryChangeReader }); ok {
		return adapter.QueryChangeSource()
	}
	return nil
}

// QueryStoreRevisionWeight reports how often source contributes to reader.Rev.
func QueryStoreRevisionWeight(reader GraphReader, source QueryChangeReader) int64 {
	if composite, ok := reader.(interface {
		QueryStoreRevisionWeight(QueryChangeReader) int64
	}); ok {
		return composite.QueryStoreRevisionWeight(source)
	}
	if QueryChangeSource(reader) == source {
		return 1
	}
	return 0
}

type queryRevision struct {
	graph, store, schema, other int64
	known                       bool
}

func readQueryRevision(reader GraphReader, rev int64) queryRevision {
	source := QueryChangeSource(reader)
	if source == nil {
		return queryRevision{graph: rev}
	}
	store, schema, ok := source.QueryChangeRevision()
	if !ok || reader.Rev() != rev {
		return queryRevision{graph: rev}
	}
	weight := QueryStoreRevisionWeight(reader, source)
	return queryRevision{graph: rev, store: store, schema: schema, other: rev - weight*store, known: true}
}

func (prior queryRevision) unchanged(current queryRevision, reader GraphReader, kinds []string) bool {
	if kinds == nil || !prior.known || !current.known || prior.schema != current.schema || prior.other != current.other {
		return false
	}
	source := QueryChangeSource(reader)
	return source != nil && source.QueryKindsUnchanged(prior.store, current.store, kinds)
}

// queryKinds describes the fixed sources of a configured query. Traversal hops
// and root rollups can resolve through record properties to arbitrary kinds.
func (s SourceConfig) queryKinds(spec QuerySpec) []string {
	if s.RootField != "" || len(spec.Hops) > 0 || spec.Query != "" {
		return nil
	}
	var kinds []string
	switch {
	case spec.Kind != "":
		kinds = []string{spec.Kind}
	case len(s.Kinds) != 0:
		kinds = append([]string(nil), s.Kinds...)
	default:
		return nil
	}
	for _, group := range s.Groups {
		if group.Query != nil {
			if group.Query.Kind == "" || len(group.Query.Hops) != 0 || group.Query.Query != "" {
				return nil
			}
			kinds = append(kinds, group.Query.Kind)
		}
		// The other group selectors can traverse beyond the configured query.
		if len(group.Related) != 0 {
			return nil
		}
	}
	return kinds
}

// queryKinds collects mounted source dependencies. Collection followers and
// active child pages check their own revisions when they synchronize.
func (p Page) queryKinds() []string {
	var kinds []string
	for _, region := range p.regions {
		if region.IsCollectionFollower() || region.Follows() != "" && region.FollowMode() == "route" {
			continue
		}
		if region.nav.collectionQuery != nil && region.source.From != SourceRelated {
			deps := region.nav.collectionQuery.kinds
			if deps == nil {
				return nil
			}
			kinds = append(kinds, deps...)
			continue
		}
		if region.source.From != SourceNone || !region.nav.items.Empty() || region.markdown != "" {
			return nil
		}
	}
	if len(kinds) > 0 && p.route.Ref != nil {
		kinds = append(kinds, p.route.Ref.Kind)
	}
	return kinds
}

// atQueryLoadRevision uses the earliest query read so a write during assembly
// remains eligible to refresh the mounted page.
func (p Page) atQueryLoadRevision() Page {
	p.queryRevision = readQueryRevision(p.reader, p.revision)
	for _, region := range p.regions {
		query := region.nav.collectionQuery
		if query != nil && query.loaded != nil && query.loaded.graph < p.revision {
			p.queryRevision = *query.loaded
			p.revision = query.loaded.graph
		}
	}
	return p
}

func (p Page) acceptUnchangedQueries(rev int64) (Page, bool) {
	if !p.queryRevision.known {
		return p, false
	}
	current := readQueryRevision(p.reader, rev)
	if !p.queryRevision.unchanged(current, p.reader, p.queryKinds()) {
		return p, false
	}
	p.revision, p.queryRevision = rev, current
	return p, true
}

func (n Nav) followerQueryKinds(ref Ref) []string {
	if n.collectionQuery == nil || n.collectionQuery.kinds == nil {
		return nil
	}
	return append(append([]string(nil), n.collectionQuery.kinds...), ref.Kind)
}

func (r Region) acceptUnchangedCollection(reader GraphReader, rev int64) (Region, bool) {
	if r.nav.collectionQuery == nil || !r.followQueryRevision.known || len(r.detailTrail) != 0 {
		return r, false
	}
	current := readQueryRevision(reader, rev)
	kinds := r.nav.followerQueryKinds(r.followRef)
	if !r.followQueryRevision.unchanged(current, reader, kinds) {
		return r, false
	}
	r.followRev, r.followQueryRevision = rev, current
	return r, true
}
