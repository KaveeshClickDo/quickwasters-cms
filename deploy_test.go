package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// A build CI publishes is checked against one the deploy makes here, byte for byte, so both build the program with
// deploy/build.sh, the one place its build settings are written, and neither builds it any other way.
func TestDeployAndCIBuildTheSameWay(t *testing.T) {
	// code reads a shell script or the CI file without its comment lines.
	code := func(name string) []string {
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
	goBuild := regexp.MustCompile(`\bgo build\b`)
	count := func(lines []string, match func(string) bool) (n int) {
		for _, line := range lines {
			if match(line) {
				n++
			}
		}
		return n
	}

	recipe := code("deploy/build.sh")
	if n := count(recipe, goBuild.MatchString); n != 1 {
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

	ci := code(".github/workflows/ci.yml")
	if n := count(ci, func(l string) bool { return strings.Contains(l, "sh deploy/build.sh") }); n != 2 {
		t.Errorf("ci.yml builds with deploy/build.sh %d times, want 2 (the check and the publish)", n)
	}
	deploy := code("deploy/deploy.sh")
	if count(deploy, func(l string) bool { return strings.Contains(l, `recipe="$src/deploy/build.sh"`) }) != 1 ||
		count(deploy, func(l string) bool { return strings.Contains(l, `sh "$recipe"`) }) != 1 {
		t.Error("deploy.sh doesn't build with the commit's deploy/build.sh")
	}
	for name, lines := range map[string][]string{"ci.yml": ci, "deploy.sh": deploy} {
		if count(lines, goBuild.MatchString) > 0 {
			t.Errorf("%s runs go build itself; build with deploy/build.sh", name)
		}
	}
}
