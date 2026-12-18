package subsystems

import (
	"fmt"

	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/steps"
	"ofam.dev/mtm-next/subsystems/values"
)

// Steps returns the encapsulated task execution steps subsystem.
func (p *Prototype) Steps() *steps.Service { return p.steps }

func (p *Prototype) initSteps() {
	p.steps = steps.New(stepsRecordStore{records: p.records})
}

func (p *Prototype) registerStepVerbs(m map[string]func(values.RunState, values.Args) values.RunState) {
	m["step.create"] = p.stepStepCreate
	m["step.list"] = p.stepStepList
	m["step.toggleAI"] = p.stepStepToggleAI
	m["step.assign"] = p.stepStepAssign
	m["step.setStatus"] = p.stepStepSetStatus
	m["step.rename"] = p.stepStepRename
	m["step.archive"] = p.stepStepArchive
	m["task.addStep"] = p.stepStepCreate
}

func (p *Prototype) stepStepCreate(rs values.RunState, args values.Args) values.RunState {
	taskRef, ok := resolveRefArg(rs, args, "task", steps.TaskKind)
	if !ok {
		return rs.Fail(fmt.Errorf("step.create: task reference is required"))
	}
	spec := steps.AddSpec{
		Title:     args.String("title", ""),
		Assignee:  args.String("assignee", ""),
		AICapable: args.Bool("aiCapable", false),
		CreatedBy: args.String("createdBy", ""),
		Status:    args.String("stepStatus", args.String("status", "")),
		Notes:     args.String("notes", ""),
	}
	if pane, ok := args.Ref("pane"); ok {
		spec.Pane = pane
	}
	if lane, ok := args.Ref("lane"); ok {
		spec.Lane = lane
	}
	if _, hasOrder := args["order"]; hasOrder {
		order := args.Int("order", 0)
		spec.Order = &order
	}
	created, err := p.steps.Add(taskRef, spec)
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", created.ToMap())
}

func (p *Prototype) stepStepList(rs values.RunState, args values.Args) values.RunState {
	taskRef, ok := resolveRefArg(rs, args, "task", steps.TaskKind)
	if !ok {
		return rs.Fail(fmt.Errorf("step.list: task reference is required"))
	}
	list, err := p.steps.ForTask(taskRef)
	if err != nil {
		return rs.Fail(err)
	}
	out := make([]values.Map, 0, len(list))
	for _, st := range list {
		out = append(out, st.ToMap())
	}
	return rs.WithValue("", out)
}

func (p *Prototype) stepStepToggleAI(rs values.RunState, args values.Args) values.RunState {
	stepRef, ok := resolveRefArg(rs, args, "step", steps.Kind)
	if !ok {
		return rs.Fail(fmt.Errorf("step.toggleAI: step reference is required"))
	}
	updated, err := p.steps.ToggleAI(stepRef)
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", updated.ToMap())
}

func (p *Prototype) stepStepAssign(rs values.RunState, args values.Args) values.RunState {
	stepRef, ok := resolveRefArg(rs, args, "step", steps.Kind)
	if !ok {
		return rs.Fail(fmt.Errorf("step.assign: step reference is required"))
	}
	updated, err := p.steps.Assign(stepRef, args.String("assignee", ""))
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", updated.ToMap())
}

func (p *Prototype) stepStepSetStatus(rs values.RunState, args values.Args) values.RunState {
	stepRef, ok := resolveRefArg(rs, args, "step", steps.Kind)
	if !ok {
		return rs.Fail(fmt.Errorf("step.setStatus: step reference is required"))
	}
	status := args.String("status", args.String("stepStatus", ""))
	updated, err := p.steps.SetStatus(stepRef, status)
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", updated.ToMap())
}

func (p *Prototype) stepStepRename(rs values.RunState, args values.Args) values.RunState {
	stepRef, ok := resolveRefArg(rs, args, "step", steps.Kind)
	if !ok {
		return rs.Fail(fmt.Errorf("step.rename: step reference is required"))
	}
	updated, err := p.steps.Rename(stepRef, args.String("title", ""))
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", updated.ToMap())
}

func (p *Prototype) stepStepArchive(rs values.RunState, args values.Args) values.RunState {
	stepRef, ok := resolveRefArg(rs, args, "step", steps.Kind)
	if !ok {
		return rs.Fail(fmt.Errorf("step.archive: step reference is required"))
	}
	archived, err := p.steps.Archive(stepRef)
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", archived.ToMap())
}

type stepsRecordStore struct {
	records *records.Records
}

func (s stepsRecordStore) Load(ref values.Ref) (values.Record, error) {
	return s.records.Reader().Load(ref)
}

func (s stepsRecordStore) Query(spec values.QuerySpec) (values.RecordSet, error) {
	return s.records.Reader().Query(spec)
}

func (s stepsRecordStore) Create(kind string, fields values.Map) (values.Record, error) {
	return s.records.Creator().Create(kind, fields)
}

func (s stepsRecordStore) Patch(ref values.Ref, fields values.Map) (values.SaveResult, error) {
	return s.records.Writer().Patch(ref, fields)
}

func (s stepsRecordStore) Relate(kind string, from, to values.Ref) (values.SaveResult, error) {
	return s.records.Writer().Relate(kind, from, to)
}

func (s stepsRecordStore) Archive(ref values.Ref) (values.SaveResult, error) {
	return s.records.Writer().Archive(ref)
}
