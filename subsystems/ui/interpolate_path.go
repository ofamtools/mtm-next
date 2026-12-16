package ui

import (
	"fmt"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
)

// interpolatePath reads a template token. A dotted token whose whole name is
// not a property walks nested objects, so {{row.badge}} reads the badge of
// the row context a rich outline row carries.
func interpolatePath(rec values.Record, key string) string {
	field := rec.Field(key)
	if field.Value != nil || !strings.Contains(key, ".") {
		return field.DisplayText()
	}
	head, rest, _ := strings.Cut(key, ".")
	value := rec.Field(head).Value
	for _, name := range strings.Split(rest, ".") {
		switch obj := value.(type) {
		case values.Map:
			value = obj[name]
		default:
			return ""
		}
	}
	if value == nil {
		return ""
	}
	if s, ok := value.(string); ok {
		return s
	}
	return fmt.Sprint(value)
}
