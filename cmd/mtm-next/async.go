package main

import (
	"context"
	"time"

	tea "ofam.dev/mtm-next/ext/bubbletea"
	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

type pageLoadedMsg struct {
	event values.PageLoadedEvent
}

type regionLoadedMsg struct {
	event values.RegionLoadedEvent
}

func (m model) context() context.Context {
	if m.terminal.ctx != nil {
		return m.terminal.ctx
	}
	return context.Background()
}

func pageLoadCmd(ctx context.Context, proto *subsystems.Prototype, fx values.Effect) tea.Cmd {
	if fx.Route == nil {
		return nil
	}
	route := *fx.Route
	args := values.Args(fx.Payload)
	routeKey := args.String("routeKey", route.Key())
	hostRegionID := args.String("hostRegionID", "")
	layerZ := args.Int("layerZ", 0)
	refresh := args.Bool("refresh", false)
	rev := int64(args.Int("rev", 0))
	if rawRev, ok := fx.Payload["rev"].(int64); ok {
		rev = rawRev
	}
	token := fx.Token
	return func() tea.Msg {
		if ctx.Err() != nil {
			return nil
		}
		var (
			page values.Page
			err  error
		)
		if refresh {
			page, err = proto.UI().OpenRefresh(route)
		} else {
			page, err = proto.UI().Open(route)
		}
		if ctx.Err() != nil {
			return nil
		}
		return pageLoadedMsg{
			event: values.PageLoadedEvent{
				RouteKey:     routeKey,
				HostRegionID: hostRegionID,
				LayerZ:       layerZ,
				Token:        token,
				Rev:          rev,
				Page:         page,
				Err:          err,
			},
		}
	}
}

func regionLoadCmd(ctx context.Context, proto *subsystems.Prototype, fx values.Effect) tea.Cmd {
	if fx.RegionLoad == nil {
		return nil
	}
	req := *fx.RegionLoad
	token := fx.Token
	return func() tea.Msg {
		if ctx.Err() != nil {
			return nil
		}
		ev := proto.LoadRegion(req, token)
		if ctx.Err() != nil {
			return nil
		}
		return regionLoadedMsg{event: ev}
	}
}

func effectCmds(ctx context.Context, proto *subsystems.Prototype, effects []values.Effect) []tea.Cmd {
	var cmds []tea.Cmd
	for _, e := range effects {
		switch e.Kind {
		case values.EffectPageLoad:
			if cmd := pageLoadCmd(ctx, proto, e); cmd != nil {
				cmds = append(cmds, cmd)
			}
		case values.EffectRegionLoad:
			if cmd := regionLoadCmd(ctx, proto, e); cmd != nil {
				cmds = append(cmds, cmd)
			}
		case values.EffectPreviewSettle, values.EffectFilterSettle:
			settle := e.AsSettleEvent()
			cmds = append(cmds, tea.Tick(e.Delay, func(time.Time) tea.Msg {
				return previewSettleMsg{event: settle}
			}))
		}
	}
	return cmds
}
