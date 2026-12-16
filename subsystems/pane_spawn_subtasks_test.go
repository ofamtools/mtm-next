package subsystems_test

import (
	"strings"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/serving"
	"ofam.dev/mtm-next/subsystems/values"
)

// TestPaneSpawnPromptCarriesTaskSubtasks covers agents.promptSubtasks: on, a
// pane.spawn prompt naming a task gains the shared subtasks section; off, the
// prompt goes out as written.
func TestPaneSpawnPromptCarriesTaskSubtasks(t *testing.T) {
	t.Parallel()
	for _, on := range []bool{true, false} {
		ctrl := &fakePaneControl{}
		proto := subsystems.NewPrototype(openTestStore(t, "mtm.db"), nil, subsystems.WithPaneControl(ctrl))
		create := func(fields values.Map) values.Record {
			t.Helper()
			rec, err := proto.Records().CreateWithOptions(records.CreateSpec{Kind: data.KindTask, Fields: fields})
			if err != nil {
				t.Fatal(err)
			}
			return rec
		}
		root := create(values.Map{"title": "unread"})
		create(values.Map{"title": "collapsing only does panes", "parent": root.Ref()})
		setSetting(t, proto, "agents.promptSubtasks", on)
		callMCPVerb(t, proto, serving.CallContext{}, "pane.spawn", values.Map{"task": root.Ref().ID, "prompt": "hi"})
		if len(ctrl.spawned) != 1 {
			t.Fatalf("spawned = %d", len(ctrl.spawned))
		}
		got := ctrl.spawned[0].Prompt
		if has := strings.Contains(got, "## "+data.SubtasksHeading+"\n") && strings.Contains(got, "collapsing only does panes"); has != on {
			t.Fatalf("setting %t: prompt =\n%s", on, got)
		}
	}
}
