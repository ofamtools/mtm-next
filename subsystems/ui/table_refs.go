package ui

import (
	"slices"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

const (
	maxInlineEnumOptions = 5
	maxTreeRowChips      = 3
)

type resolvedRefCell struct {
	text string
	tone string
}

// tableCellValue resolves reference-typed fields to human titles (matching
// Show/Detail) while caching resolved targets across a table viewport.
func tableCellValue(rec values.Record, f values.Field, cache map[values.Ref]resolvedRefCell) (string, string) {
	_, isRefValue := f.Value.(values.Ref)
	if isRefValue || f.Kind == values.FieldRef || f.RefKind != "" {
		if ref, ok := f.AsRef(); ok {
			if hit, exists := cache[ref]; exists {
				return hit.text, hit.tone
			}
			cell := resolvedRefCell{text: f.DisplayText(), tone: f.Tone}
			if linked, err := rec.ResolveReference(f); err == nil {
				cell = resolvedRefCell{text: "↗ " + linked.HumanTitle(), tone: "accent"}
			}
			if cache != nil {
				cache[ref] = cell
			}
			return cell.text, cell.tone
		}
	}
	return f.DisplayText(), f.Tone
}

// treeRowChips projects compact schema-driven choice/status badges from a
// noun's DefaultColumns onto tree/outline rows without special-casing any kind.
func treeRowChips(in values.ViewInput, rec values.Record, existing []ochazukeui.Badge) []ochazukeui.Badge {
	schema := rec.Schema()
	if len(schema.DefaultColumns) == 0 {
		return nil
	}
	var hidden []string
	if in.Nav != nil {
		hidden = in.Nav.HiddenColumns()
	}
	seen := make(map[string]bool, len(existing))
	for _, badge := range existing {
		seen[strings.Trim(badge.Text, "[]")] = true
	}
	var chips []ochazukeui.Badge
	for _, col := range schema.DefaultColumns {
		if len(chips) >= maxTreeRowChips {
			break
		}
		if col == schema.SummaryField || slices.Contains(schema.SummaryFields, col) || slices.Contains(hidden, col) {
			continue
		}
		f := rec.Field(col)
		if f.Kind != values.FieldChoice {
			continue
		}
		val := strings.TrimSpace(f.DisplayText())
		if val == "" || seen[val] {
			continue
		}
		seen[val] = true
		chips = append(chips, ochazukeui.Badge{
			Text: "[" + val + "]",
			Tone: choiceTone(f, val),
		})
	}
	return chips
}

func choiceTone(f values.Field, value string) string {
	for _, ch := range f.Choices {
		if ch.Value == value && ch.Tone != "" {
			return ch.Tone
		}
	}
	if f.Tone != "" {
		return f.Tone
	}
	return "muted"
}
