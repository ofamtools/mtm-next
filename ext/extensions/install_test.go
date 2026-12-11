package extensions

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func TestInstallValidatesBeforeRunner(t *testing.T) {
	for _, pkg := range []string{"", "-x/y", "plain", "a/ b", "a/\tb", "a/\nb", "a/\x00b", "a/\u00a0b", "a/b;bad", "a/b$(bad)", "a/b`bad`", "a/b\\bad"} {
		t.Run(pkg, func(t *testing.T) {
			installer := Installer{Runner: func(context.Context, []string, []string) (string, string, error) {
				t.Fatal("runner called for invalid package")
				return "", "", nil
			}}
			if _, err := installer.Install(context.Background(), pkg, ""); err == nil {
				t.Fatal("accepted invalid package")
			}
		})
	}
}
func TestInstallRunnerEnvironmentAndDirectFallback(t *testing.T) {
	t.Setenv("GOPROXY", "https://proxy.example")
	t.Setenv("GOPRIVATE", "old")
	t.Setenv("GOBIN", "old-bin")
	calls := 0
	installer := Installer{Runner: func(_ context.Context, argv, env []string) (string, string, error) {
		calls++
		if !reflect.DeepEqual(argv, []string{"go", "install", "ofam.dev/o-sqlite@latest"}) {
			t.Fatalf("argv %v", argv)
		}
		if envValue(env, "GOPRIVATE") != "old,ofam.dev" || envValue(env, "GOBIN") != "/target/bin" {
			t.Fatalf("environment %v", env)
		}
		if calls == 1 {
			return "first output\n", "proxy failed\n", errors.New("proxy")
		}
		if envValue(env, "GOPROXY") != "direct" {
			t.Fatal("missing direct fallback")
		}
		return "second output\n", "", nil
	}}
	got, err := installer.Install(context.Background(), "ofam.dev/o-sqlite@latest", "/target/bin")
	if err != nil || got.Attempts != 2 || got.Stdout != "first output\nsecond output\n" || got.Stderr != "proxy failed\n" {
		t.Fatalf("result %+v, %v", got, err)
	}
}
func TestInstallFailureAndCancellation(t *testing.T) {
	t.Setenv("GOPROXY", "direct")
	t.Setenv("GOBIN", "inherited")
	cause := errors.New("failed")
	installer := Installer{Runner: func(_ context.Context, _ []string, env []string) (string, string, error) {
		if envValue(env, "GOBIN") != "inherited" {
			t.Fatal("empty binDir changed GOBIN")
		}
		return "out", "permission denied", cause
	}}
	got, err := installer.Install(context.Background(), "ofam.dev/o-json@latest", "")
	if !errors.Is(err, cause) || got.Attempts != 1 || got.Stderr != "permission denied" {
		t.Fatalf("result %+v, %v", got, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	installer.Runner = func(context.Context, []string, []string) (string, string, error) {
		cancel()
		return "", "cancelled", cause
	}
	got, err = installer.Install(ctx, "ofam.dev/o-json@latest", "")
	if !errors.Is(err, context.Canceled) || got.Attempts != 1 {
		t.Fatalf("cancel %+v, %v", got, err)
	}
	got, err = installer.Install(ctx, "ofam.dev/o-json@latest", "")
	if !errors.Is(err, context.Canceled) || got.Attempts != 0 {
		t.Fatal("started cancelled install")
	}
}
