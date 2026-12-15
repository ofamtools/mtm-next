package config

import "slices"

// EmbeddedStarterPresetsJSON returns a copy of the embedded starter pipeline
// presets catalog JSON bundled with config defaults.
func EmbeddedStarterPresetsJSON() []byte {
	raw, err := kindFiles.ReadFile("defaults/pipeline_starter_presets.json")
	if err != nil {
		return nil
	}
	return slices.Clone(raw)
}
