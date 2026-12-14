// Package panehost defines the shared port contracts between the daemon PTY
// host and MCP/CLI tool layers without coupling either side to the other.
package panehost

import (
	"context"
	"strings"

	"ofam.dev/mtm-next/data"
	cfg "ofam.dev/mtm-next/internal/config"
	"ofam.dev/mtm-next/panesearch"
	"ofam.dev/ochazuke/core"
)

// Environment variables that identify a pane and its active task.
const (
	EnvPaneID = "MTM_PANE_ID"
	EnvTaskID = "MTM_TASK_ID"
)

// ConfigAccessProvider supplies packaged config defaults to read-only MCP
// tools without depending on the UI package.
type ConfigAccessProvider func() (*cfg.ConfigAccess, error)

// PaneOpenRequest describes a live PTY session to open in the daemon.
type PaneOpenRequest struct {
	ID   string
	Cmd  string
	Cwd  string
	Cols int
	Rows int
	Env  map[string]string
}

// PaneSnapshot is one read-only screen capture of a live PTY pane.
type PaneSnapshot struct {
	Plain    []string `json:"lines"`
	Cols     int      `json:"cols"`
	Rows     int      `json:"rows"`
	Exited   bool     `json:"exited"`
	ExitCode int      `json:"exitCode,omitempty"`
}

// PaneLiveStatus summarizes live daemon PTY + hook telemetry for one pane.
type PaneLiveStatus struct {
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

// PaneRuntime abstracts the live daemon PTY host for both in-process daemon
// HTTP MCP and CLI/stdio client calls.
type PaneRuntime interface {
	Open(ctx context.Context, req PaneOpenRequest) error
	Write(ctx context.Context, paneID string, data []byte) error
	Snapshot(ctx context.Context, paneID string) (PaneSnapshot, bool, error)
	Status(ctx context.Context, paneID string) (PaneLiveStatus, error)
	Close(ctx context.Context, paneID string) error
}

// PaneOnDone fires on the first agent.done, or every completion with Persistent.
// Command receives event JSON on stdin and Webhook as a POST body. NotifyPane
// also receives every agent.needs_input and agent.blocked, even after completion,
// with a wake notice pasted only when the recipient is idle.
type PaneOnDone struct {
	Persistent bool              `json:"persistent,omitempty"`
	Command    []string          `json:"command,omitempty"`
	Webhook    string            `json:"webhook,omitempty"`
	Headers    map[string]string `json:"headers,omitempty"`
	TimeoutSec int               `json:"timeoutSec,omitempty"`
	NotifyPane string            `json:"notifyPane,omitempty"`
}

// Empty reports whether no callback target is set.
func (o *PaneOnDone) Empty() bool {
	return o == nil || (len(o.Command) == 0 && strings.TrimSpace(o.Webhook) == "" && strings.TrimSpace(o.NotifyPane) == "")
}

// PaneCallbackRuntime is an optional PaneRuntime extension that registers an
// agent.done callback for a pane.
type PaneCallbackRuntime interface {
	RegisterOnDone(ctx context.Context, paneID string, onDone PaneOnDone) error
}

// PaneLaunchSpec is the resolved shell command, environment, and prompt
// delivery flag returned by ResolveLaunchWithPrompt.
type PaneLaunchSpec struct {
	Cmd                  string
	Env                  map[string]string
	PromptDeliveredInCmd bool
}

// MailNotice tells the daemon that a mailbox message was recorded, so it can
// emit mail.received (and agent.blocked) and wake the recipient when idle.
type MailNotice struct {
	MessageID string `json:"messageId"`
	FromPane  string `json:"fromPane,omitempty"`
	ToPane    string `json:"toPane"`
	Lane      string `json:"lane,omitempty"`
	Thread    string `json:"thread,omitempty"`
	MsgKind   string `json:"msgKind,omitempty"`
	Subject   string `json:"subject,omitempty"`
}

// MailNotifyRuntime is an optional PaneRuntime extension that hands a
// recorded message to the daemon's callback bus and idle-safe wake queue.
type MailNotifyRuntime interface {
	NotifyMail(ctx context.Context, n MailNotice) error
}

// NoticeFromMessage builds the daemon notice of a stored message record.
func NoticeFromMessage(rec data.Record) MailNotice {
	from, _ := rec.RefField("fromPane")
	to, _ := rec.RefField("toPane")
	lane, _ := rec.RefField("lane")
	return MailNotice{
		MessageID: rec.ID,
		FromPane:  from.ID,
		ToPane:    to.ID,
		Lane:      lane.ID,
		Thread:    data.MessageThread(rec),
		MsgKind:   rec.Text("msgKind"),
		Subject:   rec.Text("subject"),
	}
}

// PaneSearchLiveSnapshot supplies optional live daemon PTY scrollback and hook
// telemetry turns to pane.search.
type PaneSearchLiveSnapshot struct {
	Frames          map[string]panesearch.LiveFrame
	Turns           map[string][]panesearch.Turn
	TranscriptPaths map[string]string
	SessionIDs      map[string]string
}

// HandoffRefreshMode says when a refresh may run the summarizer.
type HandoffRefreshMode string

const (
	// HandoffIfStale runs the summarizer only when the transcript grew since
	// the last handoff, and creates the document when the pane has none.
	HandoffIfStale HandoffRefreshMode = "if-stale"
	// HandoffEnsure never runs the summarizer: it only makes sure the pane
	// has a handoff document.
	HandoffEnsure HandoffRefreshMode = "ensure"
	// HandoffAuto is HandoffIfStale for background triggers: a pane with
	// nothing new in its transcript is left alone, without a document.
	HandoffAuto HandoffRefreshMode = "auto"
)

// HandoffRequest is what a HandoffRunner summarizes.
type HandoffRequest struct {
	PaneID   string
	Harness  string
	Previous string
	Delta    string
	Prompt   string
}

// HandoffRunner turns a request into the new handoff document.
type HandoffRunner interface {
	Summarize(ctx context.Context, req HandoffRequest) (string, error)
}

// HandoffResult reports one handoff refresh.
type HandoffResult struct {
	PaneID     string       `json:"paneId"`
	Document   *data.Record `json:"document,omitempty"`
	Path       string       `json:"path,omitempty"`
	Refreshed  bool         `json:"refreshed"`
	Summarized bool         `json:"summarized"`
	Notice     string       `json:"notice,omitempty"`
}

// HandoffRefresher brings a pane's rolling handoff document up to date.
type HandoffRefresher interface {
	Refresh(ctx context.Context, actor core.Actor, paneID string, mode HandoffRefreshMode) (HandoffResult, error)
}

// MCPHostDeps carries the daemon-owned runtime dependencies passed to an
// injected HTTP MCP handler factory.
type MCPHostDeps struct {
	Store                   *data.Store
	ConfigAccess            ConfigAccessProvider
	ConfigDir               string
	RefreshSchemas          func() error
	ActiveTurn              func(paneID string) string
	PaneSearchLiveData      func() PaneSearchLiveSnapshot
	Runtime                 PaneRuntime
	Handoffs                HandoffRefresher
	ResolveLaunch           func(harnessID, mcpURL, paneID, customCmd string) (string, map[string]string, error)
	ResolveLaunchWithPrompt func(harnessID, mcpURL, paneID, customCmd, prompt string) (PaneLaunchSpec, error)
	ResolveLaunchWithModel  func(harnessID, model, mcpURL, paneID, customCmd, prompt string) (PaneLaunchSpec, error)
	Deliver                 func(ctx context.Context, harnessID, text string, write func([]byte) error) error
	MCPURL                  func(paneID string) string
}
