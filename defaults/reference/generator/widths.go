// Command generator reports terminal cell widths for JSON strings on stdin.
// It shares the renderer's width implementation; it does not run at startup.
package main

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/charmbracelet/x/ansi"
)

func main() {
	var texts []string
	if err := json.NewDecoder(os.Stdin).Decode(&texts); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	widths := make([]int, len(texts))
	for i, text := range texts {
		widths[i] = ansi.StringWidth(text)
	}
	if err := json.NewEncoder(os.Stdout).Encode(widths); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
