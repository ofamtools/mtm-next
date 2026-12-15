package values

import (
	"cmp"
	"slices"
	"strings"
	"unicode"
)

// RelationSpec preserves the noun's declarative relation contract.
type RelationSpec struct {
	Kind         string   `json:"kind"`
	Title        string   `json:"title,omitempty"`
	InverseLabel string   `json:"inverseLabel,omitempty"`
	TargetKinds  []string `json:"targetKinds,omitempty"`
	Direction    string   `json:"direction,omitempty"`
	FirstMatch   bool     `json:"firstMatch,omitempty"`
}

// ShowFocus is an editable show.focus record projected into a view definition.
type ShowFocus struct {
	ID                            string
	Title                         string
	Label                         string
	Description                   string
	TargetKinds                   []string
	PropertyHints                 []string
	AlwaysForSchemasWithRelations bool
}

func (f ShowFocus) ViewKey() string { return "show." + f.ID }

// MatchesField determines emphasis, never whether a property is visible.
func (f ShowFocus) MatchesField(field Field) bool {
	return slices.Contains(f.PropertyHints, field.Name) || isShowReferenceField(field) && (f.AlwaysForSchemasWithRelations || slices.Contains(f.TargetKinds, field.RefKind))
}

func isShowReferenceField(f Field) bool {
	return f.Kind == FieldRef || (f.Kind == FieldMulti || f.Kind == FieldList) && (f.RefKind != "" || f.ItemKind == FieldRef)
}

// ShowRelation is a schema-derived link or collection. Field identifies refs
// stored as properties; relation Kind/Direction identify graph edges.
type ShowRelation struct {
	Kind        string
	Title       string
	TargetKinds []string
	Direction   string
	Field       string
	Single      bool
}

// ShowRelations classifies the schema without noun-specific knowledge.
func (r Record) ShowRelations() []ShowRelation {
	var out []ShowRelation
	for _, field := range r.schema.Fields {
		if isShowReferenceField(field) {
			targets := []string(nil)
			if field.RefKind != "" {
				targets = []string{field.RefKind}
			}
			out = append(out, ShowRelation{Kind: field.Name, Title: cmp.Or(field.Label, field.Name), TargetKinds: targets, Direction: "outgoing", Field: field.Name, Single: field.Kind == FieldRef})
		}
	}
	for _, rel := range r.schema.Relations {
		direction := cmp.Or(rel.Direction, "outgoing")
		title := cmp.Or(rel.Title, rel.Kind)
		if direction == "both" && rel.InverseLabel != "" {
			out = append(out, ShowRelation{Kind: rel.Kind, Title: title, TargetKinds: slices.Clone(rel.TargetKinds), Direction: "outgoing", Single: rel.FirstMatch})
			direction = "incoming"
		}
		out = append(out, ShowRelation{Kind: rel.Kind, Title: relationCaption(rel.Kind, direction, rel.InverseLabel, title), TargetKinds: slices.Clone(rel.TargetKinds), Direction: direction, Single: direction == "outgoing" && rel.FirstMatch})
	}
	return out
}

func (f ShowFocus) MatchesRelation(rel ShowRelation) bool {
	if f.AlwaysForSchemasWithRelations {
		return true
	}
	if slices.Contains(f.PropertyHints, rel.Field) && rel.Field != "" {
		return true
	}
	for _, kind := range rel.TargetKinds {
		if slices.Contains(f.TargetKinds, kind) {
			return true
		}
	}
	return false
}

func (r Record) showFocusDefinitions() []ShowFocus {
	if r.reader == nil {
		return nil
	}
	rows, err := r.reader.Query(QuerySpec{Kind: "show.focus"})
	if err != nil {
		return nil
	}
	var out []ShowFocus
	for _, row := range rows.Items() {
		a := Args(row.Raw())
		out = append(out, ShowFocus{ID: row.Ref().ID, Title: a.String("title", row.Ref().ID), Label: a.String("label", a.String("title", row.Ref().ID)), Description: a.String("description", ""), TargetKinds: a.Strings("targetKinds"), PropertyHints: a.Strings("propertyHints"), AlwaysForSchemasWithRelations: a.Bool("alwaysForSchemasWithRelations", false)})
	}
	return out
}

// AvailableShowFocuses discovers views from schema fields and relations.
func (r Record) AvailableShowFocuses() []ShowFocus {
	relations := r.ShowRelations()
	var out []ShowFocus
	for _, focus := range r.showFocusDefinitions() {
		matches := focus.AlwaysForSchemasWithRelations && len(relations) > 0
		for _, field := range r.schema.Fields {
			matches = matches || focus.MatchesField(field)
		}
		for _, rel := range relations {
			matches = matches || focus.MatchesRelation(rel)
		}
		if matches {
			out = append(out, focus)
		}
	}
	return out
}

// ShowFocus resolves a declared focus, including user and extension definitions.
func (r Record) ShowFocus(id string) (ShowFocus, bool) {
	for _, focus := range r.AvailableShowFocuses() {
		if focus.ID == id {
			return focus, true
		}
	}
	return ShowFocus{}, false
}

// ShowRelationRecords resolves one declared relation through the shared graph.
func (r Record) ShowRelationRecords(rel ShowRelation) ([]Record, error) {
	if r.reader == nil {
		return nil, nil
	}
	var refs []Ref
	if rel.Field != "" {
		add := func(v any) {
			if ref, ok := (Field{Value: v, RefKind: r.Field(rel.Field).RefKind}).AsRef(); ok && !ref.IsZero() && !slices.Contains(refs, ref) {
				refs = append(refs, ref)
			}
		}
		v := r.Field(rel.Field).Value
		switch list := v.(type) {
		case []any:
			for _, v := range list {
				add(v)
			}
		case []Ref:
			for _, v := range list {
				add(v)
			}
		case []string:
			for _, v := range list {
				add(v)
			}
		default:
			add(v)
		}
	} else {
		edges, err := r.Relations()
		if err != nil {
			return nil, err
		}
		for _, edge := range edges {
			if edge.Kind == rel.Kind && (rel.Direction == "both" || edge.Direction == rel.Direction) && (len(rel.TargetKinds) == 0 || slices.Contains(rel.TargetKinds, edge.Target.Kind)) && !slices.Contains(refs, edge.Target) {
				refs = append(refs, edge.Target)
			}
		}
		// Graph readers may expose relations only through traversal.
		if _, ok := r.reader.(relationReader); !ok {
			for _, kind := range rel.TargetKinds {
				for _, rec := range r.Related(kind).Items() {
					if !slices.Contains(refs, rec.Ref()) {
						refs = append(refs, rec.Ref())
					}
				}
			}
		}
	}
	var rows []Record
	for _, ref := range refs {
		row, err := r.reader.Load(ref)
		if err != nil {
			return nil, err
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// ViewDescription is shared by region headers and the view picker.
type ViewDescription struct{ Title, Label, Description string }

func (r Region) ViewDescription(key string) ViewDescription {
	if id, ok := strings.CutPrefix(key, "show."); ok {
		if rec, ok := r.Selected(); ok {
			if focus, ok := rec.ShowFocus(id); ok {
				return ViewDescription{focus.Title, focus.Label, focus.Description}
			}
		}
	}
	if labels, ok := r.viewParams["viewLabels"].(map[string]any); ok {
		if raw, ok := labels[key].(map[string]any); ok {
			a := Args(raw)
			title := a.String("title", viewTitle(key))
			return ViewDescription{title, a.String("label", title), a.String("description", "")}
		}
	}
	title := viewTitle(key)
	return ViewDescription{Title: title, Label: title}
}

func viewTitle(key string) string {
	words := strings.FieldsFunc(key, func(r rune) bool { return r == '.' || r == '_' || r == '-' || r == ' ' })
	for i, word := range words {
		runes := []rune(word)
		if len(runes) > 0 {
			runes[0] = unicode.ToUpper(runes[0])
			words[i] = string(runes)
		}
	}
	return strings.Join(words, " ")
}

// PropertyOrder partitions canonical indices while retaining every property.
func (f ShowFocus) PropertyOrder(fields []Field, order []int) []int {
	var singles, focused, remaining []int
	for _, i := range order {
		field := fields[i]
		switch {
		case field.Kind == FieldRef:
			singles = append(singles, i)
		case f.MatchesField(field):
			focused = append(focused, i)
		default:
			remaining = append(remaining, i)
		}
	}
	return append(append(singles, focused...), remaining...)
}
