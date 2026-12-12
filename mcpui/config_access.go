package mcpui

import (
	"errors"
	"fmt"

	"ofam.dev/mtm-next/panehost"
)

// ConfigAccessProvider is injected by the binary so MCP can inspect app-owned
// defaults without depending on the UI package.
type ConfigAccessProvider = panehost.ConfigAccessProvider

type configAccessArgs struct {
	Op   string `json:"op,omitempty"`
	Kind string `json:"kind,omitempty"`
}

func (b *Toolbox) callConfigAccess(args configAccessArgs, getenv func(string) string) (any, error) {
	if b.ConfigAccess == nil {
		return nil, errors.New("config defaults provider is not configured")
	}
	access, err := b.ConfigAccess()
	if err != nil {
		return nil, err
	}
	switch args.Op {
	case "defaults":
		return access.Defaults(args.Kind)
	case "sources":
		return access.Sources(b.configDir(getenv)), nil
	default:
		return nil, fmt.Errorf("unknown config op %q", args.Op)
	}
}
