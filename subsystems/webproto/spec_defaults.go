package webproto

import (
	_ "embed"
	"encoding/json"
)

//go:embed spec_defaults.json
var defaultElementSpecsJSON []byte

func defaultElementSpecs() []ElementSpec {
	var specs []ElementSpec
	if err := json.Unmarshal(defaultElementSpecsJSON, &specs); err != nil {
		panic("webproto: invalid embedded spec_defaults.json: " + err.Error())
	}
	return specs
}
