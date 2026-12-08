package subsystems

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/filesystem"
	"ofam.dev/mtm-next/subsystems/values"
)

func (p *Prototype) globalSteps() map[string]func(values.RunState, values.Args) values.RunState {
	steps := p.baseSteps()
	steps["context.settings"] = p.stepContextSettings
	steps["record.property"] = p.stepRecordProperty
	steps["filesystem.cd"] = func(rs values.RunState, args values.Args) values.RunState {
		return p.finishDirChange(rs, p.filesystem.CD(args.String("path", "")))
	}
	steps["filesystem.parentDir"] = func(rs values.RunState, _ values.Args) values.RunState {
		return p.finishDirChange(rs, p.filesystem.ParentDir())
	}
	steps["filesystem.rootDir"] = func(rs values.RunState, _ values.Args) values.RunState {
		return p.finishDirChange(rs, p.filesystem.RootDir())
	}
	steps["filesystem.homeDir"] = func(rs values.RunState, _ values.Args) values.RunState {
		return p.finishDirChange(rs, p.filesystem.HomeDir())
	}
	steps["filesystem.toggleHidden"] = func(rs values.RunState, _ values.Args) values.RunState {
		return rs.WithValue("", p.filesystem.ToggleHidden())
	}
	steps["filesystem.handleFile"] = p.stepHandleFile
	steps["filesystem.handlers"] = p.stepFileHandlers
	steps["files.setRoot"] = p.stepFilesSetRoot
	steps["files.bookmarkDir"] = p.stepFilesBookmarkDir
	return steps
}

const fileBookmarksListID = "file-bookmarks"

func resetFocusedListCursor(screen values.Screen) values.Screen {
	return screen.UpdateFocusedRegion(func(cur values.Region) values.Region {
		if cur.Kind() == values.RegionList || cur.Kind() == values.RegionNav {
			return cur.Move(values.Motion{Direction: values.DirTop, Unit: values.UnitEdge})
		}
		return cur
	})
}

func (p *Prototype) finishDirChange(rs values.RunState, err error) values.RunState {
	if err != nil {
		return rs.Fail(err)
	}
	screen, err := resetFocusedListCursor(rs.Screen()).RefreshTop()
	if err != nil {
		return rs.Fail(err)
	}
	screen, err = resetFocusedListCursor(screen).SyncCollections()
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithScreen(screen)
}

func (p *Prototype) stepFilesSetRoot(rs values.RunState, args values.Args) values.RunState {
	path := strings.TrimSpace(args.String("path", ""))
	if path == "" {
		return rs.Fail(fmt.Errorf("files.setRoot: directory path is required"))
	}
	if err := p.filesystem.SetRoot(path); err != nil {
		return rs.Fail(err)
	}
	rs = p.finishDirChange(rs, nil)
	if rs.Err() != nil {
		return rs
	}
	root := p.filesystem.Root()
	return rs.WithScreen(rs.Screen().Notify(values.Toast{
		Message: "Files root: " + root,
		Tone:    "info",
	})).WithValue("", root)
}

func (p *Prototype) stepFilesBookmarkDir(rs values.RunState, args values.Args) values.RunState {
	dirPath, err := p.resolveBookmarkDirPath(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	listRec, err := p.ensureFileBookmarksList()
	if err != nil {
		return rs.Fail(err)
	}
	dirRec, err := p.ensureBookmarkDirectory(dirPath)
	if err != nil {
		return rs.Fail(err)
	}
	if _, err := listRec.Relate("member", dirRec.Ref()); err != nil {
		return rs.Fail(err)
	}
	screen := rs.Screen().AtRev(p.records.Reader().Rev()).Notify(values.Toast{
		Message: "Bookmarked " + dirPath,
		Tone:    "info",
	})
	return rs.WithScreen(screen).WithValue("", dirRec)
}

func (p *Prototype) resolveBookmarkDirPath(rs values.RunState, args values.Args) (string, error) {
	path := strings.TrimSpace(args.String("path", ""))
	if path == "" {
		path = directorySubjectPath(args["subject"])
	}
	if path == "" {
		if raw, ok := rs.Value("$subject"); ok {
			path = directorySubjectPath(raw)
		}
	}
	if path == "" {
		path = p.filesystem.CurrentDir()
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(p.filesystem.CurrentDir(), filepath.FromSlash(path))
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", fmt.Errorf("files.bookmarkDir: %q: %w", path, err)
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", fmt.Errorf("files.bookmarkDir: %q: %w", resolved, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("files.bookmarkDir: %q: expected a directory", resolved)
	}
	return resolved, nil
}

func directorySubjectPath(raw any) string {
	rec, ok := raw.(values.Record)
	if !ok || rec.Kind() != "directory" {
		return ""
	}
	if p := strings.TrimSpace(rec.Field("path").DisplayText()); p != "" {
		return p
	}
	return rec.Ref().ID
}

func (p *Prototype) ensureFileBookmarksList() (values.Record, error) {
	ref := values.Ref{Kind: "list", ID: fileBookmarksListID}
	rec, err := p.records.Load(ref)
	if err == nil || !errors.Is(err, data.ErrNotFound) {
		return rec, err
	}
	return p.records.Create("list", values.Map{
		"id":          fileBookmarksListID,
		"name":        "Bookmarked Directories",
		"description": "Bookmarked filesystem directories",
	})
}

func (p *Prototype) ensureBookmarkDirectory(dirPath string) (values.Record, error) {
	name := filepath.Base(dirPath)
	if name == "" || name == "." {
		name = dirPath
	}
	ref := values.Ref{Kind: "directory", ID: dirPath}
	rec, err := p.records.Load(ref)
	if err != nil {
		if !errors.Is(err, data.ErrNotFound) {
			return values.Record{}, err
		}
		return p.records.Create("directory", values.Map{
			"id":          dirPath,
			"name":        name,
			"path":        dirPath,
			"description": dirPath,
		})
	}
	if rec.Field("path").DisplayText() != dirPath || rec.Field("name").DisplayText() == "" {
		saved, err := rec.Patch(values.Map{
			"name":        name,
			"path":        dirPath,
			"description": dirPath,
		})
		if err != nil {
			return values.Record{}, err
		}
		return saved.Record(), nil
	}
	return rec, nil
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
