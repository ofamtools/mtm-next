package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// shortTempDir leaves room for a Unix socket path.
func shortTempDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "mtm-launch-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func TestSandboxEnvironmentNamesNothingOfTheUsers(t *testing.T) {
	sandbox := launchSandbox{root: "/s", run: "/r"}
	env := sandbox.environ([]string{
		"PATH=/bin", "TERM=xterm", "HOME=/owner", "TMPDIR=/owner/tmp", "ZDOTDIR=/owner/zsh", "XDG_CONFIG_HOME=/owner/config",
		"MTM_SOCKET=/owner/mtm.sock", "MTM_PANE_ID=p", "MTM_MCP_URL=http://127.0.0.1:4388/mcp", "MTMD_SOCKET=/owner/d", "TUIOS_SESSION=s",
	})
	want := []string{
		"PATH=/bin", "TERM=xterm", "HOME=/s/home", "TMPDIR=/s/tmp", "MTM_SOCKET=/r/mtm.sock",
		"MTM_CONFIG_DIR=/s/config", "MTM_FILES_DIR=/s/files", "MTM_NO_DAEMON=1",
	}
	if !slices.Equal(env, want) {
		t.Errorf("environ = %q, want %q", env, want)
	}
	if got := strings.Join(sandbox.argv(), " "); got != "--db /s/mtm.db --config-dir /s/config --socket /r/mtm.sock" {
		t.Errorf("argv = %s", got)
	}
}

func TestOpenSandboxKeepsOnlyANamedFolder(t *testing.T) {
	temp, named := shortTempDir(t), filepath.Join(shortTempDir(t), "named")
	for _, dir := range []string{"", named} {
		sandbox, err := openSandbox(dir, temp)
		if err != nil {
			t.Fatal(err)
		}
		if filepath.Dir(sandbox.run) != temp || filepath.Dir(sandbox.socket()) != sandbox.run {
			t.Errorf("socket %s is not in a folder of its own", sandbox.socket())
		}
		if err := os.WriteFile(sandbox.database(), []byte("data"), 0o600); err != nil {
			t.Fatal(err)
		}
		if dir != "" {
			if _, err := openSandbox(dir, temp); err == nil || !strings.Contains(err.Error(), "in use") {
				t.Errorf("a second launch in one folder = %v", err)
			}
		}
		if err := sandbox.close(); err != nil {
			t.Fatal(err)
		}
		if entries, err := os.ReadDir(temp); err != nil || len(entries) != 0 {
			t.Errorf("temporary folders left: %v, %v", entries, err)
		}
	}
	again, err := openSandbox(named, temp)
	if err != nil {
		t.Fatalf("a closed sandbox could not be used again: %v", err)
	}
	defer again.close()
	if content, err := os.ReadFile(again.database()); err != nil || string(content) != "data" {
		t.Errorf("the named sandbox lost its data: %q, %v", content, err)
	}
}

func TestOpenSandboxRefusesOtherFolders(t *testing.T) {
	temp, dir := shortTempDir(t), shortTempDir(t)
	file, shared := filepath.Join(dir, "precious"), filepath.Join(dir, "shared")
	if err := os.WriteFile(file, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(shared, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(shared, 0o777); err != nil {
		t.Fatal(err)
	}
	for name, path := range map[string]string{"folder with files": dir, "file": file, "shared folder": shared} {
		if _, err := openSandbox(path, temp); err == nil || !strings.Contains(err.Error(), "--sandbox-dir") {
			t.Errorf("%s: error = %v", name, err)
		}
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 2 {
		t.Errorf("a refused folder was changed: %v, %v", entries, err)
	}
}

// A marker alone must not let a link carry the trial's writes to live data.
func TestOpenSandboxRefusesLinksToLiveData(t *testing.T) {
	temp, live := shortTempDir(t), t.TempDir()
	liveFile := filepath.Join(live, "mtm.db")
	if err := os.WriteFile(liveFile, []byte("live"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		"mtm.db", "mtm.db-wal", "daemon.log", "config", "files", "home", "tmp", sandboxMarker,
		"config/settings.json", "home/.zshrc", "home/.config", "home/.local/share/matomeru",
	} {
		dir := shortTempDir(t)
		link := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(link), 0o700); err != nil {
			t.Fatal(err)
		}
		if name != sandboxMarker {
			if err := os.WriteFile(filepath.Join(dir, sandboxMarker), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Symlink(liveFile, link); err != nil {
			t.Fatal(err)
		}
		if sandbox, err := openSandbox(dir, temp); err == nil {
			_ = sandbox.close()
			t.Errorf("a linked %s was accepted", name)
		}
	}
	entries, err := os.ReadDir(live)
	content, readErr := os.ReadFile(liveFile)
	if err != nil || len(entries) != 1 || readErr != nil || string(content) != "live" {
		t.Errorf("live data changed: %v, %q", entries, content)
	}
}
