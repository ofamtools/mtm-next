// Package files provides local text file I/O without presentation policy.
package files

import (
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode/utf8"
)

func resolveTextPath(path, base string) (string, error) {
	if strings.HasPrefix(path, "file:") {
		u, err := url.Parse(path)
		if err != nil {
			return "", err
		}
		path = u.Path
	}
	if strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		path = filepath.Join(home, path[2:])
	}
	if !filepath.IsAbs(path) && base != "" {
		path = filepath.Join(base, path)
	}
	return path, nil
}

// ReadText reads a regular UTF-8 file, resolving relative paths against base.
func ReadText(path, base string) (string, error) {
	path, err := resolveTextPath(path, base)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%s is not a regular text file", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	content, err := io.ReadAll(f)
	if err != nil {
		return "", err
	}
	if !utf8.Valid(content) || strings.ContainsRune(string(content), 0) {
		return "", fmt.Errorf("%s is not UTF-8 text", path)
	}
	return string(content), nil
}

var textEdits sync.Mutex

// EditTextByte reads UTF-8 text and changes one byte in a single update.
// The callback returns the offset and replacement byte in the source.
func EditTextByte(path, base string, edit func(string) (int, byte, error)) error {
	textEdits.Lock()
	defer textEdits.Unlock()
	path, err := resolveTextPath(path, base)
	if err != nil {
		return err
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular text file", path)
	}
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	raw, err := io.ReadAll(f)
	if err != nil {
		return err
	}
	if !utf8.Valid(raw) || strings.ContainsRune(string(raw), 0) {
		return fmt.Errorf("%s is not UTF-8 text", path)
	}
	offset, value, err := edit(string(raw))
	if err != nil {
		return err
	}
	if offset < 0 || offset >= len(raw) || raw[offset] >= utf8.RuneSelf || value >= utf8.RuneSelf {
		return fmt.Errorf("%s: invalid text edit at byte %d", path, offset)
	}
	if _, err := f.WriteAt([]byte{value}, int64(offset)); err != nil {
		return err
	}
	return f.Sync()
}
