package main

import (
	"testing"

	tea "ofam.dev/mtm-next/ext/bubbletea"
	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestCollectionFilterKeyAndPaste(t *testing.T) {
	t.Setenv("MTM_ATTACHMENTS_DIR", t.TempDir())
	m := startupModel(t, map[string]any{"startup.page": "index:task", "filter.delayMs": 1}, subsystems.WithAsyncHost())
	m = drainCmds(m, m.Init())
	send := func(msg tea.Msg) tea.Cmd {
		next, cmd := m.Update(msg)
		m = next.(model)
		return cmd
	}
	tick := func(cmd tea.Cmd) previewSettleMsg {
		t.Helper()
		if cmd == nil {
			t.Fatalf("missing filter timer: %s", m.lastEvt)
		}
		msg := cmd()
		if batch, ok := msg.(tea.BatchMsg); ok {
			for _, c := range batch {
				if tick, ok := c().(previewSettleMsg); ok && tick.event.Filter {
					return tick
				}
			}
		}
		if tick, ok := msg.(previewSettleMsg); ok && tick.event.Filter {
			return tick
		}
		t.Fatalf("no filter settle in %T", msg)
		return previewSettleMsg{}
	}
	check := func(want string) {
		t.Helper()
		_, r := m.screen.Top().Page().FocusedLeaf()
		input, ok := r.Input()
		if !ok || input.Value() != "zxy" || r.Nav().Filter().Query != want {
			t.Fatalf("input=%q applied=%q, wanted zxy and %q", input.Value(), r.Nav().Filter().Query, want)
		}
	}
	next, _ := m.step(values.CommandEvent{Command: values.Command{Verb: "list.filter"}}, "filter")
	m = next.(model)
	first := tick(send(tea.KeyPressMsg{Code: 'z', Text: "z"}))
	last := tick(send(tea.PasteMsg{Content: "xy"}))
	check("")
	send(first)
	check("")
	send(last)
	check("zxy")
}
