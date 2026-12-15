//go:build unix

package csv

import (
	"errors"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestReaderRejectsFIFO(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fifo")
	command := exec.Command("mkfifo", path)
	if err := command.Run(); err != nil {
		t.Fatalf("make FIFO: %v", err)
	}
	if _, err := NewReaderFromPath(path); !errors.Is(err, ErrUnavailableStream) {
		t.Fatalf("FIFO: %v", err)
	}
}
