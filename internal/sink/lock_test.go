package sink

import (
	"fmt"
	"path/filepath"
	"sync"
	"testing"
)

func TestLockSinkPathConcurrentAndZeroLeak(t *testing.T) {
	dir := t.TempDir()
	var wg sync.WaitGroup
	const goroutines = 32

	// Hammer the same path concurrently + distinct ephemeral paths
	shared := filepath.Join(dir, "shared.jsonl")
	counter := 0
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			unlock := lockSinkPath(shared)
			counter++
			unlock()

			ephemeral := filepath.Join(dir, fmt.Sprintf("ephemeral_%d.jsonl", id))
			unlockE := lockSinkPath(ephemeral)
			unlockE()
		}(i)
	}
	wg.Wait()

	if counter != goroutines {
		t.Fatalf("expected counter=%d, got %d", goroutines, counter)
	}

	fileLocksMu.Lock()
	remaining := len(fileLocks)
	fileLocksMu.Unlock()
	if remaining != 0 {
		t.Fatalf("expected 0 idle file locks in registry after all unlocks, got %d", remaining)
	}
}
