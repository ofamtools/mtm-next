package subsystems

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/values"
)

const (
	defaultRefListRegister = "default"
	refListRegisterSetting = "navigation.refListRegister"
)

func (p *Prototype) registerRefListSteps(steps map[string]func(values.RunState, values.Args) values.RunState) {
	steps["reflist.add"] = p.stepRefListAdd
	steps["reflist.remove"] = p.stepRefListRemove
	steps["reflist.clear"] = p.stepRefListClear
	steps["reflist.next"] = p.stepRefListNext
	steps["reflist.prev"] = p.stepRefListPrev
	steps["reflist.use"] = p.stepRefListUse
	steps["reflist.pick"] = p.stepRefListPick
}

func (p *Prototype) refListRegister(args values.Args) string {
	if name := args.String("reg", args.String("char", "")); name != "" {
		return name
	}
	return p.settings.String(refListRegisterSetting, defaultRefListRegister)
}

func validRefListRegister(name string) bool {
	return name == defaultRefListRegister || len([]rune(name)) == 1 && strings.TrimSpace(name) != ""
}

func (p *Prototype) loadRefList(name string) (values.Record, values.RefListRing, error) {
	if !validRefListRegister(name) {
		return values.Record{}, values.RefListRing{}, fmt.Errorf("register name must be one character or %q", defaultRefListRegister)
	}
	rec, err := p.records.Load(registerRef(name))
	if errors.Is(err, data.ErrNotFound) {
		return values.Record{}, values.RefListRing{}, nil
	}
	return rec, values.NewRefListRing(rec), err
}

func (p *Prototype) saveRefList(rs values.RunState, name string, rec values.Record, list values.RefListRing) values.RunState {
	props := list.Properties()
	if rec.Ref().IsZero() {
		props["id"], props["name"] = registerRef(name).ID, name
		if _, err := p.records.Create(registerKind, props); err != nil {
			return rs.Fail(err)
		}
	} else if _, err := rec.Patch(props); err != nil {
		return rs.Fail(err)
	}
	return rs.WithScreen(rs.Screen().AtRev(p.reader.Rev())).WithValue("", list.Current)
}

func refListSubject(rs values.RunState, args values.Args) (values.Ref, bool) {
	if args["ref"] != nil {
		return args.Ref("ref")
	}
	if subject, ok := rs.Value("$subject"); ok {
		if ref, found := (values.Args{"ref": subject}).Ref("ref"); found {
			return ref, true
		}
	}
	page, region := rs.Screen().Top().Page().FocusedLeaf()
	if record, ok := region.Selected(); ok {
		return record.Ref(), true
	}
	if route := page.Route(); route.Ref != nil {
		return *route.Ref, true
	}
	return values.Ref{}, false
}

func (p *Prototype) editRefList(rs values.RunState, args values.Args, edit func(values.RefListRing) values.RefListRing) values.RunState {
	p.refListMu.Lock()
	defer p.refListMu.Unlock()
	name := p.refListRegister(args)
	rec, list, err := p.loadRefList(name)
	if err != nil {
		return rs.Fail(err)
	}
	next := edit(list)
	if slices.Equal(list.Refs, next.Refs) && list.Current == next.Current {
		return rs
	}
	return p.saveRefList(rs, name, rec, next)
}

func (p *Prototype) stepRefListAdd(rs values.RunState, args values.Args) values.RunState {
	ref, ok := refListSubject(rs, args)
	if !ok {
		return rs.Fail(fmt.Errorf("reflist.add: select a record or supply ref"))
	}
	return p.editRefList(rs, args, func(list values.RefListRing) values.RefListRing { return list.Add(ref) })
}

func (p *Prototype) stepRefListRemove(rs values.RunState, args values.Args) values.RunState {
	ref, ok := refListSubject(rs, args)
	if !ok {
		return rs.Fail(fmt.Errorf("reflist.remove: select a record or supply ref"))
	}
	return p.editRefList(rs, args, func(list values.RefListRing) values.RefListRing { return list.Remove(ref) })
}

func (p *Prototype) stepRefListClear(rs values.RunState, args values.Args) values.RunState {
	return p.editRefList(rs, args, func(values.RefListRing) values.RefListRing { return values.RefListRing{} })
}

func (p *Prototype) stepRefListNext(rs values.RunState, args values.Args) values.RunState {
	return p.stepRefList(rs, args, 1)
}

func (p *Prototype) stepRefListPrev(rs values.RunState, args values.Args) values.RunState {
	return p.stepRefList(rs, args, -1)
}

func (p *Prototype) stepRefList(rs values.RunState, args values.Args, direction int) values.RunState {
	p.refListMu.Lock()
	defer p.refListMu.Unlock()
	name := p.refListRegister(args)
	rec, list, err := p.loadRefList(name)
	if err != nil {
		return rs.Fail(err)
	}
	if len(list.Refs) == 0 {
		return rs.WithScreen(rs.Screen().Notify(values.Toast{Message: "Ref list " + name + " is empty"}))
	}
	// Keep missing refs editable on the register and move past them when
	// cycling. Commit the cursor only after the route opens.
	for range len(list.Refs) {
		list, _ = list.Step(direction)
		opened := p.stepRouteOpen(rs, values.Args{"ref": list.Current})
		if errors.Is(opened.Err(), data.ErrNotFound) {
			continue
		}
		if opened.Err() != nil {
			return opened
		}
		if _, err := rec.Set("cycleCurrent", list.Current.String()); err != nil {
			return rs.Fail(err)
		}
		return opened.WithScreen(opened.Screen().AtRev(p.reader.Rev())).WithValue("", list.Current)
	}
	return rs.WithScreen(rs.Screen().Notify(values.Toast{Message: "Ref list " + name + " has no available records"}))
}

func (p *Prototype) stepRefListUse(rs values.RunState, args values.Args) values.RunState {
	name := p.refListRegister(args)
	if !validRefListRegister(name) {
		return rs.Fail(fmt.Errorf("register name must be one character or %q", defaultRefListRegister))
	}
	setting, err := p.config.Load(values.Ref{Kind: "setting", ID: refListRegisterSetting})
	if err != nil {
		return rs.Fail(err)
	}
	if _, err := setting.Set("value", name); err != nil {
		return rs.Fail(err)
	}
	return rs.WithScreen(rs.Screen().Notify(values.Toast{Message: "Ref list " + name})).WithValue("", name)
}

func (p *Prototype) stepRefListPick(rs values.RunState, _ values.Args) values.RunState {
	set, err := p.records.Reader().Query(values.QuerySpec{Kind: registerKind})
	if err != nil {
		return rs.Fail(err)
	}
	active := p.refListRegister(nil)
	counts := map[string]int{defaultRefListRegister: 0, active: 0}
	for _, rec := range set.Items() {
		if rec.Raw()["cycleRefs"] != nil {
			counts[registerName(rec.Ref())] = len(values.NewRefListRing(rec).Refs)
		}
	}
	rows := make([]values.Record, 0, len(counts))
	for name, count := range counts {
		description := fmt.Sprintf("%d refs", count)
		if name == active {
			description += " · active"
		}
		rows = append(rows, values.NewRecord(registerRef(name), values.Schema{}, values.Map{
			"title": name, "description": description,
		}, nil, nil))
	}
	items := values.NewRecordSet(rows, nil).SortBy("title", false)
	return p.openRecordPicker(rs, "modal.picker", values.Map{"title": "Choose ref list", "items": items}, func(state values.RunState, row values.Record) values.RunState {
		return state.WithScreen(state.Screen().Pop()).Invoke(values.Command{Verb: "reflist.use", Args: values.Args{"reg": registerName(row.Ref())}})
	})
}
