package subsystems_test

import (
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
)

func TestAppAboutPageShowsVersionSHAOfamDepsAndChangelog(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	orig := values.BuildVersion()
	values.SetBuildVersion("v0.3.2-test")
	t.Cleanup(func() { values.SetBuildVersion(orig) })

	origin := mountPickerOrigin(t, proto)
	screen := commandCollection(t, proto, origin, "app.about", nil)
	if screen.ActiveRoute().View != "about" {
		t.Fatalf("app.about opened %q, want about", screen.ActiveRoute().Key())
	}
	region, ok := screen.Top().Page().FocusedRegion()
	if !ok {
		t.Fatal("about page has no focused region")
	}
	md := region.Markdown()
	for _, want := range []string{"v0.3.2-test", "Commit SHA:", "ofam Dependencies", "ofam.dev/ochazuke", "# Changelog"} {
		if !strings.Contains(md, want) {
			t.Errorf("about markdown missing %q:\n%s", want, md)
		}
	}

	// Standalone open via g p Page Picker also invokes app.about via openWith.
	picker := listKeys(t, proto, origin, "g", "p")
	filtered := listKeys(t, proto, picker, "/")
	filtered = prototypeKey(t, proto, filtered, "paste", "about")
	opened := listKeys(t, proto, filtered, "enter", "enter")
	if opened.ActiveRoute().View != "about" {
		t.Fatalf("g p about opened %q, want about", opened.ActiveRoute().Key())
	}
}
