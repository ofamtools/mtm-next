package webproto

import (
	_ "embed"
	"encoding/json"
	"sync"
)

//go:embed spec_defaults.json
var defaultElementSpecsJSON []byte

var (
	defaultSpecsOnce sync.Once
	defaultSpecsData []ElementSpec
)

func defaultElementSpecs() []ElementSpec {
	defaultSpecsOnce.Do(func() {
		if err := json.Unmarshal(defaultElementSpecsJSON, &defaultSpecsData); err != nil {
			panic("webproto: invalid embedded spec_defaults.json: " + err.Error())
		}
	})
	return defaultSpecsData
}
