package serving

import (
	"encoding/json"
	"fmt"
	"strings"

	"ofam.dev/mtm-next/subsystems/checklists"
	"ofam.dev/mtm-next/subsystems/values"
)

// ChecklistSteps exposes the shared checklist mutations to the action engine.
func ChecklistSteps(service *checklists.Checklists) map[string]func(values.RunState, values.Args) values.RunState {
	steps := checklistSteps{service: service}
	return map[string]func(values.RunState, values.Args) values.RunState{
		"checklist.create":        steps.create,
		"checklist.addItem":       steps.add,
		"checklist.toggleItem":    steps.toggle,
		"checklist.removeItem":    steps.remove,
		"checklist.setItemStatus": steps.setItemStatus,
		"checklist.setStates":     steps.setStates,
	}
}

type checklistSteps struct {
	service *checklists.Checklists
}

func (s checklistSteps) create(rs values.RunState, args values.Args) values.RunState {
	var spec checklists.ChecklistSpec
	body, err := json.Marshal(args)
	if err != nil {
		return rs.Fail(err)
	}
	if err := json.Unmarshal(body, &spec); err != nil {
		return rs.Fail(err)
	}
	if strings.TrimSpace(spec.Title) == "" {
		return rs.Fail(fmt.Errorf("checklist title is required"))
	}
	checklist, err := s.service.Create(spec)
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", checklistJSON(checklist))
}

func (s checklistSteps) add(rs values.RunState, args values.Args) values.RunState {
	checklist, err := s.open(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	title := args.String("title", "")
	_, item, err := checklist.AddItem(checklists.ItemSpec{
		Title: title, Assignee: args.String("assignee", ""), Notes: args.String("notes", ""),
		Checked: args.Bool("checked", false), ItemStatus: args.String("itemStatus", ""),
	})
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", checklistItemJSON(item))
}

func (s checklistSteps) toggle(rs values.RunState, args values.Args) values.RunState {
	_, item, err := s.openItem(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	item, err = item.Toggle()
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", checklistItemJSON(item))
}

func (s checklistSteps) remove(rs values.RunState, args values.Args) values.RunState {
	checklist, item, err := s.openItem(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	checklist, err = checklist.RemoveItem(item.ID())
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", checklistJSON(checklist))
}

func (s checklistSteps) setItemStatus(rs values.RunState, args values.Args) values.RunState {
	_, item, err := s.openItem(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	status := args.String("status", "")
	if strings.TrimSpace(status) == "" {
		return rs.Fail(fmt.Errorf("item status is required"))
	}
	item, err = item.SetStatus(status)
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", checklistItemJSON(item))
}

func (s checklistSteps) setStates(rs values.RunState, args values.Args) values.RunState {
	checklist, err := s.open(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	checklist, err = checklist.SetStates(args.Strings("states"))
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", checklistJSON(checklist))
}

func (s checklistSteps) open(rs values.RunState, args values.Args) (checklists.Checklist, error) {
	ref, ok := args.Ref("checklist")
	if args["checklist"] == nil {
		page, _ := rs.Screen().Top().Page().FocusedLeaf()
		if active := page.Route().Ref; active != nil && active.Kind == checklists.Kind {
			ref, ok = *active, true
		} else if subject, _ := rs.Value("$subject"); subject != nil {
			ref, ok = (values.Args{"checklist": subject}).Ref("checklist")
		}
	}
	if !ok || ref.Kind != checklists.Kind {
		return checklists.Checklist{}, fmt.Errorf("a checklist reference is required")
	}
	return s.service.Open(ref)
}

func (s checklistSteps) openItem(rs values.RunState, args values.Args) (checklists.Checklist, checklists.ChecklistItem, error) {
	ref, ok := args.Ref("item")
	if !ok || ref.Kind != checklists.ItemKind {
		return checklists.Checklist{}, checklists.ChecklistItem{}, fmt.Errorf("a checklist item reference is required")
	}
	checklist, err := s.open(rs, args)
	if err != nil {
		return checklists.Checklist{}, checklists.ChecklistItem{}, err
	}
	item, ok := checklist.Item(ref.ID)
	if !ok {
		return checklists.Checklist{}, checklists.ChecklistItem{}, fmt.Errorf("%w: %s", checklists.ErrItemNotFound, ref)
	}
	return checklist, item, nil
}

func checklistJSON(checklist checklists.Checklist) values.Map {
	items := checklist.Items()
	rows := make([]values.Map, 0, len(items))
	for _, item := range items {
		rows = append(rows, checklistItemJSON(item))
	}
	progress := checklist.Progress()
	return values.Map{
		"id": checklist.Ref().ID, "ref": checklist.Ref(), "title": checklist.Title(),
		"description": checklist.Description(), "ownerKind": checklist.OwnerKind(), "status": checklist.Status(),
		"states":    checklist.States(),
		"doneCount": progress.DoneCount(), "totalCount": progress.TotalCount(), "items": rows,
	}
}

func checklistItemJSON(item checklists.ChecklistItem) values.Map {
	status := "pending"
	if item.IsChecked() {
		status = "done"
	}
	return values.Map{
		"id": item.ID(), "ref": item.Ref(), "title": item.Title(), "label": item.Title(),
		"checked": item.IsChecked(), "status": status, "itemStatus": item.ItemStatus(),
		"notes": item.Notes(), "assignee": item.Assignee(), "order": item.Order(),
	}
}
