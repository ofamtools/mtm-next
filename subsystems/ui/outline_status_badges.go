package ui

import (
	"slices"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

const paramOutlineStatusBadges = "_outlineStatusBadges"

type preparedOutlineStatusBadges struct {
	badges       map[values.Ref][]ochazukeui.Badge
	relatedKinds []string
}

type outlineStatusBadgeKey struct {
	focus    values.Ref
	refs     []values.Ref
	enabled  bool
	settings []string
}

func prepareOutlineTree(in values.ViewInput, mounted *values.Region, prep *viewPreparation) {
	prepareOutlineGutters(in, mounted, prep)
	prepareOutlineStatusBadges(in, mounted, prep)
}

func outlineVisibleRecords(in values.ViewInput) (values.Outline, []values.Record, bool) {
	if in.Nav == nil || in.Nav.GroupField() != "" {
		return values.Outline{}, nil, false
	}
	outline, ok := in.Nav.Outline()
	if !ok {
		return values.Outline{}, nil, false
	}
	set := in.Nav.VisibleItems()
	if in.Input != nil {
		if preview, _, ok := in.Nav.OutlineInputPreview(*in.Input); ok {
			outline, set = preview, preview.Visible()
		}
	}
	return outline, set.Items(), true
}

func hasOutlineRelatedStatusBadges(in values.ViewInput) bool {
	if !values.Args(in.Params).Bool("outlineStatusBadges", true) {
		return false
	}
	_, records, ok := outlineVisibleRecords(in)
	if !ok {
		return false
	}
	for _, rec := range records {
		if rec.Schema().Presentation.HasRelatedStatusBadges() {
			return true
		}
	}
	return false
}

func prepareOutlineStatusBadges(in values.ViewInput, _ *values.Region, prep *viewPreparation) {
	if prep == nil {
		return
	}
	outline, records, ok := outlineVisibleRecords(in)
	if !ok {
		return
	}
	enabled := values.Args(in.Params).Bool("outlineStatusBadges", true)
	if enabled && prep.settings != nil {
		enabled = prep.settings.Bool("outline.statusBadges", true)
	}
	if !enabled {
		in.Params[paramOutlineStatusBadges] = preparedOutlineStatusBadges{}
		return
	}
	refs := make([]values.Ref, len(records))
	var settingKeys []string
	hasAny := false
	for i, rec := range records {
		refs[i] = rec.Ref()
		p := rec.Schema().Presentation
		if p == nil || len(p.StatusBadges) == 0 {
			continue
		}
		hasAny = true
		for _, key := range p.StatusBadgeSettings() {
			if !slices.Contains(settingKeys, key) {
				settingKeys = append(settingKeys, key)
			}
		}
	}
	if !hasAny {
		in.Params[paramOutlineStatusBadges] = preparedOutlineStatusBadges{}
		return
	}
	slices.Sort(settingKeys)
	settingState := make([]string, 0, len(settingKeys))
	for _, key := range settingKeys {
		state := "1"
		if prep.settings != nil && !prep.settings.Bool(key, true) {
			state = "0"
		}
		settingState = append(settingState, key+"="+state)
	}
	key := outlineStatusBadgeKey{focus: outline.FocusRef(), refs: refs, enabled: enabled, settings: settingState}
	in.Params[paramOutlineStatusBadges] = prepareValue(prep, in, paramOutlineStatusBadges, outline.FocusRef(), key, func() preparedOutlineStatusBadges {
		return projectOutlineStatusBadges(records, prep.reader, prep.settings)
	})
}

func projectOutlineStatusBadges(records []values.Record, reader values.GraphReader, settings values.SettingsReader) preparedOutlineStatusBadges {
	projected := values.ProjectStatusBadgesBatch(records, reader, settings)
	var relatedKinds []string
	for _, rec := range records {
		for _, kind := range rec.Schema().Presentation.StatusBadgeRelatedKinds() {
			if !slices.Contains(relatedKinds, kind) {
				relatedKinds = append(relatedKinds, kind)
			}
		}
	}
	if len(projected) == 0 {
		return preparedOutlineStatusBadges{relatedKinds: relatedKinds}
	}
	badges := make(map[values.Ref][]ochazukeui.Badge, len(projected))
	for ref, items := range projected {
		out := make([]ochazukeui.Badge, len(items))
		for i, item := range items {
			out[i] = ochazukeui.Badge{Text: item.Label, Tone: item.Tone}
		}
		badges[ref] = out
	}
	return preparedOutlineStatusBadges{badges: badges, relatedKinds: relatedKinds}
}
