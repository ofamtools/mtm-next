package subsystems

import (
	"fmt"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/queue"
	"ofam.dev/mtm-next/subsystems/values"
)

func (p *Prototype) registerQueueSteps(steps map[string]func(values.RunState, values.Args) values.RunState) {
	steps["queue.enqueue"] = p.stepQueueEnqueue
}

// stepQueueEnqueue adds one pending work item per record in items, in
// order, to the queue named by queue; without one, to the work queue of the
// project named by project (or the first item's project), created when the
// project has none yet.
func (p *Prototype) stepQueueEnqueue(rs values.RunState, a values.Args) values.RunState {
	refs := refList(a["items"])
	if len(refs) == 0 {
		return rs.Fail(fmt.Errorf("queue.enqueue: nothing to enqueue"))
	}
	records := make([]values.Record, 0, len(refs))
	for _, ref := range refs {
		rec, err := p.reader.Load(ref)
		if err != nil {
			return rs.Fail(err)
		}
		records = append(records, rec)
	}
	target, err := p.targetQueue(a, records[0])
	if err != nil {
		return rs.Fail(err)
	}
	base := len(target.Items())
	for i, rec := range records {
		spec := queue.ItemSpec{Title: rec.Title(), Order: base + i + 1}
		if rec.Kind() == data.KindTask {
			spec.TaskRef = rec.Ref()
		}
		if _, err := p.queue.Enqueue(target.Ref(), spec); err != nil {
			return rs.Fail(err)
		}
		if !spec.TaskRef.IsZero() {
			task, err := p.reader.Load(spec.TaskRef)
			if err != nil {
				return rs.Fail(err)
			}
			fields := values.Map{"forAgent": true}
			if task.Field("agentStatus").DisplayText() != data.AgentStatusWorking {
				fields["agentStatus"] = data.AgentStatusQueued
			}
			if _, err := p.records.Writer().Patch(spec.TaskRef, fields); err != nil {
				return rs.Fail(err)
			}
		}
	}
	return rs.WithValue(a.String("as", ""), values.Map{"queue": target.Ref(), "count": len(records)})
}

func (p *Prototype) targetQueue(a values.Args, first values.Record) (queue.WorkQueue, error) {
	if ref, ok := a.Ref("queue"); ok {
		return p.queue.Open(p.rootQueue(ref))
	}
	project, ok := a.Ref("project")
	if !ok {
		project, _ = first.Field("project").AsRef()
	}
	queues, err := p.reader.Query(values.QuerySpec{Kind: "queue"})
	if err != nil {
		return queue.WorkQueue{}, err
	}
	for _, rec := range queues.Items() {
		parent, _ := rec.Field("parent").AsRef()
		owner, _ := rec.Field("project").AsRef()
		if parent.IsZero() && owner == project {
			return p.queue.Open(rec.Ref())
		}
	}
	title := "Work queue"
	if rec, err := p.reader.Load(project); err == nil && !project.IsZero() {
		title = rec.Title() + " work queue"
	}
	return p.queue.Create(queue.QueueSpec{Title: title, ProjectRef: project})
}

// rootQueue is the queue an item belongs to, or ref itself when it is a queue.
func (p *Prototype) rootQueue(ref values.Ref) values.Ref {
	for seen := map[values.Ref]bool{}; !seen[ref]; {
		seen[ref] = true
		rec, err := p.reader.Load(ref)
		if err != nil {
			break
		}
		if parent, ok := rec.Field("parent").AsRef(); ok && !parent.IsZero() {
			ref = parent
		}
	}
	return ref
}

// refList reads a list of references from a step argument.
func refList(raw any) []values.Ref {
	switch list := raw.(type) {
	case []values.Ref:
		return list
	case values.RecordSet:
		var refs []values.Ref
		for _, rec := range list.Items() {
			refs = append(refs, rec.Ref())
		}
		return refs
	case []any:
		var refs []values.Ref
		for _, item := range list {
			if ref, ok := (values.Args{"ref": item}).Ref("ref"); ok {
				refs = append(refs, ref)
			}
		}
		return refs
	}
	return nil
}
