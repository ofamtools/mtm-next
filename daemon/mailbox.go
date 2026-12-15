package daemon

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/panehost"
)

// MailNotice is the daemon notice of one recorded mailbox message.
type MailNotice = panehost.MailNotice

// OpMailNotify hands a recorded mailbox message to the daemon.
const OpMailNotify = "mail_notify"

// mailEventBodyRunes bounds the agent response copied into a notifyPane message.
const mailEventBodyRunes = 4000

// pendingWake is the coalesced wake notice held for one recipient pane.
type pendingWake struct {
	count int
	last  MailNotice
	timer *time.Timer
}

// wakeQueue holds notices until the agent and keyboard are both ready.
type wakeQueue struct {
	mu         sync.Mutex
	pending    map[string]*pendingWake
	closed     bool
	timersDone sync.WaitGroup
}

func newWakeQueue() *wakeQueue {
	return &wakeQueue{pending: map[string]*pendingWake{}}
}

func (q *wakeQueue) hold(n MailNotice) {
	if q == nil {
		return
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return
	}
	w := q.pending[n.ToPane]
	if w == nil {
		w = &pendingWake{}
		q.pending[n.ToPane] = w
	}
	w.count++
	w.last = n
}

func (q *wakeQueue) take(pane string) *pendingWake {
	if q == nil {
		return nil
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	w := q.pending[pane]
	q.cancelTimer(w)
	delete(q.pending, pane)
	return w
}

func (q *wakeQueue) schedule(pane string, wait time.Duration, flush func(string)) {
	q.mu.Lock()
	defer q.mu.Unlock()
	w := q.pending[pane]
	if w == nil {
		return
	}
	q.cancelTimer(w)
	if wait <= 0 {
		return
	}
	q.timersDone.Add(1)
	var timer *time.Timer
	timer = time.AfterFunc(wait, func() {
		defer q.timersDone.Done()
		q.mu.Lock()
		current := w.timer == timer
		if current {
			w.timer = nil
		}
		q.mu.Unlock()
		if current {
			flush(pane)
		}
	})
	w.timer = timer
}

// cancelTimer is called with q.mu held. A callback already underway owns Done.
func (q *wakeQueue) cancelTimer(w *pendingWake) {
	if w != nil && w.timer != nil {
		if w.timer.Stop() {
			q.timersDone.Done()
		}
		w.timer = nil
	}
}

func (q *wakeQueue) stop() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.closed = true
	for _, w := range q.pending {
		q.cancelTimer(w)
	}
	clear(q.pending)
}

// held reports the number of messages waiting to wake pane.
func (q *wakeQueue) held(pane string) int {
	if q == nil {
		return 0
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if w := q.pending[pane]; w != nil {
		return w.count
	}
	return 0
}

// wakeText is the one-line notice pasted into a recipient pane.
func wakeText(w *pendingWake) string {
	from := w.last.FromPane
	if from == "" {
		from = "mtm"
	}
	head := fmt.Sprintf("[mtm mail] %s from %s: %s", w.last.MsgKind, from, w.last.Subject)
	if w.count > 1 {
		head = fmt.Sprintf("[mtm mail] %d new messages; latest %s from %s: %s", w.count, w.last.MsgKind, from, w.last.Subject)
	}
	return head + " — read with `mtm msg inbox` (MCP agent.inbox), then `mtm msg ack <id>`."
}

// wireMailbox connects the wake queue and notifyPane delivery to s.
func (s *Server) wireMailbox() {
	s.wakes = newWakeQueue()
	s.callbacks.notify = s.notifyPaneOfEvent
}

// forgetPaneHooks drops a closed pane's in-memory rules and held wakes.
func (s *Server) forgetPaneHooks(paneID string) {
	s.callbacks.forgetPane(paneID)
	s.wakes.take(paneID)
	s.input.forget(paneID)
}

// onAgentEdge receives telemetry edges: every edge goes to the callback bus;
// agent.done also feeds the queue watcher and releases held wake notices.
func (s *Server) onAgentEdge(ev AgentDoneEvent) {
	s.callbacks.publish(ev)
	if ev.Event != EventAgentDone {
		return
	}
	s.queueWatch.publish(ev)
	s.finishInputTurn(ev)
	// One finished turn: every agent.handoffEveryTurns of them refreshes the
	// pane's handoff document in the background.
	s.handoffs.NoteTurn(ev.PaneID)
}

// handleMailRequest serves OpMailNotify.
func (s *Server) handleMailRequest(req Request) Response {
	if req.Mail == nil {
		return Response{OK: false, Error: "mail_notify: mail is required"}
	}
	if err := s.handleMailNotify(*req.Mail); err != nil {
		return Response{OK: false, Error: err.Error()}
	}
	return Response{OK: true}
}

// handleMailNotify publishes the mailbox event immediately. Only the PTY
// wake waits for a safe time to deliver.
func (s *Server) handleMailNotify(n MailNotice) error {
	if strings.TrimSpace(n.ToPane) == "" {
		return errors.New("mail_notify: toPane is required")
	}
	s.callbacks.publish(mailEvent(EventMailReceived, n.ToPane, n, s))
	if n.MsgKind == data.MsgKindBlocked && n.FromPane != "" {
		s.callbacks.publish(mailEvent(EventAgentBlocked, n.FromPane, n, s))
	}
	s.wakes.hold(n)
	s.flushWake(n.ToPane)
	return nil
}

func mailEvent(event, pane string, n MailNotice, s *Server) AgentDoneEvent {
	return AgentDoneEvent{
		Event:     event,
		PaneID:    pane,
		LaneID:    n.Lane,
		MessageID: n.MessageID,
		FromPane:  n.FromPane,
		ToPane:    n.ToPane,
		MsgKind:   n.MsgKind,
		Subject:   n.Subject,
		Thread:    n.Thread,
		Summary:   n.Subject,
		At:        s.clock(),
	}
}

// paneIdleForWake reports whether pane is live, at rest (idle or done) and
// has no approval waiting, so a pasted notice cannot collide with a turn.
func (s *Server) paneIdleForWake(pane string) bool {
	if s.host == nil || pane == "" {
		return false
	}
	if exited, _, ok := s.host.ExitStatus(pane); !ok || exited {
		return false
	}
	tel, pending := s.telemetry.snapshot(pane)
	pt := tel[pane]
	return pt != nil && isRestState(pt.State) && len(pending) == 0
}

// canFlushWake reads the guard under the pane's input lock.
func (s *Server) canFlushWake(pane string, input *paneInput) (ready bool, waitFor time.Duration) {
	if !s.paneIdleForWake(pane) {
		return false, 0
	}
	settings := s.wakeSettings()
	if settings.GuardUnsubmitted && input.line.Unsubmitted() {
		return false, 0
	}
	if settings.HoldInLiveMode && input.released {
		return true, 0
	}
	activity := input.lastHumanWrite
	if settings.HoldInLiveMode && input.liveEnteredAt.After(activity) {
		activity = input.liveEnteredAt
	}
	if !activity.IsZero() && settings.QuietWindow > 0 {
		if remaining := settings.QuietWindow - s.clock().Sub(activity); remaining > 0 {
			return false, remaining
		}
	}
	return true, 0
}

// flushWake pastes pane's held wake notice when doing so is safe.
func (s *Server) flushWake(pane string) {
	if s.wakes.held(pane) == 0 || s.host == nil {
		return
	}
	input := s.input.pane(pane)
	input.mu.Lock()
	defer input.mu.Unlock()
	s.flushWakeLocked(pane, input)
}

func (s *Server) flushWakeLocked(pane string, input *paneInput) {
	if s.wakes.held(pane) == 0 {
		return
	}
	ready, wait := s.canFlushWake(pane, input)
	if !ready {
		s.wakes.schedule(pane, wait, s.flushWake)
		return
	}
	w := s.wakes.take(pane)
	if w == nil {
		return
	}
	input.released = false
	if err := s.deliverPrompt(pane, s.paneHarnessID(pane), wakeText(w)); err != nil {
		s.wakes.hold(w.last)
	}
}

func (s *Server) finishInputTurn(ev AgentDoneEvent) {
	input := s.input.pane(ev.PaneID)
	input.mu.Lock()
	defer input.mu.Unlock()
	// A hook can be processed after the user already began a new prompt.
	if !input.lastHumanWrite.After(ev.At) {
		input.line.Clear()
	}
	s.flushWakeLocked(ev.PaneID, input)
}

// notifyPaneOfEvent delivers a notifyPane hook: it records a mailbox message
// from the event's pane to target and wakes target when idle. Mail events
// already addressed to target are skipped so nothing is delivered twice.
func (s *Server) notifyPaneOfEvent(_ context.Context, target string, ev AgentDoneEvent) error {
	if ev.Event == EventMailReceived || ev.ToPane == target || ev.PaneID == target {
		return nil
	}
	store := s.cfg.Store
	if store == nil {
		return errors.New("notifyPane: daemon has no store")
	}
	rec, err := store.SendMessage(data.MessageInput{
		From:    ev.PaneID,
		To:      target,
		Lane:    ev.LaneID,
		Kind:    eventMsgKind(ev.Event),
		Subject: eventSubject(ev),
		Body:    eventBody(ev),
	}, daemonActor)
	if err != nil {
		return fmt.Errorf("notifyPane: %w", err)
	}
	return s.handleMailNotify(panehost.NoticeFromMessage(*rec))
}

func eventMsgKind(event string) string {
	switch event {
	case EventAgentDone:
		return data.MsgKindReport
	case EventAgentBlocked, EventAgentNeedsInput:
		return data.MsgKindBlocked
	}
	return data.MsgKindNote
}

func eventSubject(ev AgentDoneEvent) string {
	subject := ev.Event + " " + ev.PaneID
	if s := strings.TrimSpace(ev.Subject); s != "" {
		return subject + ": " + s
	}
	if s := strings.TrimSpace(ev.Summary); s != "" {
		return subject + ": " + s
	}
	return subject
}

func eventBody(ev AgentDoneEvent) string {
	parts := []string{}
	if ev.Summary != "" {
		parts = append(parts, ev.Summary)
	}
	if resp := []rune(strings.TrimSpace(ev.Response)); len(resp) > 0 {
		if len(resp) > mailEventBodyRunes {
			resp = append(resp[:mailEventBodyRunes], '…')
		}
		parts = append(parts, string(resp))
	}
	if ev.MessageID != "" {
		parts = append(parts, "message: "+data.KindMessage+":"+ev.MessageID)
	}
	return strings.Join(parts, "\n\n")
}

// NotifyMail implements panehost.MailNotifyRuntime in-process.
func (r *serverPaneRuntime) NotifyMail(_ context.Context, n MailNotice) error {
	return r.s.handleMailNotify(n)
}

// NotifyMail implements panehost.MailNotifyRuntime over the daemon socket.
func (r *clientPaneRuntime) NotifyMail(ctx context.Context, n MailNotice) error {
	c, err := r.client(ctx)
	if err != nil {
		return err
	}
	return c.NotifyMail(ctx, n)
}

// NotifyMail hands a recorded mailbox message to the daemon.
func (c *Client) NotifyMail(ctx context.Context, n MailNotice) error {
	_, err := c.call(ctx, Request{Op: OpMailNotify, Mail: &n}, 0)
	return err
}
