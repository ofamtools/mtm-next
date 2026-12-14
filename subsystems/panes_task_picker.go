package subsystems

import (
	"fmt"

	"ofam.dev/mtm-next/subsystems/values"
)

var clearPaneTaskRef = values.Ref{Kind: "choice", ID: "__clear__"}

func (p *Prototype) stepPanePickTask(rs values.RunState, args values.Args) values.RunState {
	pane, err := p.paneTaskPickerSubject(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	rows, err := values.QueryPickerItems(p.reader, values.QuerySpec{
		Kind: "task", SortBy: "updatedAt", Desc: true,
	}, []string{"task"}, "parent", "")
	if err != nil {
		return rs.Fail(err)
	}
	if task, ok := pane.Field("task").AsRef(); ok && !task.IsZero() {
		rows = append(rows, values.NewRecord(clearPaneTaskRef, values.Schema{}, values.Map{
			"title": "Clear root task", "description": "Unassign this pane from its current root task",
		}, nil, nil))
	}
	return p.openRecordPicker(rs, "modal.picker", values.Map{
		"title": "Assign root task · " + pane.HumanTitle(), "items": values.NewRecordSet(rows, nil),
	}, func(state values.RunState, picked values.Record) values.RunState {
		return p.assignPaneRootTask(state, pane, picked)
	})
}

func (p *Prototype) paneTaskPickerSubject(rs values.RunState, args values.Args) (values.Record, error) {
	if args["pane"] != nil {
		pane, err := p.readStepRecord(args, "pane")
		if err != nil {
			return values.Record{}, err
		}
		if pane.Kind() == "pane" {
			return pane, nil
		}
		return values.Record{}, fmt.Errorf("select a pane, got %s", pane.Ref())
	}
	subject, _ := rs.Value("$subject")
	if pane, err := p.readStepRecord(values.Args{"pane": subject}, "pane"); err == nil && pane.Kind() == "pane" {
		return pane, nil
	}
	if nav, ok := rs.Screen().Top().Page().RegionByID("panes/nav"); ok {
		if pane, selected := nav.Selected(); selected && pane.Kind() == "pane" {
			return pane, nil
		}
	}
	return values.Record{}, fmt.Errorf("select a pane to assign a root task")
}

func (p *Prototype) assignPaneRootTask(rs values.RunState, pane, picked values.Record) values.RunState {
	var task any
	message := "Cleared root task on " + pane.HumanTitle()
	if picked.Ref() != clearPaneTaskRef {
		task = picked.Ref()
		message = fmt.Sprintf("Assigned %s to root task %s", pane.HumanTitle(), picked.HumanTitle())
	}
	saved, err := pane.Set("task", task)
	if err != nil {
		return rs.Fail(err)
	}
	rev := saved.Rev()
	if rev == 0 {
		rev = p.reader.Rev()
	}
	screen := rs.Screen().Pop().AtRev(rev)
	refreshed, err := screen.RefreshTop()
	if err != nil {
		return rs.WithScreen(screen).Fail(err)
	}
	return rs.WithScreen(refreshed.Notify(values.Toast{Message: message, Tone: "success"})).WithValue("", task)
}
