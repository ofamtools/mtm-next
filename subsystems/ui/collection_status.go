package ui

import (
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func collectionStatusBadges(rec values.Record, params values.Map) []ochazukeui.Badge {
	args := values.Args(params)
	if !args.Bool("collectionStatusStyling", true) {
		return nil
	}
	field, prefix := collectionStatusField(rec)
	value, ok := field.Value.(string)
	if !ok || strings.TrimSpace(value) == "" {
		return nil
	}
	key := strings.NewReplacer("-", "_", " ", "_").Replace(strings.ToLower(strings.TrimSpace(value)))
	glyphs, _ := params["statusGlyphs"].(values.Map)
	glyph := values.Args(glyphs).String(prefix+key, values.Args(glyphs).String(key, ""))
	if spec := rec.Schema().Presentation; glyph == "" && spec != nil {
		glyph = spec.StatusGlyphs[key]
	}
	if glyph != "" && args.Bool("statusIcons", true) {
		value = glyph + " " + value
	}
	return []ochazukeui.Badge{{Text: value, Tone: "status." + prefix + key}}
}

func collectionStatusField(rec values.Record) (values.Field, string) {
	if spec := rec.Schema().Presentation; spec != nil && spec.StatusField != "" {
		return rec.Field(spec.StatusField), spec.StatusTonePrefix
	}
	if field := rec.Field("status"); !field.IsZero() {
		return field, ""
	}
	for _, field := range rec.Fields() {
		if field.IsStatus() && !field.IsToggle() && !field.IsZero() {
			return field, ""
		}
	}
	return values.Field{}, ""
}
