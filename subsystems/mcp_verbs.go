package subsystems

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/events"
	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/refiner"
	"ofam.dev/mtm-next/subsystems/values"
)

// PaneOnDoneSpec describes a completion callback for a spawned pane.
type PaneOnDoneSpec struct {
	Persistent bool              `json:"persistent,omitempty"`
	Command    []string          `json:"command,omitempty"`
	Webhook    string            `json:"webhook,omitempty"`
	Headers    map[string]string `json:"headers,omitempty"`
	TimeoutSec int               `json:"timeoutSec,omitempty"`
	NotifyPane string            `json:"notifyPane,omitempty"`
}

// Empty reports whether no callback target is set.
func (o *PaneOnDoneSpec) Empty() bool {
	return o == nil || (len(o.Command) == 0 && strings.TrimSpace(o.Webhook) == "" && strings.TrimSpace(o.NotifyPane) == "")
}

// PaneSpawnRequest carries the resolved launch inputs for a live pane PTY.
type PaneSpawnRequest struct {
	PaneID        string
	Harness       string
	Model         string
	Cwd           string
	Cmd           string
	Prompt        string
	PromptContext string
	ProjectID     string
	TaskID        string
	Cols          int
	Rows          int
	Env           map[string]string
	OnDone        *PaneOnDoneSpec
}

// PaneSpawnOutcome reports the live PTY launch result.
type PaneSpawnOutcome struct {
	Command          string
	Prompt           string
	OnDoneRegistered bool
}

// PaneSnapshotData holds a captured terminal screen buffer.
type PaneSnapshotData struct {
	Found    bool     `json:"found"`
	Lines    []string `json:"lines"`
	Cols     int      `json:"cols,omitempty"`
	Rows     int      `json:"rows,omitempty"`
	Exited   bool     `json:"exited,omitempty"`
	ExitCode int      `json:"exitCode,omitempty"`
}

// PaneLiveInfo summarizes live daemon PTY and hook telemetry for one pane.
type PaneLiveInfo struct {
	Live         bool   `json:"live"`
	Exited       bool   `json:"exited,omitempty"`
	ExitCode     int    `json:"exitCode,omitempty"`
	Cols         int    `json:"cols,omitempty"`
	Rows         int    `json:"rows,omitempty"`
	Cmd          string `json:"cmd,omitempty"`
	Cwd          string `json:"cwd,omitempty"`
	HookState    string `json:"hookState,omitempty"`
	PendingCount int    `json:"pendingApprovals,omitempty"`
	MCPURL       string `json:"mcpUrl,omitempty"`
}

// PaneControl supplies live pane PTY operations from the daemon or terminal host.
type PaneControl interface {
	SpawnPane(ctx context.Context, req PaneSpawnRequest) (PaneSpawnOutcome, error)
	SnapshotPane(ctx context.Context, paneID string, lines int) (PaneSnapshotData, error)
	SendPane(ctx context.Context, paneID, text string, enter bool) (int, error)
	PaneStatus(ctx context.Context, paneID string) (PaneLiveInfo, error)
	ClosePane(ctx context.Context, paneID string) error
}

// MailNoticeData notifies the daemon that a mailbox message was recorded.
type MailNoticeData struct {
	MessageID string
	FromPane  string
	ToPane    string
	Lane      string
	Thread    string
	MsgKind   string
	Subject   string
}

// MailNotifier hands a recorded mailbox message to the daemon callback bus.
type MailNotifier interface {
	NotifyMail(ctx context.Context, notice MailNoticeData) error
}

// WithPaneControl attaches live pane operations (spawn, snapshot, send, status,
// close) to the prototype for MCP and action verbs.
func WithPaneControl(ctrl PaneControl) PrototypeOption {
	return func(opts *prototypeOptions) {
		opts.paneCtrl = ctrl
		if n, ok := ctrl.(MailNotifier); ok && opts.mailNotifier == nil {
			opts.mailNotifier = n
		}
	}
}

// WithMailNotifier attaches a daemon mailbox wake notifier to the prototype.
func WithMailNotifier(n MailNotifier) PrototypeOption {
	return func(opts *prototypeOptions) { opts.mailNotifier = n }
}

func (p *Prototype) newRefiner(rec *records.Records) *refiner.Refiner {
	atomicWriter := refiner.WithAtomicPatches(rec.Writer(), func(_ string, patches []refiner.Patch) error {
		converted := make([]values.PropertyPatch, len(patches))
		for i, patch := range patches {
			converted[i] = values.NewPropertyPatch(patch.Ref, patch.Fields)
		}
		return rec.PatchMany(converted)
	})
	return refiner.New(rec.Reader(), atomicWriter, rec.Creator(), p.messaging, events.New(), prototypeRefinerSpawner{proto: p})
}

// prototypeRefinerSpawner opens a refiner pane linked to the task, project,
// and parent pane the refinement came from.
type prototypeRefinerSpawner struct {
	proto      *Prototype
	task       values.Ref
	project    values.Ref
	parentPane values.Ref
}

// dispatch creates a refinement request whose new pane carries the source links.
func (s prototypeRefinerSpawner) dispatch(spec refiner.RefineSpec) (refiner.Proposal, error) {
	rec := s.proto.records
	return refiner.New(rec.Reader(), rec.Writer(), rec.Creator(), s.proto.messaging, events.New(), s).Dispatch(spec)
}

func (p *Prototype) resolveAgentHarness(agent string) (harness string, profileRef values.Ref, profileTitle string) {
	trimmed := strings.TrimSpace(agent)
	if trimmed == "" {
		return "", values.Ref{}, ""
	}
	if ref, ok := values.ParseRef(trimmed); ok {
		switch ref.Kind {
		case "harness":
			return strings.TrimSpace(ref.ID), values.Ref{}, ""
		case "agent.profile":
			if p.reader != nil {
				if prof, err := p.reader.Load(ref); err == nil {
					h := strings.TrimSpace(prof.Field("harness").DisplayText())
					if href, ok := values.ParseRef(h); ok && href.Kind == "harness" {
						h = strings.TrimSpace(href.ID)
					}
					return h, prof.Ref(), prof.HumanTitle()
				}
			}
			return "", ref, ""
		}
	}
	if p.reader != nil {
		if prof, err := p.reader.Load(values.Ref{Kind: "agent.profile", ID: trimmed}); err == nil {
			h := strings.TrimSpace(prof.Field("harness").DisplayText())
			if href, ok := values.ParseRef(h); ok && href.Kind == "harness" {
				h = strings.TrimSpace(href.ID)
			}
			if h != "" {
				return h, prof.Ref(), prof.HumanTitle()
			}
		}
	}
	return trimmed, values.Ref{}, ""
}

func (s prototypeRefinerSpawner) Spawn(agent, prompt string) error {
	if s.proto.paneCtrl == nil {
		return errors.New("refiner: live daemon runtime not available")
	}
	harness, profileRef, profileTitle := s.proto.resolveAgentHarness(agent)
	if harness == "" {
		harness = "claude-fable"
	}
	paneTitle := "Refiner"
	if profileTitle != "" && !strings.EqualFold(profileTitle, "Refiner") {
		paneTitle = "Refiner · " + profileTitle
	}
	fields := values.Map{
		"title":     paneTitle,
		"harness":   harness,
		"runStatus": "running",
	}
	if !profileRef.IsZero() {
		fields["agentProfile"] = profileRef
	}
	if !s.task.IsZero() {
		fields["task"] = s.task
	}
	if !s.project.IsZero() {
		fields["project"] = s.project
	}
	if !s.parentPane.IsZero() && s.proto.settings.Bool("panes.spawnInheritsParent", true) {
		fields["parentPane"] = s.parentPane
		fields["paneKind"] = "subagent"
	}
	rec, err := s.proto.records.Create("pane", fields)
	if err != nil {
		return err
	}
	_, err = s.proto.paneCtrl.SpawnPane(context.Background(), PaneSpawnRequest{
		PaneID:    rec.Ref().ID,
		Harness:   harness,
		Prompt:    prompt,
		ProjectID: s.project.ID,
		TaskID:    s.task.ID,
	})
	return err
}

func (p *Prototype) registerMCPVerbs(steps map[string]func(values.RunState, values.Args) values.RunState) {
	// Alias for record.prop.set alongside existing record.set.
	steps["record.prop.set"] = p.stepRecordSet

	// Bucket A (20 tools).
	steps["data.query"] = p.stepDataQuery
	steps["data.get"] = p.stepDataGet
	steps["data.related"] = p.stepDataRelated
	steps["data.create"] = p.stepDataCreate
	steps["data.update"] = p.stepDataUpdate
	steps["data.relate"] = p.stepDataRelate
	steps["data.unrelate"] = p.stepDataUnrelate
	steps["data.undo"] = p.stepDataUndo
	steps["data.prop.set"] = p.stepDataPropSet
	steps["data.prop.toggle"] = p.stepDataPropToggle
	steps["data.prop.cycle"] = p.stepDataPropCycle
	steps["data.schemas"] = p.stepDataSchemas
	steps["lane.start"] = p.stepLaneStart
	steps["lane.update"] = p.stepLaneUpdate
	steps["lane.log"] = p.stepLaneLog
	steps["lane.attach"] = p.stepLaneAttach
	steps["data.suggest_command"] = p.stepDataSuggestCommand
	steps["pane.close"] = p.stepPaneClose
	steps["pane.deprecate"] = p.stepPaneDeprecate
	steps["pane.undeprecate"] = p.stepPaneUndeprecate

	// Bucket B (17 tools).
	p.registerMCPDomainVerbs(steps)

	// Bucket C / Phase 2 (46 tools).
	p.registerRecordMCPPhase2Steps(steps)
	p.registerUIMCPPhase2Steps(steps)
	p.registerTaskMCPPhase2Steps(steps)
	p.registerPaneAgentContextMCPPhase2Steps(steps)
}

func callActorID(rs values.RunState, args values.Args) string {
	return cmp.Or(strings.TrimSpace(args.String("by", "")), strings.TrimSpace(rs.CallContext().AgentID), "mcp")
}

func callPaneID(rs values.RunState, args values.Args, keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(args.String(k, "")); v != "" {
			return strings.TrimPrefix(v, data.KindPane+":")
		}
	}
	return strings.TrimPrefix(strings.TrimSpace(rs.CallContext().PaneID), data.KindPane+":")
}

func callTaskID(rs values.RunState, args values.Args, keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(args.String(k, "")); v != "" {
			return strings.TrimPrefix(v, data.KindTask+":")
		}
	}
	return strings.TrimPrefix(strings.TrimSpace(rs.CallContext().TaskID), data.KindTask+":")
}

func (p *Prototype) inheritPaneTask(paneID, explicitTask string) string {
	if t := strings.TrimPrefix(strings.TrimSpace(explicitTask), data.KindTask+":"); t != "" {
		return t
	}
	paneID = strings.TrimPrefix(strings.TrimSpace(paneID), data.KindPane+":")
	if paneID == "" {
		return ""
	}
	rec, err := p.reader.Load(values.Ref{Kind: data.KindPane, ID: paneID})
	if err != nil {
		return ""
	}
	if taskRef, ok := rec.Field("task").AsRef(); ok {
		return taskRef.ID
	}
	return ""
}

func resolveRefArgs(rs values.RunState, args values.Args, refKeys ...string) (values.Ref, error) {
	if kind, id := strings.TrimSpace(args.String("kind", "")), strings.TrimSpace(args.String("id", "")); kind != "" && id != "" {
		return values.Ref{Kind: kind, ID: id}, nil
	}
	for _, key := range refKeys {
		if ref, ok := args.Ref(key); ok {
			return ref, nil
		}
	}
	if subject, ok := rs.Value("$subject"); ok {
		if rec, ok := subject.(values.Record); ok && !rec.Ref().IsZero() {
			return rec.Ref(), nil
		}
		if ref, ok := (values.Args{"s": subject}).Ref("s"); ok {
			return ref, nil
		}
	}
	return values.Ref{}, errors.New("kind and id are required")
}

func resolvePaneRef(rs values.RunState, args values.Args) (string, error) {
	if raw := strings.TrimSpace(args.String("pane", "")); raw != "" {
		return strings.TrimPrefix(raw, data.KindPane+":"), nil
	}
	if ref, ok := args.Ref("pane"); ok && ref.ID != "" {
		return ref.ID, nil
	}
	if ref, ok := args.Ref("ref"); ok && ref.Kind == data.KindPane && ref.ID != "" {
		return ref.ID, nil
	}
	if subject, ok := rs.Value("$subject"); ok {
		if rec, ok := subject.(values.Record); ok && rec.Kind() == data.KindPane {
			return rec.Ref().ID, nil
		}
		if ref, ok := (values.Args{"s": subject}).Ref("s"); ok && ref.Kind == data.KindPane {
			return ref.ID, nil
		}
	}
	return "", errors.New("pane is required")
}

func mcpRecord(rec values.Record) values.Map {
	raw := rec.Raw()
	out := values.Map{
		"id":            rec.Ref().ID,
		"kind":          rec.Kind(),
		"ref":           rec.Ref(),
		"title":         rec.Title(),
		"fields":        raw,
		"archiveStatus": rec.Field("archiveStatus").DisplayText(),
		"starStatus":    rec.Field("starStatus").DisplayText(),
	}
	for _, k := range []string{"changeSetNumber", "createdAt", "updatedAt", "archivedAt", "snoozedUntil", "pinStatus", "markStatus"} {
		if v, ok := raw[k]; ok && v != nil {
			out[k] = v
		}
	}
	return out
}

func mcpRecords(recs []values.Record) []values.Map {
	out := make([]values.Map, 0, len(recs))
	for _, rec := range recs {
		out = append(out, mcpRecord(rec))
	}
	return out
}

// --- Bucket A handlers -------------------------------------------------------

func (p *Prototype) stepDataQuery(rs values.RunState, args values.Args) values.RunState {
	kind := strings.TrimSpace(args.String("kind", ""))
	if kind != "" && p.config.Owns(kind) {
		spec := values.QuerySpec{
			Kind:            kind,
			Query:           cmp.Or(args.String("query", ""), args.String("q", "")),
			SortBy:          cmp.Or(args.String("sort", ""), args.String("sortBy", "")),
			Desc:            args.Bool("sortDesc", false) || args.Bool("desc", false),
			Limit:           args.Int("limit", 0),
			IncludeArchived: args.Bool("includeArchived", false),
		}
		if where, ok := args["where"].(values.Map); ok {
			spec.Where = where
		}
		set, err := p.reader.Query(spec)
		if err != nil {
			return rs.Fail(err)
		}
		return rs.WithValue("", values.Map{
			"items": mcpRecords(set.Items()),
			"total": set.TotalItems(),
		})
	}
	res, err := p.records.SearchRecords(args)
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", res)
}

func (p *Prototype) stepDataGet(rs values.RunState, args values.Args) values.RunState {
	ref, err := resolveRefArgs(rs, args, "ref", "record")
	if err != nil {
		return rs.Fail(err)
	}
	rec, err := p.reader.Load(ref)
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", mcpRecord(rec))
}

func (p *Prototype) stepDataRelated(rs values.RunState, args values.Args) values.RunState {
	ref, err := resolveRefArgs(rs, args, "ref", "from")
	if err != nil {
		return rs.Fail(err)
	}
	res, err := p.records.RelatedEdges(ref, args.String("relation", ""), args.String("direction", ""))
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", res)
}

func (p *Prototype) stepDataCreate(rs values.RunState, args values.Args) values.RunState {
	kind := strings.TrimSpace(args.String("kind", ""))
	if kind == "" {
		return rs.Fail(errors.New("kind is required"))
	}
	fields := values.Map{}
	if raw, ok := args["fields"].(values.Map); ok {
		maps.Copy(fields, raw)
	}
	if p.config.Owns(kind) {
		if id := strings.TrimSpace(args.String("id", "")); id != "" && fields["id"] == nil {
			fields["id"] = id
		}
		rec, err := p.config.Create(kind, fields)
		if err != nil {
			return rs.Fail(err)
		}
		return rs.WithValue("", mcpRecord(rec))
	}
	envPane := callPaneID(rs, nil)
	envTask := callTaskID(rs, nil)
	if schema, ok := p.records.Reader().Schema(kind); ok {
		if f, has := schema.FieldDef("pane"); has && f.Kind == values.FieldRef && fields["pane"] == nil && envPane != "" {
			fields["pane"] = values.Ref{Kind: data.KindPane, ID: envPane}
		}
		if f, has := schema.FieldDef("task"); has && f.Kind == values.FieldRef && fields["task"] == nil {
			paneForTask := envPane
			if pref, ok := values.Args(fields).Ref("pane"); ok && pref.Kind == data.KindPane {
				paneForTask = pref.ID
			}
			if taskID := cmp.Or(envTask, p.inheritPaneTask(paneForTask, "")); taskID != "" {
				fields["task"] = values.Ref{Kind: data.KindTask, ID: taskID}
			}
		}
	}
	rec, err := p.records.CreateWithOptions(records.CreateSpec{
		Kind:       kind,
		ID:         args.String("id", ""),
		Fields:     fields,
		ActorID:    callActorID(rs, args),
		ClaimPane:  envPane,
		RequireDef: true,
	})
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", mcpRecord(rec))
}

func (p *Prototype) stepDataUpdate(rs values.RunState, args values.Args) values.RunState {
	ref, err := resolveRefArgs(rs, args, "ref", "record")
	if err != nil {
		return rs.Fail(err)
	}
	fields, _ := args["fields"].(values.Map)
	if len(fields) == 0 {
		return rs.Fail(errors.New("fields is required"))
	}
	rec, err := p.records.PatchWithOptions(records.PatchSpec{
		Ref:        ref,
		Fields:     fields,
		IfRevision: int64(args.Int("ifRevision", 0)),
		ActorID:    callActorID(rs, args),
	})
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", mcpRecord(rec))
}

func (p *Prototype) stepDataRelate(rs values.RunState, args values.Args) values.RunState {
	from, ok := args.Ref("from")
	if !ok {
		return rs.Fail(errors.New("from: ref is required"))
	}
	to, ok := args.Ref("to")
	if !ok {
		return rs.Fail(errors.New("to: ref is required"))
	}
	relation := strings.TrimSpace(args.String("relation", ""))
	if relation == "" {
		return rs.Fail(errors.New("relation is required"))
	}
	res, err := p.records.RelateEdge(from, relation, to, callActorID(rs, args))
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", res)
}

func (p *Prototype) stepDataUnrelate(rs values.RunState, args values.Args) values.RunState {
	from, ok := args.Ref("from")
	if !ok {
		return rs.Fail(errors.New("from: ref is required"))
	}
	to, ok := args.Ref("to")
	if !ok {
		return rs.Fail(errors.New("to: ref is required"))
	}
	relation := strings.TrimSpace(args.String("relation", ""))
	if relation == "" {
		return rs.Fail(errors.New("relation is required"))
	}
	res, err := p.records.UnrelateEdge(from, relation, to, callActorID(rs, args))
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", res)
}

func (p *Prototype) stepDataUndo(rs values.RunState, args values.Args) values.RunState {
	cs := int64(args.Int("changeSet", 0))
	if cs <= 0 {
		change, err := p.records.Undo()
		if err != nil {
			return rs.Fail(err)
		}
		return rs.WithValue("", values.Map{"results": []any{change}})
	}
	results, err := p.records.UndoChangeSet(cs, args.Bool("to", false), args.String("onLater", ""), callActorID(rs, args))
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", values.Map{"results": results})
}

func (p *Prototype) stepDataPropSet(rs values.RunState, args values.Args) values.RunState {
	return p.stepDataProp(rs, args, "set")
}

func (p *Prototype) stepDataPropToggle(rs values.RunState, args values.Args) values.RunState {
	return p.stepDataProp(rs, args, "toggle")
}

func (p *Prototype) stepDataPropCycle(rs values.RunState, args values.Args) values.RunState {
	return p.stepDataProp(rs, args, "cycle")
}

func (p *Prototype) stepDataProp(rs values.RunState, args values.Args, op string) values.RunState {
	ref, err := resolveRefArgs(rs, args, "ref", "record")
	if err != nil {
		return rs.Fail(err)
	}
	prop := cmp.Or(strings.TrimSpace(args.String("prop", "")), strings.TrimSpace(args.String("field", "")))
	var vals []any
	if raw, ok := args["values"].([]any); ok {
		vals = raw
	}
	res, err := p.records.ApplyPropOp(ref, op, prop, args["value"], vals, args.Int("dir", 0), callActorID(rs, args))
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", res)
}

func (p *Prototype) stepDataSchemas(rs values.RunState, args values.Args) values.RunState {
	schemas := p.records.Schemas(strings.TrimSpace(args.String("kind", "")))
	return rs.WithValue("", values.Map{"schemas": schemas})
}

var (
	laneStartSkip   = map[string]bool{"id": true, "pane": true, "by": true, "contextRef": true}
	laneUpdateSkip  = map[string]bool{"lane": true, "by": true, "contextRef": true}
	attachRelations = map[string]string{
		data.KindDocument: data.RelCreated,
		data.KindPage:     data.RelCreated,
		data.KindDecision: data.RelCreated,
		data.KindQuestion: data.RelCreated,
		data.KindCommand:  data.RelCreated,
		data.KindContext:  data.RelContext,
		data.KindRun:      data.RelRun,
		data.KindPane:     data.RelClaim,
	}
)

func (p *Prototype) extractLaneFields(args values.Args, skip map[string]bool, forUpdate bool) (values.Map, error) {
	schemas := p.records.Schemas(data.KindLane)
	if len(schemas) == 0 {
		return nil, errors.New("lane schema missing")
	}
	schema := schemas[0]
	fields := values.Map{}
	for k, v := range args {
		if skip[k] {
			continue
		}
		target := k
		if k == "status" {
			target = "laneStatus"
		}
		if _, ok := schema.Field(target); !ok {
			return nil, fmt.Errorf("invalid arguments: unknown field %q", k)
		}
		if s, ok := v.(string); ok && s == "" {
			if forUpdate {
				fields[target] = nil
			}
			continue
		} else if v == nil && !forUpdate {
			continue
		}
		fields[target] = v
	}
	return fields, nil
}

func (p *Prototype) stepLaneStart(rs values.RunState, args values.Args) values.RunState {
	fields, err := p.extractLaneFields(args, laneStartSkip, false)
	if err != nil {
		return rs.Fail(err)
	}
	if strings.TrimSpace(data.Text(fields["title"])) == "" {
		return rs.Fail(errors.New("title is required"))
	}
	actor := callActorID(rs, args)
	pane := callPaneID(rs, args, "pane")
	task := p.inheritPaneTask(pane, callTaskID(rs, args, "task"))
	if task != "" {
		fields["task"] = values.Ref{Kind: data.KindTask, ID: task}
	}
	lane, err := p.records.CreateWithOptions(records.CreateSpec{
		Kind:    data.KindLane,
		ID:      args.String("id", ""),
		Fields:  fields,
		ActorID: actor,
	})
	if err != nil {
		return rs.Fail(err)
	}
	out := values.Map{"lane": mcpRecord(lane)}
	if pane != "" {
		paneRef := values.Ref{Kind: data.KindPane, ID: pane}
		claimRes, err := p.records.RelateEdge(lane.Ref(), data.RelClaim, paneRef, actor)
		if err != nil {
			return rs.Fail(err)
		}
		out["claim"] = claimRes["relation"]
		if task != "" {
			if _, err := p.records.RelateEdge(values.Ref{Kind: data.KindTask, ID: task}, data.RelClaim, paneRef, actor); err != nil {
				return rs.Fail(err)
			}
		}
	}
	return rs.WithValue("", out)
}

func (p *Prototype) stepLaneUpdate(rs values.RunState, args values.Args) values.RunState {
	fields, err := p.extractLaneFields(args, laneUpdateSkip, true)
	if err != nil {
		return rs.Fail(err)
	}
	laneID := strings.TrimPrefix(strings.TrimSpace(args.String("lane", "")), data.KindLane+":")
	if laneID == "" {
		return rs.Fail(errors.New("lane is required"))
	}
	laneRef := values.Ref{Kind: data.KindLane, ID: laneID}
	if _, err := p.records.Load(laneRef); err != nil {
		return rs.Fail(err)
	}
	if len(fields) == 0 {
		return rs.Fail(errors.New("nothing to update: give status, summary or another field"))
	}
	lane, err := p.records.PatchWithOptions(records.PatchSpec{
		Ref:     laneRef,
		Fields:  fields,
		ActorID: callActorID(rs, args),
	})
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", values.Map{"lane": mcpRecord(lane)})
}

func (p *Prototype) stepLaneLog(rs values.RunState, args values.Args) values.RunState {
	laneID := strings.TrimPrefix(strings.TrimSpace(args.String("lane", "")), data.KindLane+":")
	text := args.String("text", "")
	if laneID == "" || strings.TrimSpace(text) == "" {
		return rs.Fail(errors.New("lane and text are required"))
	}
	laneRef := values.Ref{Kind: data.KindLane, ID: laneID}
	lane, err := p.records.Load(laneRef)
	if err != nil {
		return rs.Fail(err)
	}
	kind := cmp.Or(strings.ToLower(strings.TrimSpace(args.String("kind", ""))), "note")
	fields := values.Map{
		"title":    kind + ": " + text,
		"logKind":  kind,
		"loggedAt": time.Now().UTC().Format(data.TimeFormat),
	}
	if body := args.String("body", ""); body != "" {
		fields["body"] = body
	}
	if taskRef, ok := lane.Field("task").AsRef(); ok {
		fields["task"] = taskRef
	}
	actor := callActorID(rs, args)
	note, err := p.records.CreateWithOptions(records.CreateSpec{
		Kind:    data.KindNote,
		Fields:  fields,
		ActorID: actor,
	})
	if err != nil {
		return rs.Fail(err)
	}
	relRes, err := p.records.RelateEdge(note.Ref(), data.RelAbout, lane.Ref(), actor)
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", values.Map{"note": mcpRecord(note), "relation": relRes["relation"]})
}

func (p *Prototype) stepLaneAttach(rs values.RunState, args values.Args) values.RunState {
	laneID := strings.TrimPrefix(strings.TrimSpace(args.String("lane", "")), data.KindLane+":")
	kind := strings.TrimSpace(args.String("kind", ""))
	id := strings.TrimSpace(args.String("id", ""))
	if laneID == "" || kind == "" || id == "" {
		return rs.Fail(errors.New("lane, kind and id are required"))
	}
	laneRef := values.Ref{Kind: data.KindLane, ID: laneID}
	if _, err := p.records.Load(laneRef); err != nil {
		return rs.Fail(err)
	}
	relKind := cmp.Or(strings.TrimSpace(args.String("relation", "")), attachRelations[kind], data.RelCreated)
	relRes, err := p.records.RelateEdge(laneRef, relKind, values.Ref{Kind: kind, ID: id}, callActorID(rs, args))
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", values.Map{"relation": relRes["relation"]})
}

func (p *Prototype) stepDataSuggestCommand(rs values.RunState, args values.Args) values.RunState {
	title := strings.TrimSpace(args.String("title", ""))
	command := args.String("command", "")
	if title == "" || strings.TrimSpace(command) == "" {
		return rs.Fail(errors.New("title and command are required"))
	}
	pane := callPaneID(rs, args, "pane")
	task := p.inheritPaneTask(pane, callTaskID(rs, args, "task"))
	fields := values.Map{
		"title":   title,
		"command": command,
		"status":  "pending",
	}
	for _, k := range []string{"scriptPath", "cwd", "notes"} {
		if v := args.String(k, ""); v != "" {
			fields[k] = v
		}
	}
	if pane != "" {
		fields["pane"] = values.Ref{Kind: data.KindPane, ID: pane}
	}
	if task != "" {
		fields["task"] = values.Ref{Kind: data.KindTask, ID: task}
	}
	rec, err := p.records.CreateWithOptions(records.CreateSpec{
		Kind:    data.KindCommand,
		ID:      args.String("id", ""),
		Fields:  fields,
		ActorID: callActorID(rs, args),
	})
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", values.Map{"command": mcpRecord(rec)})
}

func (p *Prototype) stepPaneClose(rs values.RunState, args values.Args) values.RunState {
	id, err := resolvePaneRef(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	switch {
	case p.paneCtrl != nil:
		if err := p.paneCtrl.ClosePane(context.Background(), id); err != nil {
			return rs.Fail(err)
		}
	case p.terminal != nil:
		if err := p.terminal.Close(id); err != nil {
			return rs.Fail(err)
		}
	default:
		return rs.Fail(errors.New("live daemon runtime not available"))
	}
	out := values.Map{"paneId": id, "closed": true}
	if saved, err := p.records.PatchWithOptions(records.PatchSpec{
		Ref:     values.Ref{Kind: data.KindPane, ID: id},
		Fields:  values.Map{"runStatus": "dead"},
		ActorID: callActorID(rs, args),
	}); err == nil {
		out["pane"] = mcpRecord(saved)
	}
	p.observePanes(values.PaneLivenessEvent{At: time.Now(), Running: map[string]bool{id: false}})
	return rs.WithValue("", out)
}

func (p *Prototype) stepPaneDeprecate(rs values.RunState, args values.Args) values.RunState {
	return p.stepSetPaneState(rs, args, data.PaneStateDeprecated)
}

func (p *Prototype) stepPaneUndeprecate(rs values.RunState, args values.Args) values.RunState {
	return p.stepSetPaneState(rs, args, "")
}

func (p *Prototype) stepSetPaneState(rs values.RunState, args values.Args, state string) values.RunState {
	id, err := resolvePaneRef(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	saved, err := p.records.PatchWithOptions(records.PatchSpec{
		Ref:     values.Ref{Kind: data.KindPane, ID: id},
		Fields:  values.Map{data.FieldPaneState: state},
		ActorID: callActorID(rs, args),
	})
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", values.Map{"pane": mcpRecord(saved)})
}

func stringListArg(args values.Args, key string) []string {
	if raw := args.Strings(key); len(raw) > 0 {
		return slices.Clone(raw)
	}
	if raw, ok := args[key].([]any); ok {
		out := make([]string, 0, len(raw))
		for _, item := range raw {
			if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}
