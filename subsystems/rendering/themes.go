package rendering

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"maps"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/mtm-next/subsystems/viewtree"
	"ofam.dev/ochazuke/ui"
)

type themeDefinition struct {
	theme   ui.Theme
	palette map[string]string
	signals []string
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
		definitions[rec.Ref().ID] = themeDefinition{theme: theme, palette: palette, signals: values.Args(raw).Strings("signals")}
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

// Resolve resolves the live palette and global signals without a store read.
// An explicit name previews that palette; an empty name uses the live setting.
func (r *Rendering) Resolve(name string) ui.Theme {
	return r.engine.withFocusColor(r.engine.resolveTheme(name), "")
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
	signalName := "default"
	if e.settings != nil {
		signalName = e.settings.String("theme.signals", signalName)
	}
	global := e.themes[signalName]
	signals := mergeTheme(ResolveTheme(signalName), global.theme)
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

// withFocusColor resolves presets against the global layer, so switching a
// dark/light palette cannot silently change a universal signal.
func (e *engine) withFocusColor(theme ui.Theme, choice string) ui.Theme {
	if choice == "" && e.settings != nil {
		choice = e.settings.String("focus.color", "theme")
	}
	source := "default"
	if e.settings != nil {
		source = e.settings.String("theme.signals", source)
	}
	if definition, ok := e.themes[source]; ok {
		global := mergeTheme(ResolveTheme(source), definition.theme)
		return theme.WithFocusColor(global.WithFocusColor(choice).Color("focus"))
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
