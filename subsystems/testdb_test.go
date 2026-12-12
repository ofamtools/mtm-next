package subsystems_test

import (
	"fmt"
	"sync/atomic"
	"testing"

	"ofam.dev/mtm-next/data"
)

var testDBSeq atomic.Uint64

func openTestStore(t *testing.T, name string) *data.Store {
	t.Helper()
	// Named shared in-memory SQLite eliminates APFS WAL/SHM syscalls while
	// still allowing persistence tests to reopen store.DBPath() against the
	// same database handle while the test runs.
	dsn := fmt.Sprintf("file:subsystems_test_%d?mode=memory&cache=shared", testDBSeq.Add(1))
	store, err := data.Open(dsn)
	if err != nil {
		t.Fatalf("data.Open %s: %v", name, err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}
