package subsystems_test

import (
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/config"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestSlackChannelCanJoinAList(t *testing.T) {
	t.Parallel()
	proto, _ := openConfiguredPrototype(t, t.TempDir())
	records := proto.Records()
	channel, err := records.Create("slack.channel", values.Map{"channelId": "C0123ABCD", "name": "on-call"})
	if err != nil {
		t.Fatal(err)
	}
	list, err := records.Create("list", values.Map{"name": "Watched Slack channels"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := records.RelateEdge(list.Ref(), "member", channel.Ref(), "test"); err != nil {
		t.Fatal(err)
	}
	result, err := records.RelatedEdges(channel.Ref(), "member", "incoming")
	if err != nil {
		t.Fatal(err)
	}
	lists := result["records"].([]data.Record)
	if len(lists) != 1 || lists[0].Kind != list.Ref().Kind || lists[0].ID != list.Ref().ID {
		t.Fatalf("Slack channel's containing lists = %+v, want %s", lists, list.Ref())
	}
}

func TestSlackSettingsHaveTypedDefaults(t *testing.T) {
	t.Parallel()
	cfg, err := config.New("")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"slack.me", "slack.meId", "slack.oncallTag", "slack.oncallChannelList"} {
		if got := cfg.Settings().String(name, "missing"); got != "" {
			t.Errorf("%s = %q, want empty string", name, got)
		}
	}
	setting := mustLoad(t, cfg, values.Ref{Kind: "setting", ID: "slack.oncallChannels"})
	got := setting.Raw()["value"]
	if channels, ok := got.([]any); !ok || channels == nil || len(channels) != 0 {
		t.Errorf("slack.oncallChannels = %#v, want an empty list", got)
	}
}
