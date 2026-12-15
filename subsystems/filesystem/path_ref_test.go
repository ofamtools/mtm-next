package filesystem_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"ofam.dev/mtm-next/subsystems/filesystem"
)

type stubFileInfo struct {
	name    string
	size    int64
	isDir   bool
	modTime time.Time
}

func (s stubFileInfo) Name() string       { return s.name }
func (s stubFileInfo) Size() int64        { return s.size }
func (s stubFileInfo) ModTime() time.Time { return s.modTime }
func (s stubFileInfo) IsDir() bool        { return s.isDir }
func (s stubFileInfo) Sys() any           { return nil }
func (s stubFileInfo) Mode() fs.FileMode {
	if s.isDir {
		return fs.ModeDir | 0o755
	}
	return 0o644
}

func TestPathRefZeroStatOnConstruction(t *testing.T) {
	var calls atomic.Int64
	cache := filesystem.NewPathStatCacheWith(
		3*time.Second,
		func(string) (os.FileInfo, error) {
			calls.Add(1)
			return stubFileInfo{name: "file.go", size: 42}, nil
		},
		func() time.Time { return time.Unix(1_700_000_000, 0) },
	)

	base := "/Users/unixsuperhero/proj/mtm-next"
	refs := make([]*filesystem.PathRef, 0, 100)
	for i := range 100 {
		raw := "subsystems/filesystem/path_ref.go"
		if i%3 == 0 {
			raw = filepath.Join(base, "README.md")
		} else if i%5 == 0 {
			raw = "~/notes/todo.md"
		}
		ref := filesystem.NewPathRefWithCache(raw, base, cache)
		_ = ref.Path()
		_ = ref.BaseDir()
		_ = ref.AbsPath()
		_ = ref.RelPath()
		_ = ref.Dir()
		refs = append(refs, ref)
	}

	if got := calls.Load(); got != 0 {
		t.Fatalf("constructing and resolving 100 PathRefs triggered %d stat calls, want 0", got)
	}
	if len(refs) != 100 {
		t.Fatalf("created %d PathRefs, want 100", len(refs))
	}
}

func TestPathStatCacheDeduplicatesAndExpires(t *testing.T) {
	var calls atomic.Int64
	var mu sync.Mutex
	currentTime := time.Unix(1_700_000_000, 0)
	now := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return currentTime
	}
	advance := func(d time.Duration) {
		mu.Lock()
		currentTime = currentTime.Add(d)
		mu.Unlock()
	}

	target := "/Users/unixsuperhero/proj/mtm-next"
	cache := filesystem.NewPathStatCacheWith(
		3*time.Second,
		func(p string) (os.FileInfo, error) {
			calls.Add(1)
			if p == target {
				return stubFileInfo{name: "mtm-next", isDir: true, modTime: now()}, nil
			}
			return nil, os.ErrNotExist
		},
		now,
	)

	refs := make([]*filesystem.PathRef, 80)
	for i := range refs {
		switch i % 3 {
		case 0:
			refs[i] = filesystem.NewPathRefWithCache(target, target, cache)
		case 1:
			refs[i] = filesystem.NewPathRefWithCache(".", target, cache)
		default:
			refs[i] = filesystem.NewPathRefWithCache("sub/..", target, cache)
		}
	}

	for i, ref := range refs {
		if !ref.Exists() || ref.Broken() || !ref.IsDir() || ref.IsFile() {
			t.Fatalf("ref[%d] (%q) = exists:%v broken:%v isDir:%v isFile:%v, want existing dir",
				i, ref.Path(), ref.Exists(), ref.Broken(), ref.IsDir(), ref.IsFile())
		}
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("80 PathRefs to the same path triggered %d stat calls, want exactly 1", got)
	}

	// Within TTL (2s < 3s): still served from cache.
	advance(2 * time.Second)
	if !refs[0].Exists() || !refs[79].IsDir() {
		t.Fatalf("expected cached dir within TTL")
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("within TTL stat calls = %d, want 1", got)
	}

	// Past TTL (4s >= 3s): re-stats once.
	advance(2 * time.Second)
	if !refs[10].Exists() || !refs[20].IsDir() {
		t.Fatalf("expected re-statted dir after TTL expiry")
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("after TTL expiry stat calls = %d, want 2", got)
	}

	// Refresh on one PathRef invalidates shared cache entry for all PathRefs to that path.
	refs[0].Refresh()
	if !refs[1].Exists() {
		t.Fatalf("expected Exists after Refresh")
	}
	if got := calls.Load(); got != 3 {
		t.Fatalf("after Refresh stat calls = %d, want 3", got)
	}

	// Direct cache Invalidate triggers a fresh stat.
	cache.Invalidate(target)
	if !refs[2].IsDir() {
		t.Fatalf("expected IsDir after Invalidate")
	}
	if got := calls.Load(); got != 4 {
		t.Fatalf("after Invalidate stat calls = %d, want 4", got)
	}

	// Clear triggers a fresh stat.
	cache.Clear()
	if refs[3].Broken() {
		t.Fatalf("expected !Broken after Clear")
	}
	if got := calls.Load(); got != 5 {
		t.Fatalf("after Clear stat calls = %d, want 5", got)
	}
}

func TestPathStatCacheConcurrentDeduplication(t *testing.T) {
	var calls atomic.Int64
	target := "/virtual/shared/repo/main.go"
	cache := filesystem.NewPathStatCacheWith(
		3*time.Second,
		func(string) (os.FileInfo, error) {
			calls.Add(1)
			return stubFileInfo{name: "main.go", size: 128, isDir: false}, nil
		},
		func() time.Time { return time.Unix(1_700_000_000, 0) },
	)

	const workers = 32
	var wg sync.WaitGroup
	start := make(chan struct{})
	for range workers {
		ref := filesystem.NewPathRefWithCache("main.go", "/virtual/shared/repo", cache)
		wg.Add(1)
		go func(r *filesystem.PathRef) {
			defer wg.Done()
			<-start
			if !r.Exists() || r.Broken() || r.IsDir() || !r.IsFile() {
				t.Errorf("unexpected file state for %s", r.AbsPath())
			}
			if r.AbsPath() != target || r.RelPath() != "main.go" {
				t.Errorf("abs=%q rel=%q", r.AbsPath(), r.RelPath())
			}
		}(ref)
	}
	close(start)
	wg.Wait()

	if got := calls.Load(); got != 1 {
		t.Fatalf("concurrent stat calls = %d, want 1", got)
	}
}

func TestPathRefAccessorsAndDirDelegation(t *testing.T) {
	base := t.TempDir()
	filePath := filepath.Join(base, "sub", "deep", "notes.md")
	if err := os.MkdirAll(filepath.Dir(filePath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filePath, []byte("# notes\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var calls atomic.Int64
	cache := filesystem.NewPathStatCacheWith(
		3*time.Second,
		func(p string) (os.FileInfo, error) {
			calls.Add(1)
			return os.Stat(p)
		},
		time.Now,
	)

	// Existing file via relative path.
	fileRef := filesystem.NewPathRefWithCache("sub/deep/notes.md", base, cache)
	if fileRef.Path() != "sub/deep/notes.md" {
		t.Errorf("Path() = %q, want sub/deep/notes.md", fileRef.Path())
	}
	if fileRef.BaseDir() != base {
		t.Errorf("BaseDir() = %q, want %q", fileRef.BaseDir(), base)
	}
	if fileRef.AbsPath() != filePath {
		t.Errorf("AbsPath() = %q, want %q", fileRef.AbsPath(), filePath)
	}
	wantRel := filepath.Join("sub", "deep", "notes.md")
	if fileRef.RelPath() != wantRel {
		t.Errorf("RelPath() = %q, want %q", fileRef.RelPath(), wantRel)
	}
	if !fileRef.Exists() || fileRef.Broken() || fileRef.IsDir() || !fileRef.IsFile() {
		t.Fatalf("existing file state = exists:%v broken:%v isDir:%v isFile:%v",
			fileRef.Exists(), fileRef.Broken(), fileRef.IsDir(), fileRef.IsFile())
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("file Exists+Broken+IsDir+IsFile made %d stat calls, want 1", got)
	}

	// Dir() delegates to parent directory sharing baseDir and cache.
	dirRef := fileRef.Dir()
	wantDirAbs := filepath.Join(base, "sub", "deep")
	wantDirRel := filepath.Join("sub", "deep")
	if dirRef.BaseDir() != base {
		t.Errorf("Dir().BaseDir() = %q, want %q", dirRef.BaseDir(), base)
	}
	if dirRef.AbsPath() != wantDirAbs {
		t.Errorf("Dir().AbsPath() = %q, want %q", dirRef.AbsPath(), wantDirAbs)
	}
	if dirRef.RelPath() != wantDirRel {
		t.Errorf("Dir().RelPath() = %q, want %q", dirRef.RelPath(), wantDirRel)
	}
	if !dirRef.Exists() || dirRef.Broken() || !dirRef.IsDir() || dirRef.IsFile() {
		t.Fatalf("existing dir state = exists:%v broken:%v isDir:%v isFile:%v",
			dirRef.Exists(), dirRef.Broken(), dirRef.IsDir(), dirRef.IsFile())
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("after Dir() check total stat calls = %d, want 2", got)
	}

	// Second PathRef to the same dir hits the shared cache without extra stat.
	sameDir := filesystem.NewPathRefWithCache("sub/deep", base, cache)
	if !sameDir.IsDir() || sameDir.Broken() {
		t.Fatalf("sameDir expected existing dir")
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("sameDir stat calls = %d, want 2 (shared cache hit)", got)
	}

	// Missing path reports Broken() == true, Exists/IsDir/IsFile == false.
	missingRef := filesystem.NewPathRefWithCache("sub/missing.txt", base, cache)
	if !missingRef.Broken() || missingRef.Exists() || missingRef.IsDir() || missingRef.IsFile() {
		t.Fatalf("missing file state = exists:%v broken:%v isDir:%v isFile:%v",
			missingRef.Exists(), missingRef.Broken(), missingRef.IsDir(), missingRef.IsFile())
	}
	if got := calls.Load(); got != 3 {
		t.Fatalf("missing file stat calls = %d, want 3", got)
	}

	// Empty path is immediately Broken without touching os.Stat.
	emptyRef := filesystem.NewPathRefWithCache("", base, cache)
	if !emptyRef.Broken() || emptyRef.Exists() || emptyRef.IsDir() || emptyRef.IsFile() {
		t.Fatalf("empty PathRef state = exists:%v broken:%v isDir:%v isFile:%v",
			emptyRef.Exists(), emptyRef.Broken(), emptyRef.IsDir(), emptyRef.IsFile())
	}
	if emptyRef.AbsPath() != "" || emptyRef.RelPath() != "" {
		t.Errorf("empty PathRef abs=%q rel=%q, want empty", emptyRef.AbsPath(), emptyRef.RelPath())
	}
	if got := calls.Load(); got != 3 {
		t.Fatalf("empty PathRef triggered extra stat: calls=%d, want 3", got)
	}

	// RelPath falls back to Path() when baseDir is empty.
	noBase := filesystem.NewPathRefWithCache("/tmp/example/file.txt", "", cache)
	if noBase.RelPath() != "/tmp/example/file.txt" {
		t.Errorf("RelPath without baseDir = %q, want raw path", noBase.RelPath())
	}

	// Home expansion for "~/..." paths.
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		homeRef := filesystem.NewPathRefWithCache("~/docs/spec.md", base, cache)
		wantHomeAbs := filepath.Join(home, "docs", "spec.md")
		if homeRef.AbsPath() != wantHomeAbs {
			t.Errorf("home AbsPath() = %q, want %q", homeRef.AbsPath(), wantHomeAbs)
		}
	}

	// Process-wide DefaultPathStatCache returns a stable singleton.
	if def := filesystem.DefaultPathStatCache(); def == nil || def != filesystem.DefaultPathStatCache() {
		t.Fatalf("DefaultPathStatCache() did not return a stable non-nil singleton")
	}
	defaultRef := filesystem.NewPathRef("sub/deep/notes.md", base)
	if !defaultRef.IsFile() || defaultRef.Broken() {
		t.Fatalf("NewPathRef with DefaultPathStatCache failed on real file")
	}
}

func TestRemotePathNeverStatsLocalDisk(t *testing.T) {
	remote := filesystem.NewRemotePath("/nonexistent/remote/service/config.yaml", "ssh://prod-eu-1")
	if remote.Path() != "/nonexistent/remote/service/config.yaml" {
		t.Errorf("Path() = %q", remote.Path())
	}
	if remote.Authority() != "ssh://prod-eu-1" {
		t.Errorf("Authority() = %q", remote.Authority())
	}
	if remote.Verified() {
		t.Errorf("new RemotePath must start unverified")
	}
	if remote.Valid() {
		t.Errorf("unverified RemotePath must report Valid() == false")
	}

	verified := remote.WithVerification(true)
	if !verified.Verified() || !verified.Valid() {
		t.Errorf("WithVerification(true) = verified:%v valid:%v, want true/true", verified.Verified(), verified.Valid())
	}
	if remote.Verified() || remote.Valid() {
		t.Errorf("WithVerification mutated original RemotePath value")
	}

	invalid := verified.WithVerification(false)
	if !invalid.Verified() || invalid.Valid() {
		t.Errorf("WithVerification(false) = verified:%v valid:%v, want true/false", invalid.Verified(), invalid.Valid())
	}
	if invalid.Path() != remote.Path() || invalid.Authority() != remote.Authority() {
		t.Errorf("WithVerification altered path/authority: %+v", invalid)
	}
}
