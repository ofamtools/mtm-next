package filesystem

import (
	"cmp"
	"context"
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"ofam.dev/mtm-next/ext/exec"
	"ofam.dev/mtm-next/ext/git"
	"ofam.dev/mtm-next/subsystems/values"
)

const (
	// TrialPrefix starts the path of every trial binary.
	TrialPrefix = "/tmp/mtm-next-qa-"

	trialCommand      = "cmd/mtm-next"
	trialRecordSuffix = ".build.json"
	worktreeReaders   = 8
)

// TrialWorktree is one git worktree as a source of trial builds. Source
// identifies the files a build would read now: HEAD plus the content of every
// changed, untracked and deleted path. Problem says why it cannot be built.
type TrialWorktree struct {
	Path, Head, Branch string
	Dirty              bool
	Source             string
	Problem            string
}

// TrialBinary is one executable trial build. Worktree and Source come from the
// record BuildTrial writes; they are empty when no record describes this exact
// file. Problem says why the file must not be run.
type TrialBinary struct {
	Build            values.AboutBinaryInfo
	Worktree, Source string
	Problem          string
}

// trialRecord ties a binary to the source it was built from. Size and
// Modified identify the file, so a replaced binary loses its record.
type trialRecord struct {
	Worktree string    `json:"worktree"`
	Source   string    `json:"source"`
	Size     int64     `json:"size"`
	Modified time.Time `json:"modified"`
}

// TrialPath is where a worktree's trial binary is built. The hash keeps
// worktrees with the same folder name apart, and apart from other trials.
func TrialPath(prefix, worktree string) string {
	name := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			return r
		}
		return '-'
	}, filepath.Base(worktree))
	sum := sha256.Sum256([]byte(worktree))
	return prefix + name + "-" + hex.EncodeToString(sum[:4])
}

// TrialWorktrees reads every worktree of dir's repository, ordered by path.
func TrialWorktrees(ctx context.Context, dir string) ([]TrialWorktree, error) {
	rows, err := git.Worktrees(ctx, dir)
	if err != nil {
		return nil, err
	}
	worktrees := make([]TrialWorktree, len(rows))
	slots := make(chan struct{}, worktreeReaders)
	var wait sync.WaitGroup
	for i, row := range rows {
		wait.Add(1)
		go func() {
			defer wait.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			if ctx.Err() == nil {
				worktrees[i] = readTrialWorktree(row)
			}
		}()
	}
	wait.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	slices.SortFunc(worktrees, func(a, b TrialWorktree) int { return cmp.Compare(a.Path, b.Path) })
	return worktrees, nil
}

func readTrialWorktree(row git.Worktree) TrialWorktree {
	worktree := TrialWorktree{Path: row.Path, Head: row.Head, Branch: row.Branch}
	if row.Missing != "" {
		worktree.Problem = row.Missing
		return worktree
	}
	if info, err := os.Stat(filepath.Join(row.Path, filepath.FromSlash(trialCommand))); err != nil || !info.IsDir() {
		worktree.Problem = "no " + trialCommand + " in this worktree"
		return worktree
	}
	changed, err := git.Status(row.Path)
	if err != nil {
		worktree.Problem = err.Error()
		return worktree
	}
	worktree.Dirty = len(changed) > 0
	if worktree.Source, err = sourceIdentity(row, changed); err != nil {
		worktree.Problem = err.Error()
	}
	return worktree
}

// sourceIdentity hashes HEAD and the working copy of each changed path. The
// index is left out: staging a file does not change what a build reads.
func sourceIdentity(row git.Worktree, changed []git.StatusEntry) (string, error) {
	var paths []string
	for _, entry := range changed {
		paths = append(paths, entry.Path)
		if entry.OrigPath != "" {
			paths = append(paths, entry.OrigPath)
		}
	}
	slices.Sort(paths)
	identity := sha256.New()
	fmt.Fprintf(identity, "%s\x00", row.Head)
	for _, path := range slices.Compact(paths) {
		content, err := pathIdentity(filepath.Join(row.Path, filepath.FromSlash(path)))
		if err != nil {
			return "", err
		}
		fmt.Fprintf(identity, "%s\x00%s\x00", path, content)
	}
	return hex.EncodeToString(identity.Sum(nil)), nil
}

func pathIdentity(path string) (string, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return "deleted", nil
	}
	if err != nil {
		return "", err
	}
	switch {
	case info.Mode()&os.ModeSymlink != 0:
		target, err := os.Readlink(path)
		return "link " + target, err
	case !info.Mode().IsRegular():
		return info.Mode().Type().String(), nil
	}
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	content := sha256.New()
	if _, err := io.Copy(content, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(content.Sum(nil)), nil
}

// TrialBinaries reads the executable files whose path starts with prefix,
// ordered by path. It never runs them.
func TrialBinaries(prefix string) ([]TrialBinary, error) {
	dir, start := filepath.Split(prefix)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var binaries []TrialBinary
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), start) {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
			continue
		}
		binary := TrialBinary{Problem: fileProblem(info)}
		build, _ := buildinfo.ReadFile(path)
		binary.Build = values.BinaryBuildInfo(build, "", path)
		if record, ok := readTrialRecord(path, info); ok {
			binary.Worktree, binary.Source = record.Worktree, record.Source
		}
		binaries = append(binaries, binary)
	}
	return binaries, nil
}

// fileProblem reports why a file in a shared folder cannot be trusted.
func fileProblem(info os.FileInfo) string {
	if stat, ok := info.Sys().(*syscall.Stat_t); !ok || int(stat.Uid) != os.Getuid() {
		return "owned by another user"
	}
	if info.Mode().Perm()&0o022 != 0 {
		return "writable by other users"
	}
	return ""
}

func readTrialRecord(binary string, info os.FileInfo) (trialRecord, bool) {
	var record trialRecord
	path := binary + trialRecordSuffix
	recordInfo, err := os.Lstat(path)
	if err != nil || !recordInfo.Mode().IsRegular() || fileProblem(recordInfo) != "" {
		return record, false
	}
	content, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(content, &record) != nil {
		return record, false
	}
	return record, record.Size == info.Size() && record.Modified.Equal(info.ModTime())
}

// BuildTrial builds worktree into output and records its source. The build
// happens beside output and replaces it only on success. The recorded source
// is the one read before the build, so an edit made meanwhile leaves the
// result stale.
func BuildTrial(ctx context.Context, worktree TrialWorktree, output string) error {
	if worktree.Problem != "" {
		return errors.New(worktree.Problem)
	}
	scratch, err := os.MkdirTemp(filepath.Dir(output), ".mtm-next-build-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(scratch)
	built := filepath.Join(scratch, "mtm-next")
	result := exec.Shell(ctx, exec.ShellCommand{
		Argv: []string{"env", "GOWORK=off", "go", "build", "-trimpath", "-o", built, "./" + trialCommand},
		Dir:  worktree.Path,
	})
	if result.Err != nil {
		return fmt.Errorf("go build: %w", result.Err)
	}
	if result.ExitCode != 0 {
		return fmt.Errorf("go build failed in %s (exit %d):\n%s", worktree.Path, result.ExitCode, strings.TrimSpace(result.Stderr))
	}
	if err := os.Chmod(built, 0o700); err != nil {
		return err
	}
	info, err := os.Stat(built)
	if err != nil {
		return err
	}
	content, err := json.MarshalIndent(trialRecord{
		Worktree: worktree.Path, Source: worktree.Source, Size: info.Size(), Modified: info.ModTime(),
	}, "", "  ")
	if err != nil {
		return err
	}
	record := filepath.Join(scratch, "build.json")
	if err := os.WriteFile(record, append(content, '\n'), 0o600); err != nil {
		return err
	}
	// Between the renames the record does not match the binary, which reads as
	// a build without a record.
	if err := os.Rename(built, output); err != nil {
		return err
	}
	return os.Rename(record, output+trialRecordSuffix)
}
