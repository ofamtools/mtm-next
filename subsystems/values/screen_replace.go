package values

// ReplaceActiveTab mounts page at Z=0 in place of the active tab, closing
// any overlays, and records its route in the jump list. With no tab open it
// opens page as a new tab.
func (s Screen) ReplaceActiveTab(page Page) Screen {
	if len(s.tabs.pages) == 0 {
		return s.OpenTab(page)
	}
	if page.IsLoading() {
		page = page.RearmLoad()
	}
	before := s
	s.layers = s.layers.OpenTab(page)
	s.tabs = s.tabs.withActivePage(s.layers.Base().Page())
	return s.withTerminalActivation(Screen{}).RecordJumpFrom(before)
}
