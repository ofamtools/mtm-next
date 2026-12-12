package subsystems

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
)

func isContainer(value any) bool {
	switch value.(type) {
	case values.Map, []any, []string:
		return true
	}
	return false
}

func nestedFields(value any) []values.Field {
	switch v := value.(type) {
	case values.Map:
		return values.NewRecord(values.Ref{}, values.Schema{}, v, nil, nil).Fields()
	case []string:
		rows := make([]values.Field, len(v))
		for i, item := range v {
			rows[i] = values.Field{Name: strconv.Itoa(i), Value: item, Kind: values.FieldText}
		}
		return rows
	case []any:
		rows := make([]values.Field, len(v))
		for i, item := range v {
			name := strconv.Itoa(i)
			rows[i] = values.NewRecord(values.Ref{}, values.Schema{}, values.Map{name: item}, nil, nil).Field(name)
		}
		return rows
	}
	return nil
}

func (d designer) rows() []values.Field {
	if d.current.Ref().IsZero() {
		rows := make([]values.Field, len(d.choices))
		for i, r := range d.choices {
			ref := r.Ref()
			rows[i] = values.Field{Name: ref.ID, Kind: values.FieldRef, Value: ref}
		}
		return rows
	}
	rows := d.current.Fields()
	for _, step := range d.path {
		idx := slices.IndexFunc(rows, func(f values.Field) bool { return f.Name == step })
		if idx < 0 {
			return nil
		}
		rows = nestedFields(rows[idx].Value)
	}
	return rows
}

func (d *designer) selected(name string) (values.Field, bool) {
	if d.current.Ref().IsZero() {
		return values.Field{}, false
	}
	rows := d.rows()
	if name != "" {
		d.cursor = slices.IndexFunc(rows, func(f values.Field) bool { return f.Name == name })
	}
	if d.cursor < 0 || d.cursor >= len(rows) {
		return values.Field{}, false
	}
	return rows[d.cursor], true
}

func (d *designer) set(f values.Field, value any) error {
	rec := d.current
	path := append(slices.Clone(d.path), f.Name)
	raw := values.CopyJSONMap(rec.Raw())
	var node any = raw
	for i, key := range path {
		last := i == len(path)-1
		switch v := node.(type) {
		case values.Map:
			if last {
				v[key] = value
			}
			node = v[key]
		case []any:
			idx, e := strconv.Atoi(key)
			if e != nil || idx < 0 || idx >= len(v) {
				return fmt.Errorf("unknown entry %s", key)
			}
			if last {
				v[idx] = value
			}
			node = v[idx]
		case []string:
			idx, e := strconv.Atoi(key)
			if e != nil || idx < 0 || idx >= len(v) {
				return fmt.Errorf("unknown entry %s", key)
			}
			v[idx] = fmt.Sprint(value)
		default:
			return fmt.Errorf("unknown path %v", path)
		}
	}
	d.sandbox = d.sandbox.edit(rec, values.Map{path[0]: raw[path[0]]})
	d.current = d.sandbox.project(rec)
	return nil
}

func (d designer) markdown(height int) string {
	var out strings.Builder
	for i, tab := range d.tabs {
		if i == d.active {
			fmt.Fprintf(&out, "**[%s]** ", tab.Title)
		} else {
			fmt.Fprintf(&out, "%s ", tab.Title)
		}
	}
	fmt.Fprintf(&out, "\n\nSandbox **%d/%d**", d.sandbox.applied, len(d.sandbox.history))
	if d.frame != 0 {
		fmt.Fprintf(&out, " · frame #%d", d.frame)
	}
	if d.pinned {
		fmt.Fprintf(&out, " · pinned %s", d.preview)
	}
	if d.notice != "" {
		fmt.Fprintf(&out, "\n\n%s", d.notice)
	}
	out.WriteString("\n\n")
	if !d.current.Ref().IsZero() {
		fmt.Fprintf(&out, "`%s` %s\n\n", d.current.Ref(), strings.Join(d.path, " › "))
	}
	out.WriteString("```\n")
	switch d.panel {
	case "diff":
		out.WriteString(d.window(d.sandbox.diff(), height))
	case "json":
		raw, _ := json.MarshalIndent(d.current.Raw(), "", "  ")
		out.WriteString(d.window(string(raw), height))
	default:
		rows := d.rows()
		if len(rows) == 0 {
			out.WriteString("No entries")
		}
		start := max(0, min(d.cursor-height/2, len(rows)-height))
		for i := start; i < min(start+height, len(rows)); i++ {
			mark := " "
			if d.cursor == i {
				mark = "›"
			}
			f := rows[i]
			if d.current.Ref().IsZero() {
				rec := d.choices[i]
				labels := d.tabs[d.active].Labels
				label := rec.Title()
				if len(labels) > 0 {
					parts := make([]string, len(labels))
					for j, key := range labels {
						parts[j] = rec.Field(key).DisplayText()
					}
					label = strings.Join(parts, " · ")
				}
				fmt.Fprintf(&out, "%s %s · %s\n", mark, label, rec.Ref().ID)
				continue
			}
			display := f.DisplayText()
			if isContainer(f.Value) {
				display = fmt.Sprintf("› %d entries", len(nestedFields(f.Value)))
			}
			fmt.Fprintf(&out, "%s %-14s %s\n", mark, f.Name, strings.ReplaceAll(display, "\n", " "))
		}
		if len(rows) > 0 {
			fmt.Fprintf(&out, "%d / %d", d.cursor+1, len(rows))
		}
	}
	out.WriteString("\n```\n\n")
	var hints []string
	for _, rule := range d.source.catalog.Reader().ForNoun("region").Bindings("designer") {
		if rule.Mode == "designer" && len(rule.Keys) > 0 {
			hints = append(hints, strings.Join(rule.Keys, " ")+" "+rule.Hint)
		}
	}
	out.WriteString(strings.Join(hints, " · "))
	return out.String()
}

func (d designer) window(text string, height int) string {
	lines := strings.Split(text, "\n")
	start := min(d.offset, max(0, len(lines)-height))
	return strings.Join(lines[start:min(len(lines), start+height)], "\n")
}
