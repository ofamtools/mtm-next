package mcpui

import (
	"cmp"
	"context"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/panesearch"
)

func (b *Toolbox) dispatcher() *Dispatcher {
	b.dispOnce.Do(func() {
		d := NewDispatcher()
		d.store = b.store
		d.getenv = b.envFunc
		d.activeTurn = func(paneID string) string {
			if b.ActiveTurn == nil {
				return ""
			}
			return b.ActiveTurn(paneID)
		}
		d.refreshSchemas = b.refreshSchemas
		d.groupEnabled = b.groupEnabled
		b.registerAdapters(d)
		b.disp = d
	})
	return b.disp
}

func (b *Toolbox) store() *data.Store {
	switch {
	case b.Data != nil && b.Data.store != nil:
		return b.Data.store
	case b.Lanes != nil && b.Lanes.store != nil:
		return b.Lanes.store
	case b.Router != nil && b.Router.store != nil:
		return b.Router.store
	case b.Panes != nil && b.Panes.store != nil:
		return b.Panes.store
	case b.Tasks != nil && b.Tasks.store != nil:
		return b.Tasks.store
	case b.Context != nil && b.Context.store != nil:
		return b.Context.store
	default:
		return nil
	}
}

func (b *Toolbox) groupEnabled(group string) bool {
	switch group {
	case "ui":
		return b.Router != nil
	case "lane":
		return b.Lanes != nil
	case "data":
		return b.Data != nil
	case "triage":
		return b.Triage != nil
	case "panesearch":
		return b.PaneSearch != nil
	case "pane":
		return b.Panes != nil
	case "mail":
		return b.Mail != nil
	case "clipboard":
		return b.Clipboard != nil
	case "agent":
		return b.Agents != nil
	case "task":
		return b.Tasks != nil
	case "context":
		return b.Context != nil
	default:
		return true
	}
}

func (b *Toolbox) dataFor(ctx context.Context) DataTools {
	dt := *b.Data
	dt.Getenv = b.envFunc(ctx)
	return dt
}

func (b *Toolbox) panesFor(ctx context.Context) PaneTools {
	pt := *b.Panes
	pt.ConfigDir = cmp.Or(pt.ConfigDir, b.configDir(b.envFunc(ctx)))
	return pt
}

func (b *Toolbox) mailFor(ctx context.Context) MailTools {
	mt := *b.Mail
	mt.Getenv = b.envFunc(ctx)
	return mt
}

func (b *Toolbox) clipboardFor(ctx context.Context) ClipboardTools {
	ct := *b.Clipboard
	ct.Getenv = b.envFunc(ctx)
	return ct
}

func (b *Toolbox) agentsFor(ctx context.Context) AgentProfileTools {
	at := *b.Agents
	at.Getenv = b.envFunc(ctx)
	return at
}

func (b *Toolbox) tasksFor(ctx context.Context) TaskTools {
	tt := *b.Tasks
	tt.ConfigDir = b.configDir(b.envFunc(ctx))
	return tt
}

func (b *Toolbox) contextFor(ctx context.Context) ContextTools {
	getenv := b.envFunc(ctx)
	ct := *b.Context
	ct.Getenv = getenv
	if ct.ConfigDir == "" {
		ct.ConfigDir = b.configDir(getenv)
	}
	if ct.CapturedText == nil && b.Panes != nil && b.Panes.Runtime != nil {
		ct.CapturedText = runtimeCapturedText(b.Panes.Runtime)
	}
	return ct
}

func (b *Toolbox) registerAdapters(d *Dispatcher) {
	b.registerUILaneConfigAdapters(d)
	b.registerDataAdapters(d)
	b.registerPaneAgentTaskContextAdapters(d)
}

func (b *Toolbox) registerUILaneConfigAdapters(d *Dispatcher) {
	// ui
	d.Register("ui.create_page", Typed(func(ctx context.Context, a CreatePageArgs) (*PageResult, error) {
		return b.Router.CreatePage(ActorFromContext(ctx), a)
	}))
	d.Register("ui.update_page", Typed(func(ctx context.Context, a UpdatePageArgs) (*PageResult, error) {
		return b.Router.UpdatePage(ActorFromContext(ctx), a)
	}))
	d.Register("ui.ask", Typed(func(ctx context.Context, a AskArgs) (*PageResult, error) {
		return b.Router.Ask(ActorFromContext(ctx), a)
	}))
	d.Register("ui.list_pages", Typed(func(_ context.Context, a ListPagesArgs) (*ListPagesResult, error) {
		return b.Router.ListPages(a)
	}))

	// lane
	d.Register("lane.start", Typed(func(ctx context.Context, a LaneStartArgs) (*LaneResult, error) {
		lanes := b.lanesFor(ctx, b.envFunc(ctx))
		return lanes.Start(callActor(ctx, a.By), a)
	}))
	d.Register("lane.update", Typed(func(ctx context.Context, a LaneUpdateArgs) (*LaneResult, error) {
		lanes := b.lanesFor(ctx, b.envFunc(ctx))
		return lanes.Update(callActor(ctx, a.By), a)
	}))
	d.Register("lane.log", Typed(func(ctx context.Context, a LaneLogArgs) (*LaneLogResult, error) {
		lanes := b.lanesFor(ctx, b.envFunc(ctx))
		return lanes.Log(callActor(ctx, a.By), a)
	}))
	d.Register("lane.attach", Typed(func(ctx context.Context, a LaneAttachArgs) (*LaneAttachResult, error) {
		lanes := b.lanesFor(ctx, b.envFunc(ctx))
		return lanes.Attach(callActor(ctx, a.By), a)
	}))

	// config
	d.Register("config.access", Typed(func(ctx context.Context, a configAccessArgs) (any, error) {
		return b.callConfigAccess(a, b.envFunc(ctx))
	}))

	// work
	d.Register("work.idea", Typed(func(ctx context.Context, a workIdeaOpArgs) (WorkIdeaResult, error) {
		return NewWorkIdeaTools(b.store()).run(ActorFromContext(ctx), a)
	}))

	// refiner
	d.Register("refiner.run", Typed(func(ctx context.Context, a refinerTaskArgs) (RefinerRunResult, error) {
		return b.callRefinerRun(ctx, ActorFromContext(ctx), a, b.envFunc(ctx))
	}))
	d.Register("refiner.propose", Typed(func(ctx context.Context, a data.RefineProposalRequest) (any, error) {
		return b.callRefinerPropose(ActorFromContext(ctx), a, b.envFunc(ctx))
	}))
	d.Register("refiner.action", Typed(func(ctx context.Context, a refinerActionArgs) (any, error) {
		return b.callRefinerAction(ActorFromContext(ctx), a, b.envFunc(ctx))
	}))
}

func (b *Toolbox) registerDataAdapters(d *Dispatcher) {
	d.Register("data.schemas", Typed(func(ctx context.Context, a SchemasArgs) (*SchemasResult, error) {
		dt := b.dataFor(ctx)
		return dt.Schemas(a)
	}))
	d.Register("data.query", Typed(func(ctx context.Context, a QueryArgs) (*QueryResult, error) {
		dt := b.dataFor(ctx)
		return dt.Query(a)
	}))
	d.Register("data.get", Typed(func(ctx context.Context, a GetArgs) (*data.Record, error) {
		dt := b.dataFor(ctx)
		return dt.Get(a)
	}))
	d.Register("data.related", Typed(func(ctx context.Context, a RelatedArgs) (*RelatedResult, error) {
		dt := b.dataFor(ctx)
		return dt.Related(a)
	}))
	d.Register("data.task_tree", Typed(func(ctx context.Context, a TaskTreeArgs) (*TaskTreeResult, error) {
		dt := b.dataFor(ctx)
		return dt.TaskTree(a)
	}))
	d.Register("data.history", Typed(func(ctx context.Context, a HistoryArgs) (*HistoryResult, error) {
		dt := b.dataFor(ctx)
		return dt.History(a)
	}))
	d.Register("data.create_note", Typed(func(ctx context.Context, a CreateNoteArgs) (*CreateNoteResult, error) {
		dt := b.dataFor(ctx)
		return dt.CreateNote(callActor(ctx, a.By), a)
	}))
	d.Register("data.record_agent_input", Typed(func(ctx context.Context, a RecordAgentInputArgs) (*data.Record, error) {
		dt := b.dataFor(ctx)
		return dt.RecordAgentInput(callActor(ctx, a.By), a)
	}))
	d.Register("data.suggest_command", Typed(func(ctx context.Context, a SuggestCommandArgs) (*SuggestCommandResult, error) {
		dt := b.dataFor(ctx)
		return dt.SuggestCommand(callActor(ctx, a.By), a)
	}))
	d.Register("data.create_document", Typed(func(ctx context.Context, a CreateDocumentArgs) (*CreateDocumentResult, error) {
		dt := b.dataFor(ctx)
		return dt.CreateDocument(callActor(ctx, a.By), a)
	}))
	d.Register("data.add_context", Typed(func(ctx context.Context, a AddContextArgs) (*AddContextResult, error) {
		dt := b.dataFor(ctx)
		return dt.AddContext(callActor(ctx, a.By), a)
	}))
	d.Register("data.log_qa", Typed(func(ctx context.Context, a LogQAArgs) (*LogQAResult, error) {
		dt := b.dataFor(ctx)
		return dt.LogQA(callActor(ctx, a.By), a)
	}))
	d.Register("data.create", Typed(func(ctx context.Context, a CreateRecordArgs) (*data.Record, error) {
		dt := b.dataFor(ctx)
		return dt.CreateRecord(callActor(ctx, a.By), a)
	}))
	d.Register("data.update", Typed(func(ctx context.Context, a UpdateRecordArgs) (*data.Record, error) {
		dt := b.dataFor(ctx)
		return dt.UpdateRecord(callActor(ctx, a.By), a)
	}))
	d.Register("data.relate", Typed(func(ctx context.Context, a relateOpArgs) (map[string]any, error) {
		dt := b.dataFor(ctx)
		if a.Op == "unrelate" {
			return dt.Unrelate(callActor(ctx, a.By), a.RelateArgs)
		}
		return dt.Relate(callActor(ctx, a.By), a.RelateArgs)
	}))
	d.Register("data.relation.move", Typed(func(ctx context.Context, a RelationMoveArgs) (data.RelationMoveResult, error) {
		dt := b.dataFor(ctx)
		return dt.RelationMove(callActor(ctx, a.By), a)
	}))
	d.Register("data.inherit_from", Typed(func(ctx context.Context, a InheritFromArgs) (map[string]any, error) {
		dt := b.dataFor(ctx)
		return dt.InheritFrom(callActor(ctx, a.By), a)
	}))
	d.Register("data.derive_links", Typed(func(ctx context.Context, a DeriveLinksArgs) (map[string]any, error) {
		dt := b.dataFor(ctx)
		return dt.DeriveLinks(callActor(ctx, a.By), a)
	}))
	d.Register("data.retype", Typed(func(ctx context.Context, a RetypeArgs) (map[string]any, error) {
		dt := b.dataFor(ctx)
		return dt.Retype(callActor(ctx, a.By), a)
	}))
	d.Register("data.duplicate", Typed(func(ctx context.Context, a DuplicateArgs) (map[string]any, error) {
		dt := b.dataFor(ctx)
		return dt.Duplicate(callActor(ctx, a.By), a)
	}))
	d.Register("data.git_sync", Typed(func(ctx context.Context, a gitSyncOpArgs) (map[string]any, error) {
		dt := b.dataFor(ctx)
		return dt.GitSync(ctx, callActor(ctx, a.By), a.Mode, a.GitSyncArgs)
	}))
	d.Register("data.undo", Typed(func(ctx context.Context, a undoOpArgs) (*UndoToolResult, error) {
		dt := b.dataFor(ctx)
		return dt.applyUndo(ActorFromContext(ctx), a)
	}))
	d.Register("data.prop", Typed(func(ctx context.Context, a propOpArgs) (map[string]any, error) {
		dt := b.dataFor(ctx)
		return dt.applyProp(ActorFromContext(ctx), a)
	}))
	d.Register("data.map", Typed(func(ctx context.Context, a MapArgs) (*MapResult, error) {
		return b.Map(callActor(ctx, a.By), a, b.envFunc(ctx))
	}))
}

func (b *Toolbox) registerPaneAgentTaskContextAdapters(d *Dispatcher) {
	// triage
	d.Register("triage.ingest", Typed(func(ctx context.Context, a TriageIngestArgs) (*TriageResult, error) {
		return b.Triage.Ingest(callActor(ctx, a.By), a)
	}))
	d.Register("triage.evaluate", Typed(func(ctx context.Context, a TriageEvaluateArgs) (*TriageResult, error) {
		return b.Triage.Evaluate(callActor(ctx, a.By), a)
	}))

	// panesearch
	d.Register("pane.search", Typed(func(_ context.Context, a PaneSearchArgs) (*panesearch.SearchResult, error) {
		return b.PaneSearch.Search(a)
	}))

	// pane
	d.Register("pane.spawn", Typed(func(ctx context.Context, a PaneSpawnArgs) (PaneSpawnResult, error) {
		pt := b.panesFor(ctx)
		return pt.Spawn(ctx, ActorFromContext(ctx), a)
	}))
	d.Register("pane.snapshot", Typed(func(ctx context.Context, a PaneSnapshotArgs) (PaneSnapshotResult, error) {
		pt := b.panesFor(ctx)
		return pt.Snapshot(ctx, a)
	}))
	d.Register("pane.send", Typed(func(ctx context.Context, a PaneSendArgs) (PaneSendResult, error) {
		pt := b.panesFor(ctx)
		return pt.Send(ctx, a)
	}))
	d.Register("pane.status", Typed(func(ctx context.Context, a PaneStatusArgs) (PaneStatusResult, error) {
		pt := b.panesFor(ctx)
		return pt.Status(ctx, a)
	}))
	d.Register("pane.close", Typed(func(ctx context.Context, a PaneCloseArgs) (PaneCloseResult, error) {
		pt := b.panesFor(ctx)
		return pt.Close(ctx, ActorFromContext(ctx), a)
	}))
	d.Register("pane.state", Typed(func(ctx context.Context, a paneStateOpArgs) (PaneStateResult, error) {
		pt := b.panesFor(ctx)
		if a.State == data.PaneStateDeprecated {
			return pt.Deprecate(ActorFromContext(ctx), a.PaneStateArgs)
		}
		return pt.Undeprecate(ActorFromContext(ctx), a.PaneStateArgs)
	}))
	d.Register("pane.handoff.refresh", Typed(func(ctx context.Context, a PaneHandoffRefreshArgs) (HandoffResult, error) {
		pt := b.panesFor(ctx)
		return pt.HandoffRefresh(ctx, ActorFromContext(ctx), a)
	}))
	d.Register("pane.rotate", Typed(func(ctx context.Context, a PaneRotateArgs) (PaneRotateResult, error) {
		pt := b.panesFor(ctx)
		return pt.Rotate(ctx, ActorFromContext(ctx), a)
	}))

	// mail
	d.Register("agent.send", Typed(func(ctx context.Context, a AgentSendArgs) (AgentSendResult, error) {
		mt := b.mailFor(ctx)
		return mt.Send(ctx, ActorFromContext(ctx), a)
	}))
	d.Register("agent.inbox", Typed(func(ctx context.Context, a AgentInboxArgs) (AgentInboxResult, error) {
		mt := b.mailFor(ctx)
		return mt.Inbox(ActorFromContext(ctx), a)
	}))
	d.Register("agent.ack", Typed(func(ctx context.Context, a AgentAckArgs) (AgentAckResult, error) {
		mt := b.mailFor(ctx)
		return mt.Ack(ActorFromContext(ctx), a)
	}))
	d.Register("agent.reply", Typed(func(ctx context.Context, a AgentReplyArgs) (AgentSendResult, error) {
		mt := b.mailFor(ctx)
		return mt.Reply(ctx, ActorFromContext(ctx), a)
	}))

	// clipboard
	d.Register("clipboard.put", Typed(func(ctx context.Context, a ClipboardPutArgs) (ClipboardClipResult, error) {
		ct := b.clipboardFor(ctx)
		return ct.Put(ActorFromContext(ctx), a)
	}))
	d.Register("clipboard.list", Typed(func(ctx context.Context, a ClipboardListArgs) (ClipboardListResult, error) {
		ct := b.clipboardFor(ctx)
		return ct.List(a)
	}))
	d.Register("clipboard.get", Typed(func(ctx context.Context, a ClipboardGetArgs) (ClipboardClipResult, error) {
		ct := b.clipboardFor(ctx)
		return ct.Get(a)
	}))

	// agent profiles & segments
	d.Register("agent.profiles", Typed(func(ctx context.Context, a AgentProfilesArgs) (AgentProfilesResult, error) {
		at := b.agentsFor(ctx)
		return at.Profiles(a)
	}))
	d.Register("agent.segments", Typed(func(ctx context.Context, a AgentSegmentsArgs) (AgentSegmentsResult, error) {
		at := b.agentsFor(ctx)
		return at.Segments(a)
	}))
	d.Register("agent.compose", Typed(func(ctx context.Context, a AgentComposeArgs) (any, error) {
		at := b.agentsFor(ctx)
		return at.Compose(a)
	}))

	// task
	d.Register("task.queue", Typed(func(ctx context.Context, a TaskQueueArgs) (*TaskQueueResult, error) {
		tt := b.tasksFor(ctx)
		return tt.Queue(a)
	}))
	d.Register("task.flag_agent", Typed(func(ctx context.Context, a TaskFlagAgentArgs) (*TaskFlagAgentResult, error) {
		tt := b.tasksFor(ctx)
		return tt.FlagAgent(callActor(ctx, a.By), a)
	}))
	d.Register("task.note", Typed(func(ctx context.Context, a TaskNoteArgs) (*TaskNoteResult, error) {
		tt := b.tasksFor(ctx)
		return tt.Note(callActor(ctx, a.By), a)
	}))
	d.Register("task.thread", Typed(func(ctx context.Context, a TaskThreadArgs) (*TaskThreadResult, error) {
		tt := b.tasksFor(ctx)
		return tt.Thread(a)
	}))
	d.Register("task.dispatch", Typed(func(ctx context.Context, a TaskDispatchArgs) (*TaskDispatchResult, error) {
		tt := b.tasksFor(ctx)
		return tt.Dispatch(a)
	}))
	d.Register("task.lineage", Typed(func(ctx context.Context, a taskLineageArgs) (taskLineageResult, error) {
		tt := b.tasksFor(ctx)
		return tt.runLineage(ActorFromContext(ctx), a)
	}))

	// context
	d.Register("context.official", Typed(func(ctx context.Context, a ContextOfficialArgs) (*ContextOfficialResult, error) {
		ct := b.contextFor(ctx)
		return ct.Official(callActor(ctx, a.By), a)
	}))
	d.Register("context.project", Typed(func(ctx context.Context, a ContextProjectArgs) (*ContextProjectResult, error) {
		ct := b.contextFor(ctx)
		return ct.Project(a)
	}))
	d.Register("context.add_official", Typed(func(ctx context.Context, a ContextAddOfficialArgs) (*ContextAddOfficialResult, error) {
		ct := b.contextFor(ctx)
		return ct.AddOfficial(callActor(ctx, a.By), a)
	}))
	d.Register("context.extract", Typed(func(ctx context.Context, a ContextExtractArgs) (*ContextExtractResult, error) {
		ct := b.contextFor(ctx)
		return ct.Extract(ctx, callActor(ctx, a.By), a)
	}))
}
