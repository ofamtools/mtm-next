package values

// FocusedRecordTabHost finds the deepest inner tab host owned by a record of
// kind along the focused or linked navigation path. An empty kind accepts
// any record.
func (s Screen) FocusedRecordTabHost(kind string) (Ref, string) {
	var found Ref
	var target string
	for page := s.Top().Page(); ; {
		region, _ := page.FocusedRegion()
		if link, ok := page.RegionByID(region.tabTarget); ok {
			region = link
		}
		if route := page.Route(); route.Ref != nil && (kind == "" || route.Ref.Kind == kind) && region.IsInnerTabHost() {
			found, target = *route.Ref, region.ID()
		}
		child, ok := region.InnerTabs().ActivePage()
		if !ok {
			return found, target
		}
		page = child
	}
}

// BindingFacts exposes the current record-owned tab host to binding guards.
func (s Screen) BindingFacts() Map {
	ref, _ := s.FocusedRecordTabHost("")
	return Map{"recordTabHostKind": ref.Kind}
}

// OpenOriginTab opens a tab in its captured host. When focus has moved, the
// stored page is updated without activating its tab or replacing current focus.
// A closed host leaves the new record available for normal navigation.
func (s Screen) OpenOriginTab(target, originFocus string, child Page) Screen {
	if target == "" {
		return s
	}
	before := s
	_, focus := s.Top().Page().FocusedLeaf()
	layers := s.Layers()
	for i := len(layers) - 1; i >= 0; i-- {
		activate := i == len(layers)-1 && originFocus == focus.ID()
		if next, found := layers[i].Page().openOriginTab(target, child, activate); found {
			layers[i] = NewLayer(layers[i].Z(), next)
			s.layers.layers = layers
			if i == 0 {
				s.tabs = s.tabs.withActivePage(next)
			}
			return s.withTerminalActivation(before)
		}
	}
	for i, page := range s.tabs.Pages() {
		if next, found := page.openOriginTab(target, child, false); found {
			s.tabs = s.tabs.withPage(i, next)
			return s
		}
	}
	return s
}

func (p Page) openOriginTab(target string, child Page, activate bool) (Page, bool) {
	if host, ok := p.RegionByID(target); ok && host.IsInnerTabHost() {
		tabs := host.InnerTabs().open(child.withDefaultFocus())
		if !activate {
			tabs.active = host.InnerTabs().Active()
		}
		p = p.UpdateRegion(target, func(r Region) Region {
			return r.keepTab(child.Route().Key()).activateInnerTab(tabs)
		})
		if activate {
			p = p.Focus(target)
		}
		return p, true
	}
	for _, host := range p.Regions() {
		tabs := host.InnerTabs()
		for i, existing := range tabs.Pages() {
			childActive := activate && i == tabs.Active()
			next, found := existing.openOriginTab(target, child, childActive)
			if !found {
				continue
			}
			p = p.UpdateRegion(host.ID(), func(r Region) Region {
				return r.keepTab(existing.Route().Key()).activateInnerTab(tabs.withPage(i, next))
			})
			if childActive {
				p = p.Focus(host.ID())
			}
			return p, true
		}
	}
	return p, false
}
