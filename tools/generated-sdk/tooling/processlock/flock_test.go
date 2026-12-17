package processlock

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestAcquireProbeAndRelease(t *testing.T) {
	root := t.TempDir()
	lockPath := filepath.Join(root, ".transactions", "test.flock")

	probe, existed, err := ProbeExisting(lockPath)
	if err != nil || existed || probe != nil {
		t.Fatalf("ProbeExisting(missing) = (%v, %t, %v), want (nil, false, nil)", probe, existed, err)
	}
	if _, statErr := os.Lstat(filepath.Dir(lockPath)); !errors.Is(statErr, fs.ErrNotExist) {
		t.Fatalf("ProbeExisting created parent directory on clean root: %v", statErr)
	}

	lock, err := Acquire(lockPath)
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	if lock == nil {
		t.Skip("advisory process locks are unavailable on this platform")
	}

	if _, err := Acquire(lockPath); !errors.Is(err, ErrLocked) {
		t.Fatalf("contended Acquire error = %v, want %v", err, ErrLocked)
	}
	if _, existed, err := ProbeExisting(lockPath); !existed || !errors.Is(err, ErrLocked) {
		t.Fatalf("contended ProbeExisting = (existed=%t, err=%v), want (true, %v)", existed, err, ErrLocked)
	}

	if err := lock.Release(); err != nil {
		t.Fatalf("Release: %v", err)
	}
	if err := lock.Release(); err != nil {
		t.Fatalf("second Release: %v", err)
	}

	probe, existed, err = ProbeExisting(lockPath)
	if err != nil || !existed || probe == nil {
		t.Fatalf("ProbeExisting(unlocked) = (%v, %t, %v), want (non-nil, true, nil)", probe, existed, err)
	}
	if err := probe.Release(); err != nil {
		t.Fatalf("probe.Release: %v", err)
	}
}
