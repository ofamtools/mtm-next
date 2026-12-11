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

// relationKindChoices lists the relation kinds the kind picker offers, with
// the default first so Enter confirms it in one keypress.
var relationKindChoices = []string{
	defaultRelationKind, "track", "plan", "about", "depends_on", "blocks",
	"belongs_to", "implements", "member",
}

const relationKindChoiceKind = "relation-kind"

func (p *Prototype) registerRelationSteps(steps map[string]func(values.RunState, values.Args) values.RunState) {
	steps["record.relate"] = p.stepRecordRelate
	steps["record.unrelate"] = p.stepRecordUnrelate
	steps["record.relation.toggle"] = p.stepRecordRelationToggle
	steps["record.pickRelate"] = p.stepRecordPickRelate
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

// stepRecordPickRelate opens the shared record picker for the target, then
// relates with relate.defaultKind or asks for the relation kind.
func (p *Prototype) stepRecordPickRelate(rs values.RunState, args values.Args) values.RunState {
	from, err := p.relationFrom(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	kinds := slices.DeleteFunc(p.explorerKinds(), func(kind string) bool { return kind == from.Kind() })
	if !slices.Contains(kinds, "noun") && from.Kind() != "noun" {
		kinds = append(kinds, "noun")
	}
	page, err := p.UI().Open(values.Route{View: args.String("picker", "crossref_picker"), Params: values.Map{
		"title": "Relate " + from.Ref().String() + " to…",
		"kinds": append([]string{from.Kind()}, kinds...),
	}})
	if err != nil {
		return rs.Fail(err)
	}
	page = page.UpdateRegion(page.FocusID(), func(region values.Region) values.Region {
		return region.WithSelection(func(state values.RunState, picked values.Record) values.RunState {
			state = state.WithScreen(state.Screen().Pop())
			return p.relatePicked(state, from, picked.Ref())
		})
	})
	return rs.WithScreen(rs.Screen().Push(page))
}

func (p *Prototype) relatePicked(rs values.RunState, from values.Record, to values.Ref) values.RunState {
	if kind := strings.TrimSpace(p.settings.String("relate.defaultKind", "")); kind != "" {
		return rs.Invoke(values.Command{Verb: "record.relate", Args: values.Args{"from": from.Ref(), "to": to, "relation": kind}})
	}
	return p.pickRelationKind(rs, from, to)
}

// pickRelationKind asks for the relation kind in the shared modal picker;
// its last row opens the shared inline input for any other kind.
func (p *Prototype) pickRelationKind(rs values.RunState, from values.Record, to values.Ref) values.RunState {
	rows := make([]values.Record, 0, len(relationKindChoices)+1)
	for _, kind := range relationKindChoices {
		rows = append(rows, relationKindRow(kind, kind, false))
	}
	rows = append(rows, relationKindRow("custom", "Custom relation kind...", true))
	page, err := p.openPageForScreen(values.Route{View: "modal.picker", Params: values.Map{
		"title": fmt.Sprintf("Relation kind: %s → %s", from.Ref(), to),
		"items": values.NewRecordSet(rows, nil),
	}})
	if err != nil {
		return rs.Fail(err)
	}
	page = page.UpdateRegion(page.FocusID(), func(region values.Region) values.Region {
		return region.WithSelection(func(state values.RunState, picked values.Record) values.RunState {
			if custom, _ := picked.Field("custom").AsBool(); custom {
				return state.Invoke(values.Command{Verb: "input.open", Args: values.Args{
					"label": "Relation kind", "submitVerb": "record.relate", "submitField": "relation",
					"from": from.Ref(), "to": to, "replacePicker": true,
				}})
			}
			return state.Invoke(values.Command{Verb: "record.relate", Args: values.Args{
				"from": from.Ref(), "to": to, "relation": picked.Ref().ID, "replacePicker": true,
			}})
		})
	})
	return rs.WithScreen(rs.Screen().Push(page))
}

func relationKindRow(id, title string, custom bool) values.Record {
	ref := values.Ref{Kind: relationKindChoiceKind, ID: id}
	return values.NewRecord(ref, values.Schema{}, values.Map{"id": id, "title": title, "custom": custom}, nil, nil)
}
