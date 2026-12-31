package deleter

import (
	"fmt"
	"os"
	"time"
)

const (
	deleteAttempts = 3
	retryDelay     = 100 * time.Millisecond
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

	// Retry briefly, since another process may hold a file open for a moment.
	// Never fall back to a shell command: cmd.exe would interpret characters
	// such as & in the path.
	var err error
	for attempt := 0; attempt < deleteAttempts; attempt++ {
		if attempt > 0 {
			time.Sleep(retryDelay)
		}
		if err = os.RemoveAll(path); err == nil {
			return nil
		}
	}
	return fmt.Errorf("failed to delete %s: %w", path, err)
}
