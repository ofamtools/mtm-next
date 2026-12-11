package rendering

import (
	"encoding/json"
	"hash/fnv"
	"maps"
	"strings"
	"unicode"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/ui"
)

// ResolveStatusTone resolves a semantic status using one theme and the global
// object-setting override. It is pure: neither input is mutated. Unknown status
// values use the declared fallback status tone, so extensions need no code.
func ResolveStatusTone(theme ui.Theme, settings values.SettingsReader, status string) ui.ToneStyle {
	if settings != nil && !settings.Bool("status.colors.enabled", true) {
		return theme.Tone("text")
	}
	status = statusKey(status)
	token := "status." + status
	tone := theme.Tone(token)
	if _, ok := theme.Tones[token]; !ok {
		if _, ok := theme.Roles[token]; !ok {
			tone = theme.Tone("status")
		}
	}
	if objects, ok := settings.(interface{ Map(string) values.Map }); ok {
		if spec, ok := objects.Map("status.colors")[status].(string); ok && spec != "" {
			tone.Fg = ResolveColor(theme, spec)
		}
	}
	return tone
}

func (e *engine) withStatusColors(theme ui.Theme) ui.Theme {
	theme.Tones = maps.Clone(theme.Tones)
	if theme.Tones == nil {
		theme.Tones = map[string]ui.ToneStyle{}
	}
	for token := range theme.Tones {
		if status, ok := strings.CutPrefix(token, "status."); ok {
			theme.Tones[token] = ResolveStatusTone(theme, e.settings, status)
		}
	}
	if objects, ok := e.settings.(interface{ Map(string) values.Map }); ok {
		for status := range objects.Map("status.colors") {
			theme.Tones["status."+status] = ResolveStatusTone(theme, e.settings, status)
		}
	}
	return withToneVersion(theme)
}

// withToneVersion invalidates cached styles after compiling frame-local tokens.
func withToneVersion(theme ui.Theme) ui.Theme {
	encoded, _ := json.Marshal(theme.Tones)
	hash := fnv.New64a()
	_, _ = hash.Write(encoded)
	theme.Version += hash.Sum64()
	return theme
}

// StatusGlyph returns the configured indicator without changing caller-owned data.
// The setting map is the only glyph catalog; unknown statuses have no icon.
func StatusGlyph(settings values.SettingsReader, status string) string {
	glyphs, enabled := statusGlyphSettings(settings)
	return statusGlyph(glyphs, enabled, status)
}

func statusKey(status string) string {
	return strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(strings.TrimSpace(status), "-", "_"), " ", "_"))
}

func statusGlyphSettings(settings values.SettingsReader) (values.Map, bool) {
	enabled := settings == nil || settings.Bool("ui.statusIcons", true)
	if objects, ok := settings.(interface{ Map(string) values.Map }); ok {
		return objects.Map("status.glyphs"), enabled
	}
	return nil, enabled
}

func statusGlyph(glyphs values.Map, enabled bool, status string) string {
	if !enabled {
		return ""
	}
	glyph, _ := glyphs[statusKey(status)].(string)
	return glyph
}

// statusLabel adds an indicator only to semantic status content. Symbol-only
// badge labels are icon slots, so an override replaces rather than duplicates them.
func statusLabel(text, token string, glyphs values.Map, enabled bool) string {
	status, ok := strings.CutPrefix(token, "status.")
	if !ok {
		return text
	}
	glyph := statusGlyph(glyphs, enabled, status)
	if _, declared := glyphs[statusKey(status)]; !declared {
		return text
	}
	body := strings.TrimSpace(text)
	symbols := body != "" && strings.IndexFunc(body, func(r rune) bool { return !unicode.IsSymbol(r) && !unicode.IsPunct(r) }) < 0
	if body == "" || symbols {
		return glyph
	}
	if glyph == "" || strings.HasPrefix(body, glyph+" ") {
		return text
	}
	start := len(text) - len(strings.TrimLeftFunc(text, unicode.IsSpace))
	return text[:start] + glyph + " " + text[start:]
}
