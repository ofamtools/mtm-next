package subsystems_test

import (
	"context"
	"strings"
	"sync"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/shellio"
	"ofam.dev/mtm-next/subsystems/values"
)

// shellStub records the requests it is handed and answers each with reply.
type shellStub struct {
	mu    sync.Mutex
	calls []shellio.Request
	reply func(shellio.Request) shellio.Result
}

func (s *shellStub) Run(_ context.Context, req shellio.Request) shellio.Result {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, req)
	if s.reply == nil {
		return shellio.Result{Stdout: "out\n"}
	}
	return s.reply(req)
}

func (s *shellStub) last(t *testing.T) shellio.Request {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.calls) == 0 {
		t.Fatal("the shell runner was not called")
	}
	return s.calls[len(s.calls)-1]
}

func shellPrototype(t *testing.T, options ...subsystems.PrototypeOption) (*subsystems.Prototype, *shellStub) {
	t.Helper()
	stub := &shellStub{}
	proto := subsystems.NewPrototype(openTestStore(t, "mtm.db"), nil, append(options, subsystems.WithShellRunner(stub))...)
	return proto, stub
}

// shellOnTask opens the task outline with one task focused.
func shellOnTask(t *testing.T, proto *subsystems.Prototype, fields values.Map) (values.Screen, values.Record) {
	t.Helper()
	task := mustCreate(t, proto.Records(), "task", fields)
	return listKeys(t, proto, openInlineOutline(t, proto, proto.TasksRoute()), "j"), task
}

func shellInput(t *testing.T, screen values.Screen) values.TextInput {
	t.Helper()
	assertViewLayer(t, screen, "classic_cmdline", 1)
	input, ok := collectionRegion(t, screen).Input()
	if !ok || input.Mode() != "insert" {
		t.Fatalf("command line input present %t, mode %q", ok, input.Mode())
	}
	return input
}

func shellRecords(t *testing.T, proto *subsystems.Prototype, kind string) []values.Record {
	t.Helper()
	set, err := proto.Records().Query(values.QuerySpec{Kind: kind})
	if err != nil {
		t.Fatal(err)
	}
	return set.Items()
}

func registerText(t *testing.T, proto *subsystems.Prototype, id string) string {
	t.Helper()
	rec, err := proto.Records().Load(values.Ref{Kind: "register", ID: id})
	if err != nil {
		t.Fatalf("register %s: %v", id, err)
	}
	return rec.Field("value").DisplayText()
}

func TestShellBangOpensInteractiveTerminalTab(t *testing.T) {
	t.Parallel()
	proto, stub := shellPrototype(t)
	dir := t.TempDir()
	start, task := shellOnTask(t, proto, values.Map{"title": "it's a task", "cwd": dir})

	bar := listKeys(t, proto, start, "!")
	shellInput(t, bar)
	bar = prototypeKey(t, proto, bar, "paste", "echo $TITLE")
	done, effects := collectionEvent(t, proto, bar, values.KeyEvent{Key: "enter"})

	assertViewLayer(t, done, start.ActiveRoute().View, 0)
	if len(stub.calls) != 0 {
		t.Fatalf("interactive ! ran background shell runner: %+v", stub.calls)
	}
	var spawn *values.Effect
	for i := range effects {
		if effects[i].Kind == "pty.spawn" {
			spawn = &effects[i]
		}
	}
	if spawn == nil {
		t.Fatalf("expected pty.spawn effect, got %+v", effects)
	}
	args := values.Args(spawn.Payload)
	if got := args.String("title", ""); got != "! echo $TITLE" {
		t.Errorf("spawn title = %q, want %q", got, "! echo $TITLE")
	}
	if got := args.String("cwd", ""); got != dir {
		t.Errorf("spawn cwd = %q, want %q", got, dir)
	}
	if got := args.String("task", ""); got != task.Ref().String() {
		t.Errorf("spawn task = %q, want %q", got, task.Ref().String())
	}
	if got := args.String("tabTarget", ""); got != "" {
		t.Errorf("spawn tabTarget = %q, want empty for new top-level terminal tab", got)
	}
	cmd := args.Strings("command")
	if len(cmd) < 3 || !strings.Contains(cmd[2], `echo 'it'\''s a task'`) {
		t.Errorf("spawn command = %#v, want expanded shell command", cmd)
	}
	if got := registerText(t, proto, "command"); got != "!echo $TITLE" {
		t.Errorf(`": = %q`, got)
	}
}

func TestShellBangRunsInRecordDirAndSavesRun(t *testing.T) {
	t.Parallel()
	proto, stub := shellPrototype(t)
	mustSet(t, mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "shell.interactiveTerminal"}), "value", false)
	stub.reply = func(shellio.Request) shellio.Result {
		return shellio.Result{Stdout: "hello\n", Stderr: "warn\n", ExitCode: 2}
	}
	dir := t.TempDir()
	start, task := shellOnTask(t, proto, values.Map{"title": "it's a task", "cwd": dir})

	bar := listKeys(t, proto, start, "!")
	shellInput(t, bar)
	assertPrototypeFrameText(t, proto, bar, []string{"Shell (!)", "it's a task", "$REF", task.Ref().String(), "$DIR"}, nil)
	if got := registerText(t, proto, "path"); got != task.Ref().String() {
		t.Fatalf(`"%% = %q before the bar opened`, got)
	}
	bar = prototypeKey(t, proto, bar, "paste", "echo $TITLE $HOME")
	done := listKeys(t, proto, bar, "enter")

	assertViewLayer(t, done, start.ActiveRoute().View, 0)
	req := stub.last(t)
	if req.Command != `echo 'it'\''s a task' $HOME` || req.Dir != dir || req.Stdin != "" {
		t.Fatalf("request = %+v", req)
	}
	runs := shellRecords(t, proto, "run")
	if len(runs) != 1 {
		t.Fatalf("%d runs", len(runs))
	}
	run := runs[0]
	for field, want := range map[string]string{
		"title": "! echo $TITLE $HOME", "command": req.Command, "cwd": dir, "runStatus": "failed",
		"exitCode": "2", "output": "hello\nwarn\n", "stderr": "warn\n",
	} {
		if got := run.Field(field).DisplayText(); got != want {
			t.Errorf("run %s = %q, want %q", field, got, want)
		}
	}
	if ref, _ := values.Args(run.Raw()).Ref("task"); ref != task.Ref() {
		t.Errorf("run task = %v", run.Raw()["task"])
	}
	subjects, err := proto.Records().Reader().Related(run.Ref(), "subject")
	if err != nil || len(subjects) != 1 || subjects[0].Ref() != task.Ref() {
		t.Fatalf("run subject = %v, %v", subjects, err)
	}
	if got := registerText(t, proto, "command"); got != "!echo $TITLE $HOME" {
		t.Errorf(`": = %q`, got)
	}
	if _, err := proto.Records().Load(values.Ref{Kind: "register", ID: "unnamed"}); err == nil {
		t.Error("! yanked its output")
	}
}

func TestShellPipeRunsOffTheUIThreadAndYanks(t *testing.T) {
	t.Parallel()
	proto, stub := shellPrototype(t, subsystems.WithAsyncHost())
	stub.reply = func(req shellio.Request) shellio.Result {
		return shellio.Result{Stdout: strings.ToUpper(req.Stdin)}
	}
	start, task := shellOnTask(t, proto, values.Map{"title": "Pipe me", "body": "body text\n"})
	bar := prototypeKey(t, proto, listKeys(t, proto, start, "|"), "paste", "tr a-z A-Z")
	shellInput(t, bar)

	next, effects := collectionEvent(t, proto, bar, values.KeyEvent{Key: "enter"})
	var run *values.Effect
	for i := range effects {
		if effects[i].Kind == subsystems.EffectShellRun {
			run = &effects[i]
		}
	}
	if run == nil || len(stub.calls) != 0 {
		t.Fatalf("enter ran the command on the UI thread: effect %v, %d calls", run, len(stub.calls))
	}
	done, _ := collectionEvent(t, proto, next, proto.RunShell(context.Background(), *run))

	if req := stub.last(t); req.Stdin != "body text\n" || req.Command != "tr a-z A-Z" {
		t.Fatalf("request = %+v", req)
	}
	runs := shellRecords(t, proto, "run")
	if len(runs) != 1 || runs[0].Field("output").DisplayText() != "BODY TEXT\n" || runs[0].Field("runStatus").DisplayText() != "done" {
		t.Fatalf("runs = %v", runs)
	}
	if registerText(t, proto, "unnamed") != "BODY TEXT\n" || registerText(t, proto, "0") != "BODY TEXT\n" {
		t.Fatal("stdout was not yanked")
	}
	assertViewLayer(t, done, start.ActiveRoute().View, 0)
	_ = task
}

func TestShellPipeSendsPropertiesAsJSONWithoutBody(t *testing.T) {
	t.Parallel()
	proto, stub := shellPrototype(t)
	start, _ := shellOnTask(t, proto, values.Map{"title": "No body"})
	listKeys(t, proto, prototypeKey(t, proto, listKeys(t, proto, start, "|"), "paste", "jq .title"), "enter")
	if stdin := stub.last(t).Stdin; !strings.Contains(stdin, `"title": "No body"`) || !strings.HasSuffix(stdin, "}\n") {
		t.Fatalf("stdin = %q", stdin)
	}
}

func TestShellReadCapturesNoteAboutRecord(t *testing.T) {
	t.Parallel()
	proto, stub := shellPrototype(t)
	stub.reply = func(shellio.Request) shellio.Result { return shellio.Result{Stdout: "captured\n"} }
	start, task := shellOnTask(t, proto, values.Map{"title": "Read into me"})
	bar := listKeys(t, proto, start, "g", "!")
	assertPrototypeFrameText(t, proto, bar, []string{"Read shell into note (r!)"}, nil)
	listKeys(t, proto, prototypeKey(t, proto, bar, "paste", "date"), "enter")

	notes := shellRecords(t, proto, "note")
	if len(notes) != 1 || notes[0].Field("title").DisplayText() != "r! date" || notes[0].Field("body").DisplayText() != "captured\n" {
		t.Fatalf("notes = %v", notes)
	}
	about, err := proto.Records().Reader().Related(notes[0].Ref(), "about")
	if err != nil || len(about) != 1 || about[0].Ref() != task.Ref() {
		t.Fatalf("note about = %v, %v", about, err)
	}
	if len(shellRecords(t, proto, "run")) != 0 || registerText(t, proto, "unnamed") != "captured\n" {
		t.Fatal("r! saved a run or did not yank")
	}
}

func TestShellBarHistoryIsPerPrefixAndPastesRegisters(t *testing.T) {
	t.Parallel()
	proto, _ := shellPrototype(t)
	start, task := shellOnTask(t, proto, values.Map{"title": "History"})
	run := func(open []string, line string) {
		bar := prototypeKey(t, proto, listKeys(t, proto, start, open...), "paste", line)
		listKeys(t, proto, bar, "enter")
	}
	run([]string{"!"}, "echo one")
	run([]string{"!"}, "echo two")
	run([]string{"|"}, "wc -l")

	bang := listKeys(t, proto, start, "!")
	for keys, want := range map[string]string{"up": "echo two", "up ctrl+p": "echo one", "up ctrl+p down": "echo two", "up ctrl+n": ""} {
		if got := shellInput(t, listKeys(t, proto, bang, strings.Fields(keys)...)).Value(); got != want {
			t.Errorf("! after %s = %q, want %q", keys, got, want)
		}
	}
	pipe := listKeys(t, proto, start, "|")
	if got := shellInput(t, listKeys(t, proto, pipe, "up", "up")).Value(); got != "wc -l" {
		t.Errorf("| history = %q", got)
	}

	// ctrl+r waits for a register name: % is the focused record, " the last yank.
	pasted := listKeys(t, proto, prototypeKey(t, proto, pipe, "paste", "echo "), "ctrl+r", "%")
	if got := shellInput(t, pasted).Value(); got != "echo "+task.Ref().String() {
		t.Errorf("ctrl+r %% = %q", got)
	}
	pasted = listKeys(t, proto, pasted, "ctrl+u", "ctrl+r", `"`)
	if got := shellInput(t, pasted).Value(); got != "out" {
		t.Errorf(`ctrl+r " = %q`, got)
	}
	// Readline editing and cancel work as in every text input.
	edited := listKeys(t, proto, pasted, "ctrl+a", "x", "ctrl+e", "ctrl+w")
	if got := shellInput(t, edited).Value(); got != "" {
		t.Errorf("readline edit left %q", got)
	}
	assertViewLayer(t, listKeys(t, proto, edited, "ctrl+c"), start.ActiveRoute().View, 0)
}

func TestShellCommandLineSettingUnbindsKeys(t *testing.T) {
	t.Parallel()
	proto, stub := shellPrototype(t)
	start, _ := shellOnTask(t, proto, values.Map{"title": "Opt out"})
	mustSet(t, mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "shell.commandLine"}), "value", false)
	for _, keys := range [][]string{{"!"}, {"|"}, {"g", "!"}} {
		if screen := listKeys(t, proto, start, keys...); screen.ActiveRoute().View == "classic_cmdline" {
			t.Errorf("%v opened the command line with shell.commandLine off", keys)
		}
	}
	// The verb itself stays, and shell.yankOutput turns the yank off.
	mustSet(t, mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "shell.yankOutput"}), "value", false)
	bar, _ := collectionEvent(t, proto, start, values.CommandEvent{Command: values.Command{Verb: "shell.open", Args: values.Args{"prefix": "|"}}})
	listKeys(t, proto, prototypeKey(t, proto, bar, "paste", "cat"), "enter")
	if stub.last(t).Command != "cat" {
		t.Fatal("shell.open did not run with its keys unbound")
	}
	if _, err := proto.Records().Load(values.Ref{Kind: "register", ID: "unnamed"}); err == nil {
		t.Fatal("stdout was yanked with shell.yankOutput off")
	}
}

// TestShellRunUsesTheRealShell drives shell.run with the local /bin/sh: the
// record reaches the command on stdin and the output writes back to it.
func TestShellRunUsesTheRealShell(t *testing.T) {
	t.Parallel()
	proto := subsystems.NewPrototype(openTestStore(t, "mtm.db"), nil)
	start, task := shellOnTask(t, proto, values.Map{"title": "Real", "body": "b\na\n", "cwd": t.TempDir()})
	collectionEvent(t, proto, start, values.CommandEvent{Command: values.Command{Verb: "shell.run", Args: values.Args{
		"command": "sort; test \"$(pwd -P)\" = \"$(cd $DIR && pwd -P)\"", "subject": task.Ref(), "stdin": "record", "writeBack": "body",
	}}})
	runs := shellRecords(t, proto, "run")
	if len(runs) != 1 || runs[0].Field("output").DisplayText() != "a\nb\n" || runs[0].Field("exitCode").DisplayText() != "0" {
		t.Fatalf("runs = %v", runs)
	}
	if body := loadPrototypeRecord(t, proto, task.Ref()).Field("body").DisplayText(); body != "a\nb\n" {
		t.Fatalf("body = %q", body)
	}
}
