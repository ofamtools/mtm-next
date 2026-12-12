package daemon

import "testing"

func TestProcessMatchesCommand(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, comm, args, command, harness string
		match                              bool
	}{
		{name: "executable basename", comm: "/usr/bin/ZSH", command: "/bin/zsh -i", match: true},
		{name: "login shell", comm: "-zsh", harness: "/bin/zsh", match: true},
		{name: "argv zero", comm: "run-wrapper", args: "/usr/local/bin/claude --help", harness: "claude", match: true},
		{name: "quoted executable", comm: "/other/bin/my shell", command: `'/some path/bin/My Shell' -i`, match: true},
		{name: "shell-wrapped launch", comm: "/bin/sh", args: `sh -c 'exec /opt/bin/codex --full-auto'`, harness: "codex", match: true},
		{name: "wrapped Node harness", comm: "node", args: "node /usr/local/lib/codex.js --help", command: "env FOO=bar codex", match: true},
		{name: "wrapped Node executable", comm: "sh", args: "sh -c exec node", command: "node", match: true},
		{name: "recycled pid", comm: "bash", args: "bash -i", command: "codex", match: false},
		{name: "unrelated argument", comm: "sleep", args: "sleep /opt/bin/codex", harness: "codex", match: false},
		{name: "wrong Node entry point", comm: "node", args: "node /opt/other.js codex", harness: "codex", match: false},
		{name: "command takes precedence", comm: "zsh", command: "sh", harness: "zsh", match: false},
		{name: "existence alone", match: true},
		{name: "unknown identity", command: "sh", match: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := ProcessMatchesCommand(tc.comm, tc.args, tc.command, tc.harness); got != tc.match {
				t.Fatalf("matched = %t, want %t", got, tc.match)
			}
		})
	}
}
