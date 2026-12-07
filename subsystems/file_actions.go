package subsystems

import (
	"encoding/json"
	"fmt"
	"path/filepath"

	"ofam.dev/mtm-next/subsystems/filesystem"
	"ofam.dev/mtm-next/subsystems/values"
)

func (p *Prototype) globalSteps() map[string]func(values.RunState, values.Args) values.RunState {
	steps := p.baseSteps()
	steps["record.property"] = p.stepRecordProperty
	steps["filesystem.cd"] = func(rs values.RunState, args values.Args) values.RunState {
		return rs.Fail(p.filesystem.CD(args.String("path", "")))
	}
	steps["filesystem.parentDir"] = func(rs values.RunState, _ values.Args) values.RunState {
		return rs.Fail(p.filesystem.ParentDir())
	}
	steps["filesystem.rootDir"] = func(rs values.RunState, _ values.Args) values.RunState {
		return rs.Fail(p.filesystem.RootDir())
	}
	steps["filesystem.homeDir"] = func(rs values.RunState, _ values.Args) values.RunState {
		return rs.Fail(p.filesystem.HomeDir())
	}
	steps["filesystem.toggleHidden"] = func(rs values.RunState, _ values.Args) values.RunState {
		return rs.WithValue("", p.filesystem.ToggleHidden())
	}
	steps["filesystem.handleFile"] = p.stepHandleFile
	steps["filesystem.handlers"] = p.stepFileHandlers
	return steps
}

func (p *Prototype) stepRecordProperty(rs values.RunState, args values.Args) values.RunState {
	rec, err := p.readStepRecord(args, "record")
	return rs.WithValue("", rec.Field(args.String("property", "")).Value).Fail(err)
}

func (p *Prototype) readStepRecord(args values.Args, key string) (values.Record, error) {
	if rec, ok := args[key].(values.Record); ok {
		return rec, nil
	}
	ref, ok := args.Ref(key)
	if !ok {
		return values.Record{}, fmt.Errorf("select a record")
	}
	return p.reader.Load(ref)
}

func (p *Prototype) stepHandleFile(rs values.RunState, args values.Args) values.RunState {
	uri := args.String("uri", "")
	handlerID := args.String("handler", "")
	var target *values.Ref
	if ref, ok := args.Ref("ref"); ok {
		target = &ref
	}
	if uri == "" {
		rec, err := p.readStepRecord(args, "ref")
		if err != nil {
			return rs.Fail(err)
		}
		uri = rec.Field("uri").DisplayText()
		if handlerID == "" {
			handlerID = rec.Field("handlerId").DisplayText()
		}
		if ref, ok := rec.Field("target").AsRef(); ok {
			target = &ref
		}
	}
	option, err := p.fileHandlerConfig()
	if err != nil {
		return rs.Fail(err)
	}
	handler, err := p.aiTools.LaunchURI(uri, handlerID, option)
	if err != nil {
		return rs.Fail(err)
	}
	rs = rs.WithValue("", handler.ID())
	tabTarget := rs.Screen().FocusedTabTarget()
	switch handler.Kind() {
	case "view":
		handle := handler.Target()
		content, err := handle.Read()
		if err != nil {
			return rs.Fail(err)
		}
		if target == nil && handle.LocalPath() != "" {
			ref := values.Ref{Kind: filesystem.Kind, ID: handle.LocalPath()}
			target = &ref
		}
		route := values.Route{View: handler.View(), Ref: target, Params: values.Map{"markdown": handler.Content(content.Text)}}
		page, err := p.ui.Open(route)
		if err != nil {
			return rs.Fail(err)
		}
		return rs.WithScreen(rs.Screen().OpenTargetTab(tabTarget, page))
	case "pane":
		path := handler.Target().LocalPath()
		argv := handler.Argv()
		title := filepath.Base(argv[0])
		if path != "" {
			title += " · " + filepath.Base(path)
		}
		return p.stepTerminalSpawn(rs, values.Args{
			"command": argv, "cwd": filepath.Dir(path), "title": title, "tabTarget": tabTarget,
		})
	default:
		return rs
	}
}

func (p *Prototype) stepFileHandlers(rs values.RunState, args values.Args) values.RunState {
	ref, ok := args.Ref("ref")
	if !ok {
		return rs.Fail(fmt.Errorf("filesystem.handlers: select a target"))
	}
	option, err := p.fileHandlerConfig()
	if err != nil {
		return rs.Fail(err)
	}
	rows, err := p.aiTools.HandlerChoices(ref, args.String("uri", ""), option)
	return rs.WithValue("", rows).Fail(err)
}

// fileHandlerConfig reads the same live records edited on Configs and Show.
func (p *Prototype) fileHandlerConfig() (filesystem.HandlerOption, error) {
	set, err := p.config.Query(values.QuerySpec{Kind: "handler"})
	if err != nil {
		return nil, err
	}
	rows := make([]values.Map, 0, set.Len())
	for _, rec := range set.Items() {
		rows = append(rows, rec.Raw())
	}
	b, err := json.Marshal(rows)
	if err != nil {
		return nil, err
	}
	return filesystem.WithHandlerConfig(b)
}
