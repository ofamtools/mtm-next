package subsystems

import (
	"fmt"
	"slices"
	"strings"
	"sync"

	"ofam.dev/mtm-next/subsystems/values"
)

const activeProjectSetting = "app.activeProject"

type activeProjectLabelCache struct {
	mu            sync.RWMutex
	valid         bool
	configRev     int64
	ref           values.Ref
	entityVersion uint64
	storeRev      int64
	label         string
}

func projectScopeRef(settings values.SettingsReader) values.Ref {
	ref, _ := values.ParseRef(settings.String(activeProjectSetting, ""))
	if ref.Kind == "project" || ref.Kind == "task" {
		return ref
	}
	return values.Ref{}
}

func activeProjectScope(settings values.SettingsReader, reader values.GraphReader) values.Scope {
	if !settings.Bool("app.inheritActiveProject", true) {
		return values.Scope{}
	}
	ref := projectScopeRef(settings)
	if ref.IsZero() {
		return values.Scope{}
	}
	if _, err := reader.Load(ref); err != nil {
		return values.Scope{}
	}
	return values.NewScope("").With(ref.Kind, ref)
}

func (p *Prototype) stepPinProject(state values.RunState, args values.Args) values.RunState {
	if ref, ok := args.Ref("ref"); ok {
		if ref.Kind != "project" && ref.Kind != "task" {
			return state.Fail(fmt.Errorf("app.pinProject: expected a project or task ref, got %s", ref))
		}
		if _, err := p.reader.Load(ref); err != nil {
			return state.Fail(err)
		}
		return p.setActiveProject(state, ref.String())
	}
	items, err := values.QueryPickerItems(p.reader, values.QuerySpec{SortBy: "updatedAt", Desc: true},
		[]string{"project", "task"}, "", "")
	if err != nil {
		return state.Fail(err)
	}
	items = slices.DeleteFunc(items, func(record values.Record) bool {
		return record.Kind() == "task" && !record.Field("parent").IsZero()
	})
	return p.stepUIPick(state, values.Args{
		"items": items, "title": "Pin Project", "onPick": "app.pinProject",
	})
}

func (p *Prototype) stepUnpinProject(state values.RunState, _ values.Args) values.RunState {
	return p.setActiveProject(state, "")
}

func (p *Prototype) setActiveProject(state values.RunState, value string) values.RunState {
	return p.stepRecordSet(state, values.Args{
		"record": values.Ref{Kind: "setting", ID: activeProjectSetting},
		"field":  "value", "value": value,
	})
}

func (p *Prototype) activeProjectLabel() string {
	if !p.settings.Bool("chrome.showActiveProject", true) {
		return ""
	}
	ref := projectScopeRef(p.settings)
	if ref.IsZero() {
		return ""
	}
	if syncer, ok := p.reader.(interface{ SyncLocalWrites() }); ok {
		syncer.SyncLocalWrites()
	}
	configRev := p.config.Rev()
	entityVer := p.records.EntityCache().Version(ref)
	var storeRev int64
	if entityVer == 0 {
		storeRev = p.records.Reader().Rev()
	}
	p.activeProjectCache.mu.RLock()
	if p.activeProjectCache.valid &&
		p.activeProjectCache.configRev == configRev &&
		p.activeProjectCache.ref == ref &&
		p.activeProjectCache.entityVersion == entityVer &&
		(entityVer != 0 || p.activeProjectCache.storeRev == storeRev) {
		label := p.activeProjectCache.label
		p.activeProjectCache.mu.RUnlock()
		return label
	}
	p.activeProjectCache.mu.RUnlock()

	label := ref.String()
	if record, err := p.reader.Load(ref); err == nil {
		label = record.Title()
	}
	entityVer = p.records.EntityCache().Version(ref)
	if entityVer == 0 {
		storeRev = p.records.Reader().Rev()
	}
	p.activeProjectCache.mu.Lock()
	p.activeProjectCache.valid = true
	p.activeProjectCache.configRev = configRev
	p.activeProjectCache.ref = ref
	p.activeProjectCache.entityVersion = entityVer
	p.activeProjectCache.storeRev = storeRev
	p.activeProjectCache.label = label
	p.activeProjectCache.mu.Unlock()
	return label
}

func (p *Prototype) terminalProjectArgs(args values.Args) (project, task values.Ref, cwd string) {
	project, _ = args.Ref("project")
	task, _ = args.Ref("task")
	if project.IsZero() && task.IsZero() {
		scope := activeProjectScope(p.settings, p.reader)
		project, _ = scope.Ref("project")
		task, _ = scope.Ref("task")
	}
	cwd = strings.TrimSpace(args.String("cwd", ""))
	if cwd != "" {
		return project, task, cwd
	}
	for _, ref := range []values.Ref{project, task} {
		if ref.IsZero() {
			continue
		}
		if record, err := p.reader.Load(ref); err == nil {
			for _, field := range []string{"path", "repoPath", "defaultDir"} {
				if path := strings.TrimSpace(record.Field(field).DisplayText()); path != "" {
					return project, task, path
				}
			}
		}
	}
	return project, task, ""
}
