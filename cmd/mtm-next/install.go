package main

import (
	"context"
	tea "ofam.dev/mtm-next/ext/bubbletea"
	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

type installFinishedMsg struct{ event values.CommandEvent }

func installCmd(ctx context.Context, proto *subsystems.Prototype, fx values.Effect) tea.Cmd {
	return func() tea.Msg {
		if ctx.Err() != nil {
			return nil
		}
		event := proto.InstallOFAM(ctx, fx.Ref)
		if ctx.Err() != nil {
			return nil
		}
		return installFinishedMsg{event: event}
	}
}

// shellCmd runs a shell.run effect off the UI thread; its completion command
// steps like any other.
func shellCmd(ctx context.Context, proto *subsystems.Prototype, fx values.Effect) tea.Cmd {
	return func() tea.Msg {
		if ctx.Err() != nil {
			return nil
		}
		event := proto.RunShell(ctx, fx)
		if ctx.Err() != nil {
			return nil
		}
		return installFinishedMsg{event: event}
	}
}
