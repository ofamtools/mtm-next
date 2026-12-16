package subsystems_test

import (
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
)

// Every typed key takes effect on the turn it is pressed: a picker filters with
// it, a list runs its binding, and a list ignores it when nothing is bound.
func TestTypedKeysActImmediately(t *testing.T) {
	_, proto := openPrototypeStore(t)
	mount := func(mode, view string) values.Screen {
		items := values.NewRecordSet([]values.Record{
			testCollectionRecord("1", "λApple", "", ""), testCollectionRecord("2", "λApricot", "", ""), testCollectionRecord("3", "Pear", "", ""),
		}, nil)
		region := values.NewRegion(values.RegionSpec{ID: "typing/list", Kind: values.RegionList, Mode: mode, BaseMode: "browse", ViewKey: view, Nav: values.NewNav("Options", items)})
		return proto.UI().Mount(values.NewPage(values.PageSpec{ID: "typing", Title: "Typing", Regions: []values.Region{region}, Loader: proto.UI()}))
	}

	for _, mode := range []string{"picker", "open-page", "theme-picker", "choose-command", "help"} {
		t.Run(mode, func(t *testing.T) {
			screen := mount(mode, "picker")
			for _, step := range []struct {
				key, query string
				rows       int
			}{{"λ", "λ", 2}, {"a", "λa", 2}, {"p", "λap", 2}, {"r", "λapr", 1}} {
				screen = listKeys(t, proto, screen, step.key)
				region := collectionRegion(t, screen)
				input, open := region.Input()
				if !open || input.Value() != step.query || region.Nav().VisibleItems().Len() != step.rows {
					t.Fatalf("after %q: filter=%q open=%v rows=%d, want %q with %d rows", step.key, input.Value(), open, region.Nav().VisibleItems().Len(), step.query, step.rows)
				}
			}
		})
	}

	t.Run("browse", func(t *testing.T) {
		screen := mount("browse", "table")
		if proto.Actions().Evaluate(values.KeyEvent{Key: "λ", Text: "λ"}, screen).Ready() {
			t.Fatal("an unbound key was captured")
		}
		for want, key := range []string{"λ", "j", "j"} {
			screen = listKeys(t, proto, screen, key)
			if got := collectionRegion(t, screen).Nav().Window().Cursor; got != want {
				t.Fatalf("after %q: cursor=%d, want %d", key, got, want)
			}
		}
	})
}
