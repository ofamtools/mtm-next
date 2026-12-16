package values

import "encoding/json"

// OutlineOrigins lists the "page/region" outlines whose rows and drawers an
// outline shares. JSON may give one string or a list of strings.
type OutlineOrigins []string

// UnmarshalJSON reads a single origin or a list of origins.
func (o *OutlineOrigins) UnmarshalJSON(raw []byte) error {
	var one string
	if err := json.Unmarshal(raw, &one); err == nil {
		*o = nil
		if one != "" {
			*o = OutlineOrigins{one}
		}
		return nil
	}
	var many []string
	if err := json.Unmarshal(raw, &many); err != nil {
		return err
	}
	*o = many
	return nil
}

// MarshalJSON writes one origin as a string, so single-origin configs round-trip unchanged.
func (o OutlineOrigins) MarshalJSON() ([]byte, error) {
	if len(o) == 1 {
		return json.Marshal(o[0])
	}
	return json.Marshal([]string(o))
}
