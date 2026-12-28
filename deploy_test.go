package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// codeLines reads a shell script or the CI file without its comment lines.
func codeLines(t *testing.T, name string) []string {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, line := range strings.Split(string(b), "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "#") {
			lines = append(lines, line)
		}
	}
	return lines
}

// countLines counts the lines that match.
func countLines(lines []string, match func(string) bool) (n int) {
	for _, line := range lines {
		if match(line) {
			n++
		}
	}
	return n
}

// has counts the lines that contain s.
func has(lines []string, s string) int {
	return countLines(lines, func(l string) bool { return strings.Contains(l, s) })
}

// The server runs a program CI built only if it's byte for byte the one the deploy builds here, so both build it
// with deploy/build.sh, the one place its build settings are written, and neither builds it any other way.
func TestDeployAndCIBuildTheSameWay(t *testing.T) {
	goBuild := regexp.MustCompile(`\bgo build\b`)

	recipe := codeLines(t, "deploy/build.sh")
	if n := countLines(recipe, goBuild.MatchString); n != 1 {
		t.Fatalf("deploy/build.sh runs go build %d times, want once", n)
	}
	for _, line := range recipe {
		if !goBuild.MatchString(line) {
			continue
		}
		for _, s := range []string{"CGO_ENABLED=0", "GOOS=linux", "GOARCH=amd64", "GOAMD64=v1", "-trimpath", "-buildvcs=false"} {
			if !strings.Contains(line, s) {
				t.Errorf("deploy/build.sh builds without %s", s)
			}
		}
	}

	ci := codeLines(t, ".github/workflows/ci.yml")
	if n := has(ci, "sh deploy/build.sh"); n != 2 {
		t.Errorf("ci.yml builds with deploy/build.sh %d times, want 2 (the check and the publish)", n)
	}
	deploy := codeLines(t, "deploy/deploy.sh")
	if has(deploy, `recipe="$src/deploy/build.sh"`) != 1 || has(deploy, `sh "$recipe"`) == 0 {
		t.Error("deploy.sh doesn't build with the commit's deploy/build.sh")
	}
	if has(deploy, `GOTOOLCHAIN="$gover" sh "$recipe"`) != 1 {
		t.Error("deploy.sh doesn't build with CI's Go version when the server is to download CI's build")
	}
	for name, lines := range map[string][]string{"ci.yml": ci, "deploy.sh": deploy} {
		if countLines(lines, goBuild.MatchString) > 0 {
			t.Errorf("%s runs go build itself; build with deploy/build.sh", name)
		}
	}
}

// The deploy downloads CI's build from where CI puts it: the program as quickwasters-cms-<commit> on the pre-release
// main-builds, and the Go version it was built with beside it, in quickwasters-cms-<commit>.go-version.
func TestDeployDownloadsWhatCIPublishes(t *testing.T) {
	ci := codeLines(t, ".github/workflows/ci.yml")
	for _, s := range []string{`out="$RUNNER_TEMP/quickwasters-cms-$GITHUB_SHA"`, `go env GOVERSION >"$out.go-version"`, `gh release upload main-builds "$out" "$out.go-version"`} {
		if has(ci, s) == 0 {
			t.Errorf("ci.yml doesn't have %s", s)
		}
	}
	deploy := codeLines(t, "deploy/deploy.sh")
	for _, s := range []string{"/releases/download/main-builds/quickwasters-cms-%s", `"$1.go-version"`} {
		if has(deploy, s) == 0 {
			t.Errorf("deploy.sh doesn't have %s", s)
		}
	}
}
