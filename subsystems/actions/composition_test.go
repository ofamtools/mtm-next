package actions_test

import (
	"errors"
	"slices"
	"testing"

	"ofam.dev/mtm-next/subsystems/actions"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestComposedStepsResumeInCallerScope(t *testing.T) {
	outer, inner := tasks(2).Items()[0], tasks(2).Items()[1]
	verbs := []values.VerbSpec{
		{ID: "test.outer", ComposedOf: []values.StepSpec{
			{Verb: "test.save", As: "input", Args: values.Args{"value": "$subject.id"}},
			{Verb: "test.inner", When: "$step.missing"},
			{Verb: "test.inner", When: "$step.input != nil", As: "result",
				Args: values.Args{"subject": inner, "input": "$step.input", "literal": "$subject.literal"}},
			{Verb: "test.save", As: "caller", Args: values.Args{"value": "$subject.id"}},
			{Verb: "list.down"},
		}},
		{ID: "test.inner", Params: []values.ParamSpec{{Name: "input"}, {Name: "literal"}}, ComposedOf: []values.StepSpec{
			{Verb: "test.save", As: "forwarded", Args: values.Args{"value": ".input"}},
			{Verb: "test.save", As: "literal", Args: values.Args{"value": ".literal"}},
			{Verb: "test.save", As: "child", Args: values.Args{"value": "$subject.id"}},
			{Verb: "test.wait"},
		}},
	}
	outer = values.NewRecord(outer.Ref(), values.Schema{Kind: "task"}, values.Map{"literal": "$subject.id"}, nil, nil)
	root := duplicateMotionRoot{}
	rule := bind("app", "", "test.outer", "x")
	rule.Args = values.Args{"subject": outer}
	eng := actions.New(catalogOf(verbs, rule), root, map[string]actions.StepFunc{
		"test.save": func(rs values.RunState, args values.Args) values.RunState {
			return rs.WithValue("", args["value"])
		},
		"test.wait": func(rs values.RunState, _ values.Args) values.RunState {
			return rs.WithEffect(values.Effect{Kind: "async", Slot: "awaited"})
		},
	})
	screen := screenOf(listPage("p", 3))
	command := values.CommandEvent{Command: values.Command{Verb: "test.outer", Owner: root.Ref(), Args: rule.Args}}
	for _, tc := range []struct {
		name  string
		event values.InputEvent
	}{
		{name: "binding", event: key("x")},
		{name: "command", event: command},
	} {
		t.Run(tc.name, func(t *testing.T) {
			eval := eng.Evaluate(tc.event, screen)
			mustCommand(t, eval, "test.outer")
			run := eng.Execute(eval)
			if run.Completed() || run.Err() != nil {
				t.Fatalf("nested step did not pause: %v, %+v", run.Err(), run.Steps())
			}
			if effects := run.Effects(); len(effects) != 1 || effects[0].Slot != "awaited" {
				t.Fatalf("effects = %+v, want one wait", effects)
			}
			if got := run.Values(); got["$step.forwarded"] != "a" || got["$step.literal"] != "$subject.id" ||
				got["$step.child"] != "b" || got["$step.caller"] != nil {
				t.Fatalf("values before resume = %+v", got)
			}

			done := run.Resume(values.EffectResultEvent{Slot: "awaited", Value: "choice"})
			if got := done.Values(); !done.Completed() || done.Err() != nil || got["$step.result"] != "choice" ||
				got["$step.caller"] != "a" || got["$step.movedBy"] != root.Ref() {
				t.Fatalf("values after resume = %+v, err = %v", got, done.Err())
			}
			want := []values.StepTrace{
				{Verb: "test.save"}, {Verb: "test.inner", Skipped: true},
				{Verb: "test.save"}, {Verb: "test.save"}, {Verb: "test.save"}, {Verb: "test.wait"},
				{Verb: "test.inner"}, {Verb: "test.save"}, {Verb: "list.down", Owner: root.Ref()},
			}
			if steps := done.Steps(); !slices.Equal(steps, want) {
				t.Fatalf("steps = %+v, want %+v", steps, want)
			}

			cause := errors.New("wait failed")
			failed := run.Resume(values.EffectResultEvent{Err: cause})
			if got := failed.Values(); !failed.Completed() || !errors.Is(failed.Err(), cause) ||
				got["$step.caller"] != nil || got["$step.result"] != nil || got["$step.movedBy"] != nil {
				t.Fatalf("failed resume = %+v, err = %v", got, failed.Err())
			}
			if subject, ok := failed.Values()["$subject"].(values.Record); !ok || subject.Ref() != outer.Ref() {
				t.Fatalf("failed resume subject = %v, want %s", subject, outer.Ref())
			}
		})
	}
}
