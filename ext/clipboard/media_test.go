package clipboard

import (
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMacMediaIsReadFromItsClass(t *testing.T) {
	png := string(pngHeader) + "pixels"
	file := filepath.Join(t.TempDir(), "copied.pdf")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	held := map[string]string{}
	sys := System{
		goos: "darwin",
		look: func(string) (string, error) { return "", errors.New("missing") },
		run: func(argv []string, _ string) (string, error) {
			if argv[0] == "sips" {
				return "", os.WriteFile(argv[len(argv)-1], []byte(png), 0o600)
			}
			for class, out := range held {
				if strings.Contains(argv[2], class) {
					return out, nil
				}
			}
			return "", errors.New("can't make the clipboard into that type")
		},
	}
	read := func() string { image, _ := sys.Image(); return string(image) }
	if read() != "" || sys.File() != "" {
		t.Fatal("an empty clipboard held media")
	}
	held[classTIFF] = "«data TIFF" + hex.EncodeToString([]byte("tiff")) + "»\n"
	if read() != png {
		t.Fatalf("TIFF converted to %q", read())
	}
	held[classPNG] = "«data PNGf" + strings.ToUpper(hex.EncodeToString([]byte(png+"!"))) + "»\n"
	if image, ext := sys.Image(); string(image) != png+"!" || ext != ".png" {
		t.Fatalf("PNG = %q %s", image, ext)
	}
	held[classFile] = "/no/such/file\n"
	if got := sys.File(); got != "" {
		t.Fatalf("text read as a file: %q", got)
	}
	held[classFile] = file + "\n"
	if got := sys.File(); got != file {
		t.Fatalf("file = %q", got)
	}
}

func TestLinuxMediaIsReadByType(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "a b.txt")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	sys := System{
		goos: "linux",
		look: func(name string) (string, error) { return name, nil },
		run: func(argv []string, _ string) (string, error) {
			switch {
			case argv[0] == "xclip" && argv[4] == "image/png":
				return string(pngHeader), nil
			case argv[0] == "wl-paste" && argv[3] == "text/uri-list":
				return "file://" + strings.ReplaceAll(file, " ", "%20") + "\r\n", nil
			}
			return "", errors.New("no such target")
		},
	}
	if image, _ := sys.Image(); string(image) != string(pngHeader) {
		t.Fatalf("image = %q", image)
	}
	if got := sys.File(); got != file {
		t.Fatalf("file = %q", got)
	}
}
