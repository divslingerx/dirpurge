package scanner

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// CreateTestFile creates a file with the given content in an existing directory
func CreateTestFile(t *testing.T, dir, filename, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, filename), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// CreateTestDir creates a directory and any missing parents
func CreateTestDir(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

// CollectResults collects all results from a channel with a timeout.
// It fails the test if the scanner does not close the channel in time.
func CollectResults(t *testing.T, ch <-chan *NodeModule, timeout time.Duration) []*NodeModule {
	t.Helper()
	var results []*NodeModule
	deadline := time.After(timeout)
	for {
		select {
		case result, ok := <-ch:
			if !ok {
				return results
			}
			results = append(results, result)
		case <-deadline:
			t.Fatalf("Timeout collecting results after %v (got %d results)", timeout, len(results))
		}
	}
}
