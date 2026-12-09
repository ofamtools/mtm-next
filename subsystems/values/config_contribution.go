package values

// ConfigContribution is a named layer of declarative config records (pages,
// nouns, verbs, bindings, routes, settings, themes, handlers) contributed by
// an extension bundle or probed tool. The config subsystem merges
// contributions above built-in defaults and below user overrides.
type ConfigContribution struct {
	Name    string
	Records map[string][]Map
}

// Empty reports whether the contribution carries no records of any kind.
func (c ConfigContribution) Empty() bool {
	for _, rows := range c.Records {
		if len(rows) > 0 {
			return false
		}
	}
	return true
}

// Clone returns a deep copy of the contribution so callers cannot mutate
// cached layers.
func (c ConfigContribution) Clone() ConfigContribution {
	out := ConfigContribution{Name: c.Name}
	if len(c.Records) == 0 {
		return out
	}
	out.Records = make(map[string][]Map, len(c.Records))
	for kind, rows := range c.Records {
		if len(rows) == 0 {
			continue
		}
		copied := make([]Map, len(rows))
		for i, row := range rows {
			copied[i] = CopyJSONMap(row)
		}
		out.Records[kind] = copied
	}
	return out
}
