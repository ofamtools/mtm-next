package config

import "ofam.dev/mtm-next/subsystems/values"

// settings reads setting records, through whichever reader holds them.
type settings struct {
	reader interface {
		Load(values.Ref) (values.Record, error)
	}
}

// Settings reads the setting records.
func (c *Config) Settings() values.SettingsReader { return settings{c.engine} }

// SettingsIn reads the setting records reader holds, so a sandbox's drafts
// and a past revision answer the same way as the live ones.
func SettingsIn(reader values.GraphReader) values.SettingsReader { return settings{reader} }

// setting returns the value of the setting record key.
func (s settings) setting(key string) (any, bool) {
	ref := values.Ref{Kind: "setting", ID: key}
	rec, err := s.reader.Load(ref)
	if err != nil || rec.Ref() != ref { // a sandbox also finds a renamed draft by its old ID
		return nil, false
	}
	v, ok := rec.Raw()["value"]
	return v, ok
}

// String returns setting key as a string, else fallback.
func (s settings) String(key, fallback string) string {
	v, _ := s.setting(key)
	return values.Args{"v": v}.String("v", fallback)
}

// Bool returns setting key as a bool, else fallback.
func (s settings) Bool(key string, fallback bool) bool {
	v, _ := s.setting(key)
	return values.Args{"v": v}.Bool("v", fallback)
}

// Int returns setting key as an int, else fallback.
func (s settings) Int(key string, fallback int) int {
	v, _ := s.setting(key)
	return values.Args{"v": v}.Int("v", fallback)
}

// Map returns an object setting as an independent value snapshot.
func (s settings) Map(key string) values.Map {
	v, _ := s.setting(key)
	m, _ := v.(map[string]any)
	return values.CopyJSONMap(m)
}

// SettingsRev reports the monotonic config revision when backed by the live
// config engine, enabling O(1) SettingsSnapshot reuse without setting loads.
func (s settings) SettingsRev() (int64, bool) {
	if eng, ok := s.reader.(*engine); ok {
		return eng.Rev(), true
	}
	return 0, false
}
