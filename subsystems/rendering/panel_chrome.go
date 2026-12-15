package rendering

import (
	"maps"

	"ofam.dev/ochazuke/ui"
)

// Panel chrome is theme data: a palette that declares ochazuke's optional
// panel tones draws the innermost focused panel with them and lays
// panel.unfocused over the others. The two settings below only remove tones
// from the resolved theme, so opting out returns the flat chrome unchanged.
const (
	panelChromeStyle   = "workbench"
	panelUnfocusedTone = "panel.unfocused"
)

var panelFocusTones = []string{"panel.focus.border", "panel.focus.title", "panel.focus.bg"}

// withPanelChrome applies ui.style and ui.dimUnfocused to a resolved theme.
// Each removal changes Version, so cached frames never outlive a setting.
func (e *engine) withPanelChrome(theme ui.Theme) ui.Theme {
	if e.settings == nil {
		return theme
	}
	styled := e.settings.String("ui.style", panelChromeStyle) == panelChromeStyle
	dimmed := e.settings.Bool("ui.dimUnfocused", false)
	if styled && dimmed {
		return theme
	}
	theme.Tones = maps.Clone(theme.Tones)
	if !styled {
		for _, tone := range panelFocusTones {
			delete(theme.Tones, tone)
		}
		theme.Version += 1 << 40
	}
	if !styled || !dimmed {
		delete(theme.Tones, panelUnfocusedTone)
		theme.Version += 1 << 41
	}
	return theme
}
