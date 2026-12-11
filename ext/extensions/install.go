package extensions

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"unicode"
)

// InstallResult preserves the output from each attempt, including a failed proxy attempt.
type InstallResult struct {
	Stdout   string
	Stderr   string
	Attempts int
}

// InstallRunner executes argv with a complete environment, without a shell.
type InstallRunner func(context.Context, []string, []string) (stdout, stderr string, err error)

// Installer is the Go installation I/O adapter. A nil Runner uses os/exec.
type Installer struct{ Runner InstallRunner }

// Install installs pkg to binDir, or Go's configured destination when it is empty.
func Install(ctx context.Context, pkg, binDir string) (InstallResult, error) {
	return (Installer{}).Install(ctx, pkg, binDir)
}

// ValidateInstallPackage rejects empty, flag-like and malformed package arguments.
func ValidateInstallPackage(pkg string) error {
	if pkg == "" || strings.HasPrefix(pkg, "-") || !strings.Contains(pkg, "/") {
		return fmt.Errorf("extensions: invalid install package %q: expected a Go package path", pkg)
	}
	for _, r := range pkg {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return fmt.Errorf("extensions: invalid install package %q: whitespace or control character", pkg)
		}
	}
	if strings.ContainsAny(pkg, ";|&$`<>\"'\\") {
		return fmt.Errorf("extensions: invalid install package %q: disallowed character", pkg)
	}
	return nil
}

// Install retries a failed configured-proxy attempt directly, unless cancelled.
func (i Installer) Install(ctx context.Context, pkg, binDir string) (InstallResult, error) {
	var result InstallResult
	if err := ValidateInstallPackage(pkg); err != nil {
		return result, err
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	runner := i.Runner
	if runner == nil {
		runner = runInstall
	}
	env := os.Environ()
	private := envValue(env, "GOPRIVATE")
	if private == "" {
		private = "ofam.dev"
	} else if !slices.Contains(strings.Split(private, ","), "ofam.dev") {
		private += ",ofam.dev"
	}
	env = installEnv(env, "GOPRIVATE", private)
	if binDir != "" {
		env = installEnv(env, "GOBIN", binDir)
	}
	for attempt := 0; attempt < 2; attempt++ {
		stdout, stderr, err := runner(ctx, []string{"go", "install", pkg}, env)
		result.Stdout = appendOutput(result.Stdout, stdout)
		result.Stderr = appendOutput(result.Stderr, stderr)
		result.Attempts++
		if err == nil {
			return result, nil
		}
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		if attempt == 1 || envValue(env, "GOPROXY") == "direct" {
			detail := strings.TrimSpace(stderr)
			if detail == "" {
				detail = err.Error()
			}
			return result, fmt.Errorf("install %s: %s: %w", pkg, detail, err)
		}
		env = installEnv(env, "GOPROXY", "direct")
	}
	return result, errors.New("extensions: installation did not run")
}

func installEnv(env []string, key, value string) []string {
	out := make([]string, 0, len(env)+1)
	for _, entry := range env {
		if !strings.HasPrefix(entry, key+"=") {
			out = append(out, entry)
		}
	}
	return append(out, key+"="+value)
}
func envValue(env []string, key string) string {
	for _, entry := range env {
		if value, ok := strings.CutPrefix(entry, key+"="); ok {
			return value
		}
	}
	return ""
}
func runInstall(ctx context.Context, argv, env []string) (string, string, error) {
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	return stdout.String(), stderr.String(), err
}

func appendOutput(previous, next string) string {
	if previous != "" && next != "" && !strings.HasSuffix(previous, "\n") {
		previous += "\n"
	}
	return previous + next
}
