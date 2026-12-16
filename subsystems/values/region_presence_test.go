package values

import "testing"

type presenceTestGuard func(Map) bool

func (g presenceTestGuard) Eval(facts Map) bool { return g(facts) }
func (g presenceTestGuard) Source() string      { return "rows" }

func TestRegionPresenceRecoversConfiguredFocus(t *testing.T) {
	route := Route{View: "work"}
	band := NewRegion(RegionSpec{
		ID: "work/band",
		CollapseGuard: presenceTestGuard(func(facts Map) bool {
			siblings := facts["siblings"].(Map)
			anchor := siblings["anchor"].(Map)
			return facts["rows"] == 0 || anchor["rows"] == 0
		}),
		Nav: NewNav("band", motionRows("one")),
	})
	anchor := NewRegion(RegionSpec{ID: "work/anchor", Nav: NewNav("anchor", motionRows("one"))})
	page := NewPage(PageSpec{
		Route: route, FocusID: anchor.ID(),
		Regions: []Region{NewRegion(RegionSpec{ID: "work/earlier"}), band, anchor},
	}).Focus(band.ID())
	if page.FocusID() != band.ID() {
		t.Fatalf("populated band failed to take focus: %q", page.FocusID())
	}

	page = page.UpdateRegion(anchor.ID(), func(r Region) Region {
		r.nav = Nav{}
		return r
	})
	if got := page.FocusID(); got != anchor.ID() {
		t.Fatalf("focus = %q after sibling emptied, want %q", got, anchor.ID())
	}
	if got := page.Regions()[1]; got.Focusable() || got.PresenceFacts()["collapsed"] != true {
		t.Fatalf("collapsed band is not inspectable as collapsed: %v", got.PresenceFacts())
	}
	if got := page.FocusPrevRegion().FocusID(); got != "work/earlier" {
		t.Fatalf("previous focus stopped on collapsed region: %q", got)
	}
	if got := page.Focus(band.ID()).FocusID(); got != anchor.ID() {
		t.Fatalf("direct focus reached collapsed region: %q", got)
	}

	page = page.UpdateRegion(anchor.ID(), func(r Region) Region { return anchor })
	if got := page.FocusID(); got != anchor.ID() {
		t.Fatalf("reappearing band stole focus: %q", got)
	}
	if got := page.Regions()[1]; !got.Focusable() || got.Collapsed() {
		t.Fatal("band did not reappear when the sibling regained rows")
	}
}
