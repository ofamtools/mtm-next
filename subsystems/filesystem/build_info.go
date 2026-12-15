package filesystem

import (
	"context"
	"os"
	"path/filepath"

	"ofam.dev/mtm-next/ext/exec"
	"ofam.dev/mtm-next/subsystems/values"
)

// ResolveUpgradeBinary shares target selection between About and app.upgrade.
func ResolveUpgradeBinary(requested, currentExe, homeBin string, lookPath func(string) (string, error), stat func(string) (os.FileInfo, error)) (string, bool, error) {
	return exec.ResolveUpgradeBinary(requested, currentExe, homeBin, lookPath, stat)
}

// InstalledBuild reads the same executable app.upgrade would select.
func InstalledBuild(ctx context.Context, requested, currentExe string) values.AboutBinaryInfo {
	homeBin := ""
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		homeBin = filepath.Join(home, "bin")
	}
	path, _, err := ResolveUpgradeBinary(requested, currentExe, homeBin, exec.LookPath, os.Stat)
	if err != nil {
		return values.AboutBinaryInfo{}
	}
	info, version, err := exec.ReadBuildInfo(ctx, path, "ofam.dev/mtm-next")
	if err != nil {
		return values.AboutBinaryInfo{BinaryPath: path}
	}
	return values.BinaryBuildInfo(info, version, path)
}
