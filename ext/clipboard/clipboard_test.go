package clipboard

import (
	"errors"
	"slices"
	"testing"
)

func TestSystemUsesTheFirstCommandThatWorks(t *testing.T) {
	var ran [][]string
	var stdin string
	sys := System{
		tools: toolsFor("linux"),
		look: func(name string) (string, error) {
			if name == "xsel" || name == "xclip" {
				return "/bin/" + name, nil
			}
			return "", errors.New("missing")
		},
		run: func(argv []string, in string) (string, error) {
			ran, stdin = append(ran, argv), in
			if argv[0] == "xclip" {
				return "", errors.New("no display")
			}
			return "held", nil
		},
	}
	if err := sys.Copy("hello"); err != nil || stdin != "hello" {
		t.Fatalf("copy: %v, stdin %q", err, stdin)
	}
	if last := ran[len(ran)-1]; !slices.Equal(last, []string{"xsel", "--clipboard", "--input"}) {
		t.Fatalf("copied with %v", last)
	}
	if text, err := sys.Read(); err != nil || text != "held" {
		t.Fatalf("read = %q, %v", text, err)
	}
	sys.look = func(string) (string, error) { return "", errors.New("missing") }
	if err := sys.Copy("x"); !errors.Is(err, errNoCommand) {
		t.Fatalf("no command installed: %v", err)
	}
}
