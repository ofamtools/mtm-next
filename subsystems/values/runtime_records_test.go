package values

import "testing"

func TestRuntimeRecordIdentityFollowsExplicitPatch(t *testing.T) {
	ref := Ref{Kind: "verb", ID: "scoped/command"}
	row := NewRecord(ref, Schema{}, Map{"id": "command", "recordKind": "raw-verb"}, nil, nil)
	for _, tc := range []struct {
		name  string
		patch Map
		want  Ref
	}{
		{"id", Map{"id": "new-id"}, Ref{Kind: ref.Kind, ID: "new-id"}},
		{"kind", Map{"recordKind": "binding"}, Ref{Kind: "binding", ID: ref.ID}},
		{"empty strings", Map{"id": "", "recordKind": ""}, Ref{}},
		{"nil values", Map{"id": nil, "recordKind": nil}, ref},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := row.patchRuntime(tc.patch).Ref(); got != tc.want {
				t.Fatalf("patched ref = %s, want %s", got, tc.want)
			}
		})
	}
}
