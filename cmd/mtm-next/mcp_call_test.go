package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"ofam.dev/mtm-next/daemon"
	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/panehost"
	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/ochazuke/core"
)

func TestMCPCallPaneSpawnInheritsCallerParentLocalAndHTTP(t *testing.T) {
	t.Run("local db uses MTM_PANE_ID", func(t *testing.T) {
		dbPath := filepath.Join(t.TempDir(), "mtm.db")
		t.Setenv(panehost.EnvPaneID, "caller-local")
		t.Setenv(daemon.EnvMCPURL, "")

		var out bytes.Buffer
		err := runMCP(context.Background(), []string{
			"call", "--db", dbPath, "pane.spawn", `{"title":"Worker","noLaunch":true}`,
		}, bytes.NewReader(nil), &out)
		if err != nil {
			t.Fatalf("runMCP call local: %v", err)
		}
		var res struct {
			Pane struct {
				ID     string         `json:"id"`
				Fields map[string]any `json:"fields"`
			} `json:"pane"`
		}
		if err := json.Unmarshal(out.Bytes(), &res); err != nil {
			t.Fatalf("decode output %q: %v", out.String(), err)
		}
		parent, _ := res.Pane.Fields["parentPane"].(map[string]any)
		if parent["kind"] != "pane" || parent["id"] != "caller-local" {
			t.Fatalf("local parentPane = %#v, want pane:caller-local", res.Pane.Fields["parentPane"])
		}
		if res.Pane.Fields["paneKind"] != "subagent" {
			t.Fatalf("local paneKind = %v, want subagent", res.Pane.Fields["paneKind"])
		}
	})

	t.Run("HTTP MTM_MCP_URL inherits bound pane", func(t *testing.T) {
		store, err := records.OpenStore(filepath.Join(t.TempDir(), "mtm.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer store.Close()

		srv := httptest.NewServer(newDaemonMCPHandler(panehost.MCPHostDeps{
			Store:     store,
			ConfigDir: t.TempDir(),
		}))
		defer srv.Close()

		t.Setenv(daemon.EnvMCPURL, srv.URL+"/mcp/caller-http")
		t.Setenv(panehost.EnvPaneID, "")

		var out bytes.Buffer
		err = runMCP(context.Background(), []string{
			"call", "pane.spawn", `{"title":"HTTP Worker","noLaunch":true}`,
		}, bytes.NewReader(nil), &out)
		if err != nil {
			t.Fatalf("runMCP call http: %v", err)
		}
		var res struct {
			Pane struct {
				ID string `json:"id"`
			} `json:"pane"`
		}
		if err := json.Unmarshal(out.Bytes(), &res); err != nil {
			t.Fatalf("decode output %q: %v", out.String(), err)
		}
		rec, err := store.Get(core.Ref{Kind: data.KindPane, ID: res.Pane.ID})
		if err != nil {
			t.Fatal(err)
		}
		if parent, ok := rec.RefField("parentPane"); !ok || parent != (core.Ref{Kind: data.KindPane, ID: "caller-http"}) {
			t.Fatalf("http parentPane = %v (%v), want pane:caller-http", parent, ok)
		}
		if rec.Text("paneKind") != "subagent" {
			t.Fatalf("http paneKind = %q, want subagent", rec.Text("paneKind"))
		}
	})
}
