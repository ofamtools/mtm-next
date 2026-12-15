package rendering

import (
	"fmt"
	"maps"
	"math"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/ui"
)

const (
	fnvOffset64          uint64 = 14695981039346656037
	fnvPrime64           uint64 = 1099511628211
	maxResolvedThemes           = 128
	versionTagFocusColor uint64 = 0x666f637573636f6c
	versionTagNoFocusBg  uint64 = 0x6e6f666f63757362
	versionTagCardTheme  uint64 = 0x6361726470616c65
	versionTagGlyphs     uint64 = 0x73746174676c7970
)

type themeSnapshot struct {
	themes        map[string]themeDefinition
	scopePalettes map[string]string
	revision      uint64
	themeError    error
}

type resolvedThemeKey struct {
	name                string
	signalName          string
	focusChoice         string
	applyFocus          bool
	focusBg             bool
	uiStyle             string
	dimUnfocused        bool
	statusColorsEnabled bool
	statusColorsHash    uint64
	themesRevision      uint64
}

func (e *engine) snapshotThemes() themeSnapshot {
	e.themeMu.RLock()
	snap := themeSnapshot{
		themes:        e.themes,
		scopePalettes: e.scopePalettes,
		revision:      e.themesRevision,
		themeError:    e.themeError,
	}
	e.themeMu.RUnlock()
	return snap
}

func (e *engine) resolveCachedTheme(snap themeSnapshot, name, focusChoice string, applyFocus, focusBg bool) ui.Theme {
	effectiveName := e.effectiveThemeName(snap, name)
	signalName := "default"
	uiStyle := panelChromeStyle
	dimUnfocused := false
	statusColorsEnabled := true
	var statusColors values.Map
	if e.settings != nil {
		signalName = e.settings.String("theme.signals", signalName)
		uiStyle = e.settings.String("ui.style", uiStyle)
		dimUnfocused = e.settings.Bool("ui.dimUnfocused", dimUnfocused)
		statusColorsEnabled = e.settings.Bool("status.colors.enabled", statusColorsEnabled)
		if applyFocus && focusChoice == "" {
			focusChoice = e.settings.String("focus.color", "theme")
		}
		if objects, ok := e.settings.(interface{ Map(string) values.Map }); ok {
			statusColors = objects.Map("status.colors")
		}
	}
	if !applyFocus {
		focusChoice = ""
	}
	key := resolvedThemeKey{
		name:                effectiveName,
		signalName:          signalName,
		focusChoice:         focusChoice,
		applyFocus:          applyFocus,
		focusBg:             focusBg,
		uiStyle:             uiStyle,
		dimUnfocused:        dimUnfocused,
		statusColorsEnabled: statusColorsEnabled,
		statusColorsHash:    hashValuesMap(statusColors),
		themesRevision:      snap.revision,
	}

	e.themeMu.RLock()
	cached, ok := e.resolvedThemes[key]
	e.themeMu.RUnlock()
	if ok {
		return cached
	}

	theme := e.resolveThemeWithSnap(snap, effectiveName, signalName)
	if applyFocus {
		theme = e.withFocusColorWithSnap(snap, theme, focusChoice, signalName)
		theme.Version = mixVersion(theme.Version, versionTagFocusColor, hashString(theme.Color("focus")))
	}
	if !focusBg {
		theme.Tones = maps.Clone(theme.Tones)
		if theme.Tones == nil {
			theme.Tones = map[string]ui.ToneStyle{}
		}
		theme.Roles = maps.Clone(theme.Roles)
		theme.Tones["focus.bg"] = ui.ToneStyle{}
		delete(theme.Roles, "focusBg")
		theme.Version = mixVersion(theme.Version, versionTagNoFocusBg, 1)
	}

	e.themeMu.Lock()
	if e.themesRevision == snap.revision {
		if e.resolvedThemes == nil || len(e.resolvedThemes) >= maxResolvedThemes {
			e.resolvedThemes = make(map[resolvedThemeKey]ui.Theme, 16)
		}
		e.resolvedThemes[key] = theme
	}
	e.themeMu.Unlock()
	return theme
}

func (e *engine) effectiveThemeName(snap themeSnapshot, name string) string {
	if name != "" {
		return name
	}
	if e.settings != nil {
		return e.settings.String("theme", "default")
	}
	if _, hasDefault := snap.themes["default"]; hasDefault {
		return "default"
	}
	return ""
}

func cloneTheme(theme ui.Theme) ui.Theme {
	theme.Roles = maps.Clone(theme.Roles)
	theme.Tones = maps.Clone(theme.Tones)
	return theme
}

func splitMix64(z uint64) uint64 {
	z += 0x9e3779b97f4a7c15
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return z ^ (z >> 31)
}

func mixVersion(base, tag, val uint64) uint64 {
	return base ^ splitMix64(tag^splitMix64(val))
}

func fnvString(h uint64, s string) uint64 {
	for i := 0; i < len(s); i++ {
		h ^= uint64(s[i])
		h *= fnvPrime64
	}
	h ^= 0xff
	h *= fnvPrime64
	return h
}

func fnvUint64(h, v uint64) uint64 {
	for range 8 {
		h ^= v & 0xff
		h *= fnvPrime64
		v >>= 8
	}
	return h
}

func fnvBool(h uint64, b bool) uint64 {
	if b {
		h ^= 1
	}
	h *= fnvPrime64
	return h
}

func hashString(s string) uint64 {
	return splitMix64(fnvString(fnvOffset64, s))
}

func hashTones(tones map[string]ui.ToneStyle) uint64 {
	if len(tones) == 0 {
		return 0
	}
	var sum, xor uint64
	for name, ts := range tones {
		h := fnvOffset64
		h = fnvString(h, name)
		h = fnvString(h, ts.Fg)
		h = fnvString(h, ts.Bg)
		var flags uint64
		if ts.Bold {
			flags |= 1 << 0
		}
		if ts.Dim {
			flags |= 1 << 1
		}
		if ts.Italic {
			flags |= 1 << 2
		}
		if ts.Underline {
			flags |= 1 << 3
		}
		if ts.Strikethrough {
			flags |= 1 << 4
		}
		if ts.Reverse {
			flags |= 1 << 5
		}
		h = fnvUint64(h, flags)
		mixed := splitMix64(h)
		sum += mixed
		xor ^= mixed
	}
	return splitMix64(sum ^ splitMix64(xor) ^ uint64(len(tones)))
}

func hashValuesMap(m values.Map) uint64 {
	if len(m) == 0 {
		return 0
	}
	var sum, xor uint64
	for k, v := range m {
		h := fnvString(fnvOffset64, k)
		h = hashAnyValue(h, v)
		mixed := splitMix64(h)
		sum += mixed
		xor ^= mixed
	}
	return splitMix64(sum ^ splitMix64(xor) ^ uint64(len(m)))
}

func hashAnyValue(h uint64, v any) uint64 {
	switch val := v.(type) {
	case nil:
		return fnvUint64(h, 0)
	case string:
		return fnvString(fnvUint64(h, 1), val)
	case bool:
		return fnvBool(fnvUint64(h, 2), val)
	case int:
		return fnvUint64(fnvUint64(h, 3), uint64(val))
	case int64:
		return fnvUint64(fnvUint64(h, 4), uint64(val))
	case float64:
		return fnvUint64(fnvUint64(h, 5), math.Float64bits(val))
	case values.Map:
		return fnvUint64(fnvUint64(h, 6), hashValuesMap(val))
	default:
		return fnvString(fnvUint64(h, 8), fmt.Sprint(val))
	}
}

func hashGlyphConfig(glyphs values.Map, icons bool) uint64 {
	h := fnvOffset64
	h = fnvBool(h, icons)
	h = fnvUint64(h, hashValuesMap(glyphs))
	return splitMix64(h)
}

func hashThemeIdentity(theme ui.Theme) uint64 {
	h := fnvOffset64
	h = fnvString(h, theme.Name)
	h = fnvBool(h, theme.Dark)
	h = fnvUint64(h, theme.Version)
	h = fnvString(h, theme.Color("focus"))
	h = fnvUint64(h, hashTones(theme.Tones))
	return splitMix64(h)
}
