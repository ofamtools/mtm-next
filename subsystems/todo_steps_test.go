package subsystems_test

import (
	"testing"
	"time"

	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/steps"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestTodoAndStepsPrototypeIntegration(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)

	// AllowBlank schema check via CreateWithOptions: task, checklist_item, and step allow blank titles; checklist rejects blank title.
	for _, kind := range []string{"task", "checklist_item", "step"} {
		if _, err := proto.Records().CreateWithOptions(records.CreateSpec{Kind: kind, Fields: values.Map{"title": "  "}}); err != nil {
			t.Fatalf("%s with blank title should succeed: %v", kind, err)
		}
	}
	if _, err := proto.Records().CreateWithOptions(records.CreateSpec{Kind: "checklist", Fields: values.Map{"title": "  "}}); err == nil {
		t.Fatal("checklist with blank title should be rejected")
	}

	exec := func(verb string, args values.Args) any {
		t.Helper()
		eval := proto.Actions().Evaluate(values.CommandEvent{Command: values.Command{Verb: verb, Args: args}}, values.Screen{})
		run := proto.Actions().Execute(eval)
		if run.Failed() {
			t.Fatalf("%s failed: %v", verb, run.State().Err())
		}
		val, _ := run.State().Value("$prev")
		return val
	}

	// Add a daily Todo task and subtask via todo.add.
	added := exec("todo.add", values.Args{"title": "Ship Todo & Steps"}).(values.Map)
	taskRef, ok := values.Args(added).Ref("ref")
	if !ok {
		t.Fatalf("todo.add returned %+v", added)
	}
	sub := exec("todo.add", values.Args{"title": "Verify gate", "parent": taskRef}).(values.Map)
	if _, ok := values.Args(sub).Ref("ref"); !ok {
		t.Fatalf("todo.add subtask returned %+v", sub)
	}
	// Blank spacer task via todo.add succeeds.
	blank := exec("todo.add", values.Args{"title": "  "}).(values.Map)
	if blank["title"] != "  " {
		t.Fatalf("blank todo.add returned %+v", blank)
	}

	// Attach a step via task.addStep and mutate via step.* verbs.
	createdStep := exec("task.addStep", values.Args{
		"task":      taskRef,
		"title":     "Run AST encapsulation check",
		"assignee":  "fable",
		"aiCapable": false,
	}).(values.Map)
	stepRef, ok := values.Args(createdStep).Ref("ref")
	if !ok || stepRef.Kind != steps.Kind {
		t.Fatalf("task.addStep returned %+v", createdStep)
	}
	toggled := exec("step.toggleAI", values.Args{"step": stepRef}).(values.Map)
	if toggled["aiCapable"] != true {
		t.Fatalf("step.toggleAI = %+v", toggled)
	}
	assigned := exec("step.assign", values.Args{"step": stepRef, "assignee": "neon"}).(values.Map)
	if assigned["assignee"] != "neon" {
		t.Fatalf("step.assign = %+v", assigned)
	}
	statused := exec("step.setStatus", values.Args{"step": stepRef, "status": "in_progress"}).(values.Map)
	if statused["stepStatus"] != "in_progress" {
		t.Fatalf("step.setStatus = %+v", statused)
	}
	renamed := exec("step.rename", values.Args{"step": stepRef, "title": "Verify strict encapsulation"}).(values.Map)
	if renamed["title"] != "Verify strict encapsulation" {
		t.Fatalf("step.rename = %+v", renamed)
	}
	listed := exec("step.list", values.Args{"task": taskRef}).([]values.Map)
	if len(listed) != 1 || listed[0]["title"] != "Verify strict encapsulation" {
		t.Fatalf("step.list = %+v", listed)
	}

	// todo.today includes the root task, its subtask, and its attached step.
	today := exec("todo.today", nil).(values.Map)
	tasks := today["tasks"].([]values.Map)
	if len(tasks) != 2 {
		t.Fatalf("todo.today tasks = %d, want 2 (root + blank): %+v", len(tasks), tasks)
	}
	var rootTask values.Map
	for _, item := range tasks {
		if ref, ok := values.Args(item).Ref("ref"); ok && ref == taskRef {
			rootTask = item
			break
		}
	}
	if rootTask == nil {
		t.Fatalf("todo.today missing root task %s: %+v", taskRef, tasks)
	}
	rootSteps := rootTask["steps"].([]values.Map)
	if len(rootSteps) != 1 || rootSteps[0]["title"] != "Verify strict encapsulation" {
		t.Fatalf("todo.today steps = %+v", rootSteps)
	}

	// Retire today -> Today is blank, PastDays has prior bucket, Rollover clones task + open subtask.
	retired := exec("todo.retire", nil).(values.Map)
	if activeKey := values.Args(retired).String("activeKey", ""); activeKey == "" || activeKey == today["key"] {
		t.Fatalf("todo.retire = %+v", retired)
	}
	afterRetire := exec("todo.today", nil).(values.Map)
	if len(afterRetire["tasks"].([]values.Map)) != 0 {
		t.Fatalf("todo.today after retire should be blank: %+v", afterRetire)
	}
	past := exec("todo.past", nil).([]values.Map)
	if len(past) != 1 || past[0]["key"] != today["key"] {
		t.Fatalf("todo.past = %+v", past)
	}
	rolled := exec("todo.rollover", values.Args{"source": taskRef, "includeOpenSubtasks": true}).(values.Map)
	if rf, _ := values.Args(rolled).Ref("rolledFrom"); rf != taskRef {
		t.Fatalf("todo.rollover = %+v", rolled)
	}
	// Archive step and verify step.list is empty.
	exec("step.archive", values.Args{"step": stepRef})
	if remaining := exec("step.list", values.Args{"task": taskRef}).([]values.Map); len(remaining) != 0 {
		t.Fatalf("step.list after archive = %+v", remaining)
	}

	// Direct service accessors work cleanly.
	if proto.Todo().ActiveKey(time.Now()) == "" {
		t.Fatal("Todo().ActiveKey returned empty")
	}
	if _, err := proto.Steps().ForTask(taskRef); err != nil {
		t.Fatalf("Steps().ForTask: %v", err)
	}
}
