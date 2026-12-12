package daemon

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"
)

// ProcessProbe returns a local process's executable metadata and whether the
// PID exists.
type ProcessProbe func(pid int) (comm, args string, exists bool)

// ProbeProcess reads a local process's executable and arguments after checking
// existence with signal zero. A caller can still verify existence alone when
// ps cannot inspect an existing process.
func ProbeProcess(pid int) (comm, args string, exists bool) {
	if pid <= 0 {
		return "", "", false
	}
	if err := syscall.Kill(pid, 0); err != nil && !errors.Is(err, syscall.EPERM) {
		return "", "", false
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "ps", "-ww", "-p", strconv.Itoa(pid), "-o", "comm=,args=").Output()
	if err != nil {
		// ps commonly exits 1 when the process vanished after the signal check.
		err := syscall.Kill(pid, 0)
		return "", "", err == nil || errors.Is(err, syscall.EPERM)
	}
	line := strings.TrimSpace(string(out))
	if split := strings.IndexFunc(line, unicode.IsSpace); split >= 0 {
		return line[:split], strings.TrimSpace(line[split:]), true
	}
	return line, "", true
}

// HarnessCommand resolves a recorded harness ID to its launch command using
// configDir's harnesses.json and the built-in defaults.
func HarnessCommand(configDir, id string) string {
	cmd, _, err := ResolveHarnessLaunch(configDir, id, "", "", "")
	if err != nil {
		return ""
	}
	return cmd
}

// ProcessMatchesCommand compares executable names only. Shell command payloads
// and Node script entry points can identify wrapped processes. Other arguments
// cannot serve as executable identities.
func ProcessMatchesCommand(runningComm, runningArgs, expectedCommand, expectedHarness string) bool {
	if strings.TrimSpace(expectedCommand) == "" {
		expectedCommand = expectedHarness
	}
	if strings.TrimSpace(expectedCommand) == "" {
		return true
	}
	expected := commandBinaries(expectedCommand)
	if len(expected) == 0 {
		return false
	}
	// The innermost executable in the recorded launch is the most specific.
	want := expected[len(expected)-1]
	if binaryName(runningComm) == want {
		return true
	}
	for _, binary := range commandBinaries(runningArgs) {
		if binary == want {
			return true
		}
	}
	return false
}

func binaryName(token string) string {
	if token == "" {
		return ""
	}
	return strings.ToLower(strings.TrimPrefix(filepath.Base(token), "-"))
}

// commandBinaries walks a command prefix, including the payload of a shell
// -c and the entry point of a Node script.
func commandBinaries(command string) []string {
	var binaries []string
	for {
		token, rest := firstShellWord(command)
		if token == "" {
			return binaries
		}
		binary := binaryName(token)
		if binary == "env" || binary == "exec" || isAssignment(token) {
			command = rest
			continue
		}
		binaries = append(binaries, binary)
		switch binary {
		case "sh", "bash", "dash", "zsh", "ksh", "fish":
			command = shellPayload(rest)
		case "node", "nodejs":
			if script, _ := firstShellWord(rest); script != "" && !strings.HasPrefix(script, "-") {
				name := binaryName(script)
				switch filepath.Ext(name) {
				case ".js", ".mjs", ".cjs":
					name = strings.TrimSuffix(name, filepath.Ext(name))
				}
				binaries = append(binaries, name)
			}
			return binaries
		default:
			return binaries
		}
	}
}

func isAssignment(word string) bool {
	name, _, ok := strings.Cut(word, "=")
	return ok && name != "" && !strings.ContainsAny(name, "/-")
}

func shellPayload(args string) string {
	for args != "" {
		option, rest := firstShellWord(args)
		if !strings.HasPrefix(option, "-") || option == "--" {
			break
		}
		if !strings.HasPrefix(option, "--") && strings.Contains(option[1:], "c") {
			payload, after := firstShellWord(rest)
			if strings.HasPrefix(rest, "'") || strings.HasPrefix(rest, `"`) {
				return payload
			}
			// ps can flatten the shell's payload into multiple words.
			return strings.TrimSpace(payload + " " + after)
		}
		args = rest
	}
	return ""
}

// firstShellWord reads a quoted/escaped shell word without expanding or
// executing it. Shell control operators end an unquoted command word.
func firstShellWord(command string) (word, rest string) {
	command = strings.TrimSpace(command)
	var out strings.Builder
	var quote rune
	escaped := false
	for i, r := range command {
		switch {
		case escaped:
			out.WriteRune(r)
			escaped = false
		case r == '\\' && quote != '\'':
			escaped = true
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				out.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote = r
		case unicode.IsSpace(r):
			return out.String(), strings.TrimSpace(command[i:])
		case strings.ContainsRune(";&|<>()", r):
			return out.String(), ""
		default:
			out.WriteRune(r)
		}
	}
	return out.String(), ""
}
