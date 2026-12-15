package subsystems

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"ofam.dev/mtm-next/subsystems/filesystem"
	"ofam.dev/mtm-next/subsystems/ui"
	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/mtm-next/subsystems/viewtree"
)

func (p *Prototype) registerMarkdownSteps(steps map[string]func(values.RunState, values.Args) values.RunState) {
	steps["markdown.toggleCheckbox"] = p.stepToggleMarkdownCheckbox
	steps["markdown.followLink"] = p.stepFollowMarkdownLink
	steps["ui.nodeActions"] = p.stepNodeActions
}

func (p *Prototype) stepToggleMarkdownCheckbox(rs values.RunState, args values.Args) values.RunState {
	path, index := args.String("path", ""), args.Int("index", 0)
	if path == "" {
		return rs.Fail(fmt.Errorf("markdown.toggleCheckbox requires a path"))
	}
	checked, err := ui.ToggleMarkdownCheckboxFile(path, args.String("baseDir", ""), index)
	if err != nil {
		return rs.Fail(err)
	}
	p.ui.InvalidateProjection()
	return rs.WithValue("", checked)
}

func (p *Prototype) stepFollowMarkdownLink(rs values.RunState, args values.Args) values.RunState {
	target := args.String("target", "")
	if target == "" {
		return rs.Fail(fmt.Errorf("markdown.followLink requires a target"))
	}
	_, region := rs.Screen().Top().Page().FocusedLeaf()
	if strings.HasPrefix(target, "#") && values.Args(region.ViewParams()).Bool("authoredBlocks", false) {
		return p.followPageAnchor(rs, target)
	}
	if ref, ok := values.ParseRef(target); ok {
		if _, known := p.reader.Schema(ref.Kind); known {
			follow := args.Bool("follow", true)
			verb := "route.open"
			if follow && rs.Screen().Top().Z() > 0 {
				verb = "route.push"
			}
			return rs.Invoke(values.Command{Verb: verb, Args: values.Args{"ref": ref, "replaceTab": follow}})
		}
	}
	handle := filesystem.HandleAt(target, args.String("baseDir", ""), "")
	if err := handle.Err(); err != nil {
		return rs.Fail(err)
	}
	return rs.Invoke(values.Command{Verb: "filesystem.handleFile", Args: values.Args{"uri": handle.URI()}})
}

func (p *Prototype) stepNodeActions(rs values.RunState, args values.Args) values.RunState {
	tree := p.ui.Project(rs.Screen())
	id := args.String("node", tree.FocusID())
	actions := tree.ActionsAt(id)
	if len(actions) == 0 {
		return rs
	}
	var cat values.Catalog
	if p.catalog != nil {
		cat = p.catalog.Open()
	}
	choices := make([]values.Record, 0, len(actions))
	commands := make(map[string]values.Command, len(actions))
	for i, action := range actions {
		id := strconv.Itoa(i)
		desc := nodeActionDescription(cat, action)
		choices = append(choices, regionPickerChoice(id, action.Label, desc, false))
		commands[id] = action.Command
	}
	params := values.Map{"title": "View actions", "items": values.NewRecordSet(choices, nil)}
	return p.openRecordPicker(rs, "modal.picker", params, func(pick values.RunState, row values.Record) values.RunState {
		command := commands[row.Ref().ID]
		return pick.WithScreen(pick.Screen().Pop()).Invoke(command)
	})
}

func nodeActionDescription(cat values.Catalog, action viewtree.Action) string {
	ctx := strings.TrimSpace(action.Context)
	if ctx != "" && !strings.EqualFold(ctx, strings.TrimSpace(action.Label)) {
		return ctx
	}
	if verb := strings.TrimSpace(action.Command.Verb); verb != "" {
		if spec, ok := cat.Verb(verb); ok {
			if desc := strings.TrimSpace(spec.Description); desc != "" {
				return desc
			}
		}
		return verb
	}
	return ctx
}

// followPageAnchor is shared by authored Markdown and the region Links scope.
func (p *Prototype) followPageAnchor(rs values.RunState, target string) values.RunState {
	name := strings.TrimPrefix(target, "#")
	if decoded, err := url.PathUnescape(name); err == nil {
		name = decoded
	}
	return rs.Invoke(values.Command{Verb: "userpage.gotoSubPage", Args: values.Args{"name": name}})
}
