package daemon

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"ofam.dev/mtm-next/data"
)

// The daemon reports how it selected the database so an implicit terminal
// startup can respect explicit daemon flags and session-only switches.
const (
	DBResolved = "resolved"
	DBExplicit = "explicit"
	DBSession  = "session"
)

// databaseSwitchArgs keeps the current sockets and other daemon flags while
// changing only database selection for the PTY-preserving exec handoff.
func (s *Server) databaseSwitchArgs(args []string, req Request) ([]string, error) {
	if s.cfg.Store == nil || s.cfg.Store.DBPath() != req.ExpectedDB || s.cfg.ConfigDir != req.ConfigDir {
		return nil, errors.New("daemon database or config directory changed before switch")
	}
	if len(args) < 2 || args[0] != "daemon" || args[1] != "serve" {
		return nil, errors.New("daemon database switching requires a daemon serve process")
	}
	if !filepath.IsAbs(req.DBPath) {
		return nil, errors.New("daemon database switch requires an absolute file path")
	}
	if info, err := os.Stat(req.DBPath); err != nil || !info.Mode().IsRegular() {
		return nil, fmt.Errorf("daemon database switch: %q is not an existing database file", req.DBPath)
	}
	store, err := data.Open(req.DBPath)
	if err != nil {
		return nil, err
	}
	if err := store.Close(); err != nil {
		return nil, err
	}
	selection := "--session-db"
	if s.cfg.DBSelection == DBExplicit {
		selection = "--db"
	}
	return replaceDatabaseArgs(args, selection, req.DBPath), nil
}

func replaceDatabaseArgs(args []string, selection, path string) []string {
	out := append([]string{}, args[:2]...)
	for i := 2; i < len(args); i++ {
		switch key, _, inline := strings.Cut(args[i], "="); key {
		case "-db", "--db", "-session-db", "--session-db":
			if !inline {
				i++
			}
		case "-live", "--live", "-snapshot", "--snapshot", "-demo", "--demo":
		default:
			out = append(out, args[i])
		}
	}
	return append(out, selection+"="+path)
}
