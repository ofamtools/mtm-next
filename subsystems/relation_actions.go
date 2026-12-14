package subsystems

import (
	"fmt"
	"slices"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
)

// defaultRelationKind is the relation record.relate and its siblings use
// when no relation argument names another.
const defaultRelationKind = "related"

// relationKindChoices lists the relation kinds the kind picker offers and what
// each says about the target, with the default first so Enter confirms it.
var relationKindChoices = []struct{ kind, description string }{
	{defaultRelationKind, "Goes together with the target"},
	{"track", "Tracks progress on the target"},
	{"plan", "Is planned in the target"},
	{"about", "Is about the target"},
	{"depends_on", "Needs the target first"},
	{"blocks", "Holds up the target"},
	{"belongs_to", "Is part of the target"},
	{"implements", "Carries out the target"},
	{"member", "Has the target as a member"},
}

const relationKindChoiceKind = "relation-kind"

func (p *Prototype) registerRelationSteps(steps map[string]func(values.RunState, values.Args) values.RunState) {
	steps["record.relate"] = p.stepRecordRelate
	steps["record.unrelate"] = p.stepRecordUnrelate
	steps["record.relation.toggle"] = p.stepRecordRelationToggle
	steps["record.pickRelate"] = p.stepRecordPickRelate
	steps["pane.pickTask"] = p.stepPanePickTask
}

// relationEnds reads the from (default: the subject), to and relation
// arguments shared by every relation verb.
func (p *Prototype) relationEnds(rs values.RunState, args values.Args) (values.Record, values.Ref, string, error) {
	from, err := p.relationFrom(rs, args)
	if err != nil {
		return values.Record{}, values.Ref{}, "", err
	}
	to, ok := args.Ref("to")
	if rec, isRec := args["to"].(values.Record); isRec {
		to, ok = rec.Ref(), true
	}
	if !ok || to.IsZero() {
		return values.Record{}, values.Ref{}, "", fmt.Errorf("choose a record to relate %s to", from.Ref())
	}
	relation := strings.TrimSpace(args.String("relation", ""))
	if relation == "" {
		relation = defaultRelationKind
	}
	return from, to, relation, nil
}

func (p *Prototype) relationFrom(rs values.RunState, args values.Args) (values.Record, error) {
	if args["from"] != nil {
		return p.readStepRecord(args, "from")
	}
	subject, _ := rs.Value("$subject")
	return p.readStepRecord(values.Args{"from": subject}, "from")
}

func (p *Prototype) stepRecordRelate(rs values.RunState, args values.Args) values.RunState {
	from, to, relation, err := p.relationEnds(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	return p.applyRelation(rs, args, from, to, relation, true)
}

func (p *Prototype) stepRecordUnrelate(rs values.RunState, args values.Args) values.RunState {
	from, to, relation, err := p.relationEnds(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	return p.applyRelation(rs, args, from, to, relation, false)
}

func (p *Prototype) stepRecordRelationToggle(rs values.RunState, args values.Args) values.RunState {
	from, to, relation, err := p.relationEnds(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	switch state := args.String("state", "toggle"); state {
	case "on":
		return p.applyRelation(rs, args, from, to, relation, true)
	case "off":
		return p.applyRelation(rs, args, from, to, relation, false)
	case "toggle", "":
		return p.applyRelation(rs, args, from, to, relation, !relationExists(from, relation, to))
	default:
		return rs.Fail(fmt.Errorf("record.relation.toggle: state %q is not on, off or toggle", state))
	}
}

// relationExists reads the stored edges, so targets of any noun count even
// when the graph reader cannot load them; Related covers other readers.
func relationExists(from values.Record, relation string, to values.Ref) bool {
	if edges, err := from.Relations(); err == nil && edges != nil {
		return slices.ContainsFunc(edges, func(edge values.RelativeRelation) bool {
			return edge.Direction == "outgoing" && edge.Kind == relation && edge.Target == to
		})
	}
	return slices.ContainsFunc(from.Related(relation).Items(), func(rec values.Record) bool {
		return rec.Ref() == to
	})
}

// applyRelation writes one edge, refreshes the live screen and reports it.
func (p *Prototype) applyRelation(rs values.RunState, args values.Args, from values.Record, to values.Ref, relation string, on bool) values.RunState {
	write, verb := from.Relate, "Related"
	if !on {
		write, verb = from.Unrelate, "Unrelated"
	}
	saved, err := write(relation, to)
	if err != nil {
		return rs.Fail(err)
	}
	screen := rs.Screen()
	if args.Bool("replacePicker", false) && screen.Top().Z() > 0 {
		screen = screen.Pop()
	}
	rev := saved.Rev()
	if rev == 0 {
		rev = p.reader.Rev()
	}
	if len(screen.Layers()) > 0 {
		refreshed, err := screen.AtRev(rev).RefreshTop()
		if err != nil {
			return rs.Fail(err)
		}
		screen = refreshed
	}
	message := fmt.Sprintf("%s %s —[%s]→ %s", verb, from.Ref(), relation, to)
	return rs.WithScreen(screen.Notify(values.Toast{Message: message, Tone: "success"})).WithValue("", to)
}

// stepRecordPickRelate picks the target record, then relates with
// relate.defaultKind or asks for the relation kind. The nested layout drills
// through one list; relate.pickerLayout or a picker argument names another page.
func (p *Prototype) stepRecordPickRelate(rs values.RunState, args values.Args) values.RunState {
	from, err := p.relationFrom(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	title := "Relate " + from.HumanTitle()
	kinds := p.kindsFrom(from.Kind())
	if view := p.recordPickerPage(args, "relate.pickerLayout"); view != "" {
		return p.openRecordPicker(rs, view, values.Map{"title": title, "kinds": kinds}, func(state values.RunState, to values.Record) values.RunState {
			if p.settings.String("relate.defaultKind", "") != "" {
				return p.relateDefault(state, from, to)
			}
			state = state.WithScreen(state.Screen().Pop())
			level := relationKindLevel(from, to)
			level.Crumb = title + " › " + level.Crumb
			return state.OpenNested(p.UI(), level)
		})
	}
	return rs.OpenNested(p.UI(), values.NounRecordLevels(p.reader, title, kinds, args.Bool("includeArchived", false), values.NestedLevel{
		HasChildren: func(values.Record) bool { return p.settings.String("relate.defaultKind", "") == "" },
		Children:    func(to values.Record) (values.NestedLevel, error) { return relationKindLevel(from, to), nil },
		Choose: func(state values.RunState, to values.Record) values.RunState {
			return p.relateDefault(state, from, to)
		},
	}))
}

func (p *Prototype) relateDefault(rs values.RunState, from, to values.Record) values.RunState {
	return rs.Invoke(values.Command{Verb: "record.relate", Args: values.Args{
		"from": from.Ref(), "to": to.Ref(), "relation": p.settings.String("relate.defaultKind", ""), "replacePicker": true,
	}})
}

// relationKindLevel lists the relation kinds; its last row opens the shared
// inline input for any other kind.
func relationKindLevel(from, to values.Record) values.NestedLevel {
	rows := make([]values.Record, 0, len(relationKindChoices)+1)
	for _, choice := range relationKindChoices {
		rows = append(rows, relationKindRow(choice.kind, choice.kind, choice.description, false))
	}
	rows = append(rows, relationKindRow("custom", "Custom relation kind...", "Type any other kind", true))
	return values.NestedLevel{
		Crumb: to.HumanTitle() + " › Relation kind",
		Route: values.Route{View: "modal.picker", Params: values.Map{"items": values.NewRecordSet(rows, nil)}},
		Choose: func(state values.RunState, picked values.Record) values.RunState {
			args := values.Args{"from": from.Ref(), "to": to.Ref(), "replacePicker": true}
			if custom, _ := picked.Field("custom").AsBool(); custom {
				args["label"], args["submitVerb"], args["submitField"] = "Relation kind", "record.relate", "relation"
				return state.Invoke(values.Command{Verb: "input.open", Args: args})
			}
			args["relation"] = picked.Ref().ID
			return state.Invoke(values.Command{Verb: "record.relate", Args: args})
		},
	}
}

func relationKindRow(id, title, description string, custom bool) values.Record {
	ref := values.Ref{Kind: relationKindChoiceKind, ID: id}
	return values.NewRecord(ref, values.Schema{}, values.Map{"id": id, "title": title, "description": description, "custom": custom}, nil, nil)
}
