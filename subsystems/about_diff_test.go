package subsystems

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
)

func TestAboutGitComparison(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	write := func(name, text string) {
		t.Helper()
		file := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0644); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q")
	git("config", "user.name", "Test Author")
	git("config", "user.email", "test@example.invalid")
	git("config", "commit.gpgsign", "false")
	git("config", "tag.gpgsign", "false")
	write("data/nouns/stays.json", `{"kind":"stays"}`)
	write("data/nouns/lane.json", `{"kind":"lane","title":"Old"}`)
	write("subsystems/ui/pages/removed.json", `{"id":"old-page"}`)
	write("go.mod", "module example.org/app\n\nrequire example.org/lib v1.0.0\n")
	git("add", ".")
	git("commit", "-qm", "release: v1.0.0")
	git("tag", "v1.0.0")
	old := git("rev-parse", "HEAD")

	git("rm", "subsystems/ui/pages/removed.json")
	write("data/nouns/lane.json", `{"kind":"lane","title":"New"}`)
	write("subsystems/ui/pages/new.json", `{"id":"new-page"}`)
	write("go.mod", "module example.org/app\n\nrequire example.org/lib v1.1.0\nreplace example.org/lib => ../lib\n")
	git("add", ".")
	git("commit", "-qm", "fix: repair lane title")
	git("commit", "--allow-empty", "-qm", "release: v1.1.0")
	git("tag", "v1.1.0")
	current := git("rev-parse", "HEAD")
	write("data/nouns/lane.json", `{"kind":"lane","title":"Uncommitted"}`)

	before := values.AboutBinaryInfo{Commit: old, ShortSHA: old[:7], Version: "v1.0.0"}
	after := values.AboutBinaryInfo{Commit: current, ShortSHA: current[:7], Version: "v1.1.0"}
	got := collectAboutDiff(t.Context(), before, after, []string{dir})
	if got.UpToDate || got.AheadCount != 2 || len(got.Commits) != 2 || got.Commits[1].Author != "Test Author" || got.Commits[1].Date == "" {
		t.Fatalf("incorrect range or log: %+v", got)
	}
	want := []values.AboutChangeItem{
		{Change: "changed", Category: "Nouns", Item: "lane · title", Detail: `was "Old"; now "New"`},
		{Change: "added", Category: "Pages", Item: "new-page", Detail: `{"id":"new-page"}`},
		{Change: "removed", Category: "Pages", Item: "old-page", Detail: `{"id":"old-page"}`},
		{Change: "changed", Category: "Dependencies", Item: "example.org/lib", Detail: "was v1.0.0; now v1.1.0 ⇒ ../lib"},
		{Change: "fixed", Category: "Commits", Item: got.Commits[1].ShortSHA, Detail: "fix: repair lane title"},
	}
	if !slices.Equal(got.Changes, want) {
		t.Fatalf("changes = %+v, want %+v", got.Changes, want)
	}
	again := collectAboutDiff(t.Context(), before, after, []string{dir})
	if !reflect.DeepEqual(got, again) {
		t.Fatalf("repeated comparison differed: %+v", again)
	}
	upToDate := collectAboutDiff(t.Context(), after, after, []string{dir})
	if !upToDate.UpToDate || upToDate.FromLabel != "v1.0.0" || upToDate.AheadCount != 0 || !slices.Equal(upToDate.Changes, want) {
		t.Fatalf("wrong previous release diff: %+v", upToDate)
	}
}

func TestAboutVersionPrefixDoesNotChangeBuildIdentity(t *testing.T) {
	t.Parallel()
	running := values.AboutBinaryInfo{
		Version: "0.3.74", Commit: "0123456789abcdef",
		BuiltAt: "2026-12-15T00:00:00Z", BinaryPath: "/bin/mtm",
	}
	installed := running
	installed.Version = "v0.3.74"
	diff := collectAboutDiff(t.Context(), running, installed, nil)
	if !diff.UpToDate {
		t.Fatalf("same build with differently formatted versions: %+v", diff)
	}
}

func TestAboutWithoutGitUsesBuildDependencies(t *testing.T) {
	t.Parallel()
	before := values.AboutBinaryInfo{Version: "v1.0.0", Deps: []values.ModuleVersion{{Path: "example.org/lib", Version: "v1.0.0"}}}
	after := values.AboutBinaryInfo{Version: "v1.1.0", Deps: []values.ModuleVersion{{Path: "example.org/lib", Version: "v1.1.0"}}}
	diff := collectAboutDiff(context.Background(), before, after, nil)
	if diff.UpToDate || diff.FromLabel != "" || len(diff.Changes) != 1 || diff.Changes[0].Detail != "was v1.0.0; now v1.1.0" {
		t.Fatalf("build-only diff = %+v", diff)
	}
}
