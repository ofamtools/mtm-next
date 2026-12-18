package subsystems

import (
	"fmt"
	"time"

	"ofam.dev/mtm-next/subsystems/config"
	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/steps"
	"ofam.dev/mtm-next/subsystems/todo"
	"ofam.dev/mtm-next/subsystems/values"
)

// Todo returns the encapsulated daily Todo subsystem.
func (p *Prototype) Todo() *todo.Service { return p.todo }

func (p *Prototype) initTodo() {
	p.todo = todo.New(
		todoRecordStore{records: p.records},
		todoSettingsStore{reader: p.settings, cfg: p.config},
		todoStepReader{steps: p.steps},
	)
}

func (p *Prototype) todoNow() time.Time {
	if p.pageUsageClock != nil {
		return p.pageUsageClock()
	}
	return time.Now()
}

func (p *Prototype) registerTodoSteps(m map[string]func(values.RunState, values.Args) values.RunState) {
	m["todo.today"] = p.stepTodoToday
	m["todo.past"] = p.stepTodoPast
	m["todo.add"] = p.stepTodoAdd
	m["todo.retire"] = p.stepTodoRetire
	m["todo.rollover"] = p.stepTodoRollover
	m["todo.tagTask"] = p.stepTodoTagTask
}

func (p *Prototype) stepTodoToday(rs values.RunState, _ values.Args) values.RunState {
	bucket, err := p.todo.Today(p.todoNow())
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", bucket.ToMap())
}

func (p *Prototype) stepTodoPast(rs values.RunState, _ values.Args) values.RunState {
	buckets, err := p.todo.PastDays(p.todoNow())
	if err != nil {
		return rs.Fail(err)
	}
	out := make([]values.Map, 0, len(buckets))
	for _, b := range buckets {
		out = append(out, b.ToMap())
	}
	return rs.WithValue("", out)
}

func (p *Prototype) stepTodoAdd(rs values.RunState, args values.Args) values.RunState {
	title := args.String("title", "")
	parent, _ := args.Ref("parent")
	rec, err := p.todo.AddTask(p.todoNow(), title, parent)
	if err != nil {
		return rs.Fail(err)
	}
	out := values.Map{
		"id":       rec.Ref().ID,
		"ref":      rec.Ref(),
		"title":    rec.Field("title").DisplayText(),
		"todoDate": rec.Field("todoDate").DisplayText(),
	}
	if !parent.IsZero() {
		out["parent"] = parent
	}
	return rs.WithValue("", out)
}

func (p *Prototype) stepTodoRetire(rs values.RunState, _ values.Args) values.RunState {
	nextKey, err := p.todo.RetireToday(p.todoNow())
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", values.Map{"activeKey": nextKey})
}

func (p *Prototype) stepTodoRollover(rs values.RunState, args values.Args) values.RunState {
	source, ok := resolveRefArg(rs, args, "source", todo.TaskKind)
	if !ok {
		return rs.Fail(fmt.Errorf("todo.rollover: source task reference is required"))
	}
	includeOpen := args.Bool("includeOpenSubtasks", true)
	rec, err := p.todo.Rollover(p.todoNow(), source, includeOpen)
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", values.Map{
		"id":         rec.Ref().ID,
		"ref":        rec.Ref(),
		"title":      rec.Field("title").DisplayText(),
		"todoDate":   rec.Field("todoDate").DisplayText(),
		"rolledFrom": source,
	})
}

func (p *Prototype) stepTodoTagTask(rs values.RunState, args values.Args) values.RunState {
	taskRef, ok := resolveRefArg(rs, args, "task", todo.TaskKind)
	if !ok {
		return rs.Fail(fmt.Errorf("todo.tagTask: task reference is required"))
	}
	rec, err := p.todo.TagTask(p.todoNow(), taskRef)
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", values.Map{
		"id":       rec.Ref().ID,
		"ref":      rec.Ref(),
		"title":    rec.Field("title").DisplayText(),
		"todoDate": rec.Field("todoDate").DisplayText(),
	})
}

func resolveRefArg(rs values.RunState, args values.Args, key, wantKind string) (values.Ref, bool) {
	if ref, ok := args.Ref(key); ok && (wantKind == "" || ref.Kind == wantKind) {
		return ref, true
	}
	if subject, ok := rs.Value("$subject"); ok && subject != nil {
		if ref, ok := (values.Args{key: subject}).Ref(key); ok && (wantKind == "" || ref.Kind == wantKind) {
			return ref, true
		}
	}
	if len(rs.Screen().Layers()) > 0 {
		if _, region := rs.Screen().Top().Page().FocusedLeaf(); true {
			if sel, ok := region.Selected(); ok && (wantKind == "" || sel.Ref().Kind == wantKind) {
				return sel.Ref(), true
			}
		}
	}
	return values.Ref{}, false
}

type todoRecordStore struct {
	records *records.Records
}

func (s todoRecordStore) Load(ref values.Ref) (values.Record, error) {
	return s.records.Reader().Load(ref)
}

func (s todoRecordStore) Query(spec values.QuerySpec) (values.RecordSet, error) {
	return s.records.Reader().Query(spec)
}

func (s todoRecordStore) Create(kind string, fields values.Map) (values.Record, error) {
	return s.records.Creator().Create(kind, fields)
}

func (s todoRecordStore) Patch(ref values.Ref, fields values.Map) (values.SaveResult, error) {
	return s.records.Writer().Patch(ref, fields)
}

func (s todoRecordStore) Relate(kind string, from, to values.Ref) (values.SaveResult, error) {
	return s.records.Writer().Relate(kind, from, to)
}

type todoSettingsStore struct {
	reader values.SettingsReader
	cfg    *config.Config
}

func (s todoSettingsStore) String(key, fallback string) string {
	if s.reader == nil {
		return fallback
	}
	return s.reader.String(key, fallback)
}

func (s todoSettingsStore) Int(key string, fallback int) int {
	if s.reader == nil {
		return fallback
	}
	return s.reader.Int(key, fallback)
}

func (s todoSettingsStore) Set(key string, value any) error {
	if s.cfg == nil {
		return fmt.Errorf("config unavailable for setting %q", key)
	}
	rec, err := s.cfg.Load(values.Ref{Kind: "setting", ID: key})
	if err != nil {
		return err
	}
	_, err = rec.Set("value", value)
	return err
}

type todoStepReader struct {
	steps *steps.Service
}

func (r todoStepReader) ForTask(taskRef values.Ref) ([]values.Map, error) {
	if r.steps == nil {
		return nil, nil
	}
	list, err := r.steps.ForTask(taskRef)
	if err != nil {
		return nil, err
	}
	out := make([]values.Map, 0, len(list))
	for _, st := range list {
		out = append(out, st.ToMap())
	}
	return out, nil
}
