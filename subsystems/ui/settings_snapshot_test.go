package ui

import (
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
)

func TestSettingsSnapshotSplitRatio(t *testing.T) {
	settings := mapSettings{
		"index.listWidth":    63,
		"pipelines.navWidth": 24,
	}
	snap := buildSettingsSnapshot(settings, 1, false)

	cases := []struct {
		name     string
		page     values.Page
		fallback int
		want     int
	}{
		{
			name: "explicit splitRatioSetting wins over index.listWidth",
			page: values.NewPage(values.PageSpec{
				ID:                "pipelines",
				SplitRatioSetting: "pipelines.navWidth",
				SplitRatioMax:     40,
			}),
			fallback: 55,
			want:     24,
		},
		{
			name: "explicit splitRatioSetting clamps to splitRatioMax",
			page: values.NewPage(values.PageSpec{
				ID:                "pipelines",
				SplitRatioSetting: "pipelines.navWidth",
				SplitRatioMax:     20,
			}),
			fallback: 55,
			want:     20,
		},
		{
			name: "three-pane page without splitRatioSetting keeps fallback",
			page: values.NewPage(values.PageSpec{
				ID:     "pipeline_config",
				Layout: "three-pane",
			}),
			fallback: 20,
			want:     20,
		},
		{
			name: "nav-stack page without splitRatioSetting keeps fallback",
			page: values.NewPage(values.PageSpec{
				ID:     "work",
				Layout: "nav-stack",
			}),
			fallback: 22,
			want:     22,
		},
		{
			name: "non-index default split page without splitRatioSetting keeps fallback",
			page: values.NewPage(values.PageSpec{
				ID:    "explorer",
				Route: values.Route{View: "explorer"},
			}),
			fallback: 55,
			want:     55,
		},
		{
			name: "index route split page applies index.listWidth",
			page: values.NewPage(values.PageSpec{
				ID:    "index:task",
				Route: values.Route{View: "index", Params: values.Map{"kind": "task"}},
			}),
			fallback: 55,
			want:     63,
		},
		{
			name: "classic_noun_index applies index.listWidth and honors splitRatioMax",
			page: values.NewPage(values.PageSpec{
				ID:            "classic_noun_index:task",
				Route:         values.Route{View: "classic_noun_index", Params: values.Map{"kind": "task"}},
				SplitRatioMax: 55,
			}),
			fallback: 55,
			want:     55,
		},
		{
			name: "classic_context_index applies index.listWidth",
			page: values.NewPage(values.PageSpec{
				ID:    "classic_context_index",
				Route: values.Route{View: "classic_context_index"},
			}),
			fallback: 55,
			want:     63,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := snap.splitRatio(tc.page, tc.fallback); got != tc.want {
				t.Errorf("splitRatio() = %d, want %d", got, tc.want)
			}
		})
	}
}
