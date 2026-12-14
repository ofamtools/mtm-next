package subsystems

import (
	"fmt"
	"strings"

	"ofam.dev/mtm-next/subsystems/clipboard"
	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/values"
)

func (p *Prototype) stepQuickAdd(rs values.RunState, _ values.Args) values.RunState {
	scope := rs.Screen().Top().Page().WorkspaceScope()
	if scope.IsZero() {
		if ref := rs.Screen().ActiveRoute().Ref; ref != nil && (ref.Kind == "task" || ref.Kind == "project") {
			scope = *ref
		}
	}
	if scope.IsZero() {
		scope = projectScopeRef(p.settings)
	}
	route := values.Route{View: "quick_add", Params: values.Map{"knownKinds": p.records.SchemaKinds(), "scope": scope.String()}}
	page, err := p.openPageForScreen(route)
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithScreen(rs.Screen().Push(page))
}

func (p *Prototype) stepQuickAddSubmit(rs values.RunState, args values.Args) values.RunState {
	text := args.String("text", "")
	if v, ok := rs.Value("input"); ok {
		text, _ = v.(string)
	}
	if text == "" {
		_, region := rs.Screen().Top().Page().FocusedLeaf()
		if input, ok := region.Input(); ok {
			text = input.Value()
		}
	}
	parsed := values.ParseQuickAdd(text, p.records.SchemaKinds(), p.settings.String("quickAdd.defaultKind", "note"), p.settings.Bool("quickAdd.autoDetectPaste", true))
	if strings.TrimSpace(parsed.CleanBody) == "" {
		return rs.Fail(fmt.Errorf("enter content to add"))
	}
	schema, ok := p.reader.Schema(parsed.Kind)
	if !ok {
		return rs.Fail(fmt.Errorf("unknown noun %q", parsed.Kind))
	}
	rec, err := p.records.CreateWithOptions(records.CreateSpec{Kind: parsed.Kind, Fields: values.QuickAddFields(parsed, schema)})
	if err != nil {
		return rs.Fail(err)
	}
	for _, title := range parsed.Tags {
		matches, err := p.reader.Query(values.QuerySpec{Kind: "tag", Where: values.Map{"title": title}})
		if err != nil {
			return rs.Fail(err)
		}
		var tag values.Record
		if rows := matches.Items(); len(rows) > 0 {
			tag = rows[0]
		} else {
			tag, err = p.records.CreateWithOptions(records.CreateSpec{Kind: "tag", Fields: values.Map{"title": title}})
			if err != nil {
				return rs.Fail(err)
			}
		}
		if _, err := p.records.RelateEdge(rec.Ref(), "tag", tag.Ref(), ""); err != nil {
			return rs.Fail(err)
		}
	}
	if scope, ok := values.Args(rs.Screen().ActiveRoute().Params).Ref("scope"); ok {
		if _, err := p.records.RelateEdge(rec.Ref(), scope.Kind, scope, ""); err != nil {
			return rs.Fail(err)
		}
	}
	message := "Created " + parsed.Kind + ": " + rec.Title()
	for _, tag := range parsed.Tags {
		message += " #" + tag
	}
	return notify(rs.WithScreen(rs.Screen().Pop()).WithValue("", rec), message, "success")
}

func (p *Prototype) quickAddLinkURL(rs values.RunState, args values.Args) (string, error) {
	if ref, ok := args.Ref("ref"); ok {
		rec, err := p.reader.Load(ref)
		if err != nil {
			return "", err
		}
		return rec.Field("url").DisplayText(), nil
	}
	_, region := rs.Screen().Top().Page().FocusedLeaf()
	rec, ok := region.Selected()
	if !ok {
		return "", fmt.Errorf("select a link")
	}
	return rec.Field("url").DisplayText(), nil
}

func (p *Prototype) stepLinkOpen(rs values.RunState, args values.Args) values.RunState {
	target, err := p.quickAddLinkURL(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	if target == "" {
		return rs.Fail(fmt.Errorf("link has no URL"))
	}
	return rs.Invoke(values.Command{Verb: "filesystem.handleFile", Args: values.Args{"uri": target}})
}

func (p *Prototype) stepLinkYank(rs values.RunState, args values.Args) values.RunState {
	target, err := p.quickAddLinkURL(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	if target == "" {
		return rs.Fail(fmt.Errorf("link has no URL"))
	}
	copied, err := p.clipboard.Copy(clipboard.NewValue(clipboard.ValueSpec{Text: target, Kind: "url"}))
	if err != nil {
		return rs.Fail(err)
	}
	if !copied {
		return rs.Fail(fmt.Errorf("clipboard did not accept URL"))
	}
	return notify(rs, "Copied "+target, "success")
}
