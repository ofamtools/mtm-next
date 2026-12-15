package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

// sandboxMarker names the file that marks a sandbox and carries its lock.
const sandboxMarker = "mtm-next-sandbox.json"

// launchSandbox is where a trial keeps everything. root holds its data. run
// is new for every launch and holds the socket, so no launch can meet the
// daemon of another. Without a named folder both are the same one.
type launchSandbox struct {
	root, run string
	lock      *os.File
}

// openSandbox prepares dir, or only a new folder under tempRoot when dir is
// empty. A named folder stays locked until close.
func openSandbox(dir, tempRoot string) (launchSandbox, error) {
	run, err := os.MkdirTemp(tempRoot, "mtm-next-sandbox-*")
	if err != nil {
		return launchSandbox{}, err
	}
	sandbox := launchSandbox{root: run, run: run}
	if dir != "" {
		if sandbox.root, err = filepath.Abs(dir); err == nil {
			err = sandbox.checkOwner()
		}
	}
	if err == nil {
		err = sandbox.prepare()
	}
	if err != nil {
		return launchSandbox{}, errors.Join(err, sandbox.close())
	}
	return sandbox, nil
}

func (s launchSandbox) database() string  { return filepath.Join(s.root, "mtm.db") }
func (s launchSandbox) configDir() string { return filepath.Join(s.root, "config") }
func (s launchSandbox) filesDir() string  { return filepath.Join(s.root, "files") }
func (s launchSandbox) home() string      { return filepath.Join(s.root, "home") }
func (s launchSandbox) tempDir() string   { return filepath.Join(s.root, "tmp") }
func (s launchSandbox) daemonLog() string { return filepath.Join(s.root, "daemon.log") }
func (s launchSandbox) socket() string    { return filepath.Join(s.run, "mtm.sock") }

// argv states every path, so none falls back to the user's own.
func (s launchSandbox) argv() []string {
	return []string{"--db", s.database(), "--config-dir", s.configDir(), "--socket", s.socket()}
}

// checkOwner refuses a named folder that others can change, or that holds
// anything but an earlier sandbox.
func (s launchSandbox) checkOwner() error {
	info, err := os.Stat(s.root)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("--sandbox-dir: %w", err)
	}
	if stat, ok := info.Sys().(*syscall.Stat_t); !ok || int(stat.Uid) != os.Getuid() || info.Mode().Perm()&0o022 != 0 {
		return fmt.Errorf("--sandbox-dir %s must be yours and not writable by others", s.root)
	}
	entries, err := os.ReadDir(s.root)
	if err != nil {
		return fmt.Errorf("--sandbox-dir: %w", err)
	}
	marked := slices.ContainsFunc(entries, func(entry os.DirEntry) bool { return entry.Name() == sandboxMarker })
	if len(entries) > 0 && !marked {
		return fmt.Errorf("--sandbox-dir %s holds other files; use an empty or new folder", s.root)
	}
	return nil
}

func (s *launchSandbox) prepare() error {
	if err := os.MkdirAll(s.root, 0o700); err != nil {
		return err
	}
	lock, err := os.OpenFile(filepath.Join(s.root, sandboxMarker), os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return err
	}
	s.lock = lock
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return fmt.Errorf("--sandbox-dir %s is in use by another launch", s.root)
	}
	if _, err := lock.WriteAt([]byte("{\"createdBy\": \"mtm-next launch\"}\n"), 0); err != nil {
		return err
	}
	if err := s.checkLinks(); err != nil {
		return err
	}
	for _, dir := range []string{s.configDir(), s.filesDir(), s.home(), s.tempDir()} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	// An empty .zshrc keeps zsh's new-user questions out of trial panes.
	rc, err := os.OpenFile(filepath.Join(s.home(), ".zshrc"), os.O_CREATE|os.O_WRONLY|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return err
	}
	return rc.Close()
}

// checkLinks refuses a link anywhere Matomeru keeps data, since a write would
// follow it out of the sandbox. Other links in home and tmp belong to the
// programs a trial ran.
func (s launchSandbox) checkLinks() error {
	refuse := func(path string) error {
		return fmt.Errorf("--sandbox-dir: %s is a link out of the sandbox's control; remove it", path)
	}
	err := filepath.WalkDir(s.root, func(path string, entry fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case path != s.root && entry.Type()&fs.ModeSymlink != 0:
			return refuse(path)
		case path == s.home() || path == s.tempDir():
			return fs.SkipDir
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, name := range []string{
		".config", ".config/matomeru", ".config/matomeru-next",
		".local", ".local/share", ".local/share/matomeru",
	} {
		path := filepath.Join(s.home(), name)
		if info, err := os.Lstat(path); err == nil && info.Mode()&fs.ModeSymlink != 0 {
			return refuse(path)
		}
	}
	return nil
}

// close unlocks a named folder and removes everything made for this launch.
func (s launchSandbox) close() error {
	var err error
	if s.lock != nil {
		err = s.lock.Close()
	}
	return errors.Join(err, os.RemoveAll(s.run))
}

// environ is parent without any Matomeru, TUIOS or XDG value, and with every
// location in the sandbox; XDG folders then follow HOME. MTM_NO_DAEMON stops
// the trial from starting a second daemon on the well-known MCP port.
func (s launchSandbox) environ(parent []string) []string {
	env := slices.DeleteFunc(slices.Clone(parent), func(entry string) bool {
		name, _, _ := strings.Cut(entry, "=")
		for _, prefix := range []string{"MTM_", "MTMD_", "TUIOS_", "XDG_"} {
			if strings.HasPrefix(name, prefix) {
				return true
			}
		}
		return name == "HOME" || name == "TMPDIR" || name == "ZDOTDIR"
	})
	return append(env,
		"HOME="+s.home(), "TMPDIR="+s.tempDir(),
		"MTM_SOCKET="+s.socket(), "MTM_CONFIG_DIR="+s.configDir(), "MTM_FILES_DIR="+s.filesDir(),
		"MTM_NO_DAEMON=1")
}
