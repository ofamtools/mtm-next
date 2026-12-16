package ui

import (
	"maps"
	"math"
	"reflect"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
)

// settingsSnapshot caches all Projector-consumed settings for one monotonic
// settings revision, avoiding ~23 config.Load calls per region per frame.
type settingsSnapshot struct {
	source                   values.SettingsReader
	rev                      int64
	cacheable                bool
	regionInputPopup         bool
	modalFixedSize           bool
	modalWidthPct            int
	modalHeightPct           int
	indexListWidth           int
	hasIndexListWidth        bool
	outlineRichHeader        bool
	tableQueryHeader         string
	showSystemStats          bool
	showScopeBadge           bool
	showViewSwitcherDropdown bool
	systemStatsWarnPct       int
	systemStatsErrorPct      int
	pickerHintKeys           bool
	pickerHintModes          string
	pickerHintAlphabet       string
	splitRatios              map[string]int
	baseParams               values.Map
}

func buildSettingsSnapshot(s values.SettingsReader, rev int64, cacheable bool) *settingsSnapshot {
	listWidth := s.Int("index.listWidth", math.MinInt)
	hintKeys := s.Bool("picker.hintKeys", false)
	var hintModes, hintAlphabet string
	if hintKeys {
		hintModes = s.String("picker.hintModes", "")
		hintAlphabet = s.String("picker.hintAlphabet", "")
	}
	base := values.Map{
		"inPlaceCursor":            s.Bool("input.inPlaceCursor", true),
		"renderMarkdown":           s.Bool("outline.renderMarkdown", true),
		"layout":                   s.String("show.layout", "dossier"),
		"showHideEmpty":            s.Bool("show.hideEmpty", false),
		"showAlignColumns":         s.Bool("show.alignColumns", true),
		"fieldWidgets":             s.Bool("show.fieldWidgets", true),
		"attachmentCount":          s.Bool("ui.attachmentCount", true),
		"timeRelative":             s.Bool("time.relative", true),
		"terminalHeaderPromptedAt": s.Bool("terminal.headerPromptedAt", true),
		"statusIcons":              s.Bool("ui.statusIcons", true),
		"terminalBadges":           s.Bool("terminal.badges", true),
		"terminalThemeBg":          s.Bool("terminal.themeBg", false),
		"cardStyle":                s.String("cards.style", "bordered"),
		"cardBorder":               s.String("cards.border", "rounded"),
		"cardLines":                s.Int("cards.lines", 3),
		"cardGap":                  s.Int("cards.gap", 1),
		"cardColorBy":              s.String("cards.colorBy", "noun"),
		"cardFlipEnabled":          s.Bool("cards.flipEnabled", true),
		"cardBackHideEmpty":        s.Bool("cards.back.hideEmpty", true),
		"distinctFlagStyling":      s.Bool("ui.distinctFlagStyling", true),
		"swatchStripMaxItems":      s.Int("ui.swatchStripMaxItems", 10),
		"swatchStripCompactMode":   s.String("ui.swatchStripCompactMode", "runs"),
		"swatchStripGlyphs":        s.Bool("ui.swatchStripGlyphs", true),
		"cardPaged":                s.Bool("cards.paged", true),
		"paintShowGrid":            s.Bool("paint.showGrid", true),
		"showZeroBadges":           s.Bool("cards.showZeroBadges", false),
		"compactCollections":       s.Bool("form.compactCollections", true),
		"boolStyle":                s.String("form.boolStyle", "badge"),
		"enumStyle":                s.String("form.enumStyle", "value"),
	}
	if objects, ok := s.(interface{ Map(string) values.Map }); ok {
		base["flagStyles"] = values.CopyJSONMap(objects.Map("ui.flagStyles"))
		base["statusGlyphs"] = maps.Clone(objects.Map("status.glyphs"))
	}
	return &settingsSnapshot{
		source:                   s,
		rev:                      rev,
		cacheable:                cacheable,
		regionInputPopup:         s.Bool("ui.regionInputPopup", true),
		modalFixedSize:           s.Bool("modal.fixedSize", true),
		modalWidthPct:            s.Int("modal.widthPct", 70),
		modalHeightPct:           s.Int("modal.heightPct", 70),
		indexListWidth:           listWidth,
		hasIndexListWidth:        listWidth != math.MinInt,
		outlineRichHeader:        s.Bool("outline.richHeader", true),
		tableQueryHeader:         s.String("table.queryHeader", "inline"),
		showSystemStats:          s.Bool("chrome.showSystemStats", true),
		showScopeBadge:           s.Bool("region.showScopeBadge", true),
		showViewSwitcherDropdown: s.Bool("ui.showViewSwitcherDropdown", true),
		systemStatsWarnPct:       s.Int("chrome.systemStatsWarnPct", 80),
		systemStatsErrorPct:      s.Int("chrome.systemStatsErrorPct", 92),
		pickerHintKeys:           hintKeys,
		pickerHintModes:          hintModes,
		pickerHintAlphabet:       hintAlphabet,
		baseParams:               base,
	}
}

func (p *Projector) settingsSnapshot() *settingsSnapshot {
	if rev, ok := values.SettingsRev(p.settings); ok {
		if p.settingsSnap != nil && p.settingsSnap.cacheable && p.settingsSnap.rev == rev {
			return p.settingsSnap
		}
		snap := buildSettingsSnapshot(p.settings, rev, true)
		p.settingsSnap = snap
		return snap
	}
	return buildSettingsSnapshot(p.settings, 0, false)
}

func (p *Projector) activeSettings(acc *projection) *settingsSnapshot {
	if acc != nil && acc.settings != nil && sameSettingsReader(acc.settings.source, p.settings) {
		return acc.settings
	}
	return p.settingsSnapshot()
}

func (s *settingsSnapshot) overlayProps() map[string]any {
	if !s.modalFixedSize {
		return nil
	}
	return map[string]any{
		"widthPct":  s.modalWidthPct,
		"heightPct": s.modalHeightPct,
	}
}

func (s *settingsSnapshot) splitRatio(page values.Page, fallback int) int {
	ratio := fallback
	if key := page.SplitRatioSetting(); key != "" {
		if v, ok := s.splitRatios[key]; ok {
			if v != math.MinInt {
				ratio = v
			}
		} else {
			v := s.source.Int(key, math.MinInt)
			if s.splitRatios == nil {
				s.splitRatios = make(map[string]int, 4)
			}
			s.splitRatios[key] = v
			if v != math.MinInt {
				ratio = v
			}
		}
	} else if s.hasIndexListWidth && isIndexSplitPage(page) {
		ratio = s.indexListWidth
	}
	if limit := page.SplitRatioMax(); limit > 0 {
		ratio = max(1, min(ratio, limit))
	}
	return ratio
}

func isIndexSplitPage(page values.Page) bool {
	if page.Layout() != "" || page.SplitRatioSetting() != "" {
		return false
	}
	return strings.Contains(strings.ToLower(page.ID()), "index") ||
		strings.Contains(strings.ToLower(page.Route().View), "index")
}

func (s *settingsSnapshot) pickerHints(pageSettings values.SettingsReader) (enabled bool, modes, alphabet string) {
	if pageSettings == nil {
		return false, "", ""
	}
	if sameSettingsReader(pageSettings, s.source) {
		return s.pickerHintKeys, s.pickerHintModes, s.pickerHintAlphabet
	}
	if !pageSettings.Bool("picker.hintKeys", false) {
		return false, "", ""
	}
	return true, pageSettings.String("picker.hintModes", ""), pageSettings.String("picker.hintAlphabet", "")
}

func sameSettingsReader(a, b values.SettingsReader) bool {
	t := reflect.TypeOf(a)
	return t == reflect.TypeOf(b) && (t == nil || reflect.ValueOf(a).Comparable() && reflect.ValueOf(b).Comparable() && a == b)
}
