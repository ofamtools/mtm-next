package subsystems

import (
	"fmt"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
)

var (
	clearPaneTaskRef  = values.Ref{Kind: "choice", ID: "__clear__"}
	createPaneTaskRef = values.Ref{Kind: "choice", ID: "__create_task__"}
)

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
	next := p.openRecordPicker(rs, "modal.picker", values.Map{
		"title": "Assign root task · " + pane.HumanTitle(), "items": values.NewRecordSet(rows, nil),
	}, func(state values.RunState, picked values.Record) values.RunState {
		return p.assignPaneRootTask(state, pane, picked)
	})
	if next.Err() != nil {
		return next
	}
	return next.WithScreen(next.Screen().UpdateFocusedRegion(func(region values.Region) values.Region {
		return region.WithFilterAppendChoiceResolver(func(query string) (values.Record, bool) {
			title := strings.TrimSpace(query)
			if title == "" {
				return values.Record{}, false
			}
			return values.NewRecord(createPaneTaskRef, values.Schema{}, values.Map{
				"title":       fmt.Sprintf("+ Create root task %q", title),
				"description": "Create a new root task with this title and assign it to " + pane.HumanTitle(),
				"createTitle": title,
			}, nil, nil), true
		})
	}))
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
	switch picked.Ref() {
	case createPaneTaskRef:
		title := strings.TrimSpace(picked.Field("createTitle").DisplayText())
		if title == "" {
			return rs.Fail(fmt.Errorf("task title cannot be empty"))
		}
		fields := values.Map{"title": title}
		if proj, ok := pane.Field("project").AsRef(); ok && !proj.IsZero() {
			fields["project"] = proj
		}
		created, err := p.records.Create("task", fields)
		if err != nil {
			return rs.Fail(err)
		}
		task = created.Ref()
		message = fmt.Sprintf("Created root task %s and assigned %s", created.HumanTitle(), pane.HumanTitle())
	case clearPaneTaskRef:
		// Leave task nil to clear.
	default:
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
