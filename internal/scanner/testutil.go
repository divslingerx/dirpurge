package scanner

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestFileTree represents a directory structure for testing
type TestFileTree map[string]interface{}

// CreateTestFileTree creates a temporary directory structure based on the provided tree.
// Files are represented as strings (content), directories as nested maps.
//
// Example:
//
//	tree := TestFileTree{
//	    "project1": TestFileTree{
//	        "node_modules": TestFileTree{
//	            "package": TestFileTree{
//	                "index.js": "content",
//	            },
//	        },
//	        "package.json": `{"name": "project1"}`,
//	    },
//	}
func CreateTestFileTree(t *testing.T, root string, tree TestFileTree) {
	t.Helper()

	for name, content := range tree {
		path := filepath.Join(root, name)

		switch v := content.(type) {
		case string:
			// It's a file
			if err := os.WriteFile(path, []byte(v), 0644); err != nil {
				t.Fatalf("Failed to create test file %s: %v", path, err)
			}
		case TestFileTree:
			// It's a directory
			if err := os.MkdirAll(path, 0755); err != nil {
				t.Fatalf("Failed to create test directory %s: %v", path, err)
			}
			CreateTestFileTree(t, path, v)
		default:
			t.Fatalf("Invalid tree node type for %s: %T", name, v)
		}
	}
}

// CreateTestFile creates a file with the given content in the specified directory
func CreateTestFile(t *testing.T, dir, filename, content string) string {
	t.Helper()
	path := filepath.Join(dir, filename)
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatalf("Failed to create test file %s: %v", path, err)
	}
	return path
}

// CreateTestDir creates a directory at the given path
func CreateTestDir(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0755); err != nil {
		t.Fatalf("Failed to create test directory %s: %v", path, err)
	}
}

// WaitForChannel waits for a value on a channel with a timeout
func WaitForChannel[T any](t *testing.T, ch <-chan T, timeout time.Duration, name string) T {
	t.Helper()
	select {
	case val := <-ch:
		return val
	case <-time.After(timeout):
		var zero T
		t.Fatalf("Timeout waiting for %s after %v", name, timeout)
		return zero
	}
}

// CollectResults collects all results from a channel with a timeout.
// It returns when the channel is closed OR when no new results arrive for idleTimeout.
func CollectResults(t *testing.T, ch <-chan *NodeModule, timeout time.Duration) []*NodeModule {
	t.Helper()
	var results []*NodeModule
	deadline := time.After(timeout)
	idleTimeout := 500 * time.Millisecond // Wait this long between results before assuming done

	for {
		select {
		case result, ok := <-ch:
			if !ok {
				// Channel closed, we're done
				return results
			}
			results = append(results, result)
			// Reset idle timer by continuing the loop
		case <-time.After(idleTimeout):
			// No new results for idleTimeout, assume we're done
			return results
		case <-deadline:
			t.Fatalf("Timeout collecting results after %v (got %d results)", timeout, len(results))
			return results
		}
	}
}

// DrainChannel drains all remaining values from a channel without blocking
func DrainChannel[T any](ch <-chan T) {
	for {
		select {
		case <-ch:
			// Drain
		default:
			return
		}
	}
}

// AssertPathExists checks if a path exists
func AssertPathExists(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); os.IsNotExist(err) {
		t.Errorf("Expected path to exist: %s", path)
	}
}

// AssertPathNotExists checks if a path does not exist
func AssertPathNotExists(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("Expected path to not exist: %s", path)
	}
}

// FindResult finds a result by path in a slice of NodeModules
func FindResult(results []*NodeModule, path string) *NodeModule {
	for _, r := range results {
		if r.Path == path {
			return r
		}
	}
	return nil
}

// CountResults counts results matching a predicate
func CountResults(results []*NodeModule, predicate func(*NodeModule) bool) int {
	count := 0
	for _, r := range results {
		if predicate(r) {
			count++
		}
	}
	return count
}
