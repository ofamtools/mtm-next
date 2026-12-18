package serving_test

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestChecklistHTTPRoundTrip(t *testing.T) {
	t.Parallel()
	store, err := data.OpenTestDB(filepath.Join(t.TempDir(), "checklist.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	proto := subsystems.NewPrototype(store, nil)
	handler := proto.Serving().Handler()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	created := invoke(t, server, "checklist.create", values.Map{"title": "Release <checklist>"})["result"].(values.Map)
	ref, ok := values.Args(created).Ref("ref")
	if !ok {
		t.Fatalf("create did not return a checklist ref: %v", created)
	}
	page := "/checklist/" + ref.ID
	request := func(method, path, contentType, accept, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", contentType)
		req.Header.Set("Accept", accept)
		resp := httptest.NewRecorder()
		handler.ServeHTTP(resp, req)
		if resp.Code != want {
			t.Fatalf("%s %s returned %d, want %d: %s", method, path, resp.Code, want, resp.Body)
		}
		if accept == "application/json" && resp.Header().Get("Content-Type") != accept {
			t.Fatalf("%s %s content type = %q", method, path, resp.Header().Get("Content-Type"))
		}
		return resp
	}
	const jsonType = "application/json"
	const formType = "application/x-www-form-urlencoded"
	added := deckObject(t, request(http.MethodPost, page+"/items", jsonType, jsonType,
		`{"label":"Verify <build>","notes":"Keep log","assignee":"Owner"}`, http.StatusCreated).Body.Bytes())
	id, ok := added["id"].(string)
	if !ok || id == "" || added["status"] != "pending" {
		t.Fatalf("added item = %v", added)
	}
	itemPath := page + "/items/" + id
	html := request(http.MethodGet, page, "", "text/html", "", http.StatusOK)
	for _, fragment := range []string{"Release &lt;checklist&gt;", "Verify &lt;build&gt;",
		`action="` + page + `/items"`, `action="` + itemPath + `/toggle"`, `action="` + itemPath + `"`, "Keep log"} {
		if !strings.Contains(html.Body.String(), fragment) {
			t.Errorf("live HTML is missing %q", fragment)
		}
	}
	if strings.Contains(html.Body.String(), "Changes in this preview") {
		t.Error("live HTML showed the preview's persistence message")
	}
	toggled := deckObject(t, request(http.MethodPost, itemPath+"/toggle", "", jsonType, "", http.StatusOK).Body.Bytes())
	if toggled["checked"] != true || toggled["status"] != "done" {
		t.Fatalf("toggle returned %v", toggled)
	}
	request(http.MethodPost, itemPath, jsonType, jsonType, `{"title":"Do not save","status":"invalid"}`, http.StatusBadRequest)
	request(http.MethodPost, page+"/items/missing/toggle", "", jsonType, "", http.StatusNotFound)
	request(http.MethodGet, "/checklist/missing", "", jsonType, "", http.StatusNotFound)

	edit := request(http.MethodPost, itemPath, formType, "text/html", "title=Verify+again&status=pending", http.StatusSeeOther)
	if location := edit.Header().Get("Location"); location != page {
		t.Fatalf("edit redirect = %q, want %q", location, page)
	}
	edited := deckObject(t, request(http.MethodPost, itemPath, jsonType, jsonType,
		`{"label":"Verify logs","status":"done"}`, http.StatusOK).Body.Bytes())
	if edited["title"] != "Verify logs" || edited["checked"] != true {
		t.Fatalf("edit returned %v", edited)
	}
	request(http.MethodPost, page+"/items", formType, "text/html", "title=Publish", http.StatusSeeOther)
	snapshot := deckObject(t, request(http.MethodGet, page, "", jsonType, "", http.StatusOK).Body.Bytes())
	if snapshot["doneCount"] != float64(1) || snapshot["totalCount"] != float64(2) || snapshot["status"] != "active" {
		t.Fatalf("checklist rollup = %v", snapshot)
	}
	items, ok := snapshot["items"].([]any)
	if !ok || len(items) != 2 || items[0].(map[string]any)["title"] != "Verify logs" || items[1].(map[string]any)["title"] != "Publish" {
		t.Fatalf("persisted items = %v", snapshot["items"])
	}

	// Blank spacer rows and arbitrary item states work over both HTTP and verbs.
	blank := deckObject(t, request(http.MethodPost, page+"/items", jsonType, jsonType,
		`{"title":"   "}`, http.StatusCreated).Body.Bytes())
	blankID, _ := blank["id"].(string)
	if blankID == "" || blank["title"] != "   " || blank["itemStatus"] != "not_started" {
		t.Fatalf("blank HTTP item = %v", blank)
	}
	blankVerb := invoke(t, server, "checklist.addItem", values.Map{"checklist": ref, "title": "", "itemStatus": "waiting"})["result"].(values.Map)
	blankVerbRef, ok := values.Args(blankVerb).Ref("ref")
	if !ok || blankVerb["title"] != "" || blankVerb["itemStatus"] != "waiting" || blankVerb["checked"] != false {
		t.Fatalf("blank verb item = %v", blankVerb)
	}
	updated := invoke(t, server, "checklist.setItemStatus", values.Map{"checklist": ref, "item": blankVerbRef, "status": "completed"})["result"].(values.Map)
	if updated["itemStatus"] != "completed" || updated["checked"] != true {
		t.Fatalf("setItemStatus = %v", updated)
	}
	statesUpdated := invoke(t, server, "checklist.setStates", values.Map{"checklist": ref, "states": []string{"not_started", "waiting", "completed"}})["result"].(values.Map)
	if states, ok := statesUpdated["states"].([]any); !ok || len(states) != 3 {
		t.Fatalf("setStates = %v", statesUpdated)
	}
}
