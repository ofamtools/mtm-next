package rendering

import (
	"maps"
	"ofam.dev/ochazuke/ui"
	"slices"
)

// applyToneFallbacks resolves authored candidate lists after palette inheritance.
// Existing concrete tones win; recursive lists are deterministic and cycle-safe.
func applyToneFallbacks(theme *ui.Theme, fallbacks map[string][]string) {
	if theme.Tones == nil {
		theme.Tones = map[string]ui.ToneStyle{}
	}
	var resolve func(string, map[string]bool) ui.ToneStyle
	resolve = func(token string, visiting map[string]bool) ui.ToneStyle {
		tone := theme.Tone(token)
		if tone.Fg != "" || tone.Bg != "" || visiting[token] {
			return tone
		}
		visiting[token] = true
		defer delete(visiting, token)
		for _, candidate := range fallbacks[token] {
			next := resolve(candidate, visiting)
			if next.Fg != "" || next.Bg != "" {
				theme.Tones[token] = next
				return next
			}
		}
		return tone
	}
	for _, token := range slices.Sorted(maps.Keys(fallbacks)) {
		resolve(token, map[string]bool{})
	}
}
