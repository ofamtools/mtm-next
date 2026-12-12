package clipboard

import (
	"bytes"
	"encoding/hex"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// The clipboard classes AppleScript reads: a PNG, a TIFF and a copied file.
const (
	classPNG  = "PNGf"
	classTIFF = "TIFF"
	classFile = "furl"
)

const imageExt = ".png"

var pngHeader = []byte("\x89PNG\r\n\x1a\n")

// File returns the path of the file copied in a file manager, or "" when the
// clipboard holds none. It is asked before Image: a file manager also puts the
// file's icon there as an image.
func (s System) File() string {
	var path string
	if s.goos == "darwin" {
		out, err := s.run([]string{"osascript", "-e", "POSIX path of (the clipboard as «class " + classFile + "»)"}, "")
		if err == nil {
			path = strings.TrimSpace(out)
		}
	} else {
		path = filePath(s.target("text/uri-list"))
	}
	if path == "" || strings.ContainsAny(path, "\r\n") {
		return ""
	}
	// Plain text can also be read as a file URL, so only a path that is there counts.
	if _, err := os.Stat(path); err != nil {
		return ""
	}
	return filepath.Clean(path)
}

// filePath is the first file of a uri-list.
func filePath(list string) string {
	for _, line := range strings.Split(list, "\n") {
		if at, err := url.Parse(strings.TrimSpace(line)); err == nil && at.Scheme == "file" {
			return at.Path
		}
	}
	return ""
}

// Image returns the image on the clipboard as a PNG and its file extension, or
// nil when it holds none. A TIFF, which macOS uses for a copied picture, is
// converted.
func (s System) Image() ([]byte, string) {
	var image []byte
	if s.goos == "darwin" {
		image = s.macImage()
	} else {
		image = []byte(s.target("image/png"))
	}
	if !bytes.HasPrefix(image, pngHeader) {
		return nil, ""
	}
	return image, imageExt
}

func (s System) macImage() []byte {
	if _, err := s.look("pngpaste"); err == nil {
		if out, err := s.run([]string{"pngpaste", "-"}, ""); err == nil && out != "" {
			return []byte(out)
		}
	}
	if image := s.class(classPNG); len(image) > 0 {
		return image
	}
	return s.converted(s.class(classTIFF))
}

// class reads one clipboard class. AppleScript prints its bytes as
// «data PNGf8950…».
func (s System) class(name string) []byte {
	out, err := s.run([]string{"osascript", "-e", "the clipboard as «class " + name + "»"}, "")
	if err != nil {
		return nil
	}
	_, digits, found := strings.Cut(strings.TrimSpace(out), "«data "+name)
	if !found {
		return nil
	}
	data, err := hex.DecodeString(strings.TrimSuffix(digits, "»"))
	if err != nil {
		return nil
	}
	return data
}

// converted turns a TIFF into a PNG with sips, which works on files.
func (s System) converted(tiff []byte) []byte {
	if len(tiff) == 0 {
		return nil
	}
	dir, err := os.MkdirTemp("", "mtm-clipboard-")
	if err != nil {
		return nil
	}
	defer os.RemoveAll(dir)
	in, out := filepath.Join(dir, "in.tiff"), filepath.Join(dir, "out"+imageExt)
	if err := os.WriteFile(in, tiff, 0o600); err != nil {
		return nil
	}
	if _, err := s.run([]string{"sips", "-s", "format", "png", in, "--out", out}, ""); err != nil {
		return nil
	}
	image, err := os.ReadFile(out)
	if err != nil {
		return nil
	}
	return image
}

// target reads one media type of an X or Wayland selection.
func (s System) target(mediaType string) string {
	for _, argv := range [][]string{
		{"wl-paste", "--no-newline", "--type", mediaType},
		{"xclip", "-selection", "clipboard", "-t", mediaType, "-o"},
	} {
		if _, err := s.look(argv[0]); err != nil {
			continue
		}
		if out, err := s.run(argv, ""); err == nil && out != "" {
			return out
		}
	}
	return ""
}
