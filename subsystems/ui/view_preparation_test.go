package ui

import (
	"ofam.dev/mtm-next/subsystems/values"
	"testing"
)

func TestRetiredViewFallbackUsesAvailableContent(t *testing.T) {
	graph, views, _, _ := setup(t)
	if _, ok := views.Lookup("removed-custom-view"); ok {
		t.Fatal("retired view remains registered")
	}
	set, err := graph.Query(values.QuerySpec{Kind: "task"})
	if err != nil {
		t.Fatal(err)
	}
	nav := values.NewNav("Tasks", set)
	rec := load(t, graph, "task", "t1")
	// "rich" was retired in #104 and is now the outline's rich view.
	for _, key := range []string{"removed-custom-view"} {
		for _, tc := range []struct {
			name, want string
			input      values.ViewInput
		}{
			{"collection", "cards", values.ViewInput{Nav: &nav}},
			{"record", "show", values.ViewInput{Record: &rec}},
		} {
			t.Run(key+"/"+tc.name, func(t *testing.T) {
				got, err := views.Build(key, tc.input)
				if err != nil {
					t.Fatal(err)
				}
				want, err := views.Build(tc.want, tc.input)
				if err != nil {
					t.Fatal(err)
				}
				if got.ID != want.ID || got.Kind != want.Kind {
					t.Fatalf("fallback = (%q, %v), want %s (%q, %v)", got.ID, got.Kind, tc.want, want.ID, want.Kind)
				}
			})
		}
	}
}

func TestRichRemovedFromEmbeddedPages(t *testing.T) {
	for _, name := range []string{"rich", "classic_rich_view"} {
		_, found, err := EmbeddedPages().PageConfig(name)
		if err != nil || found {
			t.Fatalf("retired page %s: found=%v err=%v", name, found, err)
		}
	}
	for _, name := range []string{"pane-context", "pane-turns", "pane-jobs", "pane-artifacts", "project-live", "oncall_actions", "work", "classic_work", "links", "agent_profiles"} {
		cfg, found, err := EmbeddedPages().PageConfig(name)
		if err != nil || !found {
			t.Fatalf("page %s: found=%v err=%v", name, found, err)
		}
		for _, region := range cfg.Regions {
			if region.ViewKey == "rich" {
				t.Errorf("%s defaults to retired view", name)
			}
			for _, key := range region.ViewKeys {
				if key == "rich" {
					t.Errorf("%s offers retired view", name)
				}
			}
		}
	}
}
