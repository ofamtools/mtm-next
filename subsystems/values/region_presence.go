package values

import (
	"fmt"
	"maps"
	"math"
	"strings"
)

// RegionGuard is a compiled region presence expression.
type RegionGuard interface {
	Source() string
	Eval(Map) bool
}

type regionPresence struct {
	fit           RegionFit
	hasFit        bool
	guard         RegionGuard
	warning       string
	usesSettings  bool
	collapsed     bool
	compactParams Map
}

func newRegionPresence(spec RegionSpec) regionPresence {
	p := regionPresence{compactParams: maps.Clone(spec.CompactParams)}
	if spec.Fit != nil {
		p.fit, p.hasFit = *spec.Fit, true
	}
	p.guard, p.warning = spec.CollapseGuard, spec.CollapseWarning
	p.usesSettings = p.guard != nil && strings.Contains(p.guard.Source(), "settings")
	return p
}

// Collapsed reports whether this assembled region is outside the page layout.
func (r Region) Collapsed() bool { return r.presence.collapsed }

// PresenceFacts exposes the geometry guard's result for inspection.
func (r Region) PresenceFacts() Map {
	if !r.presence.hasFit && r.presence.guard == nil && r.presence.warning == "" {
		return nil
	}
	return Map{"collapsed": r.Collapsed(), "rows": r.nav.VisibleItems().Len()}
}

// FitMax returns the configured maximum height cap for a fitted region (0 when uncapped).
func (r Region) FitMax() int {
	if !r.presence.hasFit {
		return 0
	}
	return max(0, r.presence.fit.Max)
}

// FitGeometry returns the fixed height and prepared compact view parameters.
func (r Region) FitGeometry(pageHeight int) (height int, compactParams Map, fitted bool) {
	fit := r.presence.fit
	if !r.presence.hasFit {
		return 0, nil, false
	}
	if pageHeight > 0 && pageHeight < fit.CompactBelow {
		return max(0, fit.CompactRows), maps.Clone(r.presence.compactParams), true
	}
	cap := math.MaxInt
	if fit.Max > 0 {
		cap = fit.Max
	}
	chrome := min(cap, max(0, fit.Chrome))
	rows := r.nav.VisibleItems().Len()
	perItem := max(0, fit.RowsPerItem)
	if perItem > 0 && rows > (cap-chrome)/perItem {
		height = cap
	} else {
		height = chrome + rows*perItem
	}
	if r.input != nil {
		if r.kind != RegionDetail {
			height = max(height, 2)
		}
		if choices, _ := r.input.Completions(); len(choices) > 0 {
			height += min(len(choices), 6)
		}
	}
	return height, nil, true
}

func (p Page) presenceFocus() (Region, bool) {
	if r, ok := p.RegionByID(p.defaultFocusID); ok && r.Focusable() {
		return r, true
	}
	return p.firstFocusableRegion()
}

func (p Page) resolvePresence(r Region) Region {
	r.presence.collapsed = false
	if p.loading || r.presence.guard == nil || p.presenceWarning(r) != "" {
		return r
	}
	siblings := make(Map, len(p.regions))
	prefix := p.route.Key() + "/"
	for _, sibling := range p.regions {
		if sibling.ID() != r.ID() {
			siblings[strings.TrimPrefix(sibling.ID(), prefix)] = Map{"rows": sibling.nav.VisibleItems().Len()}
		}
	}
	r.presence.collapsed = r.presence.guard.Eval(Map{
		"rows": r.nav.VisibleItems().Len(), "params": p.route.Params,
		"settings": p.presenceSettings, "siblings": siblings,
	})
	return r
}

func (p Page) presenceWarning(r Region) string {
	if r.presence.usesSettings && p.presenceSettingsError != "" {
		return fmt.Sprintf("region %q collapseWhen: %s", r.ID(), p.presenceSettingsError)
	}
	return r.presence.warning
}

// Snapshot live settings at assembly, before the page reaches projection.
func (p Page) snapshotPresenceSettings() Page {
	p.presenceSettings, p.presenceSettingsError = nil, ""
	for _, r := range p.regions {
		if r.presence.usesSettings {
			p.presenceSettings = make(Map)
			break
		}
	}
	if p.presenceSettings == nil || p.reader == nil || p.loading {
		return p
	}
	rows, err := p.reader.Query(QuerySpec{Kind: "setting"})
	if err != nil {
		p.presenceSettingsError = fmt.Sprintf("load settings: %v", err)
		return p
	}
	for _, row := range rows.Items() {
		key := row.Ref().ID
		value := row.Field("value").Value
		if p.settings != nil {
			switch fallback := value.(type) {
			case bool:
				value = p.settings.Bool(key, fallback)
			case string:
				value = p.settings.String(key, fallback)
			case int:
				value = p.settings.Int(key, fallback)
			case int64:
				value = p.settings.Int(key, int(fallback))
			case float64:
				if fallback == float64(int(fallback)) {
					value = p.settings.Int(key, int(fallback))
				}
			}
		}
		path := strings.Split(key, ".")
		at := p.presenceSettings
		for _, segment := range path[:len(path)-1] {
			child, ok := at[segment].(Map)
			if !ok {
				child = make(Map)
				at[segment] = child
			}
			at = child
		}
		at[path[len(path)-1]] = value
	}
	return p
}
