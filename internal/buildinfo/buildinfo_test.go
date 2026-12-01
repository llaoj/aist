package buildinfo

import (
	"fmt"
	"runtime"
	"testing"
)

func TestUserAgent(t *testing.T) {
	orig := Default
	t.Cleanup(func() { Default = orig })

	Set("v0.7.7", "abc1234", "2026-11-26")
	want := fmt.Sprintf("aist/v0.7.7 (%s; %s)", runtime.GOOS, runtime.GOARCH)
	if got := UserAgent(); got != want {
		t.Fatalf("UserAgent() = %q, want %q", got, want)
	}

	Set("  ", "", "")
	wantFallback := fmt.Sprintf("aist/unknown (%s; %s)", runtime.GOOS, runtime.GOARCH)
	if got := UserAgent(); got != wantFallback {
		t.Fatalf("UserAgent() fallback = %q, want %q", got, wantFallback)
	}
}

func TestIsNewerVersion(t *testing.T) {
	cases := []struct {
		candidate string
		current   string
		want      bool
	}{
		{"v0.7.12", "v0.7.10", true},
		{"v0.8.0", "v0.7.12", true},
		{"v1.0.0", "v0.99.99", true},
		{"0.7.12", "v0.7.11", true},
		{"v0.7.12", "v0.7.12", false},
		{"v0.7.11", "v0.7.12", false},
		{"v0.7.12", "unknown", false},
		{"v0.7.12", "dev", false},
		{"unknown", "v0.7.10", false},
		{"", "v0.7.10", false},
		{"v0.7.13-rc1", "v0.7.12", false},
		{"v0.7.13", "v0.7.12-dirty", false},
		{"v0.7.13+meta", "v0.7.12", false},
		{"v0.7", "v0.6.9", false},
		{"v0.7.12.1", "v0.7.12", false},
	}
	for _, tc := range cases {
		if got := IsNewerVersion(tc.candidate, tc.current); got != tc.want {
			t.Fatalf("IsNewerVersion(%q, %q) = %v, want %v", tc.candidate, tc.current, got, tc.want)
		}
	}
}
