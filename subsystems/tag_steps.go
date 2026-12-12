package subsystems

import (
	"fmt"
	"slices"
	"strings"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/values"
)

const tagPickerPage = "multi_picker"

func (p *Prototype) registerTagSteps(steps map[string]func(values.RunState, values.Args) values.RunState) {
	steps["record.tag"] = p.stepRecordTag
	steps["record.untag"] = p.stepRecordUntag
	steps["record.tag.toggle"] = p.stepRecordTagToggle
	steps["record.tag.pick"] = p.stepRecordTagPick
}

// actionTargets is what an action applies to: the ref argument (one record or
// a list), the page's record when on is "page", the checked rows, else the
// focused record.
func actionTargets(rs values.RunState, args values.Args) ([]values.Ref, error) {
	refs := refList(args["ref"])
	if ref, ok := args.Ref("ref"); ok && len(refs) == 0 {
		refs = []values.Ref{ref}
	}
	page, region := rs.Screen().Top().Page().FocusedLeaf()
	if len(refs) == 0 && args.String("on", "") == "page" {
		refs = []values.Ref{page.Record().Ref()}
		if at := page.Route().Ref; at != nil {
			refs[0] = *at
		}
	}
	if len(refs) == 0 {
		refs = region.Nav().CheckedRefs()
	}
	if len(refs) == 0 {
		_, _, target := pasteTarget(rs)
		refs = []values.Ref{target}
	}
	refs = slices.DeleteFunc(slices.Clone(refs), values.Ref.IsZero)
	if len(refs) == 0 {
		return nil, fmt.Errorf("select a record first")
	}
	return refs, nil
}

// ownerOrAgent names an agent that calls a verb; the owner's own writes keep
// the session's actor, whose changes undo takes back.
func ownerOrAgent(rs values.RunState, args values.Args) string {
	return args.String("by", rs.CallContext().AgentID)
}

func tagNames(args values.Args) []string {
	return data.SplitTagNames(strings.Join(append(args.Strings("tag"), args.String("tag", "")), ","))
}

func (p *Prototype) stepRecordTag(rs values.RunState, args values.Args) values.RunState {
	return p.retag(rs, args, tagNames(args), nil)
}

func (p *Prototype) stepRecordUntag(rs values.RunState, args values.Args) values.RunState {
	return p.retag(rs, args, nil, tagNames(args))
}

// stepRecordTagToggle takes off the tags every target carries and adds the rest.
func (p *Prototype) stepRecordTagToggle(rs values.RunState, args values.Args) values.RunState {
	refs, err := actionTargets(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	shared, err := p.sharedTags(refs)
	if err != nil {
		return rs.Fail(err)
	}
	var add, remove []string
	for _, tag := range tagNames(args) {
		if slices.Contains(shared, tag) {
			remove = append(remove, tag)
		} else {
			add = append(add, tag)
		}
	}
	return p.retag(rs, values.Args{"ref": refs}, add, remove)
}

func (p *Prototype) retag(rs values.RunState, args values.Args, add, remove []string) values.RunState {
	refs, err := actionTargets(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	if err := p.records.Retag(refs, add, remove, ownerOrAgent(rs, args)); err != nil {
		return rs.Fail(err)
	}
	var said []string
	for _, tag := range add {
		said = append(said, "+#"+tag)
	}
	for _, tag := range remove {
		said = append(said, "-#"+tag)
	}
	if args.Bool("quiet", false) {
		return rs
	}
	return p.refreshed(rs, fmt.Sprintf("Tags %s on %s", strings.Join(said, " "), p.namesOf(refs)))
}

// sharedTags is the tags every one of refs carries.
func (p *Prototype) sharedTags(refs []values.Ref) ([]string, error) {
	var shared []string
	for i, ref := range refs {
		rows, err := p.reader.Related(ref, data.RelTag)
		if err != nil {
			return nil, err
		}
		tags := make([]string, 0, len(rows))
		for _, row := range rows {
			if row.Kind() == data.KindTag && (i == 0 || slices.Contains(shared, row.Ref().ID)) {
				tags = append(tags, row.Ref().ID)
			}
		}
		shared = tags
	}
	return shared, nil
}

// stepRecordTagPick checks the tags to keep among all tags. Text that matches
// no tag, or several separated by commas, makes new ones.
func (p *Prototype) stepRecordTagPick(rs values.RunState, args values.Args) values.RunState {
	refs, err := actionTargets(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	shared, err := p.sharedTags(refs)
	if err != nil {
		return rs.Fail(err)
	}
	known, err := p.reader.Query(values.QuerySpec{Kind: data.KindTag, SortBy: "name"})
	if err != nil {
		return rs.Fail(err)
	}
	var rows []values.Map
	for _, tag := range known.Items() {
		rows = append(rows, values.Map{"title": tag.Ref().ID, "value": tag.Ref().ID, "selected": slices.Contains(shared, tag.Ref().ID)})
	}
	title := "Tags of " + p.namesOf(refs) + " (type a new one; commas separate several)"
	return values.OpenMultiPicker(rs, args.String("picker", tagPickerPage), title, rows, "", func(state values.RunState, checked []values.Record, typed string) values.RunState {
		state = state.WithScreen(state.Screen().Pop())
		add, remove := pickedTags(known.Items(), shared, checked, typed)
		if len(add)+len(remove) == 0 {
			return state
		}
		return p.retag(state, values.Args{"ref": refs}, add, remove)
	})
}

func pickedTags(known []values.Record, shared []string, checked []values.Record, typed string) (add, remove []string) {
	kept := map[string]bool{}
	for _, row := range checked {
		kept[row.Field("value").DisplayText()] = true
	}
	slug := data.NormalizeTagName(typed)
	matches := slices.ContainsFunc(known, func(tag values.Record) bool { return strings.Contains(tag.Ref().ID, slug) })
	if strings.Contains(typed, ",") || !matches {
		for _, tag := range data.SplitTagNames(typed) {
			kept[tag] = true
		}
	}
	for tag := range kept {
		if !slices.Contains(shared, tag) {
			add = append(add, tag)
		}
	}
	for _, tag := range shared {
		if !kept[tag] {
			remove = append(remove, tag)
		}
	}
	slices.Sort(add)
	return add, remove
}

// refreshed reads the top page again after a write and says what was done.
func (p *Prototype) refreshed(rs values.RunState, message string) values.RunState {
	screen := rs.Screen()
	if len(screen.Layers()) > 0 {
		fresh, err := screen.AtRev(p.reader.Rev()).ReloadTop()
		if err != nil {
			return rs.Fail(err)
		}
		screen = fresh
	}
	return notify(rs.WithScreen(screen), message, "success")
}

func (p *Prototype) namesOf(refs []values.Ref) string {
	if len(refs) != 1 {
		return fmt.Sprintf("%d records", len(refs))
	}
	if rec, err := p.reader.Load(refs[0]); err == nil {
		return rec.HumanTitle()
	}
	return refs[0].String()
}
