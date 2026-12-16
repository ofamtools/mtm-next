package values

import (
	"slices"
	"strings"
)

// ViewTrait names one declarative interaction capability contributed by a view
// adapter or composed template.
type ViewTrait string

const (
	ViewTraitGrid          ViewTrait = "grid"
	ViewTraitLeafFocus     ViewTrait = "leafFocus"
	ViewTraitDetails       ViewTrait = "details"
	ViewTraitRelationGraph ViewTrait = "relationGraph"
	ViewTraitPaint         ViewTrait = "paint"
	ViewTraitCards         ViewTrait = "cards"
	ViewTraitCardPaging    ViewTrait = "cardPaging"
	ViewTraitQueryEditor   ViewTrait = "queryEditor"
	// ViewTraitDotRows lets h/l focus the dots of the selected row; the
	// focused dot's record is the region's selection.
	ViewTraitDotRows ViewTrait = "dotRows"
)

// ViewTraits is the pure-data interaction descriptor for a view adapter or
// composed template, preserving leaf capabilities, modes, and focus ownership
// across stack, split, when, and variant compositions.
type ViewTraits struct {
	LeafViews     []string              `json:"leafViews,omitempty"`
	Traits        []ViewTrait           `json:"traits,omitempty"`
	DefaultMode   string                `json:"defaultMode,omitempty"`
	BaseMode      string                `json:"baseMode,omitempty"`
	OwnsLeafFocus bool                  `json:"ownsLeafFocus,omitempty"`
	ByKind        map[string]ViewTraits `json:"byKind,omitempty"`
}

// IsZero reports whether t declares no leaf views, traits, modes, or variants.
func (t ViewTraits) IsZero() bool {
	return len(t.LeafViews) == 0 && len(t.Traits) == 0 && t.DefaultMode == "" && t.BaseMode == "" && !t.OwnsLeafFocus && len(t.ByKind) == 0
}

// Has reports whether t declares trait.
func (t ViewTraits) Has(trait ViewTrait) bool {
	return (trait == ViewTraitLeafFocus && t.OwnsLeafFocus) || slices.Contains(t.Traits, trait)
}

// Clone returns a deep copy of t.
func (t ViewTraits) Clone() ViewTraits {
	out := ViewTraits{
		LeafViews:     slices.Clone(t.LeafViews),
		Traits:        slices.Clone(t.Traits),
		DefaultMode:   t.DefaultMode,
		BaseMode:      t.BaseMode,
		OwnsLeafFocus: t.OwnsLeafFocus,
	}
	if len(t.ByKind) > 0 {
		out.ByKind = make(map[string]ViewTraits, len(t.ByKind))
		for kind, sub := range t.ByKind {
			out.ByKind[kind] = sub.Clone()
		}
	}
	return out
}

// Merge combines two ViewTraits profiles without duplicating views or traits.
func (t ViewTraits) Merge(other ViewTraits) ViewTraits {
	out := t.Clone()
	for _, view := range other.LeafViews {
		if view != "" && !slices.Contains(out.LeafViews, view) {
			out.LeafViews = append(out.LeafViews, view)
		}
	}
	for _, trait := range other.Traits {
		if trait != "" && !slices.Contains(out.Traits, trait) {
			out.Traits = append(out.Traits, trait)
		}
	}
	if out.DefaultMode == "" {
		out.DefaultMode = other.DefaultMode
	}
	if out.BaseMode == "" {
		out.BaseMode = other.BaseMode
	}
	out.OwnsLeafFocus = out.OwnsLeafFocus || other.OwnsLeafFocus
	if len(other.ByKind) > 0 {
		if out.ByKind == nil {
			out.ByKind = make(map[string]ViewTraits, len(other.ByKind))
		}
		for kind, sub := range other.ByKind {
			if prev, ok := out.ByKind[kind]; ok {
				out.ByKind[kind] = prev.Merge(sub)
			} else {
				out.ByKind[kind] = sub.Clone()
			}
		}
	}
	return out
}

// ToMap serializes t into a pure JSON-safe Map (no Go pointers or functions).
func (t ViewTraits) ToMap() Map {
	if t.IsZero() {
		return nil
	}
	out := Map{}
	if len(t.LeafViews) > 0 {
		out["leafViews"] = slices.Clone(t.LeafViews)
	}
	if len(t.Traits) > 0 {
		names := make([]string, len(t.Traits))
		for i, trait := range t.Traits {
			names[i] = string(trait)
		}
		out["traits"] = names
	}
	if t.DefaultMode != "" {
		out["defaultMode"] = t.DefaultMode
	}
	if t.BaseMode != "" {
		out["baseMode"] = t.BaseMode
	}
	if t.OwnsLeafFocus {
		out["ownsLeafFocus"] = true
	}
	if len(t.ByKind) > 0 {
		byKind := make(Map, len(t.ByKind))
		for kind, sub := range t.ByKind {
			byKind[kind] = sub.ToMap()
		}
		out["byKind"] = byKind
	}
	return out
}

// ViewTraitsFromMap decodes a pure-data ViewTraits value from Map or ViewTraits.
func ViewTraitsFromMap(raw any) ViewTraits {
	switch v := raw.(type) {
	case ViewTraits:
		return v.Clone()
	case *ViewTraits:
		if v != nil {
			return v.Clone()
		}
	case Map:
		args := Args(v)
		out := ViewTraits{
			LeafViews:     args.Strings("leafViews"),
			DefaultMode:   args.String("defaultMode", ""),
			BaseMode:      args.String("baseMode", ""),
			OwnsLeafFocus: args.Bool("ownsLeafFocus", false),
		}
		for _, name := range args.Strings("traits") {
			if name != "" {
				out.Traits = append(out.Traits, ViewTrait(name))
			}
		}
		if byKind, ok := v["byKind"].(Map); ok && len(byKind) > 0 {
			out.ByKind = make(map[string]ViewTraits, len(byKind))
			for kind, sub := range byKind {
				out.ByKind[kind] = ViewTraitsFromMap(sub)
			}
		}
		return out
	}
	return ViewTraits{}
}

var defaultViewTraits = map[string]ViewTraits{
	"swatch-grid":    {LeafViews: []string{"swatch-grid"}, Traits: []ViewTrait{ViewTraitGrid}, DefaultMode: "swatch-grid", BaseMode: "browse"},
	"show":           {LeafViews: []string{"show"}, Traits: []ViewTrait{ViewTraitLeafFocus, ViewTraitDetails}, OwnsLeafFocus: true},
	"relation-graph": {LeafViews: []string{"relation-graph"}, Traits: []ViewTrait{ViewTraitLeafFocus, ViewTraitRelationGraph}, OwnsLeafFocus: true},
	"paint":          {LeafViews: []string{"paint"}, Traits: []ViewTrait{ViewTraitLeafFocus, ViewTraitPaint}, OwnsLeafFocus: true},
	"query-editor":   {LeafViews: []string{"query-editor"}, Traits: []ViewTrait{ViewTraitLeafFocus, ViewTraitQueryEditor}, OwnsLeafFocus: true},
	"dot-rows":       {LeafViews: []string{"dot-rows"}, Traits: []ViewTrait{ViewTraitDotRows}, DefaultMode: "dot-rows", BaseMode: "browse"},
	"cards":          {LeafViews: []string{"cards"}, Traits: []ViewTrait{ViewTraitCards, ViewTraitCardPaging}, DefaultMode: "cards", BaseMode: "browse"},
}

// DefaultViewTraits returns the built-in interaction profile for direct view keys.
func DefaultViewTraits(viewKey string) ViewTraits {
	if viewKey == "" || viewKey == "composition" {
		return ViewTraits{}
	}
	for key := viewKey; key != ""; {
		if traits, ok := defaultViewTraits[key]; ok {
			out := traits.Clone()
			if key != viewKey {
				out.LeafViews = append([]string{viewKey}, out.LeafViews...)
			}
			return out
		}
		index := strings.LastIndexByte(key, '.')
		if index < 0 {
			break
		}
		key = key[:index]
	}
	return ViewTraits{LeafViews: []string{viewKey}}
}
