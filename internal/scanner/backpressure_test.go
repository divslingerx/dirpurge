package scanner

import (
	"fmt"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/divslingerx/dirpurge/internal/config"
)

func newProjectScanner(t *testing.T, projects int) *Scanner {
	t.Helper()
	dir := t.TempDir()
	for i := range projects {
		CreateTestDir(t, filepath.Join(dir, fmt.Sprintf("p%d", i), "vendor"))
	}
	return New(&config.Config{Directory: dir, TargetFolders: []string{"vendor"}, Workers: 2})
}

func TestResults_AreNotDroppedForSlowConsumer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) { // Fake clock, so the sleep is instant
		const projects = 150 // More than the results buffer holds
		results := newProjectScanner(t, projects).Start()
		time.Sleep(time.Minute)
		if got := len(CollectResults(t, results, 5*time.Second)); got != projects {
			t.Errorf("got %d results, want %d", got, projects)
		}
	})
}

func TestStop_ReleasesBlockedResults(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newProjectScanner(t, 150)
		s.Start() // Never read; synctest fails if goroutines stay blocked
		synctest.Wait()
		s.Stop()
		s.Stop() // Must be safe to call twice
	})
}

func TestScan_FindsEverythingWhenQueueOverflows(t *testing.T) {
	const projects = 1500 // More than the work queue holds
	results := newProjectScanner(t, projects).Start()
	if got := len(CollectResults(t, results, 20*time.Second)); got != projects {
		t.Errorf("got %d results, want %d", got, projects)
	}
}

func TestStop_EndsScanEarly(t *testing.T) {
	s := newProjectScanner(t, 0)
	CreateTestDir(t, filepath.Join(s.config.Directory, "vendor"))
	s.Stop()
	CollectResults(t, s.Start(), 5*time.Second) // Must still close the results
	if found := s.Found(); found != 0 {
		t.Errorf("found %d folders after Stop, want 0", found)
	}
}
