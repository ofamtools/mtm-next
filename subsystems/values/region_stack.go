package values

import "slices"

// BaseModes returns every mode whose bindings this region inherits, nearest
// first: the declared baseMode, then the further baseModes.
func (r Region) BaseModes() []string {
	var modes []string
	if base := r.BaseMode(); base != "" {
		modes = append(modes, base)
	}
	for _, mode := range r.baseModes {
		if mode != "" && mode != r.LocalMode() && !slices.Contains(modes, mode) {
			modes = append(modes, mode)
		}
	}
	return modes
}

// HeightPct is the region's declared share of a stacked column, or 0 when
// it shares whatever its siblings leave.
func (r Region) HeightPct() int { return r.heightPct }

// HasFit reports whether this region sizes itself independently of stack shares.
func (r Region) HasFit() bool { return r.presence.hasFit }
