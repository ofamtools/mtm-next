package config_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/config"
	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/values"
)

var twelveCommonNouns = []string{
	"task", "pane", "lane", "document", "note", "question",
	"turn", "setting", "context", "pr", "worktree", "ui.page",
}

func TestTwelveCommonNounsPresentationsAndRealSchemaFields(t *testing.T) {
	t.Parallel()

	presentations, err := config.LoadNounPresentations("")
	if err != nil {
		t.Fatalf("LoadNounPresentations: %v", err)
	}
	cfg, err := config.New("")
	if err != nil {
		t.Fatalf("config.New: %v", err)
	}
	store, err := records.OpenStore(":memory:")
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	recs := records.New(store)
	reader := cfg.Over(recs.Reader())

	validSectionKinds := []string{"prose", "card-grid", "badges", "relation-graph"}
	universal := map[string]bool{}
	for _, name := range data.UniversalFieldNames() {
		universal[name] = true
	}

	for _, kind := range twelveCommonNouns {
		t.Run(kind, func(t *testing.T) {
			pres, ok := presentations[kind]
			if !ok || pres == nil {
				t.Fatalf("missing NounPresentation for %q", kind)
			}
			if pres.Card.Icon == "" {
				t.Errorf("%s: Card.Icon is empty", kind)
			}
			if pres.Card.AccentTone == "" {
				t.Errorf("%s: Card.AccentTone is empty", kind)
			}
			if pres.Show.Hero.TitleField == "" {
				t.Errorf("%s: Show.Hero.TitleField is empty", kind)
			}
			if len(pres.Show.Sections) == 0 {
				t.Errorf("%s: Show.Sections is empty", kind)
			}

			schema, found := reader.Schema(kind)
			if !found {
				t.Fatalf("reader.Schema(%q) not found", kind)
			}
			if schema.Presentation == nil {
				t.Fatalf("reader.Schema(%q) did not attach NounPresentation", kind)
			}
			if schema.Presentation.Card.Icon != pres.Card.Icon {
				t.Errorf("%s: attached icon = %q, want %q", kind, schema.Presentation.Card.Icon, pres.Card.Icon)
			}

			knownFields := map[string]bool{}
			for _, f := range schema.Fields {
				knownFields[f.Name] = true
			}
			if !cfg.Owns(kind) {
				for name := range universal {
					knownFields[name] = true
				}
			}

			checkField := func(context, name string) {
				if name == "" {
					return
				}
				if !knownFields[name] {
					t.Errorf("%s: %s references unknown field %q", kind, context, name)
				}
			}

			for _, f := range pres.Card.EyebrowFields {
				checkField("card.eyebrowFields", f)
			}
			checkField("card.subtitleField", pres.Card.SubtitleField)
			checkField("card.previewField", pres.Card.PreviewField)
			for _, f := range pres.Card.MetaFields {
				checkField("card.metaFields", f)
			}
			for _, f := range pres.Card.ToggleFields {
				checkField("card.toggleFields", f)
			}
			checkField("show.hero.titleField", pres.Show.Hero.TitleField)
			for _, f := range pres.Show.Hero.SubtitleFields {
				checkField("show.hero.subtitleFields", f)
			}
			for _, f := range pres.Show.Hero.BadgeFields {
				checkField("show.hero.badgeFields", f)
			}
			for _, f := range pres.Show.Hero.ToggleFields {
				checkField("show.hero.toggleFields", f)
			}
			for _, sec := range pres.Show.Sections {
				if sec.ID == "" || sec.Title == "" {
					t.Errorf("%s: section missing id or title: %+v", kind, sec)
				}
				if !slices.Contains(validSectionKinds, sec.Kind) {
					t.Errorf("%s: section %q has invalid kind %q", kind, sec.ID, sec.Kind)
				}
				for _, f := range sec.Fields {
					checkField("show.sections["+sec.ID+"].fields", f)
				}
			}
		})
	}
}

func TestNounPresentationsUserOverrideAndRecordAttachment(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	override := `{
  "task": {
    "card": {
      "icon": "★",
      "accentTone": "warning",
      "eyebrowFields": ["priority", "workStatus"],
      "previewField": "description"
    },
    "show": {
      "hero": { "titleField": "title" },
      "sections": [{ "id": "body", "title": "Body", "kind": "prose", "fields": ["description"] }]
    }
  },
  "custom.widget": {
    "card": {
      "icon": "❖",
      "accentTone": "success",
      "eyebrowFields": ["state"]
    }
  }
}`
	if err := os.WriteFile(filepath.Join(dir, "noun_presentations.json"), []byte(override), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, err := config.New(dir)
	if err != nil {
		t.Fatalf("config.New: %v", err)
	}
	store, err := records.OpenStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	recs := records.New(store)
	reader := cfg.Over(recs.Reader())

	// Built-in override applies uniformly to records-backed schemas AND loaded records.
	created, err := recs.Create("task", values.Map{"title": "Overridden task", "workStatus": "active"})
	if err != nil {
		t.Fatal(err)
	}
	if created.Schema().Presentation == nil || created.Schema().Presentation.Card.Icon != "★" {
		t.Fatalf("created task presentation = %+v, want overridden ★", created.Schema().Presentation)
	}
	loaded, err := reader.Load(created.Ref())
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Schema().Presentation == nil || loaded.Schema().Presentation.Card.AccentTone != "warning" {
		t.Fatalf("loaded task presentation = %+v, want warning", loaded.Schema().Presentation)
	}

	// Config-backed setting record also carries its presentation.
	setting, err := cfg.Load(values.Ref{Kind: "setting", ID: "theme"})
	if err != nil {
		t.Fatal(err)
	}
	if setting.Schema().Presentation == nil || setting.Schema().Presentation.Card.Icon != "⚙" {
		t.Fatalf("setting presentation = %+v, want ⚙", setting.Schema().Presentation)
	}

	// Custom / extension noun uses the exact same mechanism.
	custom := cfg.Presentation("custom.widget")
	if custom == nil || custom.Card.Icon != "❖" || custom.Card.AccentTone != "success" {
		t.Fatalf("custom.widget presentation = %+v, want ❖ / success", custom)
	}
}

func TestNoGoKindSwitchesInPresentationAndCardCode(t *testing.T) {
	t.Parallel()

	files := []string{
		"presentations.go",
		filepath.Join("..", "ui", "cards.go"),
		filepath.Join("..", "ui", "collection_styles.go"),
	}
	fset := token.NewFileSet()
	for _, path := range files {
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			sw, ok := n.(*ast.SwitchStmt)
			if !ok || sw.Tag == nil {
				return true
			}
			call, ok := sw.Tag.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if ok && sel.Sel.Name == "Kind" {
				t.Errorf("%s:%d switches on .Kind(); noun presentations must stay 100%% declarative", path, fset.Position(sw.Pos()).Line)
			}
			return true
		})
	}
}
