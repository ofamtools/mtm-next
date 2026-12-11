package values

import "testing"

func TestRouteKeyScalarParams(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		params Map
		want   string
	}{
		{"kind only", Map{"kind": "lane"}, "index:lane"},
		{"empty", nil, "index"},
		{"without kind", Map{"title": "Tasks"}, "index?title=Tasks"},
		{"sorted scalars", Map{"kind": "lane", "title": "Tasks", "children": true, "count": 2, "ratio": 1.5}, "index:lane?children=true&count=2&ratio=1.5&title=Tasks"},
		{"complex excluded", Map{"kind": "lane", "map": Map{"a": 1}, "slice": []string{"a"}, "struct": Ref{Kind: "task", ID: "a"}, "nil": nil}, "index:lane"},
		{"escaped delimiters", Map{"kind": "lane", "a&b": "c=d&title=Tasks"}, "index:lane?a%26b=c%3Dd%26title%3DTasks"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for range 20 {
				if got := (Route{View: "index", Params: tc.params}).Key(); got != tc.want {
					t.Fatalf("key = %q, want %q", got, tc.want)
				}
			}
		})
	}
	for _, pair := range [][2]any{{"Panes", "Subpanes"}, {false, true}, {1, 2}, {1.5, 2.5}} {
		first := Route{View: "index", Params: Map{"kind": "lane", "value": pair[0]}}
		second := Route{View: "index", Params: Map{"kind": "lane", "value": pair[1]}}
		if first.Key() == second.Key() {
			t.Errorf("distinct scalar params %v and %v share key %q", pair[0], pair[1], first.Key())
		}
	}
}
