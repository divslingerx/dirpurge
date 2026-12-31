//go:build unix

package scanner

import (
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestPackageJSON_NamedPipeDoesNotHangScan(t *testing.T) {
	s := newProjectScanner(t, 0)
	s.opts.Config.TargetFolders = []string{"node_modules"}
	dir := s.opts.Config.Directory
	CreateTestDir(t, filepath.Join(dir, "node_modules"))
	if err := syscall.Mkfifo(filepath.Join(dir, "package.json"), 0o644); err != nil {
		t.Skipf("cannot create a named pipe: %v", err)
	}
	if got := len(CollectResults(t, s.Start(), 3*time.Second)); got != 1 {
		t.Errorf("got %d results, want 1", got)
	}
}
