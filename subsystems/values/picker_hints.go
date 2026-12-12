package values

import (
	"maps"
	"slices"
	"strings"
)

// WithPickerHints projects jump labels onto visible rows without changing the
// source records. Rendering and badgeKeys bindings consume this same projection.
func (r Region) WithPickerHints(settings SettingsReader) Region {
	if settings == nil || !settings.Bool("picker.hintKeys", false) || r.input != nil || r.LocalMode() == "insert" || r.LocalMode() == "normal" {
		return r
	}
	modes := strings.Fields(settings.String("picker.hintModes", ""))
	eligible := slices.Contains(modes, r.LocalMode())
	for _, mode := range r.BaseModes() {
		eligible = eligible || slices.Contains(modes, mode)
	}
	if !eligible {
		return r
	}
	alphabet := []string{}
	for _, char := range settings.String("picker.hintAlphabet", "") {
		key := string(char)
		if !slices.Contains(alphabet, key) {
			alphabet = append(alphabet, key)
		}
	}
	if len(alphabet) < 2 {
		return r
	}
	rows := r.nav.visible.Items()
	reserved := Args(r.viewParams).Strings("hintReservedKeys")
	missing := 0
	for _, row := range rows {
		keys := Args(row.Raw()).Strings("badgeKeys")
		if key, ok := row.Field("badgeKeys").Value.(string); ok {
			keys = strings.Fields(key)
		}
		if len(keys) > 0 {
			reserved = append(reserved, strings.Join(keys, ""))
		} else {
			missing++
		}
	}
	keys := allocateHintKeys(missing, alphabet, reserved)
	next := 0
	for i, row := range rows {
		if len(Args(row.Raw()).Strings("badgeKeys")) > 0 || row.Field("badgeKeys").DisplayText() != "" {
			continue
		}
		if next >= len(keys) {
			break
		}
		row.raw = maps.Clone(row.raw)
		row.raw["badgeKeys"] = keys[next]
		if row.Field("badge").DisplayText() == "" {
			row.raw["badge"] = strings.Join(keys[next], "")
		}
		rows[i] = row
		next++
	}
	r.nav.visible.items = rows
	return r
}

// allocateHintKeys expands leaves of an ordered prefix tree. Reserved codes
// retain their complete branches so generated codes never shadow explicit ones.
func allocateHintKeys(count int, alphabet, reserved []string) [][]string {
	var leaves [][]string
	var add func([]string)
	add = func(keys []string) {
		code := strings.Join(keys, "")
		for _, used := range reserved {
			if strings.HasPrefix(code, used) {
				return
			}
		}
		for _, used := range reserved {
			if strings.HasPrefix(used, code) {
				for _, key := range alphabet {
					add(append(slices.Clone(keys), key))
				}
				return
			}
		}
		leaves = append(leaves, keys)
	}
	for _, key := range alphabet {
		add([]string{key})
	}
	for len(leaves) > 0 && len(leaves) < count {
		last := len(leaves) - 1
		for i := len(leaves) - 2; i >= 0; i-- {
			if len(leaves[i]) < len(leaves[last]) {
				last = i
			}
		}
		prefix := leaves[last]
		children := make([][]string, 0, len(alphabet))
		for _, key := range alphabet {
			children = append(children, append(slices.Clone(prefix), key))
		}
		leaves = slices.Replace(leaves, last, last+1, children...)
	}
	return leaves[:min(count, len(leaves))]
}

// FocusChoice focuses a record by identity across pages, retaining collection state.
func (r Region) FocusChoice(ref Ref) Region {
	if !ref.IsZero() && !slices.ContainsFunc(r.nav.visible.Items(), func(rec Record) bool { return rec.Ref() == ref }) {
		if total := r.nav.items.TotalPages(); total > 1 {
			size := r.nav.items.PageSize()
			for page := 1; page <= total; page++ {
				if page == r.nav.items.PageNumber() {
					continue
				}
				if moved, err := r.nav.GoToPage(page, size); err == nil {
					if slices.ContainsFunc(moved.visible.Items(), func(rec Record) bool { return rec.Ref() == ref }) {
						r.nav = moved.restoreSelection(ref)
						return r
					}
				}
			}
		}
	}
	r.nav = r.nav.restoreSelection(ref)
	return r
}
