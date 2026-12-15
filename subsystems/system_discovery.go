package subsystems

import (
	"context"
	"fmt"
	"os"
	"time"

	"ofam.dev/mtm-next/harness"
	"ofam.dev/mtm-next/subsystems/shellio"
	"ofam.dev/mtm-next/subsystems/values"
)

func (p *Prototype) stepHarnessIndex(rs values.RunState, _ values.Args) values.RunState {
	var inventory []harness.InstalledHarness
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	result := p.shell.Run(ctx, shellio.Request{Argv: []string{"o-ai", "harness", "list", "--no-probe", "--format", "json"}, Limit: 4 << 20})
	if result.OK() {
		inventory, _ = harness.ParseOAIJSON([]byte(result.Stdout))
	}
	definitions := harness.DiscoverDefinitions(harness.DefaultConfigPath(), os.Getenv("PATH"), inventory)
	rows := make([]values.Map, 0, len(definitions))
	for i, def := range definitions {
		rows = append(rows, values.Map{
			"id": fmt.Sprintf("%s/%s/%d", def.Source, def.ID, i+1), "title": def.Label, "name": def.Name,
			"harness": def.ID, "label": def.Label, "aliasOf": def.AliasOf, "source": def.Source,
			"definedIn": def.DefinedIn, "executable": def.Executable, "installed": def.Installed,
			"configured": def.Configured, "disabled": def.Disabled, "defaultModel": def.DefaultModel,
			"commandModel": def.CommandModel, "processStatus": def.ProcessStatus, "catalogStatus": def.CatalogStatus,
		})
	}
	return rs.WithValue("", rows)
}

func (p *Prototype) stepModelIndex(rs values.RunState, _ values.Args) values.RunState {
	store, err := p.reader.Query(values.QuerySpec{Kind: "model", SortBy: "name"})
	if err != nil {
		return rs.Fail(err)
	}
	rows := []values.Record{}
	for _, record := range store.Items() {
		fields := record.Raw()
		fields["source"] = "store"
		fields["definedIn"] = record.Ref().String()
		rows = append(rows, record.WithProperties(fields))
	}
	home, _ := os.UserHomeDir()
	for i, fields := range harness.DiscoverModels(home, harness.DefaultConfigPath()) {
		id := fmt.Sprintf("discovered/%d/%s", i+1, fields.Name)
		props := values.Map{"name": fields.Name, "title": fields.Name, "provider": fields.Provider, "family": fields.Family,
			"harness": fields.Harness, "source": fields.Source, "definedIn": fields.DefinedIn, "contextLimit": fields.ContextLimit,
			"aliases": fields.Aliases}
		rows = append(rows, values.NewRecord(values.Ref{Kind: "model", ID: id}, values.Schema{}, props, nil, nil))
	}
	return rs.WithValue("", values.NewRecordSet(rows, p.reader))
}
