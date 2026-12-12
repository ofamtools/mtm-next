package mcpui

import (
	"context"
	"errors"

	"ofam.dev/mtm-next/panehost"
	"ofam.dev/ochazuke/core"
)

// ToolPaneHandoffRefresh rewrites a pane's handoff document now.
const ToolPaneHandoffRefresh = "pane.handoff.refresh"

// Shared handoff contracts defined in panehost.
type (
	HandoffRefreshMode = panehost.HandoffRefreshMode
	HandoffRequest     = panehost.HandoffRequest
	HandoffRunner      = panehost.HandoffRunner
	HandoffResult      = panehost.HandoffResult
	HandoffRefresher   = panehost.HandoffRefresher
)

const (
	HandoffIfStale = panehost.HandoffIfStale
	HandoffEnsure  = panehost.HandoffEnsure
	HandoffAuto    = panehost.HandoffAuto
)

// PaneHandoffRefreshArgs are the arguments of pane.handoff.refresh.
type PaneHandoffRefreshArgs struct {
	Pane string `json:"pane"`
	By   string `json:"by,omitempty"`
}

// HandoffRefresh serves pane.handoff.refresh: rewrite the pane's handoff
// document now if its transcript grew.
func (p *PaneTools) HandoffRefresh(ctx context.Context, actor core.Actor, args PaneHandoffRefreshArgs) (HandoffResult, error) {
	if p.Handoffs == nil {
		return HandoffResult{}, errors.New("pane.handoff.refresh: no handoff refresher configured")
	}
	return p.Handoffs.Refresh(ctx, agentActor(actor, args.By), args.Pane, HandoffIfStale)
}
