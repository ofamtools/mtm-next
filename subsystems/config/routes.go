package config

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/expr"
)

func (p *engine) DefaultRoute(rec values.Record, live values.SettingsReader) (values.Route, error) {
	return p.defaultRecordRoute(rec, live)
}

// defaultRecordRoute applies the noun's configured defaults before its fallback.
func (p *engine) defaultRecordRoute(rec values.Record, live values.SettingsReader) (values.Route, error) {
	set, err := p.Query(values.QuerySpec{Kind: "route", Where: values.Map{"subjectKind": rec.Kind(), "isDefault": true}})
	if err != nil {
		return values.Route{}, err
	}
	routes := set.Items()
	if len(routes) == 0 {
		return rec.DefaultRoute(), nil
	}
	slices.SortFunc(routes, func(a, b values.Record) int {
		if order := cmp.Compare(values.Args(a.Raw()).Int("priority", 0), values.Args(b.Raw()).Int("priority", 0)); order != 0 {
			return order
		}
		return cmp.Compare(a.Ref().ID, b.Ref().ID)
	})
	env, err := p.routeEnvironment(rec, live)
	if err != nil {
		return values.Route{}, err
	}
	for _, entry := range routes {
		fields := values.Args(entry.Raw())
		guard, err := expr.Parse(fields.String("when", ""))
		if err != nil {
			return values.Route{}, fmt.Errorf("route %s: %w", entry.Ref().ID, err)
		}
		if !guard.Eval(env) {
			continue
		}
		template := strings.NewReplacer("{{ref}}", rec.Ref().String(), "{{id}}", rec.Ref().ID, "{{kind}}", rec.Kind()).Replace(fields.String("pageTemplate", ""))
		view, target, hasTarget := strings.Cut(template, ":")
		if _, exists, err := p.PageConfig(view); err != nil {
			return values.Route{}, err
		} else if exists {
			if !hasTarget {
				return rec.Route(view), nil
			}
			if ref, ok := values.ParseRef(target); ok {
				return values.Route{View: view, Ref: &ref}, nil
			}
			return values.Route{View: view, SetSpec: &values.QuerySpec{Kind: target}}, nil
		}
	}
	return rec.DefaultRoute(), nil
}

func (p *engine) routeEnvironment(rec values.Record, live values.SettingsReader) (values.Map, error) {
	if live == nil {
		live = p
	}
	settings, err := p.Query(values.QuerySpec{Kind: "setting"})
	if err != nil {
		return nil, err
	}
	nested := values.Map{}
	for _, setting := range settings.Items() {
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
	return values.Map{"settings": nested, "record": rec.Raw(), "facts": rec.Raw()}, nil
}
