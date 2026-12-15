package values

import "slices"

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

// QueryListingFields reports which Where fields select the collection read by
// a graph source.
func QueryListingFields(reader GraphReader, kind string) []string {
	if source, ok := reader.(interface{ QueryListingFields(string) []string }); ok {
		return source.QueryListingFields(kind)
	}
	if source, ok := reader.(interface{ ListsBy() []string }); ok {
		return source.ListsBy()
	}
	return nil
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
// and cross-kind root rollups can resolve through record properties to arbitrary kinds.
func (s SourceConfig) queryKinds(spec QuerySpec) []string {
	if (s.RootField != "" && s.RootField != "parent") || len(spec.Hops) > 0 || spec.Query != "" {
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
	return dedupeQueryKinds(kinds)
}

// QueryKinds returns the store noun kinds this mounted Page depends on, or nil
// when its sources cannot be bounded to a fixed set of kinds.
func (p Page) QueryKinds() []string { return p.queryKinds() }

// queryKinds collects mounted source dependencies. Collection followers and
// active child pages check their own revisions when they synchronize.
func (p Page) queryKinds() []string {
	if len(p.regions) == 0 {
		if p.route.Ref != nil && p.route.Ref.Kind != "" {
			return []string{p.route.Ref.Kind}
		}
		return nil
	}
	kinds := []string{}
	for _, region := range p.regions {
		if region.IsCollectionFollower() || region.Follows() != "" && region.FollowMode() == "route" {
			continue
		}
		if region.nav.outline != nil {
			kinds = append(kinds, region.nav.outline.config.drawerKinds()...)
		}
		if region.nav.collectionQuery != nil && region.source.From != SourceRelated {
			deps := region.nav.collectionQuery.kinds
			if deps == nil {
				return nil
			}
			kinds = append(kinds, deps...)
			continue
		}
		deps := region.sourceQueryKinds(p.route, p.record)
		if deps == nil {
			return nil
		}
		kinds = append(kinds, deps...)
	}
	if p.route.Ref != nil && p.route.Ref.Kind != "" {
		kinds = append(kinds, p.route.Ref.Kind)
	}
	return dedupeQueryKinds(kinds)
}

func (r Region) sourceQueryKinds(route Route, pageRecord Record) []string {
	switch r.source.From {
	case SourceRecord:
		switch {
		case route.Ref != nil && route.Ref.Kind != "":
			return []string{route.Ref.Kind}
		case !pageRecord.Ref().IsZero():
			return []string{pageRecord.Kind()}
		case r.source.Kind != "":
			return []string{r.source.Kind}
		}
		if rec, ok := r.Selected(); ok && !rec.Ref().IsZero() {
			return []string{rec.Kind()}
		}
		return nil
	case SourceRelated:
		return r.relatedSourceKinds(route, pageRecord)
	case SourcePanes:
		return r.panesSourceKinds()
	case SourcePaneCollection:
		if Args(route.Params).Bool("children", false) {
			if r.source.Panes != nil {
				return []string{r.source.Panes.paneKind()}
			}
			return []string{"pane"}
		}
		if kind := Args(route.Params).String("kind", ""); kind != "" {
			return []string{kind}
		}
		return nil
	case SourceQuery:
		spec := QuerySpec{Kind: r.source.Kind}
		if spec.Kind == "" {
			spec.Kind = Args(route.Params).String("kind", "")
		}
		if spec.Kind == "" && route.SetSpec != nil {
			spec = *route.SetSpec
		}
		return r.source.queryKinds(spec)
	case SourceNouns, SourceKinds:
		if kinds := r.source.KindsForRoute(route); len(kinds) > 0 {
			return kinds
		}
		return nil
	case SourceProperty:
		var out []string
		if route.Ref != nil && route.Ref.Kind != "" {
			out = append(out, route.Ref.Kind)
		} else if !pageRecord.Ref().IsZero() {
			out = append(out, pageRecord.Kind())
		}
		if r.source.Record != "" {
			if ref, ok := ParseRef(r.source.Record); ok {
				out = append(out, ref.Kind)
			}
		}
		if len(out) == 0 {
			return nil
		}
		return out
	case SourceItems:
		if r.projection != nil {
			return nil
		}
		if recipe, ok := route.Params["items"].(PrioritizedItems); ok {
			if recipe.Query.Kind != "" && len(recipe.Query.Hops) == 0 && recipe.Query.Query == "" {
				return []string{recipe.Query.Kind}
			}
			return nil
		}
		if obj, ok := route.Params["items"].(Map); ok {
			if _, hasQuery := obj["query"]; hasQuery {
				return nil
			}
		}
		return []string{}
	case SourcePages:
		return []string{"page"}
	case SourceNone:
		if r.Follows() != "" && r.FollowMode() == FollowDebounced {
			if r.preview.shownKind != "" {
				return []string{r.preview.shownKind}
			}
			return []string{}
		}
		if !r.nav.items.Empty() || r.markdown != "" {
			return nil
		}
		return []string{}
	default:
		return nil
	}
}

func (r Region) relatedSourceKinds(route Route, pageRecord Record) []string {
	if len(r.source.ScopeKinds) > 0 && r.source.IncludeOtherRelated {
		return nil // Any noun may gain a link to a scope anchor.
	}
	out := slices.Clone(r.source.ScopeKinds)
	if route.Ref != nil && route.Ref.Kind != "" {
		out = append(out, route.Ref.Kind)
	} else if !pageRecord.Ref().IsZero() {
		out = append(out, pageRecord.Kind())
	}
	if r.source.Activity != nil || r.source.ActivityFrom != "" || r.nav.activity != nil {
		var cfg *ActivityConfig
		if r.source.Activity != nil {
			cfg = r.source.Activity
		} else if r.nav.activity != nil {
			c := r.nav.activity.config
			cfg = &c
		}
		if cfg == nil {
			return nil
		}
		if cfg.Parent.Kind != "" {
			out = append(out, cfg.Parent.Kind)
		}
		for _, typ := range cfg.Types {
			if typ.Kind != "" {
				out = append(out, typ.Kind)
			}
			for _, req := range typ.RequireRelated {
				if req != "" {
					out = append(out, req)
				}
			}
		}
		out = append(out, "pane", "task", "lane")
	}
	if r.source.Kind != "" {
		out = append(out, r.source.Kind)
		if r.source.Kind == "pane" {
			out = append(out, "task", "lane")
		}
	}
	if r.source.ScopeAncestor != "" {
		out = append(out, r.source.ScopeAncestor)
	}
	for _, field := range r.source.ScopeFields {
		if field != "" && field != "parent" {
			out = append(out, field)
		}
	}
	for _, rc := range r.source.RelationCounts {
		if rc.Kind != "" {
			out = append(out, rc.Kind)
		}
		if rc.Related != "" {
			out = append(out, rc.Related)
		}
	}
	for _, group := range r.source.Groups {
		if group.Query != nil {
			if group.Query.Kind == "" || len(group.Query.Hops) != 0 || group.Query.Query != "" {
				return nil
			}
			out = append(out, group.Query.Kind)
		}
		for _, rel := range group.Related {
			if rel != "" {
				out = append(out, rel)
			}
		}
	}
	if r.source.Seed != nil && r.source.Seed.Kind != "" {
		out = append(out, r.source.Seed.Kind, "pane")
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func (r Region) panesSourceKinds() []string {
	var cfg *PanesNavConfig
	if r.source.Panes != nil {
		cfg = r.source.Panes
	} else if r.nav.panes != nil {
		c := r.nav.panes.config
		cfg = &c
	}
	if cfg == nil {
		return []string{"pane", "project", "task"}
	}
	out := []string{cfg.paneKind(), cfg.projectKind(), "task"}
	out = append(out, cfg.ProjectRootKinds...)
	for _, via := range cfg.ProjectVia {
		if via != "" && via != "parent" {
			out = append(out, via)
		}
	}
	if r.nav.panes != nil && (r.nav.panes.extrasByDefault || len(r.nav.panes.extras) > 0) {
		for _, extra := range cfg.Extras {
			if extra.Kind != "" {
				out = append(out, extra.Kind)
			}
		}
	}
	if r.nav.panes != nil && (!r.nav.panes.focusRef.IsZero() || r.nav.panes.showUnread) {
		out = append(out, cfg.Focus.TurnKind)
		for _, entry := range cfg.Focus.UnreadTypes {
			out = append(out, entry.Kind)
		}
	}
	return out
}

func dedupeQueryKinds(kinds []string) []string {
	if kinds == nil {
		return nil
	}
	if len(kinds) <= 1 {
		return kinds
	}
	out := make([]string, 0, len(kinds))
	for _, k := range kinds {
		if k != "" && !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	return out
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
