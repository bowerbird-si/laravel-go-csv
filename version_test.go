package csv

import (
	"os"
	"strings"
	"testing"
)

func TestVersionMatchesRelease(t *testing.T) {
	data, err := os.ReadFile("CHANGELOG.md")
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		if !strings.HasPrefix(line, "## [") || !strings.Contains(line, "] - ") {
			continue
		}
		if !strings.HasPrefix(line, "## ["+Version+"] - ") {
			t.Fatalf("Version = %q, latest release is %s", Version, line)
		}
		return
	}
	t.Fatal("no dated release in CHANGELOG.md")
}
