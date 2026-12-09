package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"runtime"
	"runtime/debug"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
)

// Version is injected at build time by o-release via -ldflags "-X main.Version=...".
var Version = "dev"

type buildInfo struct {
	Name      string                 `json:"name"`
	Version   string                 `json:"version"`
	Commit    string                 `json:"commit,omitempty"`
	ShortSHA  string                 `json:"shortSha,omitempty"`
	Dirty     bool                   `json:"dirty,omitempty"`
	BuiltAt   string                 `json:"builtAt,omitempty"`
	GoVersion string                 `json:"goVersion"`
	Binary    string                 `json:"binary,omitempty"`
	OfamDeps  []values.ModuleVersion `json:"ofamDeps,omitempty"`
}

func currentBuildInfo() buildInfo {
	values.SetBuildVersion(Version)
	about := values.CurrentAbout()
	info := buildInfo{
		Name:      "mtm-next",
		Version:   Version,
		Commit:    about.Commit,
		ShortSHA:  about.ShortSHA,
		Dirty:     about.Dirty,
		BuiltAt:   about.BuiltAt,
		GoVersion: runtime.Version(),
		OfamDeps:  about.OfamDeps,
	}
	if exe, err := os.Executable(); err == nil {
		info.Binary = exe
	}
	if bi, ok := debug.ReadBuildInfo(); ok && info.Commit == "" {
		for _, s := range bi.Settings {
			switch s.Key {
			case "vcs.revision":
				info.Commit = s.Value
				if len(s.Value) >= 7 {
					info.ShortSHA = s.Value[:7]
				} else {
					info.ShortSHA = s.Value
				}
			case "vcs.time":
				info.BuiltAt = s.Value
			case "vcs.modified":
				info.Dirty = s.Value == "true"
			}
		}
	}
	return info
}

func printVersion(w io.Writer, compact, asJSON bool) error {
	info := currentBuildInfo()
	if asJSON {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(info)
	}
	if compact {
		_, err := fmt.Fprintf(w, "mtm-next %s\n", info.Version)
		return err
	}
	commit := info.ShortSHA
	if commit == "" {
		commit = "unknown"
	} else if info.Commit != "" && info.Commit != info.ShortSHA {
		commit = info.ShortSHA + " (" + info.Commit + ")"
	}
	if info.Dirty {
		commit += " [dirty]"
	}
	if _, err := fmt.Fprintf(w, "mtm-next %s\n", info.Version); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "commit:  %s\n", commit); err != nil {
		return err
	}
	if info.BuiltAt != "" {
		if _, err := fmt.Fprintf(w, "built:   %s\n", info.BuiltAt); err != nil {
			return err
		}
	}
	if _, err := fmt.Fprintf(w, "go:      %s\n", info.GoVersion); err != nil {
		return err
	}
	if info.Binary != "" {
		if _, err := fmt.Fprintf(w, "binary:  %s\n", info.Binary); err != nil {
			return err
		}
	}
	for _, dep := range info.OfamDeps {
		if _, err := fmt.Fprintf(w, "dep:     %s %s\n", dep.Path, dep.Version); err != nil {
			return err
		}
	}
	return nil
}

func isVersionSubcommand(args []string) (ok, asJSON bool) {
	if len(args) == 0 || args[0] != "version" {
		return false, false
	}
	for _, a := range args[1:] {
		if a == "--json" || a == "-json" {
			asJSON = true
		} else if !strings.HasPrefix(a, "-") {
			return false, false
		}
	}
	return true, asJSON
}
