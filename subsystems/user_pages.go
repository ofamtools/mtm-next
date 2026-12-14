package subsystems

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/values"
)

func (p *Prototype) registerUserPageSteps(steps map[string]func(values.RunState, values.Args) values.RunState) {
	steps["userpage.create"] = p.stepCreateUserPage
	steps["userpage.blockTypes"] = p.stepUserPageBlockTypes
	steps["userpage.changeBlocks"] = p.stepChangeUserPageBlocks
	steps["userpage.addSubPage"] = p.stepAddUserSubPage
	steps["userpage.subPageChoices"] = p.stepUserSubPageChoices
	steps["userpage.navigate"] = p.stepNavigateUserPage
}

type userPageTarget struct {
	record   values.Record
	route    values.Route
	regionID string
	field    string
	sections []values.PageSection
	index    int
	visible  bool
}

func (p *Prototype) userPageTarget(rs values.RunState, args values.Args) (userPageTarget, error) {
	page, region := rs.Screen().Top().Page().FocusedLeaf()
	ref, hasRef := args.Ref("ref")
	if !hasRef {
		ref = page.Record().Ref()
	}
	if ref.IsZero() {
		return userPageTarget{}, fmt.Errorf("open a page or supply a record reference")
	}
	rec, err := p.reader.Load(ref)
	if err != nil {
		return userPageTarget{}, err
	}
	params := values.Args(region.ViewParams())
	field := args.String("field", params.String("sectionsField", "subPages"))
	target := userPageTarget{record: rec, route: page.Route(), regionID: region.ID(), field: field}
	target.visible = page.Record().Ref() == ref && params.String("sectionsField", "") == field
	if _, ok := rec.Schema().FieldDef(field); !ok && rec.Field(field).Value == nil {
		return target, fmt.Errorf("%s has no %s property", ref, field)
	}
	target.sections, err = values.DecodePageSections(rec.Field(field).Value)
	if err != nil {
		return target, err
	}
	name := args.String("subPage", "")
	if target.visible && name == "" {
		name = values.Args(target.route.Params).String("subPage", "")
		if values.IndexPageSection(target.sections, name) < 0 {
			name = ""
		}
	}
	target.index = values.IndexPageSection(target.sections, name)
	if name != "" && target.index < 0 {
		return target, fmt.Errorf("sub-page %q was not found", name)
	}
	return target, nil
}

func (p *Prototype) stepCreateUserPage(rs values.RunState, args values.Args) values.RunState {
	title := strings.TrimSpace(args.String("title", ""))
	if title == "" {
		return rs.Invoke(values.Command{Verb: "input.open", Args: values.Args{
			"label": "New page", "submitVerb": "userpage.create", "submitField": "title", "skipBlank": true,
			"kind": args.String("kind", "ui.page"),
		}})
	}
	fields := values.Map{"title": title, "subPages": []values.PageSection{values.NewPageSection("main", title)}}
	created := p.stepDataCreate(rs, values.Args{
		"kind": args.String("kind", "ui.page"), "id": args.String("id", ""), "fields": fields,
	})
	if created.Err() != nil || rs.Screen().Top().Page().Loader() == nil {
		return created
	}
	out, _ := created.Value("$prev")
	result, _ := out.(values.Map)
	return created.Invoke(values.Command{Verb: "route.open", Args: values.Args{"ref": result["ref"], "topTab": true}}).WithValue("", out)
}

func (p *Prototype) stepUserPageBlockTypes(rs values.RunState, args values.Args) values.RunState {
	prefix := args.String("prefix", "")
	templates, err := p.reader.Query(values.QuerySpec{Kind: "template", SortBy: "title"})
	if err != nil {
		return rs.Fail(err)
	}
	var choices []values.Record
	for _, rec := range templates.Items() {
		if name, ok := strings.CutPrefix(rec.Ref().ID, prefix); ok && name != "" {
			choices = append(choices, regionPickerChoice(name, rec.Title(), "", false))
		}
	}
	return rs.WithValue("", values.NewRecordSet(choices, nil))
}

func (p *Prototype) stepChangeUserPageBlocks(rs values.RunState, args values.Args) values.RunState {
	target, err := p.userPageTarget(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	if target.index < 0 {
		return rs.Fail(fmt.Errorf("create a sub-page first"))
	}
	section := target.sections[target.index]
	blocks := section.Blocks()
	op := args.String("operation", "")
	index := args.Int("index", -1)
	if op != "add" && args["index"] == nil {
		return p.pickUserPageBlock(rs, target, blocks, args)
	}
	if op != "add" && (index < 0 || index >= len(blocks)) {
		return rs.Fail(fmt.Errorf("block index %d is outside this section", index))
	}
	if op == "edit" && args["text"] == nil && args["block"] == nil && args["params"] == nil && args["json"] == nil {
		return p.editUserPageBlock(rs, target, blocks[index], index)
	}
	switch op {
	case "add":
		block, err := p.newUserPageBlock(args)
		if err != nil {
			return rs.Fail(err)
		}
		index = args.Int("index", len(blocks))
		if index < 0 || index > len(blocks) {
			return rs.Fail(fmt.Errorf("block index %d is outside this section", index))
		}
		blocks = slices.Insert(blocks, index, block)
	case "edit":
		if raw, ok := args["json"].(string); ok {
			var block values.Map
			if err := json.Unmarshal([]byte(raw), &block); err != nil {
				return rs.Fail(err)
			}
			if values.Args(block).String("kind", "") == "" {
				return rs.Fail(fmt.Errorf("block must be a ViewNode object with a kind"))
			}
			blocks[index] = block
		} else if block, ok := argumentMap(args["block"]); ok {
			blocks[index] = block
		} else {
			block, _ := argumentMap(blocks[index])
			if block == nil {
				return rs.Fail(fmt.Errorf("block %d must be a ViewNode object", index))
			}
			block = maps.Clone(block)
			props, _ := argumentMap(block["props"])
			props = maps.Clone(props)
			if props == nil {
				props = values.Map{}
			}
			updateUserPageBlockProps(props, args)
			block["props"] = props
			blocks[index] = block
		}
	case "move":
		to := args.Int("to", index+args.Int("dir", 0))
		if to < 0 || to >= len(blocks) || to == index {
			return rs
		}
		block := blocks[index]
		blocks = slices.Insert(slices.Delete(blocks, index, index+1), to, block)
	case "delete":
		blocks = slices.Delete(blocks, index, index+1)
	default:
		return rs.Fail(fmt.Errorf("unknown block operation %q", op))
	}
	target.sections[target.index] = section.WithBlocks(blocks)
	return p.saveUserPageSections(rs, target, "")
}

func (p *Prototype) newUserPageBlock(args values.Args) (any, error) {
	if block, ok := argumentMap(args["block"]); ok {
		return block, nil
	}
	name := args.String("type", "")
	if name == "" {
		return nil, fmt.Errorf("a block type is required")
	}
	ref := values.Ref{Kind: "template", ID: args.String("prefix", "") + name}
	if _, err := p.reader.Load(ref); err != nil {
		return nil, err
	}
	props := values.Map{"templateRef": ref.ID}
	updateUserPageBlockProps(props, args)
	return values.Map{"kind": "template", "props": props}, nil
}

func updateUserPageBlockProps(props values.Map, args values.Args) {
	if params, ok := argumentMap(args["params"]); ok {
		maps.Copy(props, params)
	}
	if args["text"] != nil {
		props["text"] = args.String("text", "")
	}
}

func (p *Prototype) pickUserPageBlock(rs values.RunState, target userPageTarget, blocks []any, args values.Args) values.RunState {
	var choices []values.Record
	for index, block := range blocks {
		item, _ := argumentMap(block)
		props, _ := argumentMap(item["props"])
		kind := values.Args(props).String("templateRef", values.Args(item).String("kind", "Block"))
		kind = strings.TrimPrefix(kind, args.String("prefix", ""))
		text := values.Args(props).String("text", "")
		text, _, _ = strings.Cut(text, "\n")
		choices = append(choices, regionPickerChoice(strconv.Itoa(index), fmt.Sprintf("%d. %s", index+1, kind), text, false))
	}
	if len(choices) == 0 {
		return rs
	}
	params := values.Map{"title": "Choose block", "items": values.NewRecordSet(choices, nil)}
	return p.openRecordPicker(rs, "modal.picker", params, func(state values.RunState, row values.Record) values.RunState {
		index, err := strconv.Atoi(row.Ref().ID)
		if err != nil {
			return state.Fail(err)
		}
		next := maps.Clone(args)
		next["index"], next["ref"] = index, target.record.Ref()
		next["subPage"] = target.sections[target.index].Slug()
		return state.WithScreen(state.Screen().Pop()).Invoke(values.Command{Verb: "userpage.changeBlocks", Args: next})
	})
}

func (p *Prototype) editUserPageBlock(rs values.RunState, target userPageTarget, raw any, index int) values.RunState {
	initial, err := json.MarshalIndent(raw, "", "  ")
	if err != nil {
		return rs.Fail(err)
	}
	return rs.Invoke(values.Command{Verb: "input.open", Args: values.Args{
		"label": "Edit block properties (JSON)", "submitVerb": "userpage.editBlock", "submitField": "json",
		"initial": string(initial), "lineBreaks": true,
		"ref": target.record.Ref(), "index": index, "subPage": target.sections[target.index].Slug(),
	}})
}

func (p *Prototype) stepAddUserSubPage(rs values.RunState, args values.Args) values.RunState {
	if !p.settings.Bool("pages.presentationMode", true) {
		return rs
	}
	target, err := p.userPageTarget(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	title := strings.TrimSpace(args.String("title", ""))
	if title == "" {
		return rs.Invoke(values.Command{Verb: "input.open", Args: values.Args{
			"label": "New sub-page", "submitVerb": "userpage.addSubPage", "submitField": "title", "skipBlank": true,
			"ref": target.record.Ref(), "slug": args.String("slug", ""),
		}})
	}
	slug := strings.TrimSpace(args.String("slug", ""))
	if slug == "" {
		slug = strings.Join(strings.Fields(strings.ToLower(title)), "-")
	}
	if values.IndexPageSection(target.sections, slug) >= 0 {
		return rs.Fail(fmt.Errorf("sub-page %q already exists", slug))
	}
	target.sections = append(target.sections, values.NewPageSection(slug, title))
	return p.saveUserPageSections(rs, target, slug)
}

func (p *Prototype) saveUserPageSections(rs values.RunState, target userPageTarget, slug string) values.RunState {
	revision, _ := target.record.Field("changeSetNumber").Value.(int64)
	saved, err := p.records.PatchWithOptions(records.PatchSpec{
		Ref: target.record.Ref(), Fields: values.Map{target.field: target.sections},
		IfRevision: revision,
		ActorID:    callActorID(rs, nil),
	})
	if err != nil {
		return rs.Fail(err)
	}
	rs = rs.WithValue("", mcpRecord(saved))
	if target.visible {
		return p.reloadUserPage(rs, target, slug, values.Args(target.route.Params).Bool("presenting", false))
	}
	return rs
}

func (p *Prototype) stepUserSubPageChoices(rs values.RunState, args values.Args) values.RunState {
	if !p.settings.Bool("pages.presentationMode", true) {
		return rs.WithValue("", values.Map{"enabled": false})
	}
	target, err := p.userPageTarget(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	var choices []values.Record
	for i, section := range target.sections {
		choices = append(choices, regionPickerChoice(section.Slug(), section.Title(), section.Slug(), i == target.index))
	}
	return rs.WithValue("", values.Map{"enabled": len(choices) > 0, "items": values.NewRecordSet(choices, nil)})
}

func (p *Prototype) stepNavigateUserPage(rs values.RunState, args values.Args) values.RunState {
	if !p.settings.Bool("pages.presentationMode", true) {
		return rs
	}
	target, err := p.userPageTarget(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	if target.index < 0 {
		return rs
	}
	presenting := values.Args(target.route.Params).Bool("presenting", false)
	index := target.index
	switch {
	case args.Bool("toggle", false):
		presenting = !presenting
	case args["name"] != nil:
		name := args.String("name", "")
		index = values.IndexPageSection(target.sections, name)
		if index < 0 {
			return rs.Fail(fmt.Errorf("sub-page %q was not found", name))
		}
	default:
		if !presenting {
			return rs
		}
		index = min(max(0, index+args.Int("dir", 0)), len(target.sections)-1)
	}
	slug := target.sections[index].Slug()
	if target.visible {
		return p.reloadUserPage(rs, target, slug, presenting)
	}
	return rs.Invoke(values.Command{Verb: "route.open", Args: values.Args{
		"ref": target.record.Ref(), "subPage": slug, "presenting": presenting,
	}})
}

func (p *Prototype) reloadUserPage(rs values.RunState, target userPageTarget, slug string, presenting bool) values.RunState {
	route := target.route
	route.Params = maps.Clone(route.Params)
	if route.Params == nil {
		route.Params = values.Map{}
	}
	if slug != "" {
		route.Params["subPage"] = slug
	}
	route.Params["presenting"] = presenting
	screen, err := rs.Screen().ReloadRegionRoute(target.regionID, route)
	return rs.WithScreen(screen).Fail(err)
}
