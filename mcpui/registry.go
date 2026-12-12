package mcpui

import (
	"context"

	"ofam.dev/mtm-next/data"
)

func (b *Toolbox) dispatcher() *Dispatcher {
	b.dispOnce.Do(func() {
		d := NewDispatcher()
		d.store, d.refreshSchemas, d.groupEnabled = b.store, b.refreshSchemas, b.groupEnabled
		d.callState = func(ctx context.Context) callState {
			getenv := b.envFunc(ctx)
			cs := callState{getenv: getenv, configDir: b.configDir(getenv)}
			if b.Panes != nil && b.Panes.Runtime != nil {
				cs.capturedText = runtimeCapturedText(b.Panes.Runtime)
			}
			return cs
		}
		d.activeTurn = func(paneID string) string {
			if b.ActiveTurn == nil {
				return ""
			}
			return b.ActiveTurn(paneID)
		}
		b.registerAdapters(d)
		b.disp = d
	})
	return b.disp
}

func (b *Toolbox) store() *data.Store {
	for _, st := range []*data.Store{storeOf(b.Data), storeOf(b.Lanes), storeOf(b.Router), storeOf(b.Panes), storeOf(b.Tasks), storeOf(b.Context)} {
		if st != nil {
			return st
		}
	}
	return nil
}

func storeOf(v any) *data.Store {
	switch x := v.(type) {
	case *DataTools:
		if x != nil {
			return x.store
		}
	case *LaneTools:
		if x != nil {
			return x.store
		}
	case *Router:
		if x != nil {
			return x.store
		}
	case *PaneTools:
		if x != nil {
			return x.store
		}
	case *TaskTools:
		if x != nil {
			return x.store
		}
	case *ContextTools:
		if x != nil {
			return x.store
		}
	}
	return nil
}

func (b *Toolbox) groupEnabled(group string) bool {
	m := map[string]bool{
		"ui": b.Router != nil, "lane": b.Lanes != nil, "data": b.Data != nil,
		"triage": b.Triage != nil, "panesearch": b.PaneSearch != nil, "pane": b.Panes != nil,
		"mail": b.Mail != nil, "clipboard": b.Clipboard != nil, "agent": b.Agents != nil,
		"task": b.Tasks != nil, "context": b.Context != nil,
	}
	on, known := m[group]
	return !known || on
}

func (b *Toolbox) registerAdapters(d *Dispatcher) {
	reg(d, "config.access", b.callConfigAccess)
	regCtxAct(d, "work.idea", b.callWorkIdea)
	regCtxAct(d, "refiner.run", b.callRefinerRun)
	regCtxAct(d, "refiner.propose", b.callRefinerPropose)
	regCtxAct(d, "refiner.action", b.callRefinerAction)
	if b.Router != nil {
		regAct(d, "ui.create_page", b.Router.CreatePage)
		regAct(d, "ui.update_page", b.Router.UpdatePage)
		regAct(d, "ui.ask", b.Router.Ask)
		regFn(d, "ui.list_pages", b.Router.ListPages)
	}
	if b.Lanes != nil {
		d.Register("lane.start", b.Lanes.handleStart)
		d.Register("lane.update", b.Lanes.handleUpdate)
		regAgent(d, "lane.log", b.Lanes.Log)
		regAgent(d, "lane.attach", b.Lanes.Attach)
	}
	if b.Data != nil {
		regFn(d, "data.schemas", b.Data.Schemas)
		regFn(d, "data.query", b.Data.Query)
		regFn(d, "data.get", b.Data.Get)
		regFn(d, "data.related", b.Data.Related)
		regFn(d, "data.task_tree", b.Data.TaskTree)
		regFn(d, "data.history", b.Data.History)
		regAgent(d, "data.create_note", b.Data.CreateNote)
		regAgent(d, "data.record_agent_input", b.Data.RecordAgentInput)
		regAgent(d, "data.suggest_command", b.Data.SuggestCommand)
		regAgent(d, "data.create_document", b.Data.CreateDocument)
		regAgent(d, "data.add_context", b.Data.AddContext)
		regAgent(d, "data.log_qa", b.Data.LogQA)
		regCtxAgent(d, "data.create", b.Data.createRecordCtx)
		regAgent(d, "data.update", b.Data.UpdateRecord)
		regAgent(d, "data.relate", b.Data.applyRelate)
		regAgent(d, "data.relation.move", b.Data.RelationMove)
		regAgent(d, "data.inherit_from", b.Data.InheritFrom)
		regAgent(d, "data.derive_links", b.Data.DeriveLinks)
		regAgent(d, "data.retype", b.Data.Retype)
		regAgent(d, "data.duplicate", b.Data.Duplicate)
		regCtxAgent(d, "data.git_sync", b.Data.applyGitSync)
		regAct(d, "data.undo", b.Data.applyUndo)
		regAct(d, "data.prop", b.Data.applyProp)
		regCtxAgent(d, "data.map", b.mapCtx)
	}
	if b.Triage != nil {
		d.Register("triage.ingest", b.Triage.handleIngest)
		regAgent(d, "triage.evaluate", b.Triage.Evaluate)
	}
	if b.PaneSearch != nil {
		regFn(d, "pane.search", b.PaneSearch.Search)
	}
	if b.Panes != nil {
		regCtxAct(d, "pane.spawn", b.Panes.Spawn)
		reg(d, "pane.snapshot", b.Panes.Snapshot)
		reg(d, "pane.send", b.Panes.Send)
		reg(d, "pane.status", b.Panes.Status)
		regCtxAct(d, "pane.close", b.Panes.Close)
		regAct(d, "pane.state", b.Panes.applyState)
		regCtxAct(d, "pane.handoff.refresh", b.Panes.HandoffRefresh)
		regCtxAct(d, "pane.rotate", b.Panes.Rotate)
	}
	if b.Mail != nil {
		regCtxAct(d, "agent.send", b.Mail.Send)
		regCtxAct(d, "agent.inbox", b.Mail.inboxCtx)
		regAct(d, "agent.ack", b.Mail.Ack)
		regCtxAct(d, "agent.reply", b.Mail.Reply)
	}
	if b.Clipboard != nil {
		regCtxAct(d, "clipboard.put", b.Clipboard.putCtx)
		regFn(d, "clipboard.list", b.Clipboard.List)
		regFn(d, "clipboard.get", b.Clipboard.Get)
	}
	if b.Agents != nil {
		reg(d, "agent.profiles", b.Agents.profilesCtx)
		reg(d, "agent.segments", b.Agents.segmentsCtx)
		reg(d, "agent.compose", b.Agents.composeCtx)
	}
	if b.Tasks != nil {
		reg(d, "task.queue", b.Tasks.queueCtx)
		regAgent(d, "task.flag_agent", b.Tasks.FlagAgent)
		regAgent(d, "task.note", b.Tasks.Note)
		regFn(d, "task.thread", b.Tasks.Thread)
		reg(d, "task.dispatch", b.Tasks.dispatchCtx)
		regCtxAct(d, "task.lineage", b.Tasks.runLineage)
	}
	if b.Context != nil {
		regAgent(d, "context.official", b.Context.Official)
		reg(d, "context.project", b.Context.projectCtx)
		regCtxAgent(d, "context.add_official", b.Context.addOfficialCtx)
		regCtxAgent(d, "context.extract", b.Context.Extract)
	}
}
