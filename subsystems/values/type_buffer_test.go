package values

import "testing"

func TestTypeBufferValueCopies(t *testing.T) {
	initial := NewRegion(RegionSpec{ID: "buffer", Kind: RegionList})
	one := initial.PushTypeBuffer(KeyEvent{Key: "a", Text: "a"})
	two := one.PushTypeBuffer(KeyEvent{Key: "界", Text: "界"})
	keys := two.TypeBufferKeys()
	keys[0].Text = "changed"
	if initial.TypeBuffer() != "" || one.TypeBuffer() != "a" || two.TypeBuffer() != "a界" || two.PopTypeBuffer().TypeBuffer() != "a" || two.ClearTypeBuffer().TypeBuffer() != "" {
		t.Fatal("buffer values alias or edit incorrectly")
	}
}
