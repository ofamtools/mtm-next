package subsystems_test

import (
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/serving"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestSignalIngestBatchMCP(t *testing.T) {
	t.Parallel()
	store, proto := openPrototypeStore(t)
	if _, err := proto.Records().Create(data.KindTriageRule, values.Map{
		"title": "Status", "action": data.ActionNotify, "when": `eventKind == "pr.status_changed"`,
	}); err != nil {
		t.Fatal(err)
	}
	reply := callMCPVerb(t, proto, serving.CallContext{AgentID: "poller"}, "signal.ingest", values.Map{
		"source": "github",
		"signals": `{"signals":[
			{"key":"pr-1-s2","eventKind":"pr.status_changed","title":"PR 1","changeSummary":"ci: pending -> failing"},
			{"key":"pr-2-c1","eventKind":"pr.commented","title":"PR 2"}]}`,
	})
	if reply["ingested"] != float64(2) || reply["duplicates"] != float64(0) {
		t.Fatalf("signal.ingest = %#v", reply)
	}
	first := reply["items"].([]any)[0].(map[string]any)
	id := first["ref"].(map[string]any)["id"].(string)
	sig, err := store.Get(data.Record{Kind: data.KindSignal, ID: id}.Ref())
	if err != nil || sig.Text("source") != "github" || sig.Text("externalId") != "pr-1-s2" {
		t.Fatalf("signal = %+v, %v", sig, err)
	}
	if notes := first["outcome"].(map[string]any)["notifications"].([]any); len(notes) != 1 {
		t.Fatalf("first outcome = %#v", first)
	}
	again := callMCPVerb(t, proto, serving.CallContext{}, "signal.ingest", values.Map{
		"signal": values.Map{"source": "github", "key": "pr-1-s2", "eventKind": "pr.status_changed"},
	})
	if again["duplicates"] != float64(1) || again["ingested"] != float64(0) {
		t.Fatalf("re-ingest = %#v", again)
	}
}

func TestOncallToggleAndPoll(t *testing.T) {
	t.Parallel()
	store, proto := openPrototypeStore(t)
	scheduleRef := data.Record{Kind: data.KindSchedule, ID: "oncall-poll"}.Ref()

	status := callMCPVerb(t, proto, serving.CallContext{}, "oncall.status", values.Map{})
	if status["mode"] != "off" || status["active"] != false || status["pollInterval"] != "10m" {
		t.Fatalf("default status = %#v", status)
	}
	on := callMCPVerb(t, proto, serving.CallContext{}, "oncall.toggle", values.Map{})
	if on["mode"] != "on" || on["active"] != true {
		t.Fatalf("toggle on = %#v", on)
	}
	schedule, err := store.Get(scheduleRef)
	if err != nil || schedule.Text("cron") != "*/10 * * * *" || schedule.Bool("paused") ||
		schedule.Text("scheduleKind") != "run" || schedule.Text("command") == "" {
		t.Fatalf("schedule = %+v, %v", schedule, err)
	}
	off := callMCPVerb(t, proto, serving.CallContext{}, "oncall.toggle", values.Map{"mode": "off"})
	if schedule, err = store.Get(scheduleRef); off["active"] != false || err != nil || !schedule.Bool("paused") {
		t.Fatalf("toggle off = %#v, schedule %+v, %v", off, schedule, err)
	}

	poll := callMCPVerb(t, proto, serving.CallContext{}, "oncall.poll", values.Map{
		"sources": []any{
			`printf '%s' '{"signals":[{"id":"ENG-1","eventKind":"issue.created","title":"ENG-1"}]}'`,
			map[string]any{"command": "exit 3", "source": "broken"},
		},
	})
	sources := poll["sources"].([]any)
	if poll["ingested"] != float64(1) || len(sources) != 2 || sources[1].(map[string]any)["error"] == nil {
		t.Fatalf("oncall.poll = %#v", poll)
	}
}
