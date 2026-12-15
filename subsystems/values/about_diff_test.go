package values

import (
	"runtime/debug"
	"slices"
	"strings"
	"testing"
)

func TestDiffCatalogJSON(t *testing.T) {
	t.Parallel()
	cases := []struct {
		category, filename, before, after, item, detail string
	}{
		{"Nouns", "data/nouns/shared.json",
			`{"kind":"lane","fields":[{"name":"priority","default":1},{"name":"old"}]}`,
			`{"kind":"lane","fields":[{"name":"priority","default":2},{"name":"new"}]}`,
			"lane · fields · priority · default", "was 1; now 2"},
		{"Pages", "subsystems/ui/pages/shared.json",
			`{"id":"work","regions":[{"id":"list","viewKey":"table"},{"id":"old"}]}`,
			`{"id":"work","regions":[{"id":"list","viewKey":"outline"},{"id":"new"}]}`,
			"work · regions · list · viewKey", `was "table"; now "outline"`},
		{"Verbs", "verbs.json",
			`[{"id":"list.move","description":"old"},{"id":"old"}]`,
			`[{"id":"new"},{"id":"list.move","description":"new"}]`,
			"list.move · description", `was "old"; now "new"`},
		{"Keybindings", "bindings.json",
			`[{"nounKind":"list","mode":"browse","keys":["g","f"],"verb":"list.filter","hint":"old"},{"keys":["-"]}]`,
			`[{"keys":["+"]},{"nounKind":"list","mode":"browse","keys":["g","f"],"verb":"list.filter","hint":"new"}]`,
			`list · browse · ["g","f"] · list.filter · hint`, `was "old"; now "new"`},
		{"Settings", "settings.json",
			`[{"key":"theme.default","value":3},{"key":"old","value":false}]`,
			`[{"key":"theme.default","value":4},{"key":"new","value":true}]`,
			"theme.default · value", "was 3; now 4"},
		{"Views & Templates", "templates.json",
			`[{"id":"list","root":{"kind":"table"}},{"id":"old"}]`,
			`[{"id":"list","root":{"kind":"outline"}},{"id":"new"}]`,
			"template list · root · kind", `was "table"; now "outline"`},
		{"Themes", "themes.json",
			`[{"name":"default","tones":{"muted":"red"}},{"id":"old"}]`,
			`[{"name":"default","tones":{"muted":"blue"}},{"id":"new"}]`,
			"default · tones · muted", `was "red"; now "blue"`},
	}
	for _, tc := range cases {
		t.Run(tc.category, func(t *testing.T) {
			before := map[string][]byte{tc.filename: []byte(tc.before)}
			after := map[string][]byte{tc.filename: []byte(tc.after)}
			got := DiffCatalogJSON(tc.category, before, after)
			want := AboutChangeItem{"changed", tc.category, tc.item, tc.detail}
			if len(got) != 3 || !slices.Contains(got, want) ||
				!slices.ContainsFunc(got, func(it AboutChangeItem) bool { return it.Change == "added" }) ||
				!slices.ContainsFunc(got, func(it AboutChangeItem) bool { return it.Change == "removed" }) {
				t.Fatalf("want added/removed and %+v; got %+v", want, got)
			}
			if same := DiffCatalogJSON(tc.category, before, before); len(same) != 0 {
				t.Fatalf("unchanged catalog: %+v", same)
			}
		})
	}
}

func TestDiffCatalogJSONFileMovesAndNounIdentity(t *testing.T) {
	t.Parallel()
	old := map[string][]byte{"nouns/old.json": []byte(`{"kind":"lane","title":"Lane"}`), "nouns/note.json": []byte(`{"kind":"note"}`)}
	next := map[string][]byte{"nouns/new.json": []byte(`{"title":"Lane","kind":"lane"}`), "nouns/task.json": []byte(`{"kind":"task"}`)}
	for range 10 {
		got := DiffCatalogJSON("Nouns", old, next)
		if len(got) != 2 || got[0].Item != "note" || got[0].Change != "removed" || got[1].Item != "task" || got[1].Change != "added" {
			t.Fatalf("file move and noun changes = %+v", got)
		}
	}
}

func TestDiffModuleVersions(t *testing.T) {
	t.Parallel()
	before := []ModuleVersion{{Path: "ofam.dev/a", Version: "v1.0.0"}, {Path: "ofam.dev/z", Version: "v2.0.0"}}
	after := []ModuleVersion{{Path: "ofam.dev/b", Version: "v2.0.0"}, {Path: "ofam.dev/a", Version: "v1.0.0", Replaced: "../a"}}
	want := []AboutChangeItem{
		{"changed", "Dependencies", "ofam.dev/a", "was v1.0.0; now v1.0.0 ⇒ ../a"},
		{"added", "Dependencies", "ofam.dev/b", "v2.0.0"},
		{"removed", "Dependencies", "ofam.dev/z", "v2.0.0"},
	}
	if got := DiffModuleVersions(before, after); !slices.Equal(want, got) {
		t.Fatalf("module changes = %+v", got)
	}
}

func TestAboutVersionStatusMarkdown(t *testing.T) {
	t.Parallel()
	diff := AboutDiff{
		Running:    AboutBinaryInfo{Version: "v0.3.69", ShortSHA: "a22621c", BuiltAt: "2026-12-01T01:00:00Z"},
		Installed:  AboutBinaryInfo{Version: "v0.3.70", ShortSHA: "51f7889", BuiltAt: "2026-12-02T01:00:00Z"},
		FromLabel:  "v0.3.69",
		ToLabel:    "v0.3.70",
		AheadCount: 2,
		Changes:    []AboutChangeItem{{"added", "Settings", "mail.wakeQuietSeconds", "default 30"}},
		Commits:    []AboutCommit{{ShortSHA: "51f7889", Subject: "release: v0.3.70", Author: "Builder", Date: "2026-12-02"}},
	}
	md := FormatChangelogMarkdown(diff)
	for _, want := range []string{
		"`v0.3.69 (a22621c)` ⇒ `v0.3.70 (51f7889)` · +2 commits · press g U to upgrade",
		"2026-12-01T01:00:00Z", "2026-12-02T01:00:00Z",
		"- added: `mail.wakeQuietSeconds`", "`51f7889` · `release: v0.3.70` · `Builder` / 2026-12-02",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("missing %q in %s", want, md)
		}
	}
	diff.UpToDate = true
	diff.Running = diff.Installed
	if got := FormatChangelogMarkdown(diff); !strings.Contains(got, "up to date · showing diff since previous tag v0.3.69") || strings.Contains(got, "press g U") {
		t.Fatalf("up-to-date Markdown = %s", got)
	}
}

func TestDiffCatalogJSONKeepsUnchangedBindingWithSameIdentity(t *testing.T) {
	t.Parallel()
	before := map[string][]byte{"bindings.json": []byte(`[
		{"mode":"browse","keys":["g","f"],"verb":"list.filter","when":"facts.a"},
		{"mode":"browse","keys":["g","f"],"verb":"list.filter","when":"facts.b"}
	]`)}
	after := map[string][]byte{"bindings.json": []byte(`[
		{"mode":"browse","keys":["g","f"],"verb":"list.filter","when":"facts.b"}
	]`)}
	got := DiffCatalogJSON("Keybindings", before, after)
	if len(got) != 1 || got[0].Change != "removed" || !strings.Contains(got[0].Detail, "facts.a") {
		t.Fatalf("duplicate binding diff = %+v", got)
	}
}

func TestAboutBuildInfoNormalizesGoDirtySuffix(t *testing.T) {
	t.Parallel()
	bi := &debug.BuildInfo{
		Main: debug.Module{Path: "ofam.dev/mtm-next", Version: "v0.3.70+dirty"},
		Settings: []debug.BuildSetting{
			{Key: "vcs.revision", Value: "51f78893d3262093ed4e79639df0dc96038034d5"},
			{Key: "vcs.modified", Value: "true"},
			{Key: "vcs.time", Value: "2026-12-15T04:33:04Z"},
		},
	}
	running := BinaryBuildInfo(bi, "v0.3.70", "/bin/running")
	installed := BinaryBuildInfo(bi, bi.Main.Version, "/bin/installed")
	if running.Label() != installed.Label() || installed.Label() != "v0.3.70 (51f7889)" ||
		!installed.Dirty || installed.BuiltAt != "2026-12-15T04:33:04Z" {
		t.Fatalf("running = %+v, installed = %+v", running, installed)
	}
}
