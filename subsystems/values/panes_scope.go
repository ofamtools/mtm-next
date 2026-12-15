package values

import (
	"encoding/json"
	"fmt"
	"slices"
	"time"
)

// CollectionNav lists a collection with editable default rules, inside the
// route's scope when one is supplied.
func (c PanesNavConfig) CollectionNav(title string, route Route, reader GraphReader, settings SettingsReader) (Nav, error) {
	if reader == nil {
		return Nav{}, fmt.Errorf("panes collection needs a graph reader")
	}
	params := Args(route.Params)
	children := params.Bool("children", false)
	kind := params.String("kind", "")
	if children {
		kind = c.paneKind()
	}
	if kind == "" {
		return Nav{}, fmt.Errorf("panes collection needs a kind")
	}
	order := []SortRule{{Field: "updatedAt", Desc: true}}
	var live TreeLivenessConfig
	if raw := params["liveTree"]; raw != nil {
		var spec TreeLivenessSpec
		data, err := json.Marshal(raw)
		if err != nil {
			return Nav{}, fmt.Errorf("panes collection liveTree: %w", err)
		}
		if err := json.Unmarshal(data, &spec); err != nil {
			return Nav{}, fmt.Errorf("panes collection liveTree: %w", err)
		}
		live = spec.Config(settings)
	}
	if params["scopeRef"] != nil {
		scope, ok := params.Ref("scopeRef")
		if !ok {
			return Nav{}, fmt.Errorf("panes collection has an invalid scope ref")
		}
		return c.scopedCollectionNav(title, kind, scope, children, route, reader, settings, live)
	}
	if live.Enabled {
		return (SourceConfig{}).NewQueryNav(title, QuerySpec{Kind: kind}, route, reader, func(query QuerySpec) (RecordSet, error) {
			set, err := reader.Query(QuerySpec{Kind: kind, IncludeArchived: query.IncludeArchived})
			if err != nil {
				return RecordSet{}, err
			}
			rows := FlattenRecordTrees(FilterLiveTrees(set.Items(), live, time.Now()))
			return query.SelectRecords(rows, reader).WithFields(set.AllFields()), nil
		})
	}
	if kind != c.paneKind() {
		spec := QuerySpec{Kind: kind, SortBy: order[0].Field, Desc: order[0].Desc}
		return (SourceConfig{}).NewQueryNav(title, spec, route, reader, reader.Query)
	}
	set, err := c.paneSource(reader, paneExits(reader))
	if err != nil {
		return Nav{}, err
	}
	where := c.collectionPaneDefaults(children, settings)
	_, rules, order := queryDefaults(QuerySpec{Sort: order, Where: where}, where)
	return NewNav(title, set).WithQueryDefaults(rules, order, nil), nil
}

// scopedCollectionNav uses the ordinary query defaults for a collection
// anchored at a record, or the pane projection when drawing pane status.
func (c PanesNavConfig) scopedCollectionNav(title, kind string, scope Ref, children bool, route Route, reader GraphReader, settings SettingsReader, live TreeLivenessConfig) (Nav, error) {
	spec := QuerySpec{Kind: kind, SortBy: "updatedAt", Desc: true}
	if live.Enabled {
		spec.SortBy, spec.Desc = "", false
	}
	if kind == c.paneKind() {
		spec.Where = c.collectionPaneDefaults(children, settings)
	}
	nav, err := (SourceConfig{Where: spec.Where}).NewQueryNav(title, spec, route, reader, func(query QuerySpec) (RecordSet, error) {
		scoped, err := c.scopedRecords(reader, scope, kind, children)
		if err != nil {
			return RecordSet{}, err
		}
		rows := ExpandRecordTrees(scoped.Items(), live.ParentFields, reader)
		if live.Enabled {
			rows = FlattenRecordTrees(FilterLiveTrees(rows, live, time.Now()))
		}
		if kind != c.paneKind() {
			return query.SelectRecords(rows, reader), nil
		}
		exits := paneExits(reader)
		for i, pane := range rows {
			rows[i] = c.projectPane(pane, reader, exits)
		}
		return query.SelectRecords(rows, reader).WithFields(paneQueryFields), nil
	})
	if err == nil {
		nav.collectionQuery.kinds = dedupeQueryKinds(append([]string{kind, scope.Kind}, c.ScopeKinds...))
	}
	return nav, err
}

func (c PanesNavConfig) scopedRecords(reader GraphReader, scope Ref, kind string, children bool) (RecordSet, error) {
	root, err := reader.Load(scope)
	if err != nil {
		return RecordSet{}, err
	}
	anchors, err := relatedScopeGraph(NewRecordSet([]Record{root}, reader), c.ScopeKinds, c.ScopeFields)
	if err != nil {
		return RecordSet{}, err
	}
	if children && scope.Kind == kind {
		rows := slices.DeleteFunc(anchors.Items(), func(rec Record) bool {
			return rec.Kind() != kind || rec.Ref() == scope
		})
		return NewRecordSet(rows, reader), nil
	}
	return anchors.scopeRecords(kind)
}

func (c PanesNavConfig) collectionPaneDefaults(children bool, settings SettingsReader) Map {
	if !children {
		return nil
	}
	where := Map{"subpane": true}
	if !settingBool(settings, c.ShowDefunctSetting) {
		where["live"] = true
	}
	return where
}
