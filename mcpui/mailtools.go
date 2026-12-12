package mcpui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/panehost"
	"ofam.dev/ochazuke/core"
)

// Inter-agent mailbox tool names.
const (
	ToolAgentSend  = "agent.send"
	ToolAgentInbox = "agent.inbox"
	ToolAgentAck   = "agent.ack"
	ToolAgentReply = "agent.reply"
)

// Shared mailbox host contracts defined in panehost.
type (
	MailNotice        = panehost.MailNotice
	MailNotifyRuntime = panehost.MailNotifyRuntime
)

// NoticeFromMessage builds the daemon notice of a stored message record.
func NoticeFromMessage(rec data.Record) MailNotice {
	return panehost.NoticeFromMessage(rec)
}

// MailTools serves agent.send, agent.inbox, agent.ack and agent.reply: a
// structured mailbox that works the same for every harness, because it never
// types into a pane mid-turn.
type MailTools struct {
	store *data.Store
	// Panes supplies the live runtime used for daemon notices (optional).
	Panes  *PaneTools
	Getenv func(string) string
	Clock  func() time.Time
}

// NewMailTools returns mailbox tools over store.
func NewMailTools(store *data.Store) *MailTools {
	return &MailTools{store: store}
}

// AgentSendArgs are the arguments of agent.send.
type AgentSendArgs struct {
	data.MessageInput
	By string `json:"by,omitempty"`
}

// AgentReplyArgs are the arguments of agent.reply.
type AgentReplyArgs struct {
	ID string `json:"id"`
	data.MessageInput
	By string `json:"by,omitempty"`
}

// AgentInboxArgs are the arguments of agent.inbox.
type AgentInboxArgs struct {
	Pane   string `json:"pane,omitempty"`
	All    bool   `json:"all,omitempty"`
	Thread string `json:"thread,omitempty"`
	Limit  int    `json:"limit,omitempty"`
	Ack    bool   `json:"ack,omitempty"`
	By     string `json:"by,omitempty"`
}

// AgentAckArgs are the arguments of agent.ack.
type AgentAckArgs struct {
	ID  string   `json:"id,omitempty"`
	IDs []string `json:"ids,omitempty"`
	By  string   `json:"by,omitempty"`
}

// AgentSendResult is returned by agent.send and agent.reply.
type AgentSendResult struct {
	Message     data.Record `json:"message"`
	Notified    bool        `json:"notified"`
	NotifyError string      `json:"notifyError,omitempty"`
}

// AgentInboxResult is returned by agent.inbox.
type AgentInboxResult struct {
	Pane     string        `json:"pane"`
	Messages []data.Record `json:"messages"`
	Acked    int           `json:"acked,omitempty"`
}

// AgentAckResult is returned by agent.ack.
type AgentAckResult struct {
	Acked []data.Record `json:"acked"`
}

func (m *MailTools) env(name string) string {
	if m.Getenv != nil {
		return m.Getenv(name)
	}
	return os.Getenv(name)
}

func (m *MailTools) now() time.Time {
	if m.Clock != nil {
		return m.Clock()
	}
	return time.Now()
}

func (m *MailTools) ready() error {
	if m == nil || m.store == nil {
		return errors.New("mailbox: no store")
	}
	return nil
}

// Send records a message and notifies the daemon. A notice failure (no
// daemon running) never loses the message: it is reported, not raised.
func (m *MailTools) Send(ctx context.Context, actor core.Actor, args AgentSendArgs) (AgentSendResult, error) {
	if err := m.ready(); err != nil {
		return AgentSendResult{}, err
	}
	if strings.TrimSpace(args.From) == "" {
		args.From = m.env(EnvPaneID)
	}
	rec, err := m.store.SendMessage(args.MessageInput, agentActor(actor, args.By))
	if err != nil {
		return AgentSendResult{}, fmt.Errorf("agent.send: %w", err)
	}
	return m.notify(ctx, *rec), nil
}

// Reply records a reply to args.ID and notifies the daemon.
func (m *MailTools) Reply(ctx context.Context, actor core.Actor, args AgentReplyArgs) (AgentSendResult, error) {
	if err := m.ready(); err != nil {
		return AgentSendResult{}, err
	}
	if strings.TrimSpace(args.From) == "" {
		args.From = m.env(EnvPaneID)
	}
	rec, err := m.store.ReplyMessage(args.ID, args.MessageInput, agentActor(actor, args.By))
	if err != nil {
		return AgentSendResult{}, fmt.Errorf("agent.reply: %w", err)
	}
	return m.notify(ctx, *rec), nil
}

func (m *MailTools) notify(ctx context.Context, rec data.Record) AgentSendResult {
	res := AgentSendResult{Message: rec}
	var rt PaneRuntime
	if m.Panes != nil {
		rt = m.Panes.Runtime
	}
	n, ok := rt.(MailNotifyRuntime)
	if !ok {
		res.NotifyError = "no live daemon runtime; message recorded only"
		return res
	}
	if err := n.NotifyMail(ctx, NoticeFromMessage(rec)); err != nil {
		res.NotifyError = err.Error()
		return res
	}
	res.Notified = true
	return res
}

// Inbox lists a pane's messages, optionally acknowledging them.
func (m *MailTools) Inbox(actor core.Actor, args AgentInboxArgs) (AgentInboxResult, error) {
	if err := m.ready(); err != nil {
		return AgentInboxResult{}, err
	}
	pane := strings.TrimSpace(args.Pane)
	if pane == "" {
		pane = m.env(EnvPaneID)
	}
	msgs, err := m.store.Inbox(data.InboxQuery{Pane: pane, IncludeAll: args.All, Thread: args.Thread, Limit: args.Limit})
	if err != nil {
		return AgentInboxResult{}, fmt.Errorf("agent.inbox: %w", err)
	}
	res := AgentInboxResult{Pane: pane, Messages: msgs}
	if res.Messages == nil {
		res.Messages = []data.Record{}
	}
	if !args.Ack {
		return res, nil
	}
	ids := make([]string, 0, len(msgs))
	for _, rec := range msgs {
		if rec.Text("readAt") == "" {
			ids = append(ids, rec.ID)
		}
	}
	acked, err := m.store.AckMessages(ids, m.now(), agentActor(actor, args.By))
	res.Acked = len(acked)
	return res, err
}

// Ack marks messages read.
func (m *MailTools) Ack(actor core.Actor, args AgentAckArgs) (AgentAckResult, error) {
	if err := m.ready(); err != nil {
		return AgentAckResult{}, err
	}
	ids := args.IDs
	if id := strings.TrimSpace(args.ID); id != "" {
		ids = append([]string{id}, ids...)
	}
	if len(ids) == 0 {
		return AgentAckResult{}, errors.New("agent.ack: id or ids is required")
	}
	acked, err := m.store.AckMessages(ids, m.now(), agentActor(actor, args.By))
	if acked == nil {
		acked = []data.Record{}
	}
	return AgentAckResult{Acked: acked}, err
}
