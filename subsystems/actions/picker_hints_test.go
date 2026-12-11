package actions

import (
	"ofam.dev/mtm-next/subsystems/values"
	"testing"
)

type hintSettings map[string]bool

func (s hintSettings) Bool(key string, fallback bool) bool {
	if v, ok := s[key]; ok {
		return v
	}
	return fallback
}
func (hintSettings) String(_ string, fallback string) string { return fallback }
func (hintSettings) Int(_ string, fallback int) int          { return fallback }

func TestHintSettingNegation(t *testing.T) {
	for _, test := range []struct {
		name     string
		settings values.SettingsReader
		enabled  bool
	}{
		{"absent reader", nil, true}, {"missing key", hintSettings{}, true},
		{"enabled", hintSettings{"picker.hintKeys": true}, true}, {"disabled", hintSettings{"picker.hintKeys": false}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			available := bindingAvailability([]values.Capable{values.NewPage(values.PageSpec{ID: "test", Settings: test.settings})}, nil)
			if got := available(values.BindingRule{IfSetting: "picker.hintKeys"}); got != test.enabled {
				t.Fatalf("positive guard = %v", got)
			}
			if got := available(values.BindingRule{IfSetting: "!picker.hintKeys"}); got == test.enabled {
				t.Fatalf("negative guard = %v", got)
			}
			if !available(values.BindingRule{}) {
				t.Fatal("unconditional binding disabled")
			}
		})
	}
}
