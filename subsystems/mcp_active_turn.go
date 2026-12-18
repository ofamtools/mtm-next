package subsystems

import (
	"strings"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/values"
)

// SetActiveTurn configures the live resolver that maps a pane ID to its currently active turn ID.
func (p *Prototype) SetActiveTurn(fn func(string) string) {
	if p == nil {
		return
	}
	p.activeTurn = fn
}

// activeTurnForPane returns the active turn ID for paneID, or "" when unavailable.
func (p *Prototype) activeTurnForPane(paneID string) string {
	if p == nil || p.activeTurn == nil {
		return ""
	}
	paneID = strings.TrimPrefix(strings.TrimSpace(paneID), data.KindPane+":")
	if paneID == "" {
		return ""
	}
	return strings.TrimPrefix(strings.TrimSpace(p.activeTurn(paneID)), data.KindTurn+":")
}

func (p *Prototype) resolveTurnArg(args values.Args, paneID string) string {
	if explicit := strings.TrimPrefix(strings.TrimSpace(args.String("turn", "")), data.KindTurn+":"); explicit != "" {
		return explicit
	}
	return p.activeTurnForPane(paneID)
}
