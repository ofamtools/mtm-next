package filesystem

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	defaultPathStatTTL             = 3 * time.Second
	defaultPathStatCacheMaxEntries = 4096
)

type pathStatEntry struct {
	exists    bool
	isDir     bool
	size      int64
	modTime   time.Time
	checkedAt time.Time
}

// PathStatCache deduplicates os.Stat calls across PathRef values using a
// thread-safe, TTL-expiring, bounded map keyed by cleaned absolute path.
type PathStatCache struct {
	mu         sync.RWMutex
	entries    map[string]pathStatEntry
	ttl        time.Duration
	maxEntries int
	stat       func(string) (os.FileInfo, error)
	now        func() time.Time
}

var (
	defaultPathStatCacheOnce sync.Once
	defaultPathStatCache     *PathStatCache
)

// NewPathStatCache returns a PathStatCache using os.Stat and time.Now with
// the given TTL (defaulting to 3s when ttl <= 0).
func NewPathStatCache(ttl time.Duration) *PathStatCache {
	return NewPathStatCacheWith(ttl, nil, nil)
}

// NewPathStatCacheWith returns a PathStatCache with injectable stat and clock
// functions for deterministic testing. Nil functions default to os.Stat and
// time.Now; non-positive ttl defaults to 3s.
func NewPathStatCacheWith(
	ttl time.Duration,
	stat func(string) (os.FileInfo, error),
	now func() time.Time,
) *PathStatCache {
	if ttl <= 0 {
		ttl = defaultPathStatTTL
	}
	if stat == nil {
		stat = os.Stat
	}
	if now == nil {
		now = time.Now
	}
	return &PathStatCache{
		entries:    make(map[string]pathStatEntry),
		ttl:        ttl,
		maxEntries: defaultPathStatCacheMaxEntries,
		stat:       stat,
		now:        now,
	}
}

// DefaultPathStatCache returns the process-wide shared PathStatCache.
func DefaultPathStatCache() *PathStatCache {
	defaultPathStatCacheOnce.Do(func() {
		defaultPathStatCache = NewPathStatCache(defaultPathStatTTL)
	})
	return defaultPathStatCache
}

// Invalidate drops the cached stat entry for absPath so the next check re-stats.
func (c *PathStatCache) Invalidate(absPath string) {
	if c == nil || strings.TrimSpace(absPath) == "" {
		return
	}
	key := filepath.Clean(absPath)
	c.mu.Lock()
	delete(c.entries, key)
	c.mu.Unlock()
}

// Clear removes every entry from the cache.
func (c *PathStatCache) Clear() {
	if c == nil {
		return
	}
	c.mu.Lock()
	clear(c.entries)
	c.mu.Unlock()
}

func (c *PathStatCache) lookup(absPath string) pathStatEntry {
	if c == nil {
		c = DefaultPathStatCache()
	}
	if strings.TrimSpace(absPath) == "" {
		return pathStatEntry{}
	}
	key := filepath.Clean(absPath)
	now := c.now()

	c.mu.RLock()
	if entry, ok := c.entries[key]; ok && now.Sub(entry.checkedAt) < c.ttl {
		c.mu.RUnlock()
		return entry
	}
	c.mu.RUnlock()

	c.mu.Lock()
	defer c.mu.Unlock()
	now = c.now()
	if entry, ok := c.entries[key]; ok && now.Sub(entry.checkedAt) < c.ttl {
		return entry
	}

	entry := pathStatEntry{checkedAt: now}
	if info, err := c.stat(key); err == nil && info != nil {
		entry.exists = true
		entry.isDir = info.IsDir()
		entry.size = info.Size()
		entry.modTime = info.ModTime()
	}

	if _, exists := c.entries[key]; !exists && c.maxEntries > 0 && len(c.entries) >= c.maxEntries {
		c.evictLocked(now)
	}
	c.entries[key] = entry
	return entry
}

func (c *PathStatCache) evictLocked(now time.Time) {
	for k, e := range c.entries {
		if now.Sub(e.checkedAt) >= c.ttl {
			delete(c.entries, k)
		}
	}
	if len(c.entries) < c.maxEntries {
		return
	}
	var oldestKey string
	var oldestTime time.Time
	first := true
	for k, e := range c.entries {
		if first || e.checkedAt.Before(oldestTime) {
			oldestKey = k
			oldestTime = e.checkedAt
			first = false
		}
	}
	if !first {
		delete(c.entries, oldestKey)
	}
}

// PathRef is a sealed, lazy value object representing a local filesystem path
// anchored to a baseDir. Construction performs zero disk I/O; existence and
// file/directory checks are lazily resolved through a shared PathStatCache.
type PathRef struct {
	raw      string
	baseDir  string
	mu       sync.Mutex
	absPath  string
	relPath  string
	resolved bool
	cache    *PathStatCache
}

// NewPathRef constructs a lazy PathRef backed by DefaultPathStatCache.
// Construction performs zero disk I/O.
func NewPathRef(raw, baseDir string) *PathRef {
	return NewPathRefWithCache(raw, baseDir, DefaultPathStatCache())
}

// NewPathRefWithCache constructs a lazy PathRef backed by cache (falling back
// to DefaultPathStatCache when cache is nil). Construction performs zero disk I/O.
func NewPathRefWithCache(raw, baseDir string, cache *PathStatCache) *PathRef {
	if cache == nil {
		cache = DefaultPathStatCache()
	}
	return &PathRef{
		raw:     raw,
		baseDir: baseDir,
		cache:   cache,
	}
}

// Path returns the raw captured path string.
func (p *PathRef) Path() string {
	if p == nil {
		return ""
	}
	return p.raw
}

// BaseDir returns the anchor base directory / cwd captured with the path.
func (p *PathRef) BaseDir() string {
	if p == nil {
		return ""
	}
	return p.baseDir
}

// AbsPath returns the cleaned absolute path, lazily joining BaseDir() for
// relative paths and expanding leading "~/" when the user's home directory is known.
func (p *PathRef) AbsPath() string {
	if p == nil {
		return ""
	}
	p.mu.Lock()
	p.resolveLocked()
	abs := p.absPath
	p.mu.Unlock()
	return abs
}

// RelPath returns the path relative to BaseDir() when resolvable, else Path().
func (p *PathRef) RelPath() string {
	if p == nil {
		return ""
	}
	p.mu.Lock()
	p.resolveLocked()
	rel := p.relPath
	p.mu.Unlock()
	return rel
}

// Dir returns a PathRef for the parent directory, sharing the same BaseDir and
// PathStatCache so file paths seamlessly delegate directory actions.
func (p *PathRef) Dir() *PathRef {
	if p == nil {
		return NewPathRefWithCache("", "", DefaultPathStatCache())
	}
	if strings.TrimSpace(p.raw) == "" {
		return NewPathRefWithCache("", p.baseDir, p.cache)
	}
	parentAbs := filepath.Dir(p.AbsPath())
	return NewPathRefWithCache(parentAbs, p.baseDir, p.cache)
}

// Broken reports whether the path is empty or does not exist on disk.
func (p *PathRef) Broken() bool {
	if p == nil || strings.TrimSpace(p.raw) == "" {
		return true
	}
	return !p.statEntry().exists
}

// Exists reports whether the path exists on disk.
func (p *PathRef) Exists() bool {
	return !p.Broken()
}

// IsDir reports whether the path exists and is a directory, resolved from the
// same single cached stat entry as Exists and Broken.
func (p *PathRef) IsDir() bool {
	if p == nil || strings.TrimSpace(p.raw) == "" {
		return false
	}
	entry := p.statEntry()
	return entry.exists && entry.isDir
}

// IsFile reports whether the path exists and is not a directory.
func (p *PathRef) IsFile() bool {
	if p == nil || strings.TrimSpace(p.raw) == "" {
		return false
	}
	entry := p.statEntry()
	return entry.exists && !entry.isDir
}

// Refresh invalidates this path's cached stat entry so the next check re-stats.
func (p *PathRef) Refresh() {
	if p == nil || strings.TrimSpace(p.raw) == "" {
		return
	}
	abs := p.AbsPath()
	if abs == "" {
		return
	}
	cache := p.cache
	if cache == nil {
		cache = DefaultPathStatCache()
	}
	cache.Invalidate(abs)
}

func (p *PathRef) statEntry() pathStatEntry {
	abs := p.AbsPath()
	if abs == "" {
		return pathStatEntry{}
	}
	cache := p.cache
	if cache == nil {
		cache = DefaultPathStatCache()
	}
	return cache.lookup(abs)
}

func (p *PathRef) resolveLocked() {
	if p.resolved {
		return
	}
	raw := strings.TrimSpace(p.raw)
	if raw == "" {
		p.absPath = ""
		p.relPath = ""
		p.resolved = true
		return
	}

	expanded := expandUserHome(raw)
	base := cleanBaseDir(p.baseDir)

	var abs string
	switch {
	case filepath.IsAbs(expanded):
		abs = filepath.Clean(expanded)
	case base != "":
		abs = filepath.Clean(filepath.Join(base, expanded))
	default:
		if computed, err := filepath.Abs(expanded); err == nil {
			abs = filepath.Clean(computed)
		} else {
			abs = filepath.Clean(expanded)
		}
	}

	rel := p.raw
	if base != "" && abs != "" {
		if r, err := filepath.Rel(base, abs); err == nil {
			rel = r
		}
	}

	p.absPath = abs
	p.relPath = rel
	p.resolved = true
}

func expandUserHome(path string) string {
	if path == "~" {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			return home
		}
		return path
	}
	if after, ok := strings.CutPrefix(path, "~/"); ok {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			return filepath.Join(home, filepath.FromSlash(after))
		}
	}
	return filepath.FromSlash(path)
}

func cleanBaseDir(baseDir string) string {
	trimmed := strings.TrimSpace(baseDir)
	if trimmed == "" {
		return ""
	}
	expanded := expandUserHome(trimmed)
	if !filepath.IsAbs(expanded) {
		if abs, err := filepath.Abs(expanded); err == nil {
			return filepath.Clean(abs)
		}
	}
	return filepath.Clean(expanded)
}

// RemotePath is a sealed value object representing a path on a remote
// authority (e.g. ssh host, container, remote URI). It never calls local
// os.Stat, never touches PathStatCache, and never falsely marks a remote path
// broken due to a local disk miss.
type RemotePath struct {
	raw       string
	authority string
	verified  bool
	valid     bool
}

// NewRemotePath constructs an unverified RemotePath for raw at authority.
func NewRemotePath(raw, authority string) RemotePath {
	return RemotePath{
		raw:       raw,
		authority: authority,
	}
}

// Path returns the raw remote path.
func (r RemotePath) Path() string { return r.raw }

// Authority returns the remote host/container/authority identifier.
func (r RemotePath) Authority() string { return r.authority }

// Verified reports whether an external authority has verified this remote path.
func (r RemotePath) Verified() bool { return r.verified }

// Valid reports the external verification result (false until Verified is true).
func (r RemotePath) Valid() bool { return r.valid }

// WithVerification returns a copy marked as externally verified with validity valid.
func (r RemotePath) WithVerification(valid bool) RemotePath {
	r.verified = true
	r.valid = valid
	return r
}
