package subsystems

import (
	"fmt"
	"maps"
	"slices"

	"ofam.dev/mtm-next/subsystems/values"
)

// outlinePlacements names each paste placement as the outline planner does.
var outlinePlacements = map[string]string{"after": "below", "before": "above", "into": "child"}

// outlinePaste writes rows into the focused outline through the same planner
// the outline editor uses. The first row lands beside or inside the anchor,
// each further one below the row before it.
type outlinePaste struct {
	proto     *Prototype
	anchor    values.Record
	parent    string // the properties the planner decides
	order     string
	except    []string // properties a copy starts without
	inherit   []string // properties a new row takes from the anchor
	relations []string // relations a copy keeps
}

// place is where the next row goes.
type place struct {
	beside values.Ref
	at     string
}

// stepPasteOutline pastes into the focused outline: cut records move, yanked
// records are copied, and text becomes one row per line.
func (p *Prototype) stepPasteOutline(rs values.RunState, args values.Args) values.RunState {
	raw, _ := argumentMap(args["source"])
	source := values.Args(raw)
	_, region := rs.Screen().Top().Page().FocusedLeaf()
	outline, ok := region.Nav().Outline()
	if !ok {
		return rs.Fail(fmt.Errorf("paste.outline: the focused list is not an outline"))
	}
	at := outlinePlacements[args.String("placement", "after")]
	if at == "" {
		return rs.Fail(fmt.Errorf("paste.outline: placement must be after, before or into"))
	}
	anchor, _ := region.Selected()
	paste := outlinePaste{
		proto: p, anchor: anchor, parent: outline.ParentField(), order: outline.OrderField(),
		except: args.Strings("except"), inherit: args.Strings("inherit"), relations: args.Strings("relations"),
	}
	first := place{beside: anchor.Ref(), at: at}
	refs := slices.DeleteFunc(slices.Clone(refList(raw["refs"])), func(ref values.Ref) bool {
		return !anchor.Ref().IsZero() && ref.Kind != anchor.Kind()
	})
	var pasted []values.Ref
	switch cut := source.Bool("cut", false); {
	case len(refs) > 0 && cut:
		rs, pasted = paste.move(rs, refs, first)
	case len(refs) > 0:
		rs, pasted = paste.copyRecords(rs, refs, first)
	default:
		rs, pasted = paste.lines(rs, source.Strings("lines"), first)
	}
	if rs.Err() != nil {
		return rs
	}
	if len(pasted) == 0 {
		return rs.Fail(fmt.Errorf("nothing to paste"))
	}
	if name := source.String("register", ""); source.Bool("cut", false) && name != "" {
		// The rows are where they were cut to: pasting again copies them.
		held, err := p.storedRegister(name)
		if err == nil {
			err = p.setRegister(name, held.Copied())
		}
		if err != nil {
			return rs.Fail(err)
		}
	}
	// A filtered outline can leave the new row out; the paste still stands.
	if selected, _ := regionStep(rs, "page.selectRecord", values.Args{"ref": pasted[0]}); selected.Err() == nil {
		rs = selected
	}
	return rs.WithValue("", pasted)
}

// regionStep applies a live capability of the focused region or page and
// returns what it answered.
func regionStep(rs values.RunState, verb string, args values.Args) (values.RunState, any) {
	page, region := rs.Screen().Top().Page().FocusedLeaf()
	for _, capability := range slices.Concat(region.Capabilities(), page.Capabilities()) {
		if capability.Name == verb {
			rs = capability.Apply(rs, args)
			value, _ := rs.Value("$prev")
			return rs, value
		}
	}
	return rs.Fail(fmt.Errorf("%s is unavailable here", verb)), nil
}

// move puts refs at to. Every move is planned before the first is written, so
// a row that cannot go inside itself moves nothing.
func (o outlinePaste) move(rs values.RunState, refs []values.Ref, to place) (values.RunState, []values.Ref) {
	for _, ref := range refs {
		if planned, _ := o.planMove(rs, ref, to); planned.Err() != nil {
			return planned, nil
		}
	}
	for _, ref := range refs {
		next, plan := o.planMove(rs, ref, to)
		if next.Err() == nil {
			next = o.proto.stepRecordsPatchMany(next, values.Args{"patches": plan["patches"]})
		}
		if rs = next; rs.Err() != nil {
			return rs, nil
		}
		to = place{beside: ref, at: "below"}
	}
	return rs, refs
}

func (o outlinePaste) planMove(rs values.RunState, ref values.Ref, to place) (values.RunState, values.Map) {
	rec, err := o.proto.reader.Load(ref)
	if err != nil {
		return rs.Fail(err), nil
	}
	rs, planned := regionStep(rs, "collection.planMove", values.Args{
		"record": ref, "anchor": to.beside, "placement": to.at, "title": rec.Field("title").DisplayText(),
	})
	plan, _ := planned.(values.Map)
	return rs, plan
}

func (o outlinePaste) copyRecords(rs values.RunState, refs []values.Ref, to place) (values.RunState, []values.Ref) {
	var pasted []values.Ref
	for _, ref := range refs {
		source, err := o.proto.reader.Load(ref)
		if err != nil {
			return rs.Fail(err), nil
		}
		next, created := o.create(rs, source.Field("title").DisplayText(), o.copiedFields(source), to)
		if next.Err() != nil {
			return next, nil
		}
		if err := o.copyRelations(source, created); err != nil {
			return next.Fail(err), nil
		}
		rs, to = next, place{beside: created.Ref(), at: "below"}
		pasted = append(pasted, created.Ref())
	}
	return rs, pasted
}

func (o outlinePaste) lines(rs values.RunState, titles []string, to place) (values.RunState, []values.Ref) {
	var pasted []values.Ref
	for _, title := range titles {
		next, created := o.create(rs, title, nil, to)
		if next.Err() != nil {
			return next, nil
		}
		rs, to = next, place{beside: created.Ref(), at: "below"}
		pasted = append(pasted, created.Ref())
	}
	return rs, pasted
}

// create stores one row at to. The planner's own fields (parent, order and the
// collection's scope) win over the given ones.
func (o outlinePaste) create(rs values.RunState, title string, fields values.Map, to place) (values.RunState, values.Record) {
	args := values.Args{"placement": to.at, "title": title}
	if !to.beside.IsZero() {
		args["anchor"] = to.beside
	}
	rs, planned := regionStep(rs, "collection.planInsert", args)
	if rs.Err() != nil {
		return rs, values.Record{}
	}
	plan, _ := planned.(values.Map)
	row := values.Map{}
	for _, name := range o.inherit {
		if _, declared := o.anchor.Schema().FieldDef(name); declared && !o.anchor.Field(name).IsZero() {
			row[name] = o.anchor.Field(name).Value
		}
	}
	maps.Copy(row, fields)
	wanted, _ := plan["fields"].(values.Map)
	maps.Copy(row, wanted)
	rs = o.proto.stepRecordsCreate(rs, values.Args{"kind": plan["kind"], "fields": row, "patches": plan["patches"]})
	created, _ := rs.Value("$prev")
	rec, _ := created.(values.Record)
	return rs, rec
}

// copiedFields is every declared property of source a copy keeps.
func (o outlinePaste) copiedFields(source values.Record) values.Map {
	raw, fields := source.Raw(), values.Map{}
	for _, def := range source.Schema().Fields {
		if value := raw[def.Name]; value != nil && def.Name != o.parent && def.Name != o.order && !slices.Contains(o.except, def.Name) {
			fields[def.Name] = value
		}
	}
	return fields
}

func (o outlinePaste) copyRelations(source, created values.Record) error {
	edges, err := source.Relations()
	if err != nil {
		return err
	}
	for _, edge := range edges {
		if edge.Direction == "outgoing" && slices.Contains(o.relations, edge.Kind) {
			if _, err := created.Relate(edge.Kind, edge.Target); err != nil {
				return err
			}
		}
	}
	return nil
}
