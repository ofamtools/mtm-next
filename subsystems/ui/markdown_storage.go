package ui

import (
	"fmt"

	"ofam.dev/mtm-next/ext/files"
	"ofam.dev/ochazuke/ui"
)

// ToggleMarkdownCheckboxFile reuses the Markdown parser's occurrence index
// and byte location, persisting just the marker changed by the shared toggle.
func ToggleMarkdownCheckboxFile(path, base string, index int) (bool, error) {
	var checked bool
	err := files.EditTextByte(path, base, func(source string) (int, byte, error) {
		checks := ui.MarkdownCheckboxes(source)
		if index < 0 || index >= len(checks) {
			return 0, 0, fmt.Errorf("checkbox %d not found in %s", index, path)
		}
		updated, next, ok := ui.ToggleMarkdownCheckbox(source, index)
		if !ok {
			return 0, 0, fmt.Errorf("checkbox %d could not be toggled in %s", index, path)
		}
		checked = next
		offset := checks[index].ByteOffset
		return offset, updated[offset], nil
	})
	return checked, err
}
