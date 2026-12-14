package ui

import (
	"fmt"

	"ofam.dev/mtm-next/subsystems/values"
)

func (a *PageAssembler) loadRegionScope(rc *values.RegionConfig, ref string) error {
	if ref == "" {
		return nil
	}
	var scope struct{ Source *values.SourceConfig }
	if err := definition(a.reader, "view.scope", ref, &scope); err != nil {
		return err
	}
	if scope.Source == nil {
		return fmt.Errorf("scope %q needs a source", ref)
	}
	rc.ScopeRef = ref
	rc.Source = *scope.Source
	return nil
}

func (a *PageAssembler) applyTemplateDefaults(rc *values.RegionConfig, c *composition) error {
	// Let a configured alternative override the template while using the
	// template for the region's declared default adapter.
	if rc.ViewKeySetting != "" && rc.ViewKey != "" && a.settings.String(rc.ViewKeySetting, rc.ViewKey) == rc.ViewKey {
		rc.ViewKeySetting = ""
	}
	if rc.ScopeRef != "" || rc.Source.From != "" || rc.SourceFrom != "" || rc.Follows != "" {
		return nil
	}
	return a.loadRegionScope(rc, c.templateNavigation(rc.TemplateRef).ScopeRef)
}
