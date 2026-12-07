package filesystem

import (
	"context"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"ofam.dev/mtm-next/ext/exec"
)

// MIMEType detects content using file(1), refining generic results with
// configured extension associations. Missing file(1) falls back to sniffing.
func MIMEType(path string) string {
	info, err := os.Stat(path)
	if err == nil && info.IsDir() {
		return "inode/directory"
	}
	detected := "application/octet-stream"
	// Avoid opening devices, sockets and FIFOs during a directory listing.
	if err == nil && info.Mode().IsRegular() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		out, runErr := exec.RunContext(ctx, []string{"file", "--mime-type", "-b", "--", path})
		if kind, _, parseErr := mime.ParseMediaType(strings.TrimSpace(string(out))); runErr == nil && parseErr == nil && strings.Contains(kind, "/") {
			detected = kind
		} else if f, openErr := os.Open(path); openErr == nil {
			defer f.Close()
			buf := make([]byte, 512)
			n, _ := f.Read(buf)
			detected, _, _ = mime.ParseMediaType(http.DetectContentType(buf[:n]))
		}
	}
	if detected == "text/plain" || detected == "application/octet-stream" || detected == "inode/x-empty" || detected == "application/x-empty" {
		ext := strings.ToLower(filepath.Ext(path))
		if kind := handlerRules.MIMETypes[ext]; kind != "" {
			return kind
		}
		if kind, _, _ := mime.ParseMediaType(mime.TypeByExtension(ext)); kind != "" {
			return kind
		}
	}
	return detected
}

// MIMEType returns the content type detected for this local target.
func (h FileHandle) MIMEType() string { return h.mimeType }

// Read reads a local handle through the filesystem's ordinary read API.
func (h FileHandle) Read() (FileContent, error) {
	if h.err != nil {
		return FileContent{}, h.err
	}
	return New(filepath.Dir(h.localPath)).Read(filepath.Base(h.localPath))
}
