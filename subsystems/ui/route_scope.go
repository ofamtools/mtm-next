package ui

import "ofam.dev/mtm-next/subsystems/values"

// heightPct resolves a region's share of a stacked column: its setting,
// else its fixed share, else 0 so it shares what its siblings leave.
func (a *PageAssembler) heightPct(rc values.RegionConfig) int {
	pct := rc.HeightPct
	if rc.HeightPctSetting != "" {
		pct = a.settings.Int(rc.HeightPctSetting, pct)
	}
	return max(0, min(pct, 100))
}

// queryKinds reads the source's one kind, or each of its declared kinds in
// order as one mixed collection when it names no single kind.
func (a *PageAssembler) queryKinds(spec values.QuerySpec, src values.SourceConfig) (values.RecordSet, error) {
	if src.Kind != "" || len(src.Kinds) == 0 || spec.Kind != "" {
		return a.querySet(spec)
	}
	var rows []values.Record
	for _, kind := range src.Kinds {
		one := spec
		one.Kind = kind
		set, err := a.querySet(one)
		if err != nil {
			return values.RecordSet{}, err
		}
		rows = append(rows, set.Items()...)
	}
	return values.NewRecordSet(rows, a.reader), nil
}

// routeScopeRule is the rule the source declares for the route record's kind.
func (a *PageAssembler) routeScopeRule(src values.SourceConfig) (values.RouteScopeRule, bool) {
	if a.route.Ref == nil || len(src.RouteScope) == 0 {
		return values.RouteScopeRule{}, false
	}
	rule, ok := src.RouteScope[a.route.Ref.Kind]
	return rule, ok
}

// routeWhere keeps the rows whose declared property refers to the route record.
func (a *PageAssembler) routeWhere(src values.SourceConfig, set values.RecordSet) values.RecordSet {
	rule, ok := a.routeScopeRule(src)
	if !ok || rule.Where == "" {
		return set
	}
	var rows []values.Record
	for _, rec := range set.Items() {
		if ref, has := rec.Field(rule.Where).AsRef(); has && ref == *a.route.Ref {
			rows = append(rows, rec)
		}
	}
	return values.NewRecordSet(rows, a.reader)
}

// routeFocus zooms an outline on the route record, or on the record one of
// its properties names, as the source's routeScope declares.
func (a *PageAssembler) routeFocus(rc values.RegionConfig, nav values.Nav) values.Nav {
	rule, ok := a.routeScopeRule(rc.Source)
	if !ok || rule.Focus == "" {
		return nav
	}
	target := *a.route.Ref
	if rule.Focus != "ref" {
		rec, err := a.reader.Load(target)
		if err != nil {
			return nav
		}
		ref, has := rec.Field(rule.Focus).AsRef()
		if !has {
			return nav
		}
		target = ref
	}
	return nav.FocusOutline(target)
}
