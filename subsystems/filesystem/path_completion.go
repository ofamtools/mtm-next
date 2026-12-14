package filesystem

import (
	"os"
	"path/filepath"
	"strings"
)

// CompletePaths lists matches in the directory named by a partially typed path.
// Returned paths preserve the typed directory prefix and append a slash for dirs.
func (f *Filesystem) CompletePaths(query string) []string {
	return completePaths(f.CurrentDir(), query)
}

func completePaths(dir, query string) []string {
	prefix, partial := "", query
	if split := strings.LastIndexByte(query, '/'); split >= 0 {
		prefix, partial = query[:split+1], query[split+1:]
		target := prefix
		if afterHome, ok := strings.CutPrefix(target, "~/"); ok {
			home, err := os.UserHomeDir()
			if err != nil {
				return nil
			}
			target = filepath.Join(home, afterHome)
		}
		if filepath.IsAbs(target) {
			dir = target
		} else {
			dir = filepath.Join(dir, target)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var paths []string
	for _, entry := range entries {
		if !strings.HasPrefix(strings.ToLower(entry.Name()), strings.ToLower(partial)) {
			continue
		}
		if strings.HasPrefix(entry.Name(), ".") && !strings.HasPrefix(partial, ".") {
			continue
		}
		path := prefix + entry.Name()
		if entry.IsDir() {
			path += "/"
		}
		paths = append(paths, path)
		if len(paths) == 12 {
			break
		}
	}
	return paths
}
