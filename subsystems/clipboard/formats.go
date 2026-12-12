package clipboard

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
)

// FormatKind is the noun of one way to yank a record.
const FormatKind = "yank_format"

// The formats every record has, whatever its schema.
const (
	FormatRef      = "ref"
	FormatTitle    = "title"
	FormatID       = "id"
	FormatJSON     = "json"
	FormatLink     = "link"
	FormatMarkdown = "markdown"
)

// Format is one way to yank a record: its name and exactly what is copied.
type Format struct {
	name, label, text string
	refs              []values.Ref
}

func (f Format) Name() string       { return f.name }
func (f Format) Text() string       { return f.text }
func (f Format) Refs() []values.Ref { return slices.Clone(f.refs) }

// PrimaryRule orders the fields a record's main value is read from.
type PrimaryRule struct {
	// Fields are tried in order after the noun's summary field.
	Fields []string
	// ByKind names fields tried before the summary field for a noun.
	ByKind map[string][]string
}

func (p PrimaryRule) fieldsOf(rec values.Record) []string {
	fields := slices.Clone(p.ByKind[rec.Kind()])
	return append(append(fields, rec.Schema().SummaryField), p.Fields...)
}

// Formats lists everything that can be yanked from recs: each field that has
// a value, then the reference, ID, JSON, Markdown link and Markdown summary.
// The preferred format leads; several records are joined one per line. Only the
// leading format and the reference stand for the records themselves: any other
// field pastes as the text it shows.
func Formats(recs []values.Record, primary PrimaryRule, preferred string) []Format {
	if len(recs) == 0 {
		return nil
	}
	var out []Format
	for i, rec := range recs {
		formats := recordFormats(rec)
		if i == 0 {
			out = formats
			continue
		}
		out = joinFormats(out, formats)
	}
	if len(recs) > 1 {
		out = withJSONArray(out, recs)
	}
	lead := preferred
	if preferred == FormatTitle {
		lead = primaryField(recs[0], primary)
	}
	for i := range out {
		if out[i].name == lead {
			out[i].refs = refsOf(recs)
		}
	}
	slices.SortStableFunc(out, func(a, b Format) int { return rank(a, lead) - rank(b, lead) })
	return out
}

func refsOf(recs []values.Record) []values.Ref {
	refs := make([]values.Ref, len(recs))
	for i, rec := range recs {
		refs[i] = rec.Ref()
	}
	return refs
}

func rank(f Format, lead string) int {
	if f.name == lead {
		return 0
	}
	return 1
}

func primaryField(rec values.Record, primary PrimaryRule) string {
	for _, name := range primary.fieldsOf(rec) {
		if name != "" && strings.TrimSpace(rec.Field(name).DisplayText()) != "" {
			return name
		}
	}
	return FormatRef
}

func recordFormats(rec values.Record) []Format {
	var out []Format
	own := map[string]bool{FormatRef: true, FormatID: true, FormatJSON: true, FormatLink: true, FormatMarkdown: true}
	for _, field := range rec.Fields() {
		if text := field.DisplayText(); strings.TrimSpace(text) != "" && !own[field.Name] {
			own[field.Name] = true
			out = append(out, Format{name: field.Name, label: fieldLabel(field), text: text})
		}
	}
	return append(out,
		Format{name: FormatRef, label: "Reference", text: rec.Ref().String(), refs: []values.Ref{rec.Ref()}},
		Format{name: FormatID, label: "ID", text: rec.Ref().ID},
		Format{name: FormatJSON, label: "JSON", text: jsonText(recordObject(rec))},
		Format{name: FormatLink, label: "Markdown link", text: markdownLink(rec)},
		Format{name: FormatMarkdown, label: "Markdown", text: markdownSummary(rec, out)},
	)
}

func fieldLabel(field values.Field) string {
	if field.Label != "" && field.Label != field.Name {
		return field.Label
	}
	return values.HumanizeLabel(field.Name)
}

// joinFormats appends next's texts line by line, keeping the formats both have.
func joinFormats(formats, next []Format) []Format {
	var out []Format
	for _, f := range formats {
		i := slices.IndexFunc(next, func(n Format) bool { return n.name == f.name })
		if i < 0 {
			continue
		}
		f.text += "\n" + next[i].text
		f.refs = append(slices.Clone(f.refs), next[i].refs...)
		out = append(out, f)
	}
	return out
}

func withJSONArray(formats []Format, recs []values.Record) []Format {
	rows := make([]values.Map, len(recs))
	for i, rec := range recs {
		rows[i] = recordObject(rec)
	}
	for i := range formats {
		if formats[i].name == FormatJSON {
			formats[i].text = jsonText(rows)
		}
	}
	return formats
}

func recordObject(rec values.Record) values.Map {
	out := rec.Raw()
	out["id"], out["kind"] = rec.Ref().ID, rec.Ref().Kind
	return out
}

func jsonText(value any) string {
	encoded, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return fmt.Sprint(value)
	}
	return string(encoded)
}

// markdownLink points at the record's URL or file, else at its reference.
func markdownLink(rec values.Record) string {
	target := rec.Ref().String()
	for _, name := range []string{"url", "uri", "filePath", "path"} {
		if text := strings.TrimSpace(rec.Field(name).DisplayText()); text != "" {
			target = text
			break
		}
	}
	title := strings.NewReplacer("[", `\[`, "]", `\]`, "\n", " ").Replace(rec.HumanTitle())
	if strings.ContainsAny(target, " ()") {
		target = "<" + target + ">"
	}
	return fmt.Sprintf("[%s](%s)", title, target)
}

func markdownSummary(rec values.Record, fields []Format) string {
	var b, long strings.Builder
	fmt.Fprintf(&b, "# %s\n\n- ref: %s\n", rec.HumanTitle(), rec.Ref())
	for _, f := range fields {
		switch {
		case f.name == rec.Schema().SummaryField:
		case strings.Contains(f.text, "\n"):
			fmt.Fprintf(&long, "\n## %s\n\n%s\n", f.label, strings.TrimSpace(f.text))
		default:
			fmt.Fprintf(&b, "- %s: %s\n", f.name, f.text)
		}
	}
	return b.String() + long.String()
}

// previewWidth is how much of a value a picker row shows.
const previewWidth = 72

// Row returns the format as a picker row.
func (f Format) Row() values.Record {
	kind := "field"
	if len(f.refs) > 0 {
		kind = RefsKind
	}
	return values.NewRecord(values.Ref{Kind: FormatKind, ID: f.name}, values.Schema{Kind: FormatKind, Title: "Yank format"}, values.Map{
		"id": f.name, "title": f.label, "format": f.name, "preview": Preview(f.text, previewWidth),
		"text": f.text, "refs": f.Refs(), "valueKind": kind,
	}, nil, nil)
}
