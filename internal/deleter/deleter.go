package deleter

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"time"
)

// Deleter handles safe deletion of directories
type Deleter struct {
	dryRun bool
}

// New creates a new deleter instance
func New(dryRun bool) *Deleter {
	return &Deleter{
		dryRun: dryRun,
	}
}

// Delete removes a directory and all its contents
func (d *Deleter) Delete(path string) error {
	if d.dryRun {
		// Simulate deletion with random delay
		delay := time.Duration(200+time.Now().UnixNano()%3800) * time.Millisecond
		time.Sleep(delay)
		return nil
	}

	// Use platform-specific deletion
	var err error
	switch runtime.GOOS {
	case "windows":
		err = d.deleteWindows(path)
	default:
		err = d.deleteUnix(path)
	}

	return err
}

// deleteWindows uses Windows-specific deletion
func (d *Deleter) deleteWindows(path string) error {
	// Try native Go removal first
	err := os.RemoveAll(path)
	if err == nil {
		return nil
	}

	// Fall back to rmdir command for stubborn directories
	cmd := exec.Command("cmd", "/c", "rmdir", "/s", "/q", path)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("failed to delete %s: %v (output: %s)", path, err, output)
	}
	return nil
}

// deleteUnix uses Unix-specific deletion
func (d *Deleter) deleteUnix(path string) error {
	// Try native Go removal first
	err := os.RemoveAll(path)
	if err == nil {
		return nil
	}

	// Fall back to rm command for stubborn directories
	cmd := exec.Command("rm", "-rf", path)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("failed to delete %s: %v (output: %s)", path, err, output)
	}
	return nil
}

// BatchDelete deletes multiple directories concurrently
func (d *Deleter) BatchDelete(paths []string, progress func(path string, err error)) {
	for _, path := range paths {
		err := d.Delete(path)
		if progress != nil {
			progress(path, err)
		}
	}
}