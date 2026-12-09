package values

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// WithPresentation supplies declarative styling without coupling a field to a surface.
func (f Field) WithPresentation(meta Map) Field { f.presentation = CopyJSONMap(meta); return f }
func (f Field) Section() string {
	if section := Args(f.presentation).String("section", ""); section != "" {
		return section
	}
	if f.Kind == FieldTime {
		return "Metadata"
	}
	if f.Kind == FieldRef {
		return "References & Links"
	}
	return "Core Fields"
}

// DisplayFormat identifies the optional format declared for the property's full value.
func (f Field) DisplayFormat() string { return Args(f.presentation).String("format", "") }

// DisplayRole identifies the property's presentation role as declared by the schema.
func (f Field) DisplayRole() string { return Args(f.presentation).String("role", "") }

// NormalizeShowStyle resolves saved layouts from before the redesign.
func NormalizeShowStyle(style string) string {
	switch style {
	case "", "classic", "ledger", "stacked":
		return "dossier"
	}
	return style
}

// PropertyGroup describes a property's position in an editorial record view.
type PropertyGroup int

const (
	PropertyTitle PropertyGroup = iota
	PropertyMetadata
	PropertyContent
	PropertyShort
	PropertyUnset
)

func (f Field) PropertyGroup(schema Schema) PropertyGroup {
	switch {
	case f.IsUnset():
		return PropertyUnset
	case f.DisplayRole() == "title" || f.Name == schema.SummaryField || slices.Contains(schema.SummaryFields, f.Name):
		return PropertyTitle
	case f.IsToggle() || f.IsChoice() || isReferenceField(f) || f.Kind == FieldTime:
		return PropertyMetadata
	case f.IsProse():
		return PropertyContent
	default:
		return PropertyShort
	}
}

// IsProse keeps configured body text and long authored text in the content flow.
func (f Field) IsProse() bool {
	if f.Kind != FieldText || isReferenceField(f) {
		return false
	}
	text := f.DisplayText()
	return f.DisplayRole() == "body" || strings.ContainsAny(text, "\r\n") || utf8.RuneCountInString(text) > 96
}

func (f Field) IsToggle() bool { return f.Kind == FieldBool || len(f.Choices) == 2 }
func (f Field) ToggleValue() any {
	if f.Kind == FieldBool {
		v, _ := f.AsBool()
		return !v
	}
	on := Args(f.presentation).String("on", f.Choices[len(f.Choices)-1].Value)
	off := Args(f.presentation).String("off", f.Choices[0].Value)
	if fmt.Sprint(f.Value) == on {
		return off
	}
	return on
}

var semanticChoiceTones = map[string]string{
	"active":      "success",
	"running":     "success",
	"passing":     "success",
	"done":        "success",
	"open":        "success",
	"merged":      "accent",
	"starred":     "warning",
	"pending":     "warning",
	"waiting":     "warning",
	"needs_you":   "warning",
	"needs_input": "warning",
	"p1":          "warning",
	"pinned":      "info",
	"marked":      "info",
	"review":      "info",
	"queued":      "info",
	"working":     "info",
	"p2":          "info",
	"p0":          "error",
	"blocked":     "error",
	"failing":     "error",
	"dead":        "error",
	"error":       "error",
	"errored":     "error",
	"archived":    "error",
	"cancelled":   "error",
	"interrupted": "error",
	"closed":      "muted",
	"dismissed":   "muted",
	"parked":      "muted",
	"exited":      "muted",
	"idle":        "muted",
	"none":        "muted",
	"unknown":     "muted",
	"p3":          "muted",
	"p5":          "muted",
}

// HasDropdown reports whether this field uses an option or reference dropdown picker
// rather than a binary toggle or plain text input.
func (f Field) HasDropdown() bool {
	if f.Kind == FieldRef || (f.RefKind != "" && f.Kind != FieldList && f.Kind != FieldMulti) {
		return true
	}
	if f.Kind == FieldBool {
		return false
	}
	if f.OptionsField() != "" && len(f.Choices) > 0 {
		return true
	}
	return f.IsChoice() && len(f.Choices) > 2
}

// ChoiceTone returns the active option's semantic tone: choice-declared tone first,
// then field Tone, then a semantic value fallback for common status/priority tokens.
func (f Field) ChoiceTone() string {
	val := strings.TrimSpace(f.DisplayText())
	if val == "" && f.Value != nil {
		val = strings.TrimSpace(fmt.Sprint(f.Value))
	}
	if val != "" {
		for _, c := range f.Choices {
			if c.Value == val || strings.EqualFold(c.Value, val) {
				if c.Tone != "" {
					return c.Tone
				}
				break
			}
		}
	}
	if f.Tone != "" {
		return f.Tone
	}
	if val != "" && (f.IsChoice() || f.IsToggle()) {
		if tone, ok := semanticChoiceTones[strings.ToLower(val)]; ok {
			return tone
		}
	}
	return ""
}

// Presentation returns text, tone and active state from the same schema on every surface.
func (f Field) Presentation() (string, string, bool) {
	if !f.IsToggle() {
		return f.DisplayText(), f.ChoiceTone(), false
	}
	active := false
	var activeChoice ChoiceOption
	var hasChoice bool
	if f.Kind == FieldBool {
		active, _ = f.AsBool()
	} else {
		onVal := Args(f.presentation).String("on", f.Choices[len(f.Choices)-1].Value)
		curVal := fmt.Sprint(f.Value)
		active = curVal == onVal
		for _, c := range f.Choices {
			if c.Value == curVal || strings.EqualFold(c.Value, curVal) {
				activeChoice, hasChoice = c, true
				break
			}
		}
	}
	label := f.Label
	if label == "" {
		label = f.Name
	}
	labelKey, iconKey, toneKey, defaultIcon := "offLabel", "offIcon", "offTone", "○ "
	if active {
		labelKey, iconKey, toneKey, defaultIcon = "onLabel", "onIcon", "onTone", "● "
	}
	if styled := Args(f.presentation).String(labelKey, ""); styled != "" {
		label = styled
	} else {
		prefix := defaultIcon
		if icon := Args(f.presentation).String(iconKey, ""); icon != "" {
			if !strings.HasSuffix(icon, " ") {
				icon += " "
			}
			prefix = icon
		}
		label = prefix + label
	}
	tone := Args(f.presentation).String(toneKey, "")
	if tone == "" && hasChoice && activeChoice.Tone != "" {
		tone = activeChoice.Tone
	}
	if tone == "" && active {
		if f.Tone != "" {
			tone = f.Tone
		} else if hasChoice {
			if semantic, ok := semanticChoiceTones[strings.ToLower(activeChoice.Value)]; ok {
				tone = semantic
			}
		}
	}
	if tone == "" {
		if active {
			tone = "success"
		} else {
			tone = "muted"
		}
	}
	return label, tone, active
}

// IsUnset reports whether a non-toggle field currently carries no value.
func (f Field) IsUnset() bool {
	if f.IsToggle() {
		return false
	}
	if isReferenceField(f) {
		if _, has := f.AsRef(); has {
			return false
		}
	}
	text := strings.TrimSpace(f.DisplayText())
	return text == "" || text == "—"
}

// DisplayLabel returns the human-readable display label for f.
func (f Field) DisplayLabel() string {
	if strings.TrimSpace(f.Label) != "" {
		return HumanizeLabel(f.Label)
	}
	return HumanizeLabel(f.Name)
}

var labelAcronyms = map[string]string{
	"id":  "ID",
	"url": "URL",
	"uri": "URI",
	"pr":  "PR",
	"pid": "PID",
	"cwd": "CWD",
	"api": "API",
	"cli": "CLI",
}

// HumanizeLabel converts camelCase, snake_case, kebab-case, or dotted identifiers into readable labels.
func HumanizeLabel(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.ContainsAny(trimmed, " \t") {
		return trimmed
	}
	runes := []rune(trimmed)
	var words []string
	var cur []rune
	flush := func() {
		if len(cur) > 0 {
			words = append(words, string(cur))
			cur = cur[:0]
		}
	}
	for i, r := range runes {
		if r == '_' || r == '-' || r == '.' {
			flush()
			continue
		}
		if len(cur) > 0 && unicode.IsUpper(r) {
			prev := runes[i-1]
			nextLower := i+1 < len(runes) && unicode.IsLower(runes[i+1])
			if unicode.IsLower(prev) || unicode.IsDigit(prev) || (unicode.IsUpper(prev) && nextLower) {
				flush()
			}
		}
		cur = append(cur, r)
	}
	flush()
	if len(words) == 0 {
		return trimmed
	}
	for i, word := range words {
		lower := strings.ToLower(word)
		if acronym, ok := labelAcronyms[lower]; ok {
			words[i] = acronym
			continue
		}
		if i == 0 {
			wr := []rune(lower)
			wr[0] = unicode.ToUpper(wr[0])
			words[i] = string(wr)
		} else {
			words[i] = lower
		}
	}
	return strings.Join(words, " ")
}

// DetailFields orders every property once in visual top-to-bottom order. Layout changes never omit a property.
func (r Record) DetailFields() []Field {
	fields := r.Fields()
	rank := func(f Field) int {
		if f.IsToggle() {
			return 0
		}
		if f.IsUnset() {
			return 4
		}
		switch f.Section() {
		case "References & Links":
			return 2
		case "Metadata":
			return 3
		}
		return 1
	}
	slices.SortStableFunc(fields, func(a, b Field) int { return rank(a) - rank(b) })
	return fields
}

// WithReader binds cross-peer reference resolution without changing the writer.
func (r Record) WithReader(reader GraphReader) Record { r.reader = reader; return r }

// ResolveReference resolves a property's human label before rendering.
func (r Record) ResolveReference(f Field) (Record, error) {
	ref, ok := f.AsRef()
	if !ok {
		return Record{}, fmt.Errorf("%s is not a reference", f.Name)
	}
	if r.reader == nil {
		return Record{}, fmt.Errorf("no reader for %s", ref)
	}
	return r.Resolve(ref)
}

// WithScreenChange carries an atomic runtime mutation through the ordinary save path.
func (s SaveResult) WithScreenChange(apply func(Screen) Screen) SaveResult {
	s.applyScreen = apply
	return s
}
func (s SaveResult) ApplyScreen(screen Screen) Screen {
	if s.applyScreen != nil {
		return s.applyScreen(screen)
	}
	return screen
}

func (s SaveResult) WithReader(reader GraphReader) SaveResult {
	s.record = s.record.WithReader(reader)
	return s
}

func (f Field) clone() Field {
	f.presentation = CopyJSONMap(f.presentation)
	f.Choices = slices.Clone(f.Choices)
	f.Value = copyJSONValue(f.Value)
	return f
}

// AsSet keeps this record's peer reader attached to an ordinary one-record collection.
func (r Record) AsSet() RecordSet { return NewRecordSet([]Record{r}, r.reader) }

// Resolve loads another subject through the same universal peer reader.
func (r Record) Resolve(ref Ref) (Record, error) {
	if r.reader == nil {
		return Record{}, fmt.Errorf("no reader for %s", ref)
	}
	return r.reader.Load(ref)
}
