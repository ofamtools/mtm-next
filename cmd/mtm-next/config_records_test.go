package main

import (
	"bytes"
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestConfigRecordCLI(t *testing.T) {
	dir := t.TempDir()
	const key = "test.configRecordCLI"
	call := func(args ...string) string {
		t.Helper()
		var out bytes.Buffer
		args = append(args, "--config-dir", dir)
		if err := run(context.Background(), args, &out); err != nil {
			t.Fatalf("run %v: %v\n%s", args, err, out.String())
		}
		return out.String()
	}

	created := call("setting", "create", "--field", "key="+key, "--field", "value=true", "--field", "description=CLI roundtrip")
	if created != "created setting:"+key+"\n" {
		t.Fatalf("create output = %q", created)
	}
	var built map[string]any
	if err := json.Unmarshal([]byte(call("setting", "show", key, "--json")), &built); err != nil {
		t.Fatal(err)
	}
	if built["value"] != true || built["description"] != "CLI roundtrip" {
		t.Fatalf("created properties = %v", built)
	}

	call("setting", "edit", key, "--fields", `{"value":{"flags":[true,4,"test"]},"title":"Updated"}`)
	var out bytes.Buffer
	invalidEdit := []string{"setting", "edit", key, "--config-dir", dir, "--title", "Discard this", "--fields", "[]"}
	if err := run(context.Background(), invalidEdit, &out); err == nil {
		t.Fatal("an invalid edit succeeded")
	}

	out.Reset()
	show := []string{"--config-dir", dir, "setting", "show", key, "--json"}
	if err := run(context.Background(), show, &out); err != nil {
		t.Fatal(err)
	}
	var updated map[string]any
	if err := json.Unmarshal(out.Bytes(), &updated); err != nil {
		t.Fatal(err)
	}
	wantValue := map[string]any{"flags": []any{true, float64(4), "test"}}
	if !reflect.DeepEqual(updated["value"], wantValue) || updated["title"] != "Updated" || updated["description"] != "CLI roundtrip" {
		t.Fatalf("updated properties = %v", updated)
	}

	found := false
	for _, line := range strings.Split(call("setting", "list"), "\n") {
		if id, _, _ := strings.Cut(line, "\t"); id == key {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("list did not include %s", key)
	}
}
