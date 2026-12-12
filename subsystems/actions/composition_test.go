package actions_test

import (
	"errors"
	"reflect"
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
				Args: values.Args{"subject": inner, "input": "$step.input", "name": "$step.input",
					"tweak": values.Map{"rules": []any{values.Map{"text": "$subject.literal"}}}}},
			{Verb: "test.save", As: "caller", Args: values.Args{"value": "$subject.id"}},
			{Verb: "list.down"},
		}},
		{ID: "test.inner", Params: []values.ParamSpec{{Name: "input"}}, ComposedOf: []values.StepSpec{
			{Verb: "test.save", As: "forwarded", Args: values.Args{"value": ".input"}},
			{Verb: "test.save", As: "input", Args: values.Args{
				"value": values.Map{"name": "$args.name", "rules": "$args.tweak.rules"},
			}},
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
			return rs.WithEffect(values.Effect{Kind: "async", Slot: "input"})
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
			if effects := run.Effects(); len(effects) != 1 || effects[0].Slot != "input" {
				t.Fatalf("effects = %+v, want one wait", effects)
			}
			wantInput := values.Map{"name": "a", "rules": []any{values.Map{"text": "$subject.id"}}}
			if got := run.Values(); got["$step.forwarded"] != "a" || !reflect.DeepEqual(got["$step.input"], wantInput) ||
				got["$step.child"] != "b" || got["$step.caller"] != nil {
				t.Fatalf("values before resume = %+v", got)
			}

			done := run.Resume(values.EffectResultEvent{Slot: "input", Value: "choice"})
			if got := done.Values(); !done.Completed() || done.Err() != nil || got["$step.result"] != "choice" ||
				got["$step.caller"] != "a" || got["$step.movedBy"] != root.Ref() ||
				got["$step.input"] != "a" || got["$step.forwarded"] != "a" {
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
				got["$step.caller"] != nil || got["$step.result"] != nil || got["$step.movedBy"] != nil ||
				got["$step.input"] != "a" {
				t.Fatalf("failed resume = %+v, err = %v", got, failed.Err())
			}
			if subject, ok := failed.Values()["$subject"].(values.Record); !ok || subject.Ref() != outer.Ref() {
				t.Fatalf("failed resume subject = %v, want %s", subject, outer.Ref())
			}
		})
	}
}

func TestNestedCompositionUsesCatalogBeforeAtomicHandler(t *testing.T) {
	verbs := []values.VerbSpec{
		{ID: "test.wrapper", ComposedOf: []values.StepSpec{{Verb: "list.down"}}},
		{ID: "list.down", ComposedOf: []values.StepSpec{{Verb: "list.down"}, {Verb: "test.mark"}}},
	}
	root := duplicateMotionRoot{}
	eng := actions.New(catalogOf(verbs), root, map[string]actions.StepFunc{
		"test.mark": func(rs values.RunState, _ values.Args) values.RunState {
			return rs.WithValue("composed", true)
		},
	})
	for _, verb := range []string{"list.down", "test.wrapper"} {
		t.Run(verb, func(t *testing.T) {
			screen := screenOf(listPage("p", 3))
			event := values.CommandEvent{Command: values.Command{Verb: verb, Owner: root.Ref()}}
			run := eng.Execute(eng.Evaluate(event, screen))
			if got := run.Values(); run.Err() != nil ||
				got["$step.composed"] != true || got["$step.movedBy"] != root.Ref() {
				t.Fatalf("selected composition and its targeted atomic step = %+v, err = %v", got, run.Err())
			}
		})
	}
}

func TestComposedStepSettingsGuards(t *testing.T) {
	verbs := []values.VerbSpec{{ID: "test.settings", ComposedOf: []values.StepSpec{
		{Verb: "test.hit", As: "matching", When: `settings.test.mode == "two  words"`},
		{Verb: "test.hit", As: "different", When: `settings.test.mode == "two words"`},
		{Verb: "test.hit", As: "false", When: "settings.test.enabled"},
		{Verb: "test.hit", As: "boolean", When: "settings.test.enabled == false"},
		{Verb: "test.hit", As: "zero", When: "settings.test.number < 1"},
		{Verb: "test.hit", As: "missing", When: "settings.test.missing"},
		{Verb: "test.hit", As: "empty", When: `settings.test.empty == ""`},
	}}, {ID: "test.invalidSetting", ComposedOf: []values.StepSpec{
		{Verb: "test.hit", When: "settings.test.mode == nil"},
	}}}
	eng := actions.New(catalogOf(verbs), nil, map[string]actions.StepFunc{
		"test.hit": func(rs values.RunState, _ values.Args) values.RunState { return rs.WithValue("", true) },
	})
	settings := values.Args{"test.mode": "two  words", "test.enabled": false, "test.number": 0, "test.empty": ""}
	for _, tc := range []struct {
		name     string
		settings values.SettingsReader
		matching bool
	}{
		{name: "configured", settings: settings, matching: true},
		{name: "empty", settings: values.Args{}},
		{name: "nil"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			screen := screenOf(values.NewPage(values.PageSpec{ID: "background"})).
				Push(values.NewPage(values.PageSpec{ID: "active"}).WithSettings(tc.settings))
			run := func(verb string) values.ActionRun {
				event := values.CommandEvent{Command: values.Command{Verb: verb}}
				return eng.Execute(eng.Evaluate(event, screen))
			}
			done := run("test.settings")
			if done.Err() != nil {
				t.Fatal(done.Err())
			}
			got := done.Values()
			for name, want := range map[string]bool{
				"matching": tc.matching, "boolean": true, "zero": true, "empty": true,
				"different": false, "false": false, "missing": false,
			} {
				if ran := got["$step."+name] == true; ran != want {
					t.Errorf("guard %q ran = %v, want %v", name, ran, want)
				}
			}
			failed := run("test.invalidSetting")
			const wantError = `actions: setting guard "settings.test.mode" needs a string, boolean, or numeric comparison`
			if err := failed.Err(); err == nil || err.Error() != wantError {
				t.Errorf("invalid guard error = %v, want %q", err, wantError)
			}
		})
	}
}
