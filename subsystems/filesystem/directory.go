package filesystem

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// CD changes the browsing directory. Relative paths start at CurrentDir.
func (f *Filesystem) CD(relOrAbs string) error { return f.engine.CD(relOrAbs) }

// ParentDir navigates to the directory containing CurrentDir.
func (f *Filesystem) ParentDir() error { return f.engine.CD("..") }

// RootDir returns to the filesystem's starting directory.
func (f *Filesystem) RootDir() error { return f.engine.CD(f.Root()) }

// HomeDir navigates to the user's home directory.
func (f *Filesystem) HomeDir() error { return f.engine.HomeDir() }

// ToggleHidden toggles the inclusion of dotfiles in directory queries.
func (f *Filesystem) ToggleHidden() bool { return f.engine.ToggleHidden() }

// SetRoot validates path is an existing directory, updates the root and current directory.
func (f *Filesystem) SetRoot(path string) error { return f.engine.SetRoot(path) }

// CurrentDir returns the absolute directory used by the file query.
func (f *Filesystem) CurrentDir() string { dir, _ := f.engine.directory(); return dir }

func (e *engine) CD(path string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	dir, info, err := resolveExistingDir(e.dir, path)
	if err != nil {
		return fmt.Errorf("filesystem: cd %q: %w", path, err)
	}
	if dir != e.dir {
		e.dir, e.dirStamp = dir, info.ModTime()
		e.rev++
	}
	return nil
}

func (e *engine) SetRoot(path string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	dir, info, err := resolveExistingDir(e.dir, path)
	if err != nil {
		return fmt.Errorf("filesystem: set root %q: %w", path, err)
	}
	e.root, e.dir, e.dirStamp = dir, dir, info.ModTime()
	e.rev++
	return nil
}

func resolveExistingDir(base, path string) (string, os.FileInfo, error) {
	if path == "" {
		return "", nil, fmt.Errorf("directory path is required")
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(base, filepath.FromSlash(path))
	}
	dir, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", nil, err
	}
	info, err := os.Stat(dir)
	if err != nil {
		return "", nil, err
	}
	if !info.IsDir() {
		return "", nil, fmt.Errorf("expected a directory")
	}
	return dir, info, nil
}

func (e *engine) HomeDir() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	return e.CD(home)
}

func (e *engine) ToggleHidden() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.showHidden = !e.showHidden
	e.rev++
	return e.showHidden
}

func (e *engine) directory() (string, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.dir, e.showHidden
}

// Rev grows on browsing changes and when the current directory changes on disk.
func (e *engine) Rev() int64 {
	e.mu.Lock()
	defer e.mu.Unlock()
	var stamp time.Time
	if info, err := os.Stat(e.dir); err == nil {
		stamp = info.ModTime()
	}
	if stamp != e.dirStamp {
		e.dirStamp = stamp
		e.rev++
	}
	return e.rev
}
