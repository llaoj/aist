package buildinfo

import (
	"fmt"
	"runtime"
	"strconv"
	"strings"
)

// Info holds build metadata injected at link time.
type Info struct {
	Version   string
	Commit    string
	BuildDate string
}

// Default is the process-wide build information.
var Default = Info{
	Version:   "unknown",
	Commit:    "unknown",
	BuildDate: "unknown",
}

// Set updates the process-wide build information.
func Set(version, commit, buildDate string) {
	Default.Version = version
	Default.Commit = commit
	Default.BuildDate = buildDate
}

// UserAgent returns the HTTP User-Agent string identifying this aist client.
func UserAgent() string {
	version := strings.TrimSpace(Default.Version)
	if version == "" {
		version = "unknown"
	}
	return fmt.Sprintf("aist/%s (%s; %s)", version, runtime.GOOS, runtime.GOARCH)
}

// IsNewerVersion reports whether candidate is a strictly newer stable vMAJOR.MINOR.PATCH release than current.
func IsNewerVersion(candidate, current string) bool {
	next, ok := parseStableVersion(candidate)
	if !ok {
		return false
	}
	cur, ok := parseStableVersion(current)
	if !ok {
		return false
	}
	for i := range next {
		if next[i] != cur[i] {
			return next[i] > cur[i]
		}
	}
	return false
}

func parseStableVersion(raw string) ([3]int, bool) {
	var parsed [3]int
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "v")
	if s == "" || strings.ContainsAny(s, "-+") {
		return parsed, false
	}
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return parsed, false
	}
	for i, part := range parts {
		if part == "" {
			return parsed, false
		}
		for j := 0; j < len(part); j++ {
			if part[j] < '0' || part[j] > '9' {
				return parsed, false
			}
		}
		n, err := strconv.Atoi(part)
		if err != nil {
			return parsed, false
		}
		parsed[i] = n
	}
	return parsed, true
}
