package subsystems

import (
	"fmt"
	"time"

	"ofam.dev/mtm-next/subsystems/values"
)

// PaneLive answers confirmed process state for the host's polling loops.
func (p *Prototype) PaneLive(paneID string) (live, known bool) {
	return values.ObservePaneProcess(paneID, p.reader, func() values.Record {
		pane, _ := p.reader.Load(values.Ref{Kind: "pane", ID: paneID})
		return pane
	})
}

func (p *Prototype) closePane(screen values.Screen, ref values.Ref) (values.Screen, error) {
	if ref.Kind != "pane" || ref.ID == "" {
		return screen, fmt.Errorf("terminal.close: expected a pane reference")
	}
	if p.terminal == nil {
		return screen, fmt.Errorf("terminal.close: terminal host is unavailable")
	}
	pane, err := p.records.Load(ref)
	if err != nil {
		return screen, err
	}
	if err := p.terminal.Close(ref.ID); err != nil {
		return screen, err
	}
	fields := values.Map{"runStatus": "dead"}
	if pid := pane.Field("pid").DisplayText(); pid != "" && pid != "0" {
		fields["pid"] = 0
	}
	saved, err := pane.Patch(fields)
	if err != nil {
		return screen, err
	}
	p.observePanes(values.PaneLivenessEvent{At: time.Now(), Running: map[string]bool{ref.ID: false}})
	screen, err = saved.ApplyScreen(screen).ReloadTop()
	if err != nil {
		return screen, err
	}
	return screen.Notify(values.Toast{Message: "Closed pane " + pane.Title(), Tone: "info"}), nil
}
