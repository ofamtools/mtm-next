package rendering

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"maps"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/mtm-next/subsystems/viewtree"
	"ofam.dev/ochazuke/ui"
)

type themeDefinition struct {
	theme        ui.Theme
	mode         string
	palette      map[string]string
	signals      []string
	signalModes  map[string]map[string]string
	focusPresets map[string]map[string]string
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
		mode := values.Args(raw).String("mode", "dark")
		theme.Dark = mode == "dark"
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
		definitions[rec.Ref().ID] = themeDefinition{
			theme:        theme,
			mode:         mode,
			palette:      palette,
			signals:      values.Args(raw).Strings("signals"),
			signalModes:  parseSignalModes(raw["signalModes"]),
			focusPresets: parseFocusPresets(raw["focusPresets"]),
		}
	}
	e.themes = definitions
	e.scopePalettes = make(map[string]string, len(scopePalettes))
	for scope, palette := range scopePalettes {
		if name, ok := palette.(string); ok {
			e.scopePalettes[scope] = name
		}
	}
	return nil
}

func parseSignalModes(raw any) map[string]map[string]string {
	modes, ok := raw.(map[string]any)
	if !ok || len(modes) == 0 {
		return nil
	}
	out := make(map[string]map[string]string, len(modes))
	for mode, entry := range modes {
		obj, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		rolesRaw, ok := obj["roles"].(map[string]any)
		if !ok {
			continue
		}
		roles := make(map[string]string, len(rolesRaw))
		for role, value := range rolesRaw {
			if color, ok := value.(string); ok {
				roles[role] = color
			}
		}
		if len(roles) > 0 {
			out[mode] = roles
		}
	}
	return out
}

func parseFocusPresets(raw any) map[string]map[string]string {
	modes, ok := raw.(map[string]any)
	if !ok || len(modes) == 0 {
		return nil
	}
	out := make(map[string]map[string]string, len(modes))
	for mode, entry := range modes {
		presetsRaw, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		if nested, ok := presetsRaw["roles"].(map[string]any); ok {
			presetsRaw = nested
		}
		presets := make(map[string]string, len(presetsRaw))
		for name, value := range presetsRaw {
			if color, ok := value.(string); ok {
				key := strings.ToLower(strings.TrimSpace(name))
				color = strings.TrimSpace(color)
				if key != "" && color != "" {
					presets[key] = color
				}
			}
		}
		modeKey := strings.ToLower(strings.TrimSpace(mode))
		if modeKey != "" && len(presets) > 0 {
			out[modeKey] = presets
		}
	}
	return out
}

// Resolve resolves the live palette and global signals without a store read.
// An explicit name previews that palette; an empty name uses the live setting.
func (r *Rendering) Resolve(name string) ui.Theme {
	return r.engine.withFocusColor(r.engine.resolveTheme(name), "")
}

func (e *engine) signalSourceName() string {
	source := "default"
	if e.settings != nil {
		source = e.settings.String("theme.signals", source)
	}
	return source
}

func (e *engine) resolveSignals(source, mode string, dark bool) (themeDefinition, ui.Theme, bool) {
	global, found := e.themes[source]
	signals := mergeTheme(ResolveTheme(source), global.theme)
	signals.Dark = dark
	if modeRoles, ok := global.signalModes[mode]; ok {
		if signals.Roles == nil {
			signals.Roles = make(map[string]string, len(modeRoles))
		}
		maps.Copy(signals.Roles, modeRoles)
	}
	return global, signals, found
}

func (e *engine) resolveTheme(name string) ui.Theme {
	if name == "" && e.settings != nil {
		name = e.settings.String("theme", "default")
	}
	base := ResolveTheme(name)
	definition, found := e.themes[name]
	if !found {
		return base
	}
	global, signals, _ := e.resolveSignals(e.signalSourceName(), definition.mode, definition.theme.Dark)
	theme := mergeTheme(base, definition.theme)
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
	theme.Version += signals.Version
	return theme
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
func (r *Rendering) SetThemeError(err error) { r.engine.themeError = err }

// withFocusColor resolves presets against the global layer for the theme's
// polarity, so switching palettes within a mode cannot change a universal signal.
func (e *engine) withFocusColor(theme ui.Theme, choice string) ui.Theme {
	if choice == "" && e.settings != nil {
		choice = e.settings.String("focus.color", "theme")
	}
	mode := "dark"
	if !theme.Dark {
		mode = "light"
	}
	if def, ok := e.themes[theme.Name]; ok && def.mode != "" {
		mode = def.mode
	}
	if global, signals, ok := e.resolveSignals(e.signalSourceName(), mode, theme.Dark); ok {
		key := strings.ToLower(strings.TrimSpace(choice))
		if hex := global.focusPresets[mode][key]; hex != "" {
			return theme.WithFocusColor(hex)
		}
		return theme.WithFocusColor(signals.WithFocusColor(choice).Color("focus"))
	}
	return theme.WithFocusColor(choice)
}

// scopedTheme selects the active surface's palette. The outer-to-inner
// responder path makes nearer scopes win; route page/view keys are explicit.
// Global signals are resolved later, independently of this palette selection.
func (e *engine) scopedTheme(tree viewtree.ViewTree, explicit string) string {
	if explicit != "" {
		return explicit
	}
	name := ""
	choose := func(scope string) {
		if palette, ok := e.scopePalettes[scope]; ok {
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
	return name
}
