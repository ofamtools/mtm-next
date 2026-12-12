package values

import "testing"

func TestCopyJSONMapKeepsNestedStringListsIndependent(t *testing.T) {
	keys := []string{"ctrl+k"}
	source := Map{"items": []any{Map{"keys": keys}}}
	copy := CopyJSONMap(source)
	copy["items"].([]any)[0].(Map)["keys"].([]string)[0] = "x"
	if keys[0] != "ctrl+k" {
		t.Fatal("a draft changed its input")
	}
}
