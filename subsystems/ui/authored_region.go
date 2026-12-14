package ui

import (
	"maps"

	"ofam.dev/mtm-next/subsystems/values"
)

type regionConfigAdapter interface {
	configureRegion(*PageAssembler, values.RegionConfig) (values.RegionConfig, error)
}

func (a *PageAssembler) configureRegionAdapter(rc values.RegionConfig) (values.RegionConfig, error) {
	if a.loader == nil || a.loader.views == nil {
		return rc, nil
	}
	adapter, _ := a.loader.views.Lookup(a.viewKey(rc))
	if config, ok := adapter.(regionConfigAdapter); ok {
		return config.configureRegion(a, rc)
	}
	return rc, nil
}

// A sourced authored root owns the same mounted collection as a template
// selected in a region definition. The page record remains the page subject.
func (s storedPageAdapter) configureRegion(a *PageAssembler, rc values.RegionConfig) (values.RegionConfig, error) {
	if a.record == nil || values.Args(a.viewParams(rc)).String("view", "rendered") == "show" {
		return rc, nil
	}
	params := a.viewParams(rc)
	sections, err := values.DecodePageSections(a.record.Field(values.Args(params).String("sectionsField", "")).Value)
	if err != nil {
		return rc, err
	}
	if len(sections) > 0 {
		rc.ViewParams = maps.Clone(params)
		rc.ViewParams["authoredBlocks"] = true
		rc.ViewParams["subPage"] = values.Args(a.route.Params).String("subPage", "")
		rc.ViewParams["presenting"] = values.Args(params).Bool("presentationEnabled", true) && values.Args(a.route.Params).Bool("presenting", false)
		return rc, nil
	}
	_, root, err := storedPageContent(values.ViewInput{}, *a.record)
	if err != nil || root.Kind != "template" {
		return rc, err
	}
	ref := values.Args(root.Props).String("templateRef", "")
	if ref == "" {
		return rc, nil
	}
	c, err := s.views.authoredComposition(a.reader, ref)
	if err != nil {
		return rc, err
	}
	scope := values.Args(root.Props).String("scopeRef", c.templateNavigation(ref).ScopeRef)
	source, hasSource := root.Props["source"]
	if scope == "" && !hasSource {
		return rc, nil
	}
	rc.Kind = values.RegionList
	rc.TemplateRef = ref
	rc.ScopeRef = scope
	rc.Source = values.SourceConfig{}
	if hasSource {
		if err := decodeRecordJSON(source, &rc.Source); err != nil {
			return rc, err
		}
		rc.ScopeRef = ""
	}
	rc.ViewParams = maps.Clone(rc.ViewParams)
	if rc.ViewParams == nil {
		rc.ViewParams = values.Map{}
	}
	for key, value := range root.Props {
		if key != "templateRef" && key != "scopeRef" && key != "source" {
			rc.ViewParams[key] = value
		}
	}
	if err := a.composeRegion(&rc); err != nil {
		return rc, err
	}
	return rc, nil
}

func (c *composition) finalizeCompilation(lookupKey string) {
	if c.templateRef != "" {
		c.traits = c.computeTraits(c.views)
	}
	var hash string
	c.spec, hash = c.pureSpec()
	c.cacheKey = lookupKey + "#h=" + hash
}
