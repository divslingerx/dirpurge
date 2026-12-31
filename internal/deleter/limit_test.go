package deleter

import (
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestDelete_LimitsConcurrentDeletes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) { // Fake clock, so the sleep is instant
		var running, peak, finished atomic.Int32
		d := New(false)
		d.remove = func(string) error {
			peak.Store(max(peak.Load(), running.Add(1)))
			time.Sleep(time.Second)
			running.Add(-1)
			finished.Add(1)
			return nil
		}
		const deletes = maxConcurrentDeletes * 3
		for range deletes {
			go d.Delete("x")
		}
		time.Sleep(time.Minute)
		if peak.Load() > maxConcurrentDeletes {
			t.Errorf("%d deletes ran at once, want at most %d", peak.Load(), maxConcurrentDeletes)
		}
		if finished.Load() != deletes {
			t.Errorf("%d deletes finished, want %d", finished.Load(), deletes)
		}
	})
}
