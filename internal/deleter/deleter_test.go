package deleter

import (
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestDelete_RemovesOnlyTheFolder(t *testing.T) {
	root := t.TempDir()
	target, outside := filepath.Join(root, "target"), filepath.Join(root, "outside")
	for _, dir := range []string{filepath.Join(target, "sub"), outside} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// Linked packages point outside the folder, and must survive
	if err := os.Symlink(outside, filepath.Join(target, "link")); err != nil {
		t.Logf("continuing without a symlink: %v", err)
	}

	if err := New(false).Delete(target); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Error("folder still exists")
	}
	if _, err := os.Stat(outside); err != nil {
		t.Errorf("deleted a folder that was only linked to: %v", err)
	}
}

func TestDelete_DryRunRemovesNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) { // Fake clock, so the delay is instant
		d := New(true)
		d.remove = func(string) error {
			t.Error("dry run removed a folder")
			return nil
		}
		if err := d.Delete("x"); err != nil {
			t.Error(err)
		}
	})
}

func TestDelete_RetriesBriefly(t *testing.T) {
	errBusy := errors.New("busy")
	for name, tt := range map[string]struct {
		failures, wantCalls int
		wantErr             error
	}{
		"succeeds on the last attempt": {deleteAttempts - 1, deleteAttempts, nil},
		"gives up":                     {deleteAttempts, deleteAttempts, errBusy},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				calls := 0
				d := New(false)
				d.remove = func(string) error {
					if calls++; calls <= tt.failures {
						return errBusy
					}
					return nil
				}
				if err := d.Delete("x"); !errors.Is(err, tt.wantErr) || calls != tt.wantCalls {
					t.Errorf("error %v after %d attempts, want %v after %d", err, calls, tt.wantErr, tt.wantCalls)
				}
			})
		})
	}
}

func TestDelete_LimitsConcurrentDeletes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var running, finished atomic.Int32
		d := New(false)
		d.remove = func(string) error {
			if n := running.Add(1); n > MaxConcurrentDeletes {
				t.Errorf("%d deletes ran at once, want at most %d", n, MaxConcurrentDeletes)
			}
			time.Sleep(time.Second)
			running.Add(-1)
			finished.Add(1)
			return nil
		}
		const deletes = MaxConcurrentDeletes * 3
		for range deletes {
			go d.Delete("x")
		}
		time.Sleep(time.Minute)
		if finished.Load() != deletes {
			t.Errorf("%d deletes finished, want %d", finished.Load(), deletes)
		}
	})
}
