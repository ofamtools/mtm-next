package values

import (
	"maps"
	"slices"
)

// CopyJSONMap copies the objects and arrays in a decoded JSON object.
func CopyJSONMap(row Map) Map {
	out := maps.Clone(row)
	for key, child := range out {
		out[key] = copyJSONValue(child)
	}
	return out
}

func copyJSONValue(value any) any {
	switch value := value.(type) {
	case Map:
		return CopyJSONMap(value)
	case []Map:
		out := make([]Map, len(value))
		for i, row := range value {
			out[i] = CopyJSONMap(row)
		}
		return out
	case []string:
		return slices.Clone(value)
	case []any:
		out := slices.Clone(value)
		for i, child := range out {
			out[i] = copyJSONValue(child)
		}
		return out
	default:
		return value
	}
}
