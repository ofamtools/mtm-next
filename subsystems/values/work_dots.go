package values

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Gutter column presentations: how a column shows the records its sources
// match.
const (
	GutterPresentFirst = "first"
	GutterPresentCount = "count"
	GutterPresentDots  = "dots"
	GutterPresentParts = "parts"
)

// Dot orders and glyph sources a dots column understands. Any other order
// names a property to sort the matches by, ascending.
const (
	WorkDotsOrderProgress = "progress"
	WorkDotsGlyphsSchema  = "schema"
	workDotsDefaultMax    = 8
	workDotsDefaultMore   = "+N"
	workDotsPendingLabel  = "○"
	workDotsPendingTone   = "muted"
)

// WorkDots configures the dots and parts presentations of a gutter column.
// All of it is data: a page turns a task's lanes into a done-first strip
// (✓✓◉▶○○ +2), a run's steps into phase dots, or a lane's numbers into
// toned segments, with the same projector.
type WorkDots struct {
	Present string `json:"present,omitempty"`
	// Max caps the dots shown; the rest fold into Overflow. Zero means 8.
	Max int `json:"max,omitempty"`
	// Overflow is the label for the folded rest; N stands for their count.
	// Empty means "+N".
	Overflow     string `json:"overflow,omitempty"`
	OverflowTone string `json:"overflowTone,omitempty"`
	// Order is "progress" (finished values first, then the furthest along),
	// a property name to sort by, or empty for graph order.
	Order string `json:"order,omitempty"`
	// DistinctBy keeps one match per value of the property: the one with the
	// greatest LatestBy (or the last seen without LatestBy).
	DistinctBy string `json:"distinctBy,omitempty"`
	LatestBy   string `json:"latestBy,omitempty"`
	// Glyphs is "schema" (the default): a dot takes the icon and tone the
	// noun schema's status column declares for the source field's value. A
	// source Map overrides it per value.
	Glyphs string `json:"glyphs,omitempty"`
	// Parts are the numeric segments of a parts column, joined by Separator
	// (default one space) unless a part attaches to the one before it.
	Parts     []WorkDotsPart `json:"parts,omitempty"`
	Separator *string        `json:"separator,omitempty"`
	// UniverseField names a list property on the row whose entries, in
	// order, are the strip: each entry draws the match whose DistinctBy value
	// equals it, or Pending when none does. Matches outside the list follow
	// in their own order. It replaces Order, since the list is the order.
	UniverseField string `json:"universeField,omitempty"`
	// Pending is the dot for a universe entry with no match. Empty means a
	// muted "○".
	Pending *ChoiceOption `json:"pending,omitempty"`
	// CellWidth is the display cells each dot takes: a one-glyph label
	// repeats to fill it and a longer one pads with spaces. Zero means 1.
	CellWidth int `json:"cellWidth,omitempty"`
	// DotGap is the blank cells between dots. Nil means none at cell width 1
	// and one at any wider cell, so ✓✓ ✓✓ ▶▶ stays readable.
	DotGap *int `json:"dotGap,omitempty"`
}

// WorkDotsPart is one numeric segment of a parts column: an aggregate of
// Field over the matched records, written Prefix + number + Suffix.
type WorkDotsPart struct {
	Field     string `json:"field"`
	Aggregate string `json:"aggregate,omitempty"` // sum (default), max, first
	Prefix    string `json:"prefix,omitempty"`
	Suffix    string `json:"suffix,omitempty"`
	Tone      string `json:"tone,omitempty"`
	HideZero  bool   `json:"hideZero,omitempty"`
	Attach    bool   `json:"attach,omitempty"`
}

// On reports whether the column draws; Enabled false drops it.
func (column OutlineGutterColumn) On() bool { return column.Enabled == nil || *column.Enabled }

func (column OutlineGutterColumn) presentation() string {
	switch {
	case column.Present != "":
		return column.Present
	case column.CountPrefix != "":
		return GutterPresentCount
	}
	return GutterPresentFirst
}

// workDot is one matched record with its glyph and its place in the status
// column's declared values.
type workDot struct {
	match  gutterMatch
	mark   ChoiceOption
	choice int
	ends   bool
}

func (column OutlineGutterColumn) dots(row Record, matches []gutterMatch) []ChoiceOption {
	dots := column.strip(row, matches)
	if len(dots) == 0 {
		return nil
	}
	limit := cmp.Or(column.Max, workDotsDefaultMax)
	if limit < 0 {
		limit = len(dots)
	}
	out := make([]ChoiceOption, 0, min(limit, len(dots))+1)
	for i, d := range dots[:min(limit, len(dots))] {
		out = append(out, column.cell(d.mark, i > 0))
	}
	if rest := len(dots) - limit; rest > 0 {
		label := strings.Replace(cmp.Or(column.Overflow, workDotsDefaultMore), "N", strconv.Itoa(rest), 1)
		out = append(out, ChoiceOption{Label: " " + label, Tone: cmp.Or(column.OverflowTone, "muted")})
	}
	return out
}

// strip orders the matches as the column draws them, one dot each: by the
// row's universe list, or by the column's order.
func (column OutlineGutterColumn) strip(row Record, matches []gutterMatch) []workDot {
	matches = column.distinct(matches)
	dots := make([]workDot, 0, len(matches))
	for _, match := range matches {
		dots = append(dots, column.workDot(match))
	}
	if column.UniverseField != "" {
		return column.universe(row, dots)
	}
	column.sortDots(dots)
	return dots
}

// universe lays the dots out in the order of the row's UniverseField list:
// the dot whose DistinctBy value matches an entry, or a pending dot, then
// any dot the list does not name.
func (column OutlineGutterColumn) universe(row Record, dots []workDot) []workDot {
	entries := row.Field(column.UniverseField).Entries()
	byKey := make(map[string]int, len(dots))
	for i, d := range dots {
		if key := d.match.record.Field(column.DistinctBy).DisplayText(); key != "" {
			if _, seen := byKey[key]; !seen {
				byKey[key] = i
			}
		}
	}
	pending := ChoiceOption{Label: workDotsPendingLabel, Tone: workDotsPendingTone}
	if column.Pending != nil {
		pending = *column.Pending
	}
	used := make([]bool, len(dots))
	out := make([]workDot, 0, len(entries)+len(dots))
	for _, entry := range entries {
		if i, ok := byKey[entry.Text]; ok && !used[i] {
			used[i] = true
			out = append(out, dots[i])
			continue
		}
		mark := pending
		mark.Value = entry.Text
		out = append(out, workDot{mark: mark, choice: -1})
	}
	for i, d := range dots {
		if !used[i] {
			out = append(out, d)
		}
	}
	return out
}

// cell widens a dot to CellWidth display cells and puts DotGap blanks before
// every dot after the first.
func (column OutlineGutterColumn) cell(mark ChoiceOption, after bool) ChoiceOption {
	width := max(1, column.CellWidth)
	gap := 0
	if width > 1 {
		gap = 1
	}
	if column.DotGap != nil {
		gap = max(0, *column.DotGap)
	}
	label := mark.Label
	if n := utf8.RuneCountInString(label); n == 1 {
		label = strings.Repeat(label, width)
	} else if n < width {
		label += strings.Repeat(" ", width-n)
	}
	if after {
		label = strings.Repeat(" ", gap) + label
	}
	mark.Label = label
	return mark
}

func (column OutlineGutterColumn) workDot(match gutterMatch) workDot {
	field := match.record.Field(match.source.Field)
	text := field.DisplayText()
	d := workDot{match: match, choice: slices.IndexFunc(field.Choices, func(opt ChoiceOption) bool { return opt.Value == text })}
	if d.choice >= 0 {
		d.ends = field.Choices[d.choice].Ends
	}
	if mark, ok := match.source.Map[text]; ok {
		d.mark = mark
		return d
	}
	if choice, ok := field.Choice(); ok && cmp.Or(column.Glyphs, WorkDotsGlyphsSchema) == WorkDotsGlyphsSchema {
		d.mark = ChoiceOption{Value: text, Label: cmp.Or(choice.Icon, "•"), Tone: cmp.Or(choice.Tone, column.Tone)}
		return d
	}
	d.mark = ChoiceOption{Value: text, Label: "•", Tone: column.Tone}
	return d
}

// sortDots orders by progress: values the schema marks as ending the work
// first (in declared order), then the rest furthest along first, so the strip
// reads like a filling bar. Any other order sorts by that property.
func (column OutlineGutterColumn) sortDots(dots []workDot) {
	switch column.Order {
	case "":
	case WorkDotsOrderProgress:
		slices.SortStableFunc(dots, func(a, b workDot) int {
			if a.ends != b.ends {
				if a.ends {
					return -1
				}
				return 1
			}
			if a.ends {
				return cmp.Compare(a.choice, b.choice)
			}
			return cmp.Compare(b.choice, a.choice)
		})
	default:
		slices.SortStableFunc(dots, func(a, b workDot) int {
			return compareFieldValues(a.match.record.Field(column.Order), b.match.record.Field(column.Order))
		})
	}
}

// distinct keeps one match per DistinctBy value, the latest by LatestBy, at
// the place its group first appeared.
func (column OutlineGutterColumn) distinct(matches []gutterMatch) []gutterMatch {
	if column.DistinctBy == "" {
		return matches
	}
	index := map[string]int{}
	var out []gutterMatch
	for _, match := range matches {
		key := match.record.Field(column.DistinctBy).DisplayText()
		i, seen := index[key]
		if !seen {
			index[key] = len(out)
			out = append(out, match)
			continue
		}
		if column.LatestBy == "" || compareFieldValues(match.record.Field(column.LatestBy), out[i].record.Field(column.LatestBy)) >= 0 {
			out[i] = match
		}
	}
	return out
}

func (column OutlineGutterColumn) parts(matches []gutterMatch) []ChoiceOption {
	separator := " "
	if column.Separator != nil {
		separator = *column.Separator
	}
	var out []ChoiceOption
	for _, part := range column.Parts {
		total, found := part.aggregate(matches)
		if !found || (part.HideZero && total == 0) {
			continue
		}
		label := part.Prefix + strconv.FormatFloat(total, 'f', -1, 64) + part.Suffix
		if len(out) > 0 && !part.Attach {
			label = separator + label
		}
		out = append(out, ChoiceOption{Label: label, Tone: cmp.Or(part.Tone, column.Tone)})
	}
	return out
}

func (part WorkDotsPart) aggregate(matches []gutterMatch) (float64, bool) {
	var total float64
	found := false
	for _, match := range matches {
		n, ok := fieldNumber(match.record.Field(part.Field))
		if !ok {
			continue
		}
		switch {
		case !found:
			total = n
		case part.Aggregate == "first":
			return total, true
		case part.Aggregate == "max":
			total = max(total, n)
		default:
			total += n
		}
		found = true
	}
	return total, found
}

func fieldNumber(field Field) (float64, bool) {
	switch v := field.Value.(type) {
	case float64:
		return v, true
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	case nil:
		return 0, false
	}
	n, err := strconv.ParseFloat(strings.TrimSpace(fmt.Sprint(field.Value)), 64)
	return n, err == nil
}

// compareFieldValues compares numbers numerically and anything else as text.
func compareFieldValues(a, b Field) int {
	if x, ok := fieldNumber(a); ok {
		if y, ok := fieldNumber(b); ok {
			return cmp.Compare(x, y)
		}
	}
	return strings.Compare(a.DisplayText(), b.DisplayText())
}
