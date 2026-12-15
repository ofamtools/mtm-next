package daemon

import (
	"cmp"
	"context"
	"errors"
	"log"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/internal/config"
	"ofam.dev/mtm-next/journey"
	"ofam.dev/mtm-next/panesearch"
	"ofam.dev/ochazuke/core"
)

// Design-journey capture.
//
// On every top-level Stop and SessionEnd hook the daemon re-reads the
// session's transcript, scores its user turns with the journey package (the
// Python miner's deterministic scorer, no model) and, when three or more
// distinct user turns change course or state design rules, keeps one
// design-journey document for the transcript: created once under an id made
// from the transcript's path, then patched in place as the session grows.
// The document's own history decides what is written: a field the owner
// wrote last stays theirs, and a document the owner deleted is not made
// again. Links are retried on every capture: the tag and the pane, lane,
// project and turn relations go through the store's idempotent Tag and
// Relate each time, so a link that failed before, or a scope that appeared
// since (a lane claiming the pane later), is linked on the next capture,
// and a link the owner removed comes back then too.
// hooks.captureDesignJourneys turns it off.

// journeyDebounce is how long a Stop waits for a later event of the same
// session before the capture runs; SessionEnd and shutdown run at once.
const journeyDebounce = 2 * time.Second

// journeyActor writes the documents the capture owns. A field whose last
// write is by another actor belongs to whoever wrote it.
var journeyActor = core.Actor{Kind: "hook", ID: "design-journey", Label: "design-journey capture"}

// journeyOwnedFields are the document fields the capture writes.
var journeyOwnedFields = []string{"title", "summary", "body"}

// errJourneyDeleted reports a journey document the owner deleted.
var errJourneyDeleted = errors.New("design journey document was deleted")

// JourneyCapture runs design-journey captures in the background, one at a
// time per session. Its life cycle matches TurnSummarizer's.
type JourneyCapture struct {
	store     *data.Store
	configDir string
	signals   *journey.Signals
	clock     func() time.Time
	home      string
	debounce  time.Duration
	laneOf    func(core.Ref) (core.Ref, bool)

	mu      sync.Mutex
	pending map[string]captureRequest
	workers map[string]chan struct{}
	closed  bool
	writeMu sync.Mutex

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// captureRequest is what one hook event says about a session.
type captureRequest struct {
	paneID     string
	harness    string
	shape      string
	sessionID  string
	transcript string
	final      bool
}

// Key names the session: transcript shape and session id, else the
// transcript path, else the pane.
func (r captureRequest) Key() string {
	switch {
	case r.sessionID != "":
		return r.shape + "\nsession:" + r.sessionID
	case r.transcript != "":
		return r.shape + "\npath:" + filepath.Clean(r.transcript)
	}
	return r.shape + "\npane:" + r.paneID
}

// Final reports a SessionEnd: it runs without waiting.
func (r captureRequest) Final() bool { return r.final }

// merge keeps the newest request and fills what it lacks from an older one.
func (r captureRequest) merge(older captureRequest) captureRequest {
	r.final = r.final || older.final
	r.paneID = cmp.Or(r.paneID, older.paneID)
	r.sessionID = cmp.Or(r.sessionID, older.sessionID)
	r.transcript = cmp.Or(r.transcript, older.transcript)
	return r
}

// captureRequestFrom reads a capture request from a top-level Stop (state
// done) or SessionEnd hook event of a harness whose transcripts are read.
func captureRequestFrom(ev HookEvent) (captureRequest, bool) {
	if ev.Kind != HookKindState || ev.Tool != "" || isSubagentMetadataEvent(ev) {
		return captureRequest{}, false
	}
	name := payloadString(ev.Payload, "hook_event_name", "hookEventName")
	final := name == "SessionEnd" || name == "session_end"
	if ev.State != StateDone && !final {
		return captureRequest{}, false
	}
	shape := journey.ShapeOf(ev.Harness)
	req := captureRequest{
		paneID:     strings.TrimSpace(ev.PaneID),
		harness:    strings.TrimSpace(ev.Harness),
		shape:      shape,
		sessionID:  extractSessionID(ev.Payload),
		transcript: extractTranscriptPath(ev.Payload),
		final:      final,
	}
	if shape == "" || (req.paneID == "" && req.sessionID == "" && req.transcript == "") {
		return captureRequest{}, false
	}
	return req, true
}

// newJourneyCapture is nil without a store.
func newJourneyCapture(cfg Config, clock func() time.Time) *JourneyCapture {
	if cfg.Store == nil {
		return nil
	}
	if clock == nil {
		clock = time.Now
	}
	j := &JourneyCapture{
		store: cfg.Store, configDir: cfg.ConfigDir, signals: journey.DefaultSignals(),
		clock: clock, debounce: journeyDebounce,
		pending: map[string]captureRequest{}, workers: map[string]chan struct{}{},
	}
	j.ctx, j.cancel = context.WithCancel(context.Background())
	return j
}

// Note schedules a capture for ev's session and returns at once. It reads
// the setting on every event, so turning it off works at once.
func (j *JourneyCapture) Note(ev HookEvent) bool {
	if j == nil {
		return false
	}
	req, ok := captureRequestFrom(ev)
	if !ok || !config.LoadJourneySettings(j.configDir).Capture() {
		return false
	}
	return j.schedule(req)
}

// schedule keeps the newest request per session and starts the session's
// worker when none runs. A request that arrives during a capture runs after
// it.
func (j *JourneyCapture) schedule(req captureRequest) bool {
	key := req.Key()
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.closed {
		return false
	}
	if older, ok := j.pending[key]; ok {
		req = req.merge(older)
	}
	j.pending[key] = req
	kick, running := j.workers[key]
	if !running {
		kick = make(chan struct{}, 1)
		j.workers[key] = kick
		j.wg.Add(1)
		go j.run(key, kick)
	}
	if req.final {
		select {
		case kick <- struct{}{}:
		default:
		}
	}
	return true
}

// run is one session's worker: wait out the debounce (unless the request is
// final or the daemon is stopping), capture, and repeat while requests keep
// coming. Repeated Stops during the wait coalesce into one capture.
func (j *JourneyCapture) run(key string, kick chan struct{}) {
	defer j.wg.Done()
	for {
		j.mu.Lock()
		req, ok := j.pending[key]
		j.mu.Unlock()
		if ok && !req.final && j.debounce > 0 {
			timer := time.NewTimer(j.debounce)
			select {
			case <-j.ctx.Done():
			case <-kick:
			case <-timer.C:
			}
			timer.Stop()
		}
		j.mu.Lock()
		req, ok = j.pending[key]
		delete(j.pending, key)
		if !ok {
			delete(j.workers, key)
			j.mu.Unlock()
			return
		}
		j.mu.Unlock()
		select {
		case <-kick:
		default:
		}
		j.runCapture(req)
	}
}

// runCapture runs one capture. A failure is logged and never reaches the
// hook or the daemon.
func (j *JourneyCapture) runCapture(req captureRequest) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("daemon: design journey capture %s: panic: %v\n%s", req.Key(), r, debug.Stack())
		}
	}()
	if err := j.capture(req); err != nil {
		log.Printf("daemon: design journey capture %s: %v", req.Key(), err)
	}
}

// stop takes no new requests and runs the waiting ones at once. The
// daemon calls it after its listeners close, so no hook is lost.
func (j *JourneyCapture) stop() {
	if j == nil {
		return
	}
	j.mu.Lock()
	j.closed = true
	j.mu.Unlock()
	j.cancel()
}

// Wait waits for scheduled and running captures.
func (j *JourneyCapture) Wait() {
	if j != nil {
		j.wg.Wait()
	}
}

// capture reads, scores, collects and writes one session's journey. A
// session without a readable transcript, or below the limits, writes
// nothing.
func (j *JourneyCapture) capture(req captureRequest) error {
	var pane *data.Record
	if req.paneID != "" {
		if rec, err := j.store.Get(core.Ref{Kind: data.KindPane, ID: req.paneID}); err == nil {
			pane = rec
		}
	}
	sid := req.sessionID
	if sid == "" && pane != nil {
		sid = pane.Text("sessionId")
	}
	path := j.transcriptPath(req, pane, sid)
	if path == "" || strings.Contains(filepath.ToSlash(path), "/subagents/") {
		return nil
	}
	f, _, err := panesearch.OpenRegular(path)
	if err != nil {
		return nil // no transcript yet, or not a regular file: nothing to read
	}
	session, err := journey.Read(f, req.shape, j.signals)
	_ = f.Close()
	if err != nil {
		return nil // a transcript that cannot be read scores nothing
	}
	analysis := journey.Analyze(session, j.signals)
	if !analysis.Qualifies(journey.LiveMinTurns, journey.LiveMinSignalTurns) {
		return nil
	}
	doc := core.Ref{Kind: data.KindDocument, ID: journey.DocumentID(req.shape, transcriptIdentity(path))}
	turns := j.sessionTurns(req.paneID, sid)
	artifacts := append(j.artifacts(doc, pane, turns, session), journey.Evidence(session, j.signals)...)
	fields := map[string]any{
		"title":   panesearch.MaskSecrets(analysis.Title()),
		"summary": journey.Summary(analysis),
		"body":    panesearch.MaskSecrets(journey.Markdown(analysis, sid, artifacts, j.signals)),
	}
	if pane != nil {
		if task, ok := pane.RefField("task"); ok && task.ID != "" {
			fields["task"] = task
		}
	}

	j.writeMu.Lock()
	defer j.writeMu.Unlock()
	rec, err := j.upsert(doc, fields, req)
	if errors.Is(err, errJourneyDeleted) {
		return nil
	}
	if err != nil {
		return err
	}
	return j.link(rec, req, pane, turns)
}

// transcriptIdentity is the transcript's resolved absolute path: the same
// transcript gives the same journey document whether or not a hook event
// carried the session id.
func transcriptIdentity(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	return filepath.Clean(path)
}

// transcriptPath is the hook's transcript path, else the pane's, else the
// one panesearch finds for the session.
func (j *JourneyCapture) transcriptPath(req captureRequest, pane *data.Record, sid string) string {
	if req.transcript != "" {
		return req.transcript
	}
	cwd := ""
	if pane != nil {
		if p := pane.Text("transcriptPath"); p != "" && (sid == "" || pane.Text("sessionId") == sid) {
			return p
		}
		cwd = pane.Text("cwd")
	}
	if sid == "" {
		return ""
	}
	return panesearch.ResolveTranscriptPath(req.harness, cwd, sid, "", j.home)
}

// sessionTurns are the pane's turn records of the session, oldest first.
func (j *JourneyCapture) sessionTurns(paneID, sid string) []data.Record {
	if paneID == "" {
		return nil
	}
	paneRef := core.Ref{Kind: data.KindPane, ID: paneID}
	res, err := j.store.Query(data.Query{Kind: data.KindTurn, Parent: &paneRef, ParentField: "pane", IncludeArchived: true})
	if err != nil {
		return nil
	}
	var out []data.Record
	for _, t := range res.Items {
		if sid == "" || t.Text("sessionId") == "" || t.Text("sessionId") == sid {
			out = append(out, t)
		}
	}
	slices.SortStableFunc(out, func(a, b data.Record) int {
		if c := turnStart(a).Compare(turnStart(b)); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out
}

func turnStart(t data.Record) time.Time {
	if at, err := time.Parse(time.RFC3339, t.Text("startedAt")); err == nil {
		return at
	}
	return t.CreatedAt
}

// artifacts are the records made on the session's turns, plus the records
// the pane created or took as context since the session's first user turn.
func (j *JourneyCapture) artifacts(doc core.Ref, pane *data.Record, turns []data.Record, session journey.Session) []journey.Artifact {
	seen := map[core.Ref]bool{doc: true}
	var out []journey.Artifact
	add := func(rec data.Record, at time.Time) {
		if seen[rec.Ref()] || rec.Kind == data.KindTurn || rec.Kind == data.KindPane {
			return
		}
		seen[rec.Ref()] = true
		out = append(out, journey.NewArtifact(j.recordLabel(rec), recordTarget(rec), at))
	}
	for _, t := range turns {
		spawned, err := j.store.RelatedRecords(t.Ref(), data.RelSpawnedBy, data.Incoming)
		if err != nil {
			continue
		}
		for _, rec := range spawned {
			add(rec, turnStart(t))
		}
	}
	start := sessionStart(session)
	if pane == nil || start.IsZero() {
		return out
	}
	for _, rel := range []string{data.RelCreated, data.RelContext} {
		recs, err := j.store.RelatedRecords(pane.Ref(), rel, data.Outgoing)
		if err != nil {
			continue
		}
		for _, rec := range recs {
			if !rec.CreatedAt.Before(start) {
				add(rec, rec.CreatedAt)
			}
		}
	}
	return out
}

func sessionStart(s journey.Session) time.Time {
	for _, t := range s.Turns() {
		if !t.At().IsZero() {
			return t.At()
		}
	}
	return time.Time{}
}

// recordLabel is the record's noun title and its own title: never kind:id.
func (j *JourneyCapture) recordLabel(rec data.Record) string {
	noun := rec.Kind
	if schema, ok := j.store.Registry().Get(rec.Kind); ok && schema.Title != "" {
		noun = schema.Title
	}
	title := strings.TrimSpace(data.RecordTitle(rec, j.store.Registry(), j.store.Presentations()))
	if title == "" {
		return noun
	}
	return noun + ": " + title
}

func recordTarget(rec data.Record) string {
	for _, field := range []string{"url", "filePath", "path"} {
		if v := strings.TrimSpace(rec.Text(field)); v != "" {
			return v
		}
	}
	return ""
}

// upsert creates the journey document, or patches the fields the capture
// wrote last (by the document's history). It never makes a document the
// owner deleted again.
func (j *JourneyCapture) upsert(ref core.Ref, fields map[string]any, req captureRequest) (*data.Record, error) {
	rec, err := j.store.Get(ref)
	if err != nil || rec == nil {
		if hist, herr := j.store.History(&ref, 1); herr == nil && len(hist) > 0 {
			return nil, errJourneyDeleted
		}
		created, _, cerr := j.store.Create(data.CreateInput{Kind: ref.Kind, ID: ref.ID, Fields: fields}, j.actor(req))
		if cerr == nil {
			return created, nil
		}
		// Another writer made it first: carry on with theirs.
		if rec, err = j.store.Get(ref); err != nil || rec == nil {
			return nil, cerr
		}
	}
	owned, err := j.ownedFields(ref)
	if err != nil {
		return nil, err
	}
	patch := map[string]any{}
	for _, field := range journeyOwnedFields {
		want, _ := fields[field].(string)
		if owned[field] && rec.Text(field) != want {
			patch[field] = want
		}
	}
	if task, ok := fields["task"]; ok {
		if _, has := rec.RefField("task"); !has {
			patch["task"] = task
		}
	}
	if len(patch) == 0 {
		return rec, nil
	}
	updated, _, err := j.store.Patch(data.PatchInput{
		Ref: ref, Fields: patch, IfRevision: rec.ChangeSetNumber, Summary: "update design journey",
	}, j.actor(req))
	return updated, err
}

// ownedFields reports, for each field the capture writes, whether the
// document's history shows the capture's actor wrote it last.
func (j *JourneyCapture) ownedFields(ref core.Ref) (map[string]bool, error) {
	hist, err := j.store.History(&ref, 0)
	if err != nil {
		return nil, err
	}
	owned, decided := map[string]bool{}, map[string]bool{}
	for _, cs := range hist {
		ours := cs.Actor.Kind == journeyActor.Kind && cs.Actor.ID == journeyActor.ID
		for _, ch := range cs.Changes {
			if ch.Ref != ref {
				continue
			}
			for _, field := range journeyOwnedFields {
				touches := ch.Op == data.OpCreate || ((ch.Op == data.OpField || ch.Op == data.OpLocal) && ch.Field == field)
				if touches && !decided[field] {
					decided[field], owned[field] = true, ours
				}
			}
		}
		if len(decided) == len(journeyOwnedFields) {
			break
		}
	}
	return owned, nil
}

// link tags the document and relates it to the pane, its claiming lane, its
// task's project and the session's latest turn. Tag and Relate are
// idempotent, so every capture makes them all again: a link that failed
// before, or a lane claimed since, is made now.
func (j *JourneyCapture) link(doc *data.Record, req captureRequest, pane *data.Record, turns []data.Record) error {
	ref := doc.Ref()
	actor := j.actor(req)
	var errs []error
	relate := func(from core.Ref, kind string) {
		if _, _, err := j.store.Relate(data.RelateInput{From: from, Kind: kind, To: ref}, actor); err != nil {
			errs = append(errs, err)
		}
	}
	if _, err := j.store.Tag(ref, journey.Tag, actor); err != nil {
		errs = append(errs, err)
	}
	if pane == nil {
		return errors.Join(errs...)
	}
	relate(pane.Ref(), data.RelCreated)
	if j.laneOf != nil {
		if lane, ok := j.laneOf(pane.Ref()); ok {
			relate(lane, data.RelCreated)
		}
	}
	for _, project := range j.projectsOf(pane) {
		relate(project, data.RelRelated)
	}
	if len(turns) > 0 {
		if err := data.LinkToTurn(j.store, ref, turns[len(turns)-1].ID, actor); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// projectsOf are the projects a pane works in: its task's root task (a
// project is a root task, data.Store.ProjectScope) and any project ref the
// pane or its task carries. The pane's own task is left out: the document's
// task field links it.
func (j *JourneyCapture) projectsOf(pane *data.Record) []core.Ref {
	var out []core.Ref
	task, hasTask := pane.RefField("task")
	add := func(ref core.Ref) {
		if ref.ID == "" || (hasTask && ref == task) || slices.Contains(out, ref) {
			return
		}
		out = append(out, ref)
	}
	if ref, ok := pane.RefField("project"); ok {
		add(ref)
	}
	if hasTask && task.ID != "" {
		add(core.Ref{Kind: data.KindTask, ID: j.store.RootTaskID(task.ID)})
		if rec, err := j.store.Get(task); err == nil {
			if ref, ok := rec.RefField("project"); ok {
				add(ref)
			}
		}
	}
	return out
}

// actor is the capture's actor, labelled with the session's harness.
func (j *JourneyCapture) actor(req captureRequest) core.Actor {
	a := journeyActor
	if req.harness != "" {
		a.Label = journeyActor.Label + " (" + req.harness + ")"
	}
	return a
}
