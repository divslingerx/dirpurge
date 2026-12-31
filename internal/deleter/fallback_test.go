//go:build !windows

package deleter

import (
	"os"
	"path/filepath"
	"testing"
)

// Passing a path to an external command risks shell interpretation (notably
// cmd.exe on Windows), so a failed delete must return an error instead.
func TestDelete_FailureDoesNotRunExternalCommand(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root bypasses directory permissions")
	}

	// Put a fake rm first on PATH that records being called.
	bin := t.TempDir()
	marker := filepath.Join(bin, "called")
	script := "#!/bin/sh\n: > '" + marker + "'\n"
	if err := os.WriteFile(filepath.Join(bin, "rm"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	parent := t.TempDir()
	target := filepath.Join(parent, "target")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(parent, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(parent, 0o755) })

	if err := New(false).Delete(target); err == nil {
		t.Error("Delete() = nil, want an error")
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("Delete() ran an external command")
	}
}
