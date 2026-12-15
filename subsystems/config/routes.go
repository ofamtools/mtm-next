package config

import (
	"cmp"
	"iter"
	"slices"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
)

const (
	recordRouteScope   = "record"
	pageViewRouteScope = "page-view"
	openViewSetting    = "record.openView"
	openViewPrimary    = "primary"
)

func (p *engine) DefaultRoute(rec values.Record, live values.SettingsReader) (values.Route, error) {
	return p.defaultRecordRoute(rec, live)
}

// defaultRecordRoute applies the noun's configured defaults before its fallback.
func (p *engine) defaultRecordRoute(rec values.Record, live values.SettingsReader) (values.Route, error) {
	if live == nil {
		live = settings{p}
	}
	// record.openView=show makes raw Show the primary page of every record.
	if live.String(openViewSetting, openViewPrimary) == "show" {
		return rec.Route("show"), nil
	}
	route, found, err := p.declaredDefaultRoute(rec, live, recordRouteScope)
	if err != nil || found {
		return route, err
	}
	return rec.DefaultRoute(), nil
}

// defaultPageRoute resolves an alternate view for a default page request.
func (p *engine) defaultPageRoute(route values.Route, live values.SettingsReader) (values.Route, error) {
	page, err := p.Load(values.Ref{Kind: "page", ID: route.View})
	if err != nil {
		return route, nil
	}
	if alternate, found, err := p.declaredDefaultRoute(page, live, pageViewRouteScope); err != nil {
		return route, err
	} else if found {
		route.View = alternate.View
	}
	return route, nil
}

// declaredDefaultRoute finds the first matching route in scope whose target page exists.
func (p *engine) declaredDefaultRoute(rec values.Record, live values.SettingsReader, scope string) (values.Route, bool, error) {
	for entry, err := range p.matchingRoutes(rec, live, scope, true) {
		if err != nil {
			return values.Route{}, false, err
		}
		if route, found, err := p.routePage(rec, entry); err != nil || found {
			return route, found, err
		}
	}
	return values.Route{}, false, nil
}

// routePage applies a route's declared target template to its subject.
func (p *engine) routePage(rec, entry values.Record) (values.Route, bool, error) {
	fields := values.Args(entry.Raw())
	template := strings.NewReplacer("{{ref}}", rec.Ref().String(), "{{id}}", rec.Ref().ID, "{{kind}}", rec.Kind()).Replace(fields.String("pageTemplate", ""))
	view, target, hasTarget := strings.Cut(template, ":")
	if _, exists, err := p.PageConfig(view); err != nil || !exists {
		return values.Route{}, false, err
	}
	params, _ := fields["pageParams"].(values.Map)
	if !hasTarget {
		route := rec.Route(view)
		route.Params = values.CopyJSONMap(params)
		return route, true, nil
	}
	if ref, ok := values.ParseRef(target); ok {
		return values.Route{View: view, Ref: &ref, Params: values.CopyJSONMap(params)}, true, nil
	}
	return values.Route{View: view, SetSpec: &values.QuerySpec{Kind: target}, Params: values.CopyJSONMap(params)}, true, nil
}

func (p *engine) defaultAction(rec values.Record, live values.SettingsReader) (string, error) {
	if live == nil {
		live = settings{p}
	}
	if live.String(openViewSetting, openViewPrimary) == "show" {
		return "", nil
	}
	for entry, err := range p.matchingRoutes(rec, live, "record-action", true) {
		if err != nil {
			return "", err
		}
		if verb := routeVerb(entry); verb != "" {
			return verb, nil
		}
	}
	return "", nil
}

func (p *engine) recordActions(rec values.Record, live values.SettingsReader) (values.RecordSet, error) {
	byName := map[string]values.Record{}
	for entry, err := range p.matchingRoutes(rec, live, "record-picker", false) {
		if err != nil {
			return values.RecordSet{}, err
		}
		slot := routeSlot(entry)
		if _, exists := byName[slot]; !exists && routeVerb(entry) != "" {
			byName[slot] = entry
		}
	}
	entries := make([]values.Record, 0, len(byName))
	for _, entry := range byName {
		entries = append(entries, entry)
	}
	slices.SortFunc(entries, compareRoutePriority)
	choices := make([]values.Record, 0, len(entries))
	for _, entry := range entries {
		choices = append(choices, values.NewRecord(values.Ref{Kind: "choice", ID: entry.Ref().ID}, values.Schema{}, values.Map{
			"title":       entry.Field("label").DisplayText(),
			"description": entry.Field("description").DisplayText(),
			"command":     routeVerb(entry),
			"name":        routeSlot(entry),
		}, nil, nil))
	}
	return values.NewRecordSet(choices, nil), nil
}

func routeVerb(entry values.Record) string {
	return strings.TrimPrefix(values.Args(entry.Raw()).String("verb", ""), "verb:")
}

func compareRoutePriority(a, b values.Record) int {
	if order := cmp.Compare(values.Args(a.Raw()).Int("priority", 0), values.Args(b.Raw()).Int("priority", 0)); order != 0 {
		return order
	}
	return cmp.Compare(a.Ref().ID, b.Ref().ID)
}

func (p *engine) matchingRoutes(rec values.Record, live values.SettingsReader, scope string, defaultsOnly bool) iter.Seq2[values.Record, error] {
	entries := p.indexedRoutes(rec, live, func(routes *subjectRoutes) []values.Record {
		return routes.scopes[scope]
	})
	return p.applicableRoutes(rec, live, func(yield func(values.Record) bool) {
		for entry := range entries {
			fields := values.Args(entry.Raw())
			defaultRoute := fields.Bool("isDefault", false)
			openSlot := routeSlot(entry) == "open"
			primaryBehavior := scope == recordRouteScope && openSlot
			if defaultsOnly {
				// Legacy wildcard entries supplied chooser actions and raw Show.
				// Only the universal open slot supplies a primary override.
				if RouteSubject(entry) == "noun:*" && !openSlot {
					continue
				}
				if !defaultRoute && !primaryBehavior {
					continue
				}
			}
			if !yield(entry) {
				return
			}
		}
	})
}

func (p *engine) routeEnvironment(rec values.Record, live values.SettingsReader) (values.Map, error) {
	if live == nil {
		live = settings{p}
	}
	records, err := p.Query(values.QuerySpec{Kind: "setting"})
	if err != nil {
		return nil, err
	}
	nested := values.Map{}
	for _, setting := range records.Items() {
		key := setting.Ref().ID
		value := setting.Field("value").Value
		switch fallback := value.(type) {
		case bool:
			value = live.Bool(key, fallback)
		case string:
			value = live.String(key, fallback)
		}
		path := strings.Split(key, ".")
		at := nested
		for _, segment := range path[:len(path)-1] {
			child, ok := at[segment].(values.Map)
			if !ok {
				child = values.Map{}
				at[segment] = child
			}
			at = child
		}
		at[path[len(path)-1]] = value
	}
	facts := values.CopyJSONMap(rec.Raw())
	facts["isUnread"] = values.RecordIsUnread(rec)
	return values.Map{"settings": nested, "record": rec.Raw(), "facts": facts}, nil
}
