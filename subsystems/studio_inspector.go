package subsystems

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
)

func (d *designer) handleTestVerb(p *Prototype, a values.Args, size values.Size) error {
	target := d.current
	if ref, ok := a.Ref("definition"); ok {
		loaded, e := d.sandbox.Load(ref)
		if e != nil {
			return e
		}
		target = loaded
	} else if verbID := strings.TrimSpace(a.String("verb", "")); verbID != "" {
		loaded, e := d.sandbox.Load(values.Ref{Kind: "verb", ID: verbID})
		if e != nil {
			return e
		}
		target = loaded
	}
	if target.Kind() != "verb" {
		return fmt.Errorf("select a verb definition to dry-run")
	}
	res := p.dryRunVerb(d, target, a, size)
	d.lastDryRun = &res
	if !d.pinned {
		d.preview = target.Ref()
	}
	if res.err != "" {
		d.notice, d.noticeTone = fmt.Sprintf("Dry-run %s failed: %s", res.verbID, res.err), "error"
	} else {
		d.notice, d.noticeTone = fmt.Sprintf("Dry-run %s: %d steps (0 live side effects)", res.verbID, len(res.steps)), "success"
	}
	return nil
}

func (d *designer) handleRebind(a values.Args) error {
	target := d.current
	if ref, ok := a.Ref("definition"); ok {
		loaded, e := d.sandbox.Load(ref)
		if e != nil {
			return e
		}
		target = loaded
	}
	if target.Kind() != "binding" {
		return fmt.Errorf("select a binding definition to rebind")
	}
	rawVal, ok := a["value"]
	if !ok {
		rawVal = a["keys"]
	}
	keys := parseKeyListArg(rawVal)
	if len(keys) == 0 {
		return fmt.Errorf("rebind requires at least one key")
	}
	patch := values.Map{"keys": keys, "unbind": false}
	if verb := strings.TrimSpace(a.String("verb", "")); verb != "" {
		patch["verb"] = verb
	}
	if mode, ok := a["mode"].(string); ok {
		patch["mode"] = mode
	}
	saved, e := d.sandbox.Patch(target.Ref(), patch)
	if e != nil {
		return e
	}
	d.current = saved.Record()
	d.lastProbe = nil
	if sev, lbl := d.sandbox.BindingConflictSeverity(d.current.Ref()); lbl != "" {
		d.notice = fmt.Sprintf("Rebound to %s · %s", strings.Join(keys, " "), lbl)
		if sev == "reserved" || sev == "collision" || sev == "error" {
			d.noticeTone = "error"
		} else {
			d.noticeTone = "warning"
		}
	} else {
		d.notice, d.noticeTone = fmt.Sprintf("Rebound to %s · clean", strings.Join(keys, " ")), "success"
	}
	return nil
}

func (d *designer) handleToggleUnbind(a values.Args) error {
	target := d.current
	if ref, ok := a.Ref("definition"); ok {
		loaded, e := d.sandbox.Load(ref)
		if e != nil {
			return e
		}
		target = loaded
	}
	if target.Kind() != "binding" {
		return fmt.Errorf("select a binding definition to toggle unbind")
	}
	cur, _ := target.Field("unbind").AsBool()
	saved, e := d.sandbox.Patch(target.Ref(), values.Map{"unbind": !cur})
	if e != nil {
		return e
	}
	d.current = saved.Record()
	d.lastProbe = nil
	_ = d.sandbox.ConflictMap()
	if !cur {
		d.notice, d.noticeTone = "Binding marked unbound", "warning"
	} else {
		d.notice, d.noticeTone = "Binding re-enabled", "success"
	}
	return nil
}

func starterFieldsForKind(kind, id, title string) values.Map {
	fields := values.Map{}
	if id != "" {
		fields[idFieldForKind(kind)] = id
	}
	if title != "" {
		fields["title"] = title
	}
	switch kind {
	case "page":
		if _, ok := fields["title"]; !ok {
			fields["title"] = "New Page"
		}
		fields["regions"] = []any{}
	case "view":
		if _, ok := fields["title"]; !ok {
			fields["title"] = "New View"
		}
		fields["templateRef"] = "record.title"
	case "view.scope":
		if _, ok := fields["title"]; !ok {
			fields["title"] = "New Scope"
		}
		fields["source"] = values.Map{"from": "query", "kind": "task"}
	case "template":
		if _, ok := fields["title"]; !ok {
			fields["title"] = "New Template"
		}
		fields["root"] = values.Map{"leaf": "{{title}}"}
	case "verb":
		nounKind := "task"
		if prefix, _, cut := strings.Cut(id, "."); cut && prefix != "" {
			nounKind = prefix
		}
		fields["nounKind"], fields["description"], fields["composedOf"] = nounKind, "Custom composed verb", []any{}
	case "binding":
		fields["nounKind"], fields["mode"], fields["keys"], fields["verb"], fields["hint"] = "*", "normal", []string{}, "", "Custom binding"
	case "noun":
		if _, ok := fields["title"]; !ok {
			fields["title"] = cmp.Or(id, "Custom Noun")
		}
		fields["plural"] = fields["title"].(string) + "s"
		fields["defaultColumns"] = []string{"title", "status"}
		fields["fields"] = []any{
			values.Map{"name": "title", "label": "Title", "kind": "text"},
			values.Map{"name": "status", "label": "Status", "kind": "choice", "choices": []any{"open", "done"}},
		}
	}
	return fields
}

func parseKeyListArg(raw any) []string {
	switch v := raw.(type) {
	case []string:
		return slices.Clone(v)
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s := strings.TrimSpace(fmt.Sprint(item)); s != "" {
				out = append(out, s)
			}
		}
		return out
	case string:
		trimmed := strings.TrimSpace(v)
		if trimmed == "" {
			return nil
		}
		if strings.HasPrefix(trimmed, "[") {
			var list []string
			if err := json.Unmarshal([]byte(trimmed), &list); err == nil {
				return list
			}
		}
		return strings.Fields(trimmed)
	}
	return nil
}

// --- Legacy markdown inspector fallback (only used while designer.json has viewKey:"markdown") ---

func isContainerValue(value any) bool {
	switch value.(type) {
	case values.Map, []any, []string:
		return true
	}
	return false
}

func nestedFieldRows(value any) []values.Field {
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
		rows = nestedFieldRows(rows[idx].Value)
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

func (d *designer) setFieldValue(f values.Field, value any) error {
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
	d.sandbox.edit(rec, values.Map{path[0]: raw[path[0]]})
	d.current = d.sandbox.project(rec)
	return nil
}

func (d designer) legacyInspectorMarkdown(height int) string {
	var out strings.Builder
	for i, tab := range d.tabs {
		if i == d.active {
			fmt.Fprintf(&out, "**[%s]** ", tab.Title)
		} else {
			fmt.Fprintf(&out, "%s ", tab.Title)
		}
	}
	applied, total := d.sandbox.HistoryPos()
	fmt.Fprintf(&out, "\n\nSandbox **%d/%d**", applied, total)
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
		out.WriteString(d.windowText(d.sandbox.UnifiedDiff(values.Ref{}), height))
	case "code", "json":
		out.WriteString(d.windowText(losslessRecordJSON(d.current), height))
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
				label := rec.Title()
				if labels := d.tabs[d.active].Labels; len(labels) > 0 {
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
			if isContainerValue(f.Value) {
				display = fmt.Sprintf("› %d entries", len(nestedFieldRows(f.Value)))
			}
			fmt.Fprintf(&out, "%s %-14s %s\n", mark, f.Name, strings.ReplaceAll(display, "\n", " "))
		}
		if len(rows) > 0 {
			fmt.Fprintf(&out, "%d / %d", d.cursor+1, len(rows))
		}
	}
	out.WriteString("\n```")
	return out.String()
}

func (d designer) windowText(text string, height int) string {
	lines := strings.Split(text, "\n")
	start := min(d.offset, max(0, len(lines)-height))
	return strings.Join(lines[start:min(len(lines), start+height)], "\n")
}

// openStudioSamplePicker opens the generic reusable ui.pick record picker so the
// user picks a real record from the store rather than ever typing raw kind:id text.
func (p *Prototype) openStudioSamplePicker(rs values.RunState, d *designer) values.RunState {
	var rows []values.Record
	rows = append(rows, values.NewRecord(
		values.Ref{Kind: "choice", ID: "clear"},
		values.Schema{},
		values.Map{
			"id":          "clear",
			"title":       "Clear sample record (use default)",
			"description": "Reset preview to automatic sample selection",
			"value":       "",
		},
		nil, nil,
	))
	for _, kind := range []string{"task", "project", "lane", "note", "document", "command"} {
		set, err := d.sandbox.Query(values.QuerySpec{Kind: kind, Limit: 25})
		if err != nil {
			continue
		}
		for _, rec := range set.Items() {
			title := strings.TrimSpace(rec.Title())
			if title == "" {
				title = rec.Ref().ID
			}
			rows = append(rows, values.NewRecord(
				values.Ref{Kind: "choice", ID: rec.Ref().String()},
				values.Schema{},
				values.Map{
					"id":          rec.Ref().String(),
					"title":       fmt.Sprintf("[%s] %s", kind, title),
					"description": rec.Ref().String(),
					"value":       rec.Ref(),
				},
				nil, nil,
			))
		}
	}
	return rs.Invoke(values.Command{
		Verb: "ui.pick",
		Args: values.Args{
			"title":      "Pick Sample Record for Preview",
			"items":      values.NewRecordSet(rows, nil),
			"onPick":     "designer.subject",
			"onPickArgs": values.Map{"value": "$picked.value"},
		},
	})
}
