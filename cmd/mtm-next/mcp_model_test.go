package main

import (
	"slices"
	"testing"
)

func TestStdioPaneArgvKeepsFallbackExecutableLiteral(t *testing.T) {
	fallback := "unconfigured harness; echo other"
	if got := stdioPaneArgv(fallback, " UNCONFIGURED HARNESS; ECHO OTHER ", ""); !slices.Equal(got, []string{fallback}) {
		t.Fatalf("fallback argv = %q, want one executable name", got)
	}
	custom := "printf '%s' 'quoted arg'"
	if got := stdioPaneArgv(custom, "omp", custom); !slices.Equal(got, []string{"/bin/sh", "-c", custom}) {
		t.Fatalf("custom argv = %q, want the shell command", got)
	}
}
