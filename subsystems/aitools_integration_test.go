package subsystems

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/aitools"
	"ofam.dev/mtm-next/subsystems/config"
	"ofam.dev/mtm-next/subsystems/values"
)

type integrationSpawner func(aitools.Launch) (string, error)

func (f integrationSpawner) Spawn(l aitools.Launch) (string, error) { return f(l) }

type integrationHandler func([]string) error

func (f integrationHandler) Run(argv []string) error { return f(argv) }

func TestAIToolsRunnerKeyboardWorkflow(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	bin := filepath.Join(home, "bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	mtm := filepath.Join(bin, "mtm")
	if err := os.WriteFile(mtm, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	for n := range 60 {
		dir := filepath.Join(home, ".codex", "skills", fmt.Sprintf("aaa-skill-%02d", n))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	store, err := data.OpenTestDB(filepath.Join(home, "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	cfg, err := config.New("")
	if err != nil {
		t.Fatal(err)
	}
	var launched []aitools.Launch
	var opens [][]string
	tools := aitools.New(aitools.Options{
		Home: home, BinDir: bin, GOOS: "darwin", Editor: "code",
		Spawner: integrationSpawner(func(l aitools.Launch) (string, error) {
			launched = append(launched, l)
			return "test-pane", nil
		}),
		ExecRunner: integrationHandler(func(argv []string) error {
			opens = append(opens, argv)
			return nil
		}),
	})
	p := newConfiguredPrototype(store, nil, cfg, tools)
	base, err := p.UI().Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	if err != nil {
		t.Fatal(err)
	}
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 160, Height: 44}}
	screen := p.UI().Mount(base)
	var frame values.Frame
	key := func(name string) {
		t.Helper()
		screen, frame, _, err = p.Step(screen, values.KeyEvent{Key: name}, target)
		if err != nil {
			t.Fatalf("step %q: %v", name, err)
		}
	}
	typeText := func(text string) {
		t.Helper()
		for _, ch := range text {
			key(string(ch))
		}
	}
	assertView := func(view string) {
		t.Helper()
		if got := screen.ActiveRoute().View; got != view {
			t.Fatalf("active route = %s, want %s\n%s\n%v", got, view, frame.String(), screen.Notifications())
		}
	}
	focusRecord := func() values.Record {
		t.Helper()
		region, _ := screen.Top().Page().FocusedRegion()
		rec, ok := region.Selected()
		if !ok {
			t.Fatalf("no selected record in %s\n%s", region.ID(), frame.String())
		}
		return rec
	}
	edit := func(field, value string) {
		t.Helper()
		fields := focusRecord().Fields()
		for range fields {
			region, _ := screen.Top().Page().FocusedRegion()
			if fields[region.FormField()].Name == field {
				key("enter")
				key("ctrl+u")
				typeText(value)
				key("enter")
				return
			}
			key("down")
		}
		t.Fatalf("field %s unavailable", field)
	}

	screen, frame, _, err = p.Step(screen, values.CommandEvent{Command: values.Command{Verb: "route.open", Args: values.Args{"view": "ai_tools"}}}, target)
	if err != nil {
		t.Fatalf("open ai_tools: %v", err)
	}
	assertView("ai_tools")
	if !strings.Contains(frame.String(), "Tool Details") || !strings.Contains(frame.String(), "Harnesses") {
		t.Fatalf("hub lacks detail or harnesses\n%s", frame.String())
	}
	if focusRecord().Title() == "subsystems" {
		t.Fatal("fixture should require filtering beyond page one")
	}
	key("g")
	key("f")
	key("/")
	typeText("name")
	key("ctrl+n")
	key("space")
	key("ctrl+n")
	key("l")
	key("l")
	key("space")
	typeText("subsystems")
	key("enter")
	key("enter")
	tool := focusRecord()
	if tool.Ref().ID != "skill/subsystems" {
		t.Fatalf("wrong tool %s", tool.Ref())
	}
	key("r")
	assertView("skill_runner")
	draft := focusRecord()
	if ref, _ := draft.Field("tool").AsRef(); ref != tool.Ref() {
		t.Fatalf("draft tool = %s", ref)
	}
	if focused, _ := screen.Top().Page().FocusedRegion(); focused.Kind() != values.RegionForm {
		t.Fatal("runner did not mount the structured editor")
	}
	edit("mode", "build")
	edit("baseDir", home)
	edit("subdirs", "src, docs")
	edit("harness", "codex")
	edit("model", "demo")
	edit("prompt", "Summarize the project.")
	key("i")
	if len(launched) != 1 || launched[0].Cwd != home || launched[0].RunID != draft.Ref().ID ||
		(!strings.Contains(launched[0].Prompt, "Summarize the project.") ||
			!strings.Contains(launched[0].Prompt, "Embedded definition subsystems/references/mode-build.md")) {
		t.Fatalf("launches = %+v, notifications = %v", launched, screen.Notifications())
	}
	if got := focusRecord().Field("runStatus").DisplayText(); got != "running" {
		t.Fatalf("status after invoke = %s", got)
	}
	key("A")
	typeText("report.html")
	key("enter")
	key("tab")
	if got := focusRecord().Field("paneId").DisplayText(); got != "test-pane" {
		t.Fatalf("tracked run pane = %s", got)
	}
	key("tab")
	art := focusRecord()
	if art.Field("uri").DisplayText() != filepath.Join(home, "report.html") {
		t.Fatalf("bad attached artifact %v", art.Raw())
	}
	key("o")
	key("O")
	assertView("artifact_handlers")
	if screen.Top().Z() != 1 || focusRecord().Field("handlerId").DisplayText() != "system-html" {
		t.Fatal("handler overlay did not list the preferred method first")
	}
	key("j")
	if got := focusRecord().Field("handlerId").DisplayText(); got != "mtm-web" {
		t.Fatalf("second handler = %s", got)
	}
	key("enter")
	assertView("skill_runner")
	reportPath := filepath.Join(home, "report.html")
	if len(opens) != 2 || !slices.Equal(opens[0], []string{"open", reportPath}) ||
		!slices.Equal(opens[1], []string{"mtm-md", reportPath}) {
		t.Fatalf("handler calls: %v", opens)
	}

	screen, frame, _, err = p.Step(screen, values.CommandEvent{Command: values.Command{Verb: "app.openSkillRunner"}}, target)
	if err != nil {
		t.Fatalf("app.openSkillRunner: %v", err)
	}
	assertView("skill_runner")
	fresh := focusRecord()
	if _, hasTool := fresh.Field("tool").AsRef(); fresh.Ref() == draft.Ref() || hasTool {
		t.Fatalf("app.openSkillRunner should open a blank draft: %v", fresh.Raw())
	}
	key("down") // Tool, after Title.
	key("enter")
	assertView("ref_picker")
	key("/")
	typeText("skill/subsystems")
	key("enter")
	key("enter")
	assertView("skill_runner")
	if got, _ := focusRecord().Field("tool").AsRef(); got != tool.Ref() {
		t.Fatalf("reference picker set %v", got)
	}
}

func TestAIToolsCompareLocalAndEmbeddedSkill(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".cursor", "skills", "example")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	const header = "---\nname: example\n---\n"
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(header+"local copy\n"), 0600); err != nil {
		t.Fatal(err)
	}
	store, err := data.OpenTestDB(filepath.Join(home, "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	cfg, err := config.New("")
	if err != nil {
		t.Fatal(err)
	}
	p := newConfiguredPrototype(store, nil, cfg, aitools.New(aitools.Options{
		Home: home,
		Builtin: fstest.MapFS{
			"example/SKILL.md": {Data: []byte(header + "embedded copy\n")},
		},
	}))
	page, err := p.UI().Open(values.Route{View: "ai_tools"})
	if err != nil {
		t.Fatal(err)
	}
	_, region := page.FocusedLeaf()
	rec, _ := region.Selected()
	if rec.VariantCount() != 2 || region.Nav().Items().Len() < 1 {
		t.Fatalf("AI Tools duplicate group missing: %v", rec.Raw())
	}
	screen, _, _, err := p.Step(p.UI().Mount(page), values.KeyEvent{Key: "alt+d"},
		values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 140, Height: 44}})
	if err != nil {
		t.Fatal(err)
	}
	if screen.Top().Page().Route().View != "crossref" {
		t.Fatalf("variant compare opened %s", screen.Top().Page().Route().View)
	}
	_, region = screen.Top().Page().FocusedLeaf()
	for _, row := range region.Nav().Items().Items() {
		if row.Field("Name").DisplayText() == "contentDiff" {
			diff := row.Field("Details").DisplayText()
			if !strings.Contains(diff, "-local copy") || !strings.Contains(diff, "+embedded copy") {
				t.Fatalf("missing skill text in unified diff: %q", diff)
			}
			return
		}
	}
	t.Fatal("skill comparison omitted its content diff")
}
