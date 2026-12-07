package subsystems_test

import (
	"path/filepath"
	"testing"

	"ofam.dev/mtm-next/data"
)

func openTestStore(t *testing.T, name string) *data.Store {
	t.Helper()
	store, err := data.OpenTestDB(filepath.Join(t.TempDir(), name))
	if err != nil {
		t.Fatalf("data.OpenTestDB %s: %v", name, err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}
