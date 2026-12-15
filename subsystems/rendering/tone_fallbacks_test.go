package rendering

import (
	"ofam.dev/ochazuke/ui"
	"testing"
)

func TestSwatchGridToneFallbacks(t *testing.T) {
	for _, tc := range []struct {
		name  string
		tones map[string]ui.ToneStyle
		want  string
	}{
		{"explicit", map[string]ui.ToneStyle{"swatch.tile": {Fg: "#123456"}, "surface.elevated": {Fg: "#345678"}}, "#123456"},
		{"elevated", map[string]ui.ToneStyle{"surface.elevated": {Fg: "#345678"}}, "#345678"},
		{"muted", nil, "#567890"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			theme := ui.Theme{Roles: map[string]string{"muted": "#567890"}, Tones: tc.tones}
			applyToneFallbacks(&theme, map[string][]string{"swatch.tile": {"surface.elevated", "muted"}})
			if got := theme.Tone("swatch.tile").Fg; got != tc.want {
				t.Fatalf("got %s want %s", got, tc.want)
			}
		})
	}
}
