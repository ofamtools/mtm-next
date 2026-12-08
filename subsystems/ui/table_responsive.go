package ui

import (
	"slices"
	"strings"
	"unicode"

	"ofam.dev/mtm-next/subsystems/values"
)

const (
	narrowTableMinColWidth   = 10
	narrowTableColBudget     = 12
	narrowTableMinCols       = 2
	narrowTableTriggerCols   = 3
	narrowEditCompactWidth   = 38
	narrowEditUltraThinWidth = 27
)

// fitNarrowTableColumns trims wide multi-column tables when rendered in narrow
// panes (e.g. 80x23 splits) so columns stay readable instead of crushing to 3-5
// chars. Active sort/filter/group columns and the focused column are always
// preserved, and callers can opt out via adaptive=false (layout.adaptiveNarrow).
// It also returns the resolved focused column index within the returned slice.
func fitNarrowTableColumns(cols []string, in values.ViewInput, width int, adaptive, columnQuery bool) ([]string, int) {
	focusIdx := 0
	focusedName := ""
	if in.Nav != nil && len(cols) > 0 && columnQuery {
		focusIdx = in.Nav.MoveColumn(0, len(cols)).FocusedColumn()
		focusedName = cols[focusIdx]
	}
	if !adaptive || width <= 0 || len(cols) <= narrowTableTriggerCols || width >= len(cols)*narrowTableMinColWidth {
		return cols, focusIdx
	}
	maxCols := min(len(cols), max(narrowTableMinCols, width/narrowTableColBudget))
	if maxCols >= len(cols) {
		return cols, focusIdx
	}
	keep := make([]bool, len(cols))
	keep[0] = true
	kept := 1

	mark := func(name string) {
		if idx := slices.Index(cols, name); idx >= 0 && !keep[idx] {
			keep[idx] = true
			kept++
		}
	}

	if in.Nav != nil {
		for _, rule := range in.Nav.SortRules() {
			mark(rule.Field)
		}
		filter := in.Nav.Filter()
		for _, col := range cols {
			if filter.ReferencesField(col) || (filter.Field == col && filter.Query != "") {
				mark(col)
			}
		}
		for _, field := range in.Nav.GroupFields() {
			mark(field)
		}
		if focusedName != "" {
			mark(focusedName)
		}
	}

	for i := 1; i < len(cols) && kept < maxCols; i++ {
		if !keep[i] {
			keep[i] = true
			kept++
		}
	}

	out := make([]string, 0, kept)
	for i, col := range cols {
		if keep[i] {
			out = append(out, col)
		}
	}
	if focusedName != "" {
		if idx := slices.Index(out, focusedName); idx >= 0 {
			focusIdx = idx
		} else {
			focusIdx = 0
		}
	}
	return out, focusIdx
}

// editSubmitLabel returns a width-aware footer hint for Record Edit forms so
// narrow panes never clip the label mid-word.
func editSubmitLabel(width int) string {
	switch {
	case width > 0 && width < narrowEditUltraThinWidth:
		return "Enter edit · saves"
	case width > 0 && width < narrowEditCompactWidth:
		return "Enter edit · auto-saves"
	default:
		return "Enter edit field · auto-saves"
	}
}

// cleanNounPlural normalizes a schema plural string: un-pluralized lowercase
// kind fallbacks ("project") and dotted plurals ("Trait.Overlays") become clean
// human labels ("Projects", "Trait Overlays").
func cleanNounPlural(kind, plural string) string {
	plural = strings.TrimSpace(plural)
	if plural == "" || plural == kind {
		return defaultNounPlural(kind)
	}
	if strings.Contains(plural, ".") {
		parts := strings.Split(plural, ".")
		words := make([]string, 0, len(parts))
		for _, part := range parts {
			if w := titleWord(part); w != "" {
				words = append(words, w)
			}
		}
		if len(words) > 0 {
			return strings.Join(words, " ")
		}
	}
	return plural
}

// defaultNounPlural turns a raw noun kind ("project", "trait.overlay",
// "trait.split") into a title-cased English plural ("Projects",
// "Trait Overlays", "Trait Splits").
func defaultNounPlural(kind string) string {
	kind = strings.TrimSpace(kind)
	if kind == "" {
		return "Records"
	}
	rawParts := strings.FieldsFunc(kind, func(r rune) bool {
		return r == '.' || r == '_' || r == '-' || unicode.IsSpace(r)
	})
	if len(rawParts) == 0 {
		return "Records"
	}
	words := make([]string, 0, len(rawParts))
	for _, p := range rawParts {
		if w := titleWord(p); w != "" {
			words = append(words, w)
		}
	}
	if len(words) == 0 {
		return "Records"
	}
	last := len(words) - 1
	words[last] = pluralizeWord(words[last])
	return strings.Join(words, " ")
}

func titleWord(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	runes := []rune(s)
	runes[0] = unicode.ToUpper(runes[0])
	return string(runes)
}

func pluralizeWord(w string) string {
	lower := strings.ToLower(w)
	switch {
	case len(lower) > 1 && strings.HasSuffix(lower, "y") && !isEnglishVowel(lower[len(lower)-2]):
		return w[:len(w)-1] + "ies"
	case strings.HasSuffix(lower, "s"), strings.HasSuffix(lower, "x"), strings.HasSuffix(lower, "z"),
		strings.HasSuffix(lower, "ch"), strings.HasSuffix(lower, "sh"):
		return w + "es"
	default:
		return w + "s"
	}
}

func isEnglishVowel(b byte) bool {
	return b == 'a' || b == 'e' || b == 'i' || b == 'o' || b == 'u'
}
