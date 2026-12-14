package subsystems

import (
	"fmt"
	"maps"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
)

func (p *Prototype) stepRecordRouteChoices(rs values.RunState, args values.Args) values.RunState {
	record, err := p.readStepRecord(args, "record")
	if err != nil {
		return rs.Fail(err)
	}
	choices, err := p.config.RecordActions(record, p.settings)
	return withActionResult(rs, choices, err)
}

func (p *Prototype) stepRunRecordAction(rs values.RunState, args values.Args) values.RunState {
	record, err := p.readStepRecord(args, "record")
	if err != nil {
		return rs.Fail(err)
	}
	choices, err := p.config.RecordActions(record, p.settings)
	if err != nil {
		return rs.Fail(err)
	}
	name := args.String("name", "")
	for _, choice := range choices.Items() {
		if choice.Field("name").DisplayText() == name {
			return rs.Invoke(values.Command{
				Verb: choice.Field("command").DisplayText(),
				Args: values.Args{"subject": record},
			})
		}
	}
	return rs.Fail(fmt.Errorf("record.runAction: no action named %q for %s", name, record.Ref()))
}

func (p *Prototype) stepUIPick(rs values.RunState, a values.Args) values.RunState {
	items := a["items"]
	if prepend, ok := a["prependItems"].([]any); ok && len(prepend) > 0 {
		var rows []values.Record
		for i, raw := range prepend {
			fields, ok := raw.(map[string]any)
			if !ok {
				return rs.Fail(fmt.Errorf("ui.pick: prependItems must contain property objects"))
			}
			ref := values.Ref{Kind: values.Args(fields).String("kind", "choice"), ID: values.Args(fields).String("id", fmt.Sprint(i))}
			rows = append(rows, values.NewRecord(ref, values.Schema{}, fields, nil, nil))
		}
		switch set := items.(type) {
		case values.RecordSet:
			rows = append(rows, set.Items()...)
		case []values.Record:
			rows = append(rows, set...)
		}
		items = values.NewRecordSet(rows, nil)
	}
	view := a.String("page", "modal.picker")
	if view == "" {
		view = "modal.picker"
	}
	route, err := p.resolveRouteArg(rs, values.Args{
		"view": view, "items": items, "title": a["title"], "params": a["params"],
	})
	if err != nil {
		return rs.Fail(err)
	}
	top := rs.Screen().Top()
	if top.Z() > 0 && top.Page().Route().Key() == route.Key() {
		return rs
	}
	page, err := p.openPageForScreen(route)
	if err != nil {
		return rs.Fail(err)
	}
	if onPick := a.String("onPick", ""); onPick != "" {
		tmpl, hasArgs := pickArgsTemplate(a["onPickArgs"])
		page = page.UpdateRegion(page.FocusID(), func(region values.Region) values.Region {
			return region.WithSelection(func(state values.RunState, picked values.Record) values.RunState {
				state = state.WithScreen(state.Screen().Pop())
				verb, _ := resolvePickString(onPick, picked).(string)
				if verb == "" {
					return state
				}
				return state.Invoke(values.Command{
					Verb: verb,
					Args: resolveOnPickArgs(tmpl, hasArgs, picked),
				})
			})
		})
	}
	return rs.WithScreen(rs.Screen().Push(page))
}

func pickArgsTemplate(raw any) (values.Args, bool) {
	switch m := raw.(type) {
	case values.Args:
		if m == nil {
			return nil, false
		}
		return maps.Clone(m), true
	case values.Map:
		if m == nil {
			return nil, false
		}
		return maps.Clone(values.Args(m)), true
	}
	return nil, false
}

func resolveOnPickArgs(tmpl values.Args, hasArgs bool, picked values.Record) values.Args {
	if !hasArgs {
		return values.Args{"ref": picked.Ref()}
	}
	out := make(values.Args, len(tmpl))
	for k, v := range tmpl {
		out[k] = resolvePickValue(v, picked)
	}
	return out
}

func resolvePickValue(v any, picked values.Record) any {
	switch val := v.(type) {
	case string:
		return resolvePickString(val, picked)
	case values.Args:
		out := make(values.Args, len(val))
		for k, item := range val {
			out[k] = resolvePickValue(item, picked)
		}
		return out
	case values.Map:
		out := make(values.Map, len(val))
		for k, item := range val {
			out[k] = resolvePickValue(item, picked)
		}
		return out
	case []any:
		out := make([]any, len(val))
		for i, item := range val {
			out[i] = resolvePickValue(item, picked)
		}
		return out
	}
	return v
}

func resolvePickString(s string, picked values.Record) any {
	if s == "$picked" {
		return picked.Ref()
	}
	if s == "$picked.ref" {
		return picked.Ref().String()
	}
	if field, ok := strings.CutPrefix(s, "$picked."); ok && field != "" && !strings.ContainsAny(field, " \t\n") {
		return resolvePickedField(picked, field)
	}
	if strings.Contains(s, "$picked") {
		return interpolatePicked(s, picked)
	}
	return s
}

func resolvePickedField(picked values.Record, field string) any {
	f := picked.Field(field)
	if f.Value != nil {
		return f.Value
	}
	switch field {
	case "id":
		return picked.Ref().ID
	case "kind":
		return picked.Ref().Kind
	case "title":
		return picked.Title()
	}
	return f.DisplayText()
}

func interpolatePicked(s string, picked values.Record) string {
	var b strings.Builder
	for len(s) > 0 {
		idx := strings.Index(s, "$picked")
		if idx < 0 {
			b.WriteString(s)
			break
		}
		b.WriteString(s[:idx])
		rest := s[idx+len("$picked"):]
		if !strings.HasPrefix(rest, ".") {
			b.WriteString(picked.Ref().String())
			s = rest
			continue
		}
		afterDot := rest[1:]
		end := 0
		for end < len(afterDot) && isPickIdentChar(afterDot[end]) {
			end++
		}
		if end == 0 {
			b.WriteString(picked.Ref().String())
			s = rest
			continue
		}
		field := afterDot[:end]
		if field == "ref" {
			b.WriteString(picked.Ref().String())
		} else {
			b.WriteString(fmt.Sprint(resolvePickedField(picked, field)))
		}
		s = afterDot[end:]
	}
	return b.String()
}

func isPickIdentChar(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_'
}
