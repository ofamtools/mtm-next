package subsystems

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
)

func (p *Prototype) registerPageTemplateSteps(steps map[string]func(values.RunState, values.Args) values.RunState) {
	steps["page.openAsTab"] = p.stepOpenPageAs("route.open", values.Args{"exactPage": true, "topTab": true})
	steps["page.openAsOverlay"] = p.stepOpenPageAs("route.push", values.Args{"exactPage": true})
	steps["page.entryContainer"] = p.stepPageEntryContainer
	steps["page.installFromTemplate"] = p.stepInstallPageTemplate
	steps["page.editTemplateArguments"] = p.stepEditTemplateArguments
	steps["record.jsonMarkdown"] = p.stepRecordJSONMarkdown
}

// stepOpenPageAs opens the one page definition the caller named, in verb's
// container; container fixes the route arguments that keep it exactly there.
func (p *Prototype) stepOpenPageAs(verb string, container values.Args) func(values.RunState, values.Args) values.RunState {
	return func(rs values.RunState, args values.Args) values.RunState {
		page, err := p.pageDefinition(args, "page")
		if err != nil {
			return rs.Fail(err)
		}
		routeArgs := maps.Clone(container)
		routeArgs["view"] = page.Ref().ID
		if ref, ok := args.Ref("ref"); ok {
			routeArgs["ref"] = ref
		} else if args["ref"] != nil {
			return rs.Fail(fmt.Errorf("invalid route record %v", args["ref"]))
		}
		if args["params"] != nil {
			params, ok := argumentMap(args["params"])
			if !ok {
				return rs.Fail(fmt.Errorf("route params must be an object"))
			}
			routeArgs["params"] = params
		}
		return rs.Invoke(values.Command{Verb: verb, Args: routeArgs})
	}
}

func (p *Prototype) stepPageEntryContainer(rs values.RunState, args values.Args) values.RunState {
	page, err := p.pageDefinition(args, "page")
	if err != nil {
		return rs.Fail(err)
	}
	switch container := page.Field("defaultContainer").DisplayText(); container {
	case "tab", "overlay":
		return rs.WithValue("", container)
	default:
		return rs.WithValue("", "entry")
	}
}

func (p *Prototype) pageDefinition(args values.Args, key string) (values.Record, error) {
	ref, ok := args.Ref(key)
	if !ok {
		ref = values.Ref{Kind: "page", ID: args.String(key, "")}
	}
	if ref.Kind != "page" || strings.TrimSpace(ref.ID) == "" {
		return values.Record{}, fmt.Errorf("%s must identify a page", key)
	}
	return p.config.Load(ref)
}

func (p *Prototype) stepRecordJSONMarkdown(rs values.RunState, args values.Args) values.RunState {
	rec, err := p.readStepRecord(args, "record")
	if err != nil {
		return rs.Fail(err)
	}
	encoded, err := json.MarshalIndent(rec.Raw(), "", "  ")
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", "```json\n"+string(encoded)+"\n```")
}

func (p *Prototype) stepInstallPageTemplate(rs values.RunState, args values.Args) values.RunState {
	template, err := p.pageDefinition(args, "template")
	if err != nil {
		return rs.Fail(err)
	}
	id := strings.TrimSpace(args.String("id", ""))
	title := strings.TrimSpace(args.String("title", ""))
	container := args.String("container", "")
	if id == "" || title == "" {
		return rs.Fail(fmt.Errorf("page id and title are required"))
	}
	if container != "tab" && container != "overlay" {
		return rs.Fail(fmt.Errorf("container must be tab or overlay"))
	}
	fields, err := bindPageTemplate(template, args["slots"])
	if err != nil {
		return rs.Fail(err)
	}
	fields["id"], fields["title"] = id, title
	delete(fields, "titleFrom")
	fields["defaultContainer"], fields["live"] = container, true
	page, err := p.config.Create("page", fields)
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", page)
}

// bindPageTemplate retains every property on the template, including properties
// an installed extension added to the same page schema.
func bindPageTemplate(template values.Record, rawBindings any) (values.Map, error) {
	cfg, err := values.DecodePageConfig(template)
	if err != nil {
		return nil, err
	}
	fields := values.CopyJSONMap(template.Raw())
	rawRegions, _ := fields["regions"].([]any)
	if len(rawRegions) == 0 {
		return nil, fmt.Errorf("page %s has no regions", cfg.ID)
	}
	regions := make(map[string]values.Map, len(cfg.Regions))
	for i, region := range cfg.Regions {
		raw, ok := rawRegions[i].(values.Map)
		if !ok {
			return nil, fmt.Errorf("page %s region %d must be an object", cfg.ID, i+1)
		}
		if region.ID == "" {
			continue
		}
		if _, exists := regions[region.ID]; exists {
			return nil, fmt.Errorf("page %s repeats region %q", cfg.ID, region.ID)
		}
		regions[region.ID] = raw
	}
	slots := make(map[string]values.PageSlotConfig, len(cfg.Slots))
	for _, slot := range cfg.Slots {
		if slot.ID == "" || regions[slot.Region] == nil {
			return nil, fmt.Errorf("invalid slot %q referencing region %q on page %s", slot.ID, slot.Region, cfg.ID)
		}
		if _, exists := slots[slot.ID]; exists {
			return nil, fmt.Errorf("page %s repeats slot %q", cfg.ID, slot.ID)
		}
		slots[slot.ID] = slot
	}
	bindings, ok := argumentMap(rawBindings)
	if rawBindings != nil && !ok {
		return nil, fmt.Errorf("slots must be an object keyed by slot id")
	}
	for _, id := range slices.Sorted(maps.Keys(bindings)) {
		slot, exists := slots[id]
		if !exists {
			return nil, fmt.Errorf("page %s has no slot %q", cfg.ID, id)
		}
		changes, ok := argumentMap(bindings[id])
		if !ok {
			return nil, fmt.Errorf("slot %q binding must be an object", id)
		}
		if err := bindPageRegion(regions, slot, changes); err != nil {
			return nil, fmt.Errorf("bind slot %q: %w", id, err)
		}
	}
	if err := validatePageFollows(regions); err != nil {
		return nil, err
	}
	return fields, nil
}

func bindPageRegion(regions map[string]values.Map, slot values.PageSlotConfig, changes values.Map) error {
	region := regions[slot.Region]
	source, _ := region["source"].(values.Map)
	if from, ok := changes["from"].(string); ok {
		if err := validateSlotSource(slot, from); err != nil {
			return err
		}
		if from != values.Args(source).String("from", "") {
			source = nil
		}
	}
	if kind, ok := changes["kind"].(string); ok && kind != values.Args(source).String("kind", "") {
		if _, supplied := changes["where"]; !supplied {
			delete(source, "where")
		}
	}
	for _, key := range slices.Sorted(maps.Keys(changes)) {
		value := changes[key]
		switch key {
		case "where":
			if value != nil {
				where, ok := argumentMap(value)
				if !ok {
					return fmt.Errorf("where must be an object")
				}
				value = where
			}
		case "kind", "from", "sortBy", "groupBy", "follows", "viewKey":
			if _, ok := value.(string); !ok {
				return fmt.Errorf("%s must be text", key)
			}
		default:
			return fmt.Errorf("unknown binding property %q", key)
		}
		switch key {
		case "follows":
			region[key] = value
		case "viewKey":
			region[key] = value
			delete(region, "viewKeySetting")
			delete(region, "viewKeyFrom")
		default:
			if source == nil {
				source = values.Map{}
				region["source"] = source
			}
			source[key] = value
		}
	}
	return nil
}

func validateSlotSource(slot values.PageSlotConfig, from string) error {
	switch from {
	case values.SourceNone:
		return nil
	case values.SourceRelated, values.SourceQuery, values.SourceRecord, values.SourceNouns,
		values.SourceKinds, values.SourceItems, values.SourceProperty, values.SourcePages:
		if len(slot.Accepts) == 0 || slices.Contains(slot.Accepts, from) {
			return nil
		}
		return fmt.Errorf("source %q is outside the declared sources %s", from, strings.Join(slot.Accepts, ", "))
	default:
		return fmt.Errorf("unknown source %q", from)
	}
}

func validatePageFollows(regions map[string]values.Map) error {
	done := make(map[string]bool, len(regions))
	for _, id := range slices.Sorted(maps.Keys(regions)) {
		seen := map[string]bool{}
		for next := id; next != "" && !done[next]; {
			if seen[next] {
				return fmt.Errorf("region %q is part of a follows cycle", next)
			}
			region, exists := regions[next]
			if !exists {
				return fmt.Errorf("region %q follows a missing region %q", id, next)
			}
			seen[next] = true
			next = values.Args(region).String("follows", "")
		}
		maps.Copy(done, seen)
	}
	return nil
}

func (p *Prototype) stepEditTemplateArguments(rs values.RunState, args values.Args) values.RunState {
	template, err := p.pageDefinition(args, "template")
	if err != nil {
		return rs.Fail(err)
	}
	cfg, err := values.DecodePageConfig(template)
	if err != nil {
		return rs.Fail(err)
	}
	container := cfg.DefaultContainer
	if container == "" {
		container = "tab"
	}
	slots := make(values.Map, len(cfg.Slots))
	for _, slot := range cfg.Slots {
		slots[slot.ID] = values.Map{}
	}
	draft, err := json.Marshal(values.Map{"id": "", "title": cfg.Title, "container": container, "slots": slots})
	if err != nil {
		return rs.Fail(err)
	}
	page, err := p.ui.Open(template.Route(args.String("view", "")))
	if err != nil {
		return rs.Fail(err)
	}
	input := values.NewTextInput(page.FocusID()+"/input", args.String("label", ""), string(draft), "insert",
		func(state values.RunState, text string) values.RunState {
			return p.submitPageTemplate(state, template.Ref(), text)
		},
		func(state values.RunState) values.RunState { return state.WithScreen(state.Screen().Pop()) },
	)
	page = page.UpdateRegion(page.FocusID(), func(region values.Region) values.Region { return region.WithInput(input) })
	return rs.WithScreen(rs.Screen().Push(page))
}

func (p *Prototype) submitPageTemplate(rs values.RunState, template values.Ref, text string) values.RunState {
	var args values.Args
	if err := json.Unmarshal([]byte(text), &args); err != nil || args == nil {
		return rs.Fail(fmt.Errorf("enter template arguments as a JSON object"))
	}
	args["template"] = template
	rs = p.stepInstallPageTemplate(rs, args)
	if rs.Err() != nil {
		return rs
	}
	return rs.WithScreen(rs.Screen().Pop().Notify(values.Toast{
		Message: "Installed " + args.String("id", ""), Tone: "success",
	}))
}
