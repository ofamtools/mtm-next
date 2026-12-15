package filesystem

import (
	"context"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"ofam.dev/mtm-next/ext/exec"
)

type detectedContent struct {
	size     int64
	modified time.Time
	mimeType string
}

// detectedContents keeps each file's detected type while its size and
// modification time hold. A listing otherwise starts one process per file on
// every read.
var detectedContents sync.Map // path -> detectedContent

func contentType(path string, info os.FileInfo) string {
	if known, ok := detectedContents.Load(path); ok {
		if seen := known.(detectedContent); seen.size == info.Size() && seen.modified.Equal(info.ModTime()) {
			return seen.mimeType
		}
	}
	detected := detectContent(path)
	detectedContents.Store(path, detectedContent{size: info.Size(), modified: info.ModTime(), mimeType: detected})
	return detected
}

func detectContent(path string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.RunContext(ctx, []string{"file", "--mime-type", "-b", "--", path})
	if kind, _, parseErr := mime.ParseMediaType(strings.TrimSpace(string(out))); err == nil && parseErr == nil && strings.Contains(kind, "/") {
		return kind
	}
	f, err := os.Open(path)
	if err != nil {
		return "application/octet-stream"
	}
	defer f.Close()
	buf := make([]byte, 512)
	n, _ := f.Read(buf)
	kind, _, _ := mime.ParseMediaType(http.DetectContentType(buf[:n]))
	return kind
}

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
		detected = contentType(path, info)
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
