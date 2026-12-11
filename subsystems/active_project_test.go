package subsystems_test

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/config"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestActiveProjectPickerPersistsPinAndUnpin(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	cfg, err := config.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	proto := subsystems.NewConfiguredPrototype(openTestStore(t, "mtm.db"), nil, cfg)
	recs := proto.Records()
	project := mustCreate(t, recs, "project", values.Map{"title": "Project from catalog"})
	root := mustCreate(t, recs, "task", values.Map{"title": "Root without a project"})
	mustCreate(t, recs, "task", values.Map{"title": "Nested task", "parent": root.Ref()})
	screen := mountTasksIndex(t, proto)

	checkPersisted := func(want string) {
		t.Helper()
		fresh, err := config.New(dir)
		if err != nil {
			t.Fatal(err)
		}
		if got := fresh.Settings().String("app.activeProject", "missing"); got != want {
			t.Fatalf("persisted project = %q, want %q", got, want)
		}
	}
	checkPersisted("")
	screen = listKeys(t, proto, screen, "g", "m")
	if screen.Top().Z() != 1 || screen.Top().Page().Route().View != "modal.picker" {
		t.Fatalf("pin chord opened %s at layer %d", screen.Top().Page().Route().View, screen.Top().Z())
	}
	rows := collectionRegion(t, screen).Nav().VisibleItems().Items()
	if len(rows) != 2 || rows[0].Ref() != project.Ref() || rows[1].Ref() != root.Ref() {
		t.Fatalf("expected only project and root task, got %v", rows)
	}
	screen = listKeys(t, proto, screen, "enter")
	if screen.Top().Z() != 0 {
		t.Fatal("choosing a project left the picker open")
	}
	checkPersisted(project.Ref().String())
	screen = listKeys(t, proto, screen, "g", "m", "esc")
	checkPersisted(project.Ref().String())
	childProject := mustCreate(t, recs, "project", values.Map{"title": "Nested project", "parent": project.Ref()})
	screen = listKeys(t, proto, screen, "g", "m")
	rows = collectionRegion(t, screen).Nav().VisibleItems().Items()
	if len(rows) != 3 || !slices.ContainsFunc(rows, func(record values.Record) bool { return record.Ref() == childProject.Ref() }) {
		t.Fatal("picker excluded a project with a parent")
	}
	screen = listKeys(t, proto, screen, "j", "j", "enter")
	checkPersisted(root.Ref().String())
	listKeys(t, proto, screen, "g", "M")
	checkPersisted("")
}

func TestActiveProjectAppliesToNewRecords(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	recs := proto.Records()
	project := mustCreate(t, recs, "project", values.Map{"title": "Active project"})
	rootTask := mustCreate(t, recs, "task", values.Map{"title": "Active root task"})
	otherProject := mustCreate(t, recs, "project", values.Map{"title": "Explicit project"})
	screen := mountTasksIndex(t, proto)
	setActiveProjectSetting(t, proto, "app.activeProject", project.Ref().String())

	const title = "Created through the public action"
	commandCollection(t, proto, screen, "records.create", values.Args{"kind": "task", "fields": values.Map{"title": title}})
	set, err := recs.Query(values.QuerySpec{Kind: "task", Where: values.Map{"title": title}})
	if err != nil {
		t.Fatal(err)
	}
	record, ok := set.First()
	if !ok {
		t.Fatal("records.create did not write a task")
	}
	wantSingular(t, record, project)
	wantSingular(t, mustCreate(t, recs, "note", values.Map{"title": "Ambient note"}), project)
	scoped := recs.In(values.NewScope(recs.DB()).With("project", otherProject.Ref()))
	wantSingular(t, mustCreate(t, scoped, "task", values.Map{"title": "Explicit scope"}), otherProject)
	wantSingular(t, mustCreate(t, recs, "task", values.Map{"title": "Explicit field", "project": otherProject.Ref()}), otherProject)

	setActiveProjectSetting(t, proto, "app.activeProject", rootTask.Ref().String())
	note := mustCreate(t, recs, "note", values.Map{"title": "Task note"})
	wantSingular(t, note, rootTask)
	if ref, ok := note.Field("task").AsRef(); !ok || ref != rootTask.Ref() {
		t.Errorf("note task property = %s, want %s", ref, rootTask.Ref())
	}
	setActiveProjectSetting(t, proto, "app.inheritActiveProject", false)
	loose := mustCreate(t, recs, "note", values.Map{"title": "Unscoped note"})
	wantRelated(t, loose, "task")
	if _, ok := loose.Field("task").AsRef(); ok {
		t.Error("unscoped note inherited the task property")
	}
}

func TestActiveProjectDefaultsTerminalSpawn(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	recs := proto.Records()
	path := t.TempDir()
	project := mustCreate(t, recs, "project", values.Map{"title": "Active project", "repoPath": path})
	taskDir := t.TempDir()
	root := mustCreate(t, recs, "task", values.Map{"title": "Active root task", "defaultDir": taskDir})
	screen := mountTasksIndex(t, proto)

	tests := []struct {
		name    string
		active  values.Ref
		inherit bool
		args    values.Args
		want    [3]string
	}{
		{"project repo path", project.Ref(), true, nil, [3]string{project.Ref().String(), "", path}},
		{"root task directory", root.Ref(), true, nil, [3]string{"", root.Ref().String(), taskDir}},
		{"explicit directory", project.Ref(), true, values.Args{"cwd": taskDir}, [3]string{project.Ref().String(), "", taskDir}},
		{"explicit task", project.Ref(), true, values.Args{"task": root.Ref()}, [3]string{"", root.Ref().String(), taskDir}},
		{"opt out", project.Ref(), false, nil, [3]string{}},
		{"opt out with explicit project", root.Ref(), false, values.Args{"project": project.Ref()}, [3]string{project.Ref().String(), "", path}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			setActiveProjectSetting(t, proto, "app.activeProject", test.active.String())
			setActiveProjectSetting(t, proto, "app.inheritActiveProject", test.inherit)
			origin := screen
			event := values.InputEvent(values.CommandEvent{Command: values.Command{Verb: "terminal.spawn", Args: test.args}})
			if test.args == nil {
				origin = listKeys(t, proto, origin, "g")
				event = values.KeyEvent{Key: "n", Text: "n"}
			}
			next, effects := collectionEvent(t, proto, origin, event)
			i := slices.IndexFunc(effects, func(effect values.Effect) bool { return effect.Kind == "pty.spawn" })
			if i < 0 || next.Top().Z() != 0 {
				t.Fatalf("terminal.spawn should launch immediately, got effects %v at layer %d", effects, next.Top().Z())
			}
			args := values.Args(effects[i].Payload)
			got := [3]string{args.String("project", ""), args.String("task", ""), args.String("cwd", "")}
			if got != test.want {
				t.Errorf("spawn [project, task, cwd] = %q, want %q", got, test.want)
			}
		})
	}
}

func TestActiveProjectChromeBadge(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	task := mustCreate(t, proto.Records(), "task", values.Map{"title": "Pinned root"})
	screen := mountTasksIndex(t, proto)
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 100, Height: 30}}
	for _, test := range []struct {
		name    string
		active  string
		visible bool
		want    bool
	}{
		{"shown", task.Ref().String(), true, true},
		{"opt out", task.Ref().String(), false, false},
		{"unpinned", "", true, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			setActiveProjectSetting(t, proto, "app.activeProject", test.active)
			setActiveProjectSetting(t, proto, "chrome.showActiveProject", test.visible)
			_, frame, _, err := proto.Step(screen, values.LayoutEvent{}, target)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(frame.String(), "Project · Pinned root") != test.want {
				t.Errorf("want badge visible = %t in frame:\n%s", test.want, frame.String())
			}
		})
	}
}

func setActiveProjectSetting(t *testing.T, proto *subsystems.Prototype, key string, value any) {
	t.Helper()
	mustSet(t, mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: key}), "value", value)
}
