package aitools

import (
	"io"
	"io/fs"
	"strings"
)

// OpenEmbeddedDefinition opens the same embedded definition exposed by discovery.
func (a *AITools) OpenEmbeddedDefinition(location string) (io.ReadCloser, error) {
	return a.engine.openEmbeddedDefinition(location)
}

func (e *engine) openEmbeddedDefinition(location string) (io.ReadCloser, error) {
	path, ok := strings.CutPrefix(location, "embedded:skills/")
	if ok && e.cfg.builtin != nil && fs.ValidPath(path) {
		return e.cfg.builtin.Open(path)
	}
	for _, tool := range builtinTools {
		if location == tool.Location && e.cfg.rules != "" {
			return io.NopCloser(strings.NewReader(e.cfg.rules)), nil
		}
	}
	return nil, fs.ErrNotExist
}
