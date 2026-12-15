package subsystems

import (
	"cmp"
	"fmt"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
)

func (p *Prototype) nounBehaviorRows(subject values.Ref, schema bool) (values.RecordSet, error) {
	rec, err := p.behaviorSubject(subject, schema)
	if err != nil {
		return values.RecordSet{}, err
	}
	resolved, err := p.config.Behaviors(subject, rec, schema, p.settings)
	if err != nil {
		return values.RecordSet{}, err
	}

	const kind = "nounExplorer.behavior"
	rowSchema, _ := p.reader.Schema(kind)
	rows := make([]values.Record, 0, len(resolved))
	for _, row := range resolved {
		target := row.Effective.Ref()
		if !row.Disabled.Ref().IsZero() {
			target = row.Disabled.Ref()
		}
		effective, defaultTarget := behaviorTarget(row.Effective), behaviorTarget(row.Default)
		diff := "same as default"
		if effective != defaultTarget {
			diff = fmt.Sprintf("was %s; now %s", defaultTarget, effective)
		}
		props := values.Map{
			"title": row.Slot, "slot": row.Slot, "origin": row.Origin,
			"effective": effective, "diffFromDefault": diff, "scope": row.Scope,
			"subjectRef": subject.String(), "schema": schema,
			"enabled": row.Disabled.Ref().IsZero() && !row.Effective.Ref().IsZero(),
		}
		if !target.IsZero() {
			props["targetRef"] = target.String()
		}
		rows = append(rows, values.NewRecord(values.Ref{Kind: kind, ID: row.Slot}, rowSchema, props, nil, nil))
	}
	return values.NewRecordSet(rows, p.reader), nil
}

func behaviorTarget(entry values.Record) string {
	raw := values.Args(entry.Raw())
	return cmp.Or(strings.TrimPrefix(raw.String("verb", ""), "verb:"), raw.String("pageTemplate", ""), "—")
}

func (p *Prototype) behaviorSubject(subject values.Ref, schema bool) (values.Record, error) {
	if schema {
		declaration, _ := p.reader.Schema(subject.ID)
		declaration.Kind = subject.ID
		return values.NewRecord(values.Ref{Kind: subject.ID}, declaration, nil, p.reader, nil), nil
	}
	return p.reader.Load(subject)
}

func (p *Prototype) stepNounBehaviorOverride(rs values.RunState, args values.Args) values.RunState {
	_, region := rs.Screen().Top().Page().FocusedLeaf()
	row, _ := region.Selected()
	fields := values.Args(row.Raw())
	subject, ok := args.Ref("subject")
	if !ok {
		subject, ok = fields.Ref("subjectRef")
	}
	slot := cmp.Or(args.String("slot", ""), fields.String("slot", ""))
	if !ok || slot == "" {
		return rs.Fail(fmt.Errorf("choose a subject and behavior slot"))
	}

	schema := args.Bool("schema", fields.Bool("schema", subject.Kind == "noun"))
	rec, err := p.behaviorSubject(subject, schema)
	if err != nil {
		return rs.Fail(err)
	}
	resolutions, err := p.config.Behaviors(subject, rec, schema, p.settings)
	if err != nil {
		return rs.Fail(err)
	}
	scope := cmp.Or(args.String("scope", ""), fields.String("scope", ""))
	var effective values.Record
	for _, candidate := range resolutions {
		if candidate.Slot == slot && (scope == "" || scope == candidate.Scope) {
			scope, effective = candidate.Scope, candidate.Effective
			break
		}
	}
	scope = cmp.Or(scope, "record")
	override := p.config.OwnedBehavior(subject, slot, scope)
	if override.Ref().IsZero() {
		raw := values.Args(effective.Raw())
		override, err = p.config.Create("route", values.Map{
			"subjectRef": subject.String(), "behaviorSlot": slot, "name": slot,
			"scope": scope, "enabled": true, "label": raw.String("label", slot),
			"verb": raw.String("verb", ""), "pageTemplate": raw.String("pageTemplate", ""),
			"args": raw["args"], "pageParams": raw["pageParams"],
		})
		if err != nil {
			return rs.Fail(err)
		}
	}
	return rs.Invoke(values.Command{Verb: "route.push", Args: values.Args{"view": "edit", "ref": override.Ref()}})
}

func (p *Prototype) stepNounBehaviorToggle(rs values.RunState, args values.Args) values.RunState {
	ref, explicit := args.Ref("ref")
	if !explicit {
		_, region := rs.Screen().Top().Page().FocusedLeaf()
		row, _ := region.Selected()
		if target, ok := values.Args(row.Raw()).Ref("targetRef"); ok {
			ref = target
		} else {
			ref = row.Ref()
		}
	}
	rec, err := p.reader.Load(ref)
	if err != nil {
		return rs.Fail(err)
	}
	field, declared := rec.Schema().FieldDef("enabled")
	if !declared || field.Kind != values.FieldBool {
		return rs
	}
	return rs.Invoke(values.Command{
		Verb: "record.prop.toggle",
		Args: values.Args{"record": rec, "field": "enabled", "on": true, "off": false},
	})
}
