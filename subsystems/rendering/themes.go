package rendering

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"maps"
	"strconv"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/mtm-next/subsystems/viewtree"
	"ofam.dev/ochazuke/ui"
)

type themeDefinition struct {
	theme     ui.Theme
	palette   map[string]string
	signals   []string
	fallbacks map[string][]string
}

// SetThemes replaces the renderer's data snapshot. The host owns store reads;
// rendering only consumes values and never retains a record's store handles.
func (r *Rendering) SetThemes(records []values.Record, scopePalettes values.Map) error {
	return r.engine.setThemes(records, scopePalettes)
}

func (e *engine) setThemes(records []values.Record, scopePalettes values.Map) error {
	definitions := make(map[string]themeDefinition, len(records))
	for _, rec := range records {
		raw := rec.Raw()
		encoded, err := json.Marshal(raw)
		if err != nil {
			return err
		}
		var theme ui.Theme
		if err := json.Unmarshal(encoded, &theme); err != nil {
			return fmt.Errorf("theme %s: %w", rec.Ref().ID, err)
		}
		theme.Dark = values.Args(raw).String("mode", "dark") == "dark"
		normalizeThemeRoles(&theme)
		hash := fnv.New64a()
		_, _ = hash.Write(encoded)
		theme.Version = hash.Sum64()
		palette := make(map[string]string)
		if data, ok := raw["palette"].(map[string]any); ok {
			for slot, value := range data {
				if role, ok := value.(string); ok {
					palette[slot] = role
				}
			}
		}
		var options struct {
			ToneFallbacks map[string][]string `json:"toneFallbacks"`
		}
		if err := json.Unmarshal(encoded, &options); err != nil {
			return fmt.Errorf("theme %s: %w", rec.Ref().ID, err)
		}
		definitions[rec.Ref().ID] = themeDefinition{theme: theme, palette: palette, signals: values.Args(raw).Strings("signals"), fallbacks: options.ToneFallbacks}
	}
	palettes := make(map[string]string, len(scopePalettes))
	for scope, palette := range scopePalettes {
		if name, ok := palette.(string); ok {
			palettes[scope] = name
		}
	}
	e.themeMu.Lock()
	e.themes = definitions
	e.themesRevision++
	e.scopePalettes = palettes
	clear(e.resolvedThemes)
	e.themeMu.Unlock()
	return nil
}

// NormalizeColor normalizes a direct color spec ("#RRGGBB", "#RGB", "0".."255",
// or "ansi:0".."ansi:255") into the concrete form ochazuke/Lip Gloss accepts.
// Non-color strings (such as role names) are returned unchanged.
func NormalizeColor(spec string) string {
	s := strings.TrimSpace(spec)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(strings.ToLower(s), "ansi:") {
		idx := strings.TrimSpace(s[5:])
		if n, err := strconv.Atoi(idx); err == nil && n >= 0 && n <= 255 {
			return strconv.Itoa(n)
		}
		return s
	}
	if len(s) == 4 && s[0] == '#' {
		if _, err := strconv.ParseUint(s[1:], 16, 16); err == nil {
			return fmt.Sprintf("#%c%c%c%c%c%c", s[1], s[1], s[2], s[2], s[3], s[3])
		}
	}
	return s
}

// IsDirectColor reports whether spec is a literal hex (#RGB / #RRGGBB) or
// ANSI-256 ("0".."255" / "ansi:N") color value.
func IsDirectColor(spec string) bool {
	s := NormalizeColor(spec)
	if len(s) == 7 && s[0] == '#' {
		_, err := strconv.ParseUint(s[1:], 16, 32)
		return err == nil
	}
	if n, err := strconv.Atoi(s); err == nil && n >= 0 && n <= 255 {
		return true
	}
	return false
}

// ResolveColor resolves a named role, tone, hex string (#RGB/#RRGGBB), or
// ANSI-256 palette index ("0".."255", "ansi:N") against theme.
func ResolveColor(theme ui.Theme, spec string) string {
	norm := NormalizeColor(spec)
	if norm == "" {
		return ""
	}
	if c := theme.Color(norm); c != "" {
		return c
	}
	if ts := theme.Tone(norm); ts.Fg != "" {
		return ts.Fg
	} else if ts.Bg != "" {
		return ts.Bg
	}
	return ""
}

func normalizeThemeRoles(theme *ui.Theme) {
	if theme == nil || len(theme.Roles) == 0 {
		return
	}
	for role, val := range theme.Roles {
		theme.Roles[role] = NormalizeColor(val)
	}
}

// Resolve resolves the live palette and global signals without a store read.
// An explicit name previews that palette; an empty name uses the live setting.
func (r *Rendering) Resolve(name string) ui.Theme {
	snap := r.engine.snapshotThemes()
	return cloneTheme(r.engine.resolveCachedTheme(snap, name, "", true, true))
}

func (e *engine) resolveThemeWithSnap(snap themeSnapshot, name, signalName string) ui.Theme {
	base := ResolveTheme(name)
	definition, found := snap.themes[name]
	if !found {
		applyToneFallbacks(&base, snap.themes["default"].fallbacks)
		return e.withStatusColors(base)
	}
	global := snap.themes[signalName]
	signals := mergeTheme(ResolveTheme(signalName), global.theme)
	theme := mergeTheme(base, definition.theme)
	for token, fallback := range snap.themes["default"].theme.Tones {
		if _, exists := theme.Tones[token]; exists {
			continue
		}
		switch {
		case token == "status" || strings.HasPrefix(token, "status."):
			theme.Tones[token] = signals.Tone(token)
		case strings.HasPrefix(token, "md.") || strings.HasPrefix(token, "input.") || strings.HasPrefix(token, "swatch."):
			theme.Tones[token] = fallback
			if tone, ok := signals.Tones[token]; ok {
				theme.Tones[token] = tone
			}
		}
	}

	// Slot-to-role correspondence is data too. New palettes use the same
	// semantic slots as the global source, without encoding instances in Go.
	resolved := make(map[string]string, len(global.palette))
	for slot, role := range global.palette {
		if selected, ok := definition.palette[slot]; ok {
			resolved[role] = theme.Color(selected)
		}
	}
	maps.Copy(theme.Roles, resolved)
	for _, role := range global.signals {
		theme.Roles[role] = signals.Color(role)
		tone := theme.Tones[role]
		tone.Fg = role
		theme.Tones[role] = tone
	}
	// Inherit full-palette semantic roles (noun.*, card.*) from the matching
	// mode's base theme unless overridden on the active theme.
	inheritPaletteRoles(&theme, paletteFallbackWithSnap(snap, theme.Dark, global.theme))
	synthesizeSemanticTones(&theme)
	fallbacks := map[string][]string{}
	for _, layer := range []map[string][]string{snap.themes["default"].fallbacks, global.fallbacks, definition.fallbacks} {
		maps.Copy(fallbacks, layer)
	}
	applyToneFallbacks(&theme, fallbacks)
	theme.Version += signals.Version
	return e.withStatusColors(e.withPanelChrome(theme))
}

func paletteFallbackWithSnap(snap themeSnapshot, dark bool, global ui.Theme) ui.Theme {
	if !dark {
		if light, ok := snap.themes["paper-ink"]; ok {
			return light.theme
		}
	}
	return global
}

func inheritPaletteRoles(theme *ui.Theme, fallback ui.Theme) {
	if theme.Roles == nil {
		theme.Roles = map[string]string{}
	}
	for role, val := range fallback.Roles {
		if !strings.HasPrefix(role, "noun.") && !strings.HasPrefix(role, "card.") {
			continue
		}
		if _, exists := theme.Roles[role]; !exists {
			theme.Roles[role] = NormalizeColor(val)
		}
	}
}

// synthesizeSemanticTones derives reusable foreground, badge, and tinted
// surface tones directly from theme.Roles (purely data-driven, zero per-noun
// code). Explicit entries in theme.Tones always take precedence.
func synthesizeSemanticTones(theme *ui.Theme) {
	if theme.Tones == nil {
		theme.Tones = map[string]ui.ToneStyle{}
	}
	surfaceRole, textRole := "surface", "text"
	for role := range theme.Roles {
		if !strings.HasPrefix(role, "noun.") || strings.HasSuffix(role, ".bg") {
			continue
		}
		if _, exists := theme.Tones[role]; !exists {
			var ts ui.ToneStyle
			ts.Fg = role
			theme.Tones[role] = ts
		}
		boldName := role + ".bold"
		if _, exists := theme.Tones[boldName]; !exists {
			var ts ui.ToneStyle
			ts.Fg = role
			ts.Bold = true
			theme.Tones[boldName] = ts
		}
		badgeName := role + ".badge"
		if _, exists := theme.Tones[badgeName]; !exists {
			var ts ui.ToneStyle
			ts.Fg = surfaceRole
			ts.Bg = role
			ts.Bold = true
			theme.Tones[badgeName] = ts
		}
		bgRole := role + ".bg"
		if _, hasBg := theme.Roles[bgRole]; hasBg {
			if _, exists := theme.Tones[bgRole]; !exists {
				var ts ui.ToneStyle
				ts.Fg = textRole
				ts.Bg = bgRole
				theme.Tones[bgRole] = ts
			}
			tintName := role + ".tint"
			if _, exists := theme.Tones[tintName]; !exists {
				var ts ui.ToneStyle
				ts.Fg = role
				ts.Bg = bgRole
				ts.Bold = true
				theme.Tones[tintName] = ts
			}
		}
	}
	for _, bgRole := range []string{"card.bg", "card.bg.alt"} {
		if _, has := theme.Roles[bgRole]; has {
			if _, exists := theme.Tones[bgRole]; !exists {
				var ts ui.ToneStyle
				ts.Fg = textRole
				ts.Bg = bgRole
				theme.Tones[bgRole] = ts
			}
		}
	}
	if _, has := theme.Roles["card.focus.bg"]; has {
		if _, exists := theme.Tones["card.focus"]; !exists {
			var ts ui.ToneStyle
			ts.Fg = textRole
			if _, hasFg := theme.Roles["card.focus.fg"]; hasFg {
				ts.Fg = "card.focus.fg"
			}
			ts.Bg = "card.focus.bg"
			ts.Bold = true
			theme.Tones["card.focus"] = ts
		}
	}
	if _, has := theme.Roles["card.divider"]; has {
		if _, exists := theme.Tones["card.divider"]; !exists {
			var ts ui.ToneStyle
			ts.Fg = "card.divider"
			theme.Tones["card.divider"] = ts
		}
	}
}

func mergeTheme(base, overlay ui.Theme) ui.Theme {
	base.Roles = maps.Clone(base.Roles)
	base.Tones = maps.Clone(base.Tones)
	maps.Copy(base.Roles, overlay.Roles)
	maps.Copy(base.Tones, overlay.Tones)
	base.Name, base.Dark, base.Version = overlay.Name, overlay.Dark, overlay.Version
	return base
}

// SetThemeError records a host projection failure for the next paint.
func (r *Rendering) SetThemeError(err error) {
	r.engine.themeMu.Lock()
	r.engine.themeError = err
	r.engine.themeMu.Unlock()
}

// withFocusColorWithSnap resolves the focus signal. The "theme" choice honors
// the active palette's own focus role, falling back to the global layer's; a
// named preset or hex resolves against the global layer, so it reads the same
// on every palette.
func (e *engine) withFocusColorWithSnap(snap themeSnapshot, theme ui.Theme, choice, source string) ui.Theme {
	definition, ok := snap.themes[source]
	if !ok {
		return theme.WithFocusColor(choice)
	}
	global := mergeTheme(ResolveTheme(source), definition.theme)
	if (ui.Theme{Dark: global.Dark}).WithFocusColor(choice).Color("focus") != "" {
		return theme.WithFocusColor(global.WithFocusColor(choice).Color("focus"))
	}
	if own := snap.themes[theme.Name].theme.Color("focus"); own != "" {
		return theme.WithFocusColor(own)
	}
	return theme.WithFocusColor(global.Color("focus"))
}

// scopedThemeWithSnap selects the active surface's palette. The outer-to-inner
// responder path makes nearer scopes win; route page/view keys are explicit.
// Global signals are resolved later, independently of this palette selection.
func (e *engine) scopedThemeWithSnap(snap themeSnapshot, tree viewtree.ViewTree, explicit string) string {
	if explicit != "" {
		return explicit
	}
	name := ""
	choose := func(scope string) {
		if palette, ok := snap.scopePalettes[scope]; ok {
			name = palette
		}
	}
	route := tree.Screen().ActiveRoute()
	if project, ok := values.Args(route.Params).Ref("project"); ok {
		choose(project.String())
	}
	chain := tree.ContextChain()
	for i := len(chain) - 1; i >= 0; i-- {
		if ref := chain[i].Subject; ref != nil {
			choose("noun:" + ref.Kind)
			choose(ref.Kind + ":" + ref.ID)
		}
	}
	if route.SetSpec != nil {
		choose("noun:" + route.SetSpec.Kind)
	}
	if kind := values.Args(route.Params).String("kind", ""); kind != "" {
		choose("noun:" + kind)
	}
	if route.Ref != nil {
		choose("noun:" + route.Ref.Kind)
	}
	choose("page:" + tree.Screen().Top().Page().ID())
	choose("view:" + route.View)
	if route.Ref != nil && (e.settings == nil || e.settings.Bool("theme.recordOverrides", true)) {
		record := tree.Screen().Top().Page().Record()
		assigned := themeProperty(record.Field("theme").Value)
		if record.Ref() == *route.Ref {
			if _, exists := snap.themes[assigned]; assigned != "" && exists {
				return assigned
			}
		}

		for _, node := range tree.Nodes() {
			if node.Ref == nil || node.Ref.Kind != route.Ref.Kind || node.Ref.ID != route.Ref.ID {
				continue
			}
			assigned, _ := node.Props["recordTheme"].(string)
			if _, exists := snap.themes[assigned]; assigned != "" && exists {
				return assigned
			}
		}
	}
	return name
}
