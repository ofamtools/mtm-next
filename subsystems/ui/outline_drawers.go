package ui

import (
	"fmt"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
)

// shareDrawers completes a region's outline: the rows and drawers of each
// region its drawersFrom names, in order, under its own, without those a setting turns
// off.
func (a *PageAssembler) shareDrawers(rc *values.RegionConfig) error {
	if rc.Outline == nil {
		return nil
	}
	outline := *rc.Outline
	for _, ref := range outline.DrawersFrom {
		page, id, _ := strings.Cut(ref, "/")
		cfg, found, err := a.loader.pages.PageConfig(page)
		if err != nil {
			return err
		}
		shared := false
		if found {
			for _, origin := range cfg.Regions {
				if origin.ID == id && origin.Outline != nil {
					outline, shared = outline.Sharing(*origin.Outline), true
				}
			}
		}
		if !shared {
			return fmt.Errorf("ui: region %q: no outline at %q", rc.ID, ref)
		}
	}
	outline = outline.WithSettings(a.settings)
	rc.Outline = &outline
	return nil
}
