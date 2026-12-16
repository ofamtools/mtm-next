package subsystems

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/clipboard"
	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/shellio"
	"ofam.dev/mtm-next/subsystems/values"
)

// EffectShellRun asks the host to run Prototype.RunShell off the UI thread
// and to step the command event it returns.
const EffectShellRun = "shell.run"

// WithShellRunner replaces the local /bin/sh with runner.
func WithShellRunner(runner shellio.Runner) PrototypeOption {
	return func(opts *prototypeOptions) { opts.shellRunner = runner }
}

func (p *Prototype) registerShellSteps(steps map[string]func(values.RunState, values.Args) values.RunState) {
	steps["shell.open"] = p.stepShellOpen
	steps["shell.run"] = p.stepShellRun
	steps["shell.finished"] = p.stepShellFinished
	steps["register.yank"] = p.stepRegisterYank
	steps["register.insert"] = p.stepRegisterInsert
}

// shellSubject is the record a command line is about: the named subject,
// else the row the focused region selects, else the page's own record.
func (p *Prototype) shellSubject(rs values.RunState, args values.Args) (values.Record, bool) {
	ref, ok := args.Ref("subject")
	if !ok {
		ref, ok = values.Args(rs.Values()).Ref("$subject")
	}
	if !ok {
		page := rs.Screen().Top().Page()
		if region, found := page.FocusedRegion(); found {
			if rec, selected := region.Selected(); selected {
				ref, ok = rec.Ref(), true
			}
		}
		if route := page.Route(); !ok && route.Ref != nil {
			ref, ok = *route.Ref, true
		}
	}
	if !ok {
		return values.Record{}, false
	}
	rec, err := p.reader.Load(ref)
	return rec, err == nil
}

// shellContext names the subject for the shell: the variables a command
// line may expand and the directory it runs in.
func shellContext(rec values.Record, found bool) (vars map[string]string, dir string) {
	vars = map[string]string{}
	if !found {
		return vars, ""
	}
	home, _ := os.UserHomeDir()
	text := func(names ...string) string {
		for _, name := range names {
			if v := rec.Field(name).DisplayText(); v != "" {
				return v
			}
		}
		return ""
	}
	vars["REF"], vars["ID"], vars["TITLE"] = rec.Ref().String(), rec.Ref().ID, rec.Title()
	if file := text("filePath", "path"); file != "" {
		vars["FILE"] = shellio.ExpandHome(file, home)
		dir = filepath.Dir(vars["FILE"])
	} else if url := text("url"); url != "" {
		vars["FILE"] = url
	}
	if d := text("defaultDir", "cwd"); d != "" {
		dir = shellio.ExpandHome(d, home)
	}
	if dir != "" {
		vars["DIR"] = dir
	}
	return vars, dir
}

// shellStdin is the subject as text: its body, else every stored property
// as indented JSON.
func shellStdin(rec values.Record) string {
	if body := rec.Field("body").DisplayText(); body != "" {
		return body
	}
	raw, err := json.MarshalIndent(rec.Raw(), "", "  ")
	if err != nil {
		return rec.Ref().String()
	}
	return string(raw) + "\n"
}

// shellHint lists what the command line expands, in a stable order.
func shellHint(hint string, vars map[string]string) string {
	names := make([]string, 0, len(vars))
	for name := range vars {
		names = append(names, name)
	}
	slices.Sort(names)
	lines := []string{hint}
	for _, name := range names {
		lines = append(lines, fmt.Sprintf("- `$%s` %s", name, vars[name]))
	}
	return strings.Join(lines, "\n")
}

func nestedArgs(v any) values.Args {
	switch m := v.(type) {
	case values.Args:
		return m
	case values.Map:
		return values.Args(m)
	}
	return nil
}

// stepShellOpen opens the command-line overlay for one prefix. What a
// prefix means (its title, what it reads on stdin, what it captures) is the
// "modes" data of the verb's own definition.
func (p *Prototype) stepShellOpen(rs values.RunState, args values.Args) values.RunState {
	prefix := args.String("prefix", "!")
	mode := nestedArgs(nestedArgs(args["modes"])[prefix])
	if mode == nil {
		return rs.Fail(fmt.Errorf("Shell prefix %q has no mode in the shell.open definition", prefix))
	}
	subject, found := p.shellSubject(rs, args)
	vars, _ := shellContext(subject, found)
	title := mode.String("title", "Shell")
	if found {
		// "% names the focused record before the bar opens, so ctrl+r % pastes it.
		path := vars["FILE"]
		if path == "" {
			path = vars["REF"]
		}
		if err := p.setRegister(registerPath, clipboard.NewValue(clipboard.ValueSpec{Text: path, Origin: subject.Ref().String()})); err != nil {
			return rs.Fail(err)
		}
		title += " · " + subject.Title()
	}
	overlay, err := p.ui.Open(values.Route{View: args.String("view", "classic_cmdline"), Params: values.Map{
		"title": title, "markdown": shellHint(mode.String("hint", ""), vars),
	}})
	if err != nil {
		return rs.Fail(err)
	}
	run := values.Args{"prefix": prefix}
	for _, name := range []string{"stdin", "capture", "yank", "writeBack", "interactive"} {
		if v, ok := mode[name]; ok {
			run[name] = v
		}
	}
	if found {
		run["subject"] = subject.Ref()
	}
	submitVerb := args.String("submitVerb", "shell.run")
	close := func(rs values.RunState) values.RunState { return rs.WithScreen(rs.Screen().Pop()) }
	input := values.NewTextInput(overlay.FocusID()+"/input", prefix, "", "insert", func(rs values.RunState, text string) values.RunState {
		run["command"] = text
		return close(rs).Invoke(values.Command{Verb: submitVerb, Args: run})
	}, close).WithHistory(p.shell.History(prefix))
	overlay = overlay.UpdateRegion(overlay.FocusID(), func(region values.Region) values.Region { return region.WithInput(input) })
	return rs.WithScreen(rs.Screen().AtRev(p.reader.Rev()).Push(overlay))
}

// stepShellRun expands one command line against its subject and runs it:
// through the host's effect when one is attached, else at once.
func (p *Prototype) stepShellRun(rs values.RunState, args values.Args) values.RunState {
	raw := strings.TrimSpace(args.String("command", ""))
	if raw == "" {
		return rs.WithScreen(rs.Screen().Notify(values.Toast{Message: "Empty shell command", Tone: "warning"}))
	}
	prefix := args.String("prefix", "!")
	subject, found := p.shellSubject(rs, args)
	vars, dir := shellContext(subject, found)
	expanded := shellio.Expand(raw, vars)
	workDir := cmp.Or(args.String("dir", ""), dir)
	p.shell.Remember(prefix, raw, p.settings.Int("shell.historyLimit", 200))
	if err := p.setRegister(registerCommand, clipboard.NewValue(clipboard.ValueSpec{Text: prefix + raw})); err != nil {
		return rs.Fail(err)
	}
	if args.Bool("interactive", false) && p.settings.Bool("shell.interactiveTerminal", true) &&
		args.String("stdin", "none") != "record" && args.String("writeBack", "") == "" {
		spawnArgs := values.Args{
			"title":   prefix + " " + raw,
			"command": interactiveShellCommand(expanded),
		}
		if workDir != "" {
			spawnArgs["cwd"] = workDir
		}
		if found {
			switch subject.Kind() {
			case "task":
				spawnArgs["task"] = subject.Ref()
				if proj := terminalScopeRef(subject, "project"); !proj.IsZero() {
					spawnArgs["project"] = proj
				}
			case "project":
				spawnArgs["project"] = subject.Ref()
			default:
				if task := terminalScopeRef(subject, "task"); !task.IsZero() {
					spawnArgs["task"] = task
				}
				if proj := terminalScopeRef(subject, "project"); !proj.IsZero() {
					spawnArgs["project"] = proj
				}
			}
		}
		return rs.Invoke(values.Command{Verb: "terminal.spawn", Args: spawnArgs})
	}
	payload := values.Map{
		"prefix": prefix, "raw": raw, "command": expanded,
		"dir": workDir, "stdin": args.String("input", ""),
		"capture": args.String("capture", "run"), "yank": args.Bool("yank", false),
		"writeBack": args.String("writeBack", ""),
	}
	if found {
		payload["subject"] = subject.Ref().String()
		if args.String("stdin", "") == "record" {
			payload["stdin"] = shellStdin(subject)
		}
	}
	fx := values.Effect{Kind: EffectShellRun, Payload: payload}
	if !p.asyncHost {
		return rs.Invoke(p.RunShell(context.Background(), fx).Command)
	}
	return rs.WithScreen(rs.Screen().Notify(values.Toast{Message: "Running " + prefix + " " + raw, Tone: "info"})).WithEffect(fx)
}

func interactiveShellCommand(command string) []string {
	shell := cmp.Or(strings.TrimSpace(os.Getenv("SHELL")), "/bin/sh")
	switch filepath.Base(shell) {
	case "zsh", "bash":
		return []string{shell, "-lic", command + "\nexec " + shell}
	default:
		return []string{shell, "-c", command + "; exec " + shell}
	}
}

// RunShell executes a shell.run effect off the UI thread and returns the
// ordinary completion command. The host supplies its lifetime context.
func (p *Prototype) RunShell(ctx context.Context, fx values.Effect) values.CommandEvent {
	in := values.Args(fx.Payload)
	res := p.shell.Run(ctx, shellio.Request{
		Command: in.String("command", ""), Dir: in.String("dir", ""), Stdin: in.String("stdin", ""),
		Limit:   p.settings.Int("shell.outputLimit", 1<<20),
		Timeout: time.Duration(p.settings.Int("shell.timeoutSeconds", 600)) * time.Second,
	})
	out := values.Args{}
	for key, value := range fx.Payload {
		out[key] = value
	}
	delete(out, "stdin")
	out["stdout"], out["stderr"], out["exitCode"], out["error"] = res.Stdout, res.Stderr, res.ExitCode, res.Error
	out["truncated"] = res.Truncated
	out["startedAt"], out["finishedAt"] = res.StartedAt.UTC().Format(time.RFC3339), res.FinishedAt.UTC().Format(time.RFC3339)
	out["durationMs"] = int(res.Duration().Milliseconds())
	return values.CommandEvent{Command: values.Command{Verb: "shell.finished", Args: out}}
}

// stepShellFinished stores what a finished command wrote: a run or a note
// linked to the subject, the unnamed register, and the subject's own field
// when the mode writes back.
func (p *Prototype) stepShellFinished(rs values.RunState, args values.Args) values.RunState {
	stdout, stderr, exit := args.String("stdout", ""), args.String("stderr", ""), args.Int("exitCode", 0)
	failure := args.String("error", "")
	ok := failure == "" && exit == 0
	subject, hasSubject := args.Ref("subject")
	title := args.String("prefix", "!") + " " + args.String("raw", args.String("command", ""))
	done := []string{fmt.Sprintf("%s finished (exit %d)", title, exit)}
	if failure != "" {
		done = []string{title + " failed: " + failure}
	}
	var saved values.Ref
	switch capture := args.String("capture", "run"); capture {
	case "run":
		status := "done"
		if !ok {
			status = "failed"
		}
		fields := values.Map{
			"title": title, "command": args.String("command", ""), "runStatus": status, "exitCode": exit,
			"output": stdout + stderr, "stderr": stderr, "outputTruncated": args.Bool("truncated", false),
			"startedAt": args.String("startedAt", ""), "finishedAt": args.String("finishedAt", ""),
			"durationMs": args.Int("durationMs", 0),
		}
		if dir := args.String("dir", ""); dir != "" {
			fields["cwd"] = dir
		}
		if hasSubject && subject.Kind == "task" {
			fields["task"] = subject
		}
		rec, err := p.records.Create("run", fields)
		if err != nil {
			return rs.Fail(err)
		}
		saved = rec.Ref()
		if hasSubject {
			if _, err := p.records.RelateEdge(saved, "subject", subject, ""); err != nil {
				return rs.Fail(err)
			}
		}
		done = append(done, "saved as run")
	case "note":
		if stdout == "" && !ok {
			return rs.Fail(fmt.Errorf("%s wrote nothing to capture: %s", title, strings.TrimSpace(failure+" "+stderr)))
		}
		spec := records.CreateNoteSpec{Title: title, Body: stdout}
		if hasSubject {
			spec.About = &subject
		}
		note, err := p.records.CreateNote(spec)
		if err != nil {
			return rs.Fail(err)
		}
		if rec, isRecord := note["note"].(*data.Record); isRecord && rec != nil {
			saved = values.Ref{Kind: rec.Ref().Kind, ID: rec.Ref().ID}
		}
		done = append(done, "captured as note")
	case "none":
	default:
		return rs.Fail(fmt.Errorf("Shell capture %q is not run, note or none", capture))
	}
	if field := args.String("writeBack", ""); field != "" && hasSubject && ok {
		rec, err := p.reader.Load(subject)
		if err == nil {
			_, err = rec.Set(field, stdout)
		}
		if err != nil {
			return rs.Fail(err)
		}
		done = append(done, "wrote "+field)
	}
	if args.Bool("yank", false) && stdout != "" && p.settings.Bool("shell.yankOutput", true) {
		if err := p.yankRegister(clipboard.NewValue(clipboard.ValueSpec{Text: stdout, Origin: saved.String()})); err != nil {
			return rs.Fail(err)
		}
		done = append(done, "yanked")
	}
	tone := "success"
	if !ok {
		tone = "warning"
	}
	screen, err := rs.Screen().AtRev(p.reader.Rev()).RefreshTop()
	if err != nil {
		screen = rs.Screen()
	}
	return rs.WithScreen(screen.Notify(values.Toast{Message: strings.Join(done, " · "), Tone: tone})).
		WithValue("", values.Map{"ref": saved, "stdout": stdout, "stderr": stderr, "exitCode": exit, "error": failure})
}
