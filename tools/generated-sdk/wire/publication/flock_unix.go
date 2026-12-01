//go:build unix

package publication

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"syscall"
)

const processLockPath = "tools/generated-sdk/.transactions/wire.flock"

var errLiveWireTransaction = errors.New("another Wire publication transaction is currently running")

func flockFD(file *os.File) (int, error) {
	rawFD := file.Fd()
	if rawFD > uintptr(math.MaxInt) {
		return 0, errors.New("invalid Wire process lock file descriptor")
	}
	return int(rawFD), nil
}

func lockOpenProcessLockFile(file *os.File) (*os.File, error) {
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	if !info.Mode().IsRegular() {
		_ = file.Close()
		return nil, errors.New("wire publication process lock is not a regular file")
	}
	fd, err := flockFD(file)
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	if err := syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = file.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			return nil, errLiveWireTransaction
		}
		return nil, err
	}
	return file, nil
}

func acquireProcessLock(repoRoot string) (*os.File, error) {
	flockPath := filepath.Join(repoRoot, filepath.FromSlash(processLockPath))
	if err := os.MkdirAll(filepath.Dir(flockPath), 0o750); err != nil {
		return nil, err
	}
	// #nosec G304 -- flockPath is constructed from a fixed repository-contained transaction path.
	file, err := os.OpenFile(flockPath, os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil, err
	}
	return lockOpenProcessLockFile(file)
}

func probeExistingProcessLock(repoRoot string) (*os.File, bool, error) {
	flockPath := filepath.Join(repoRoot, filepath.FromSlash(processLockPath))
	// #nosec G304 -- flockPath is constructed from a fixed repository-contained transaction path.
	file, err := os.OpenFile(flockPath, os.O_RDWR|syscall.O_NOFOLLOW, 0)
	if errors.Is(err, os.ErrPermission) || errors.Is(err, syscall.EROFS) {
		// #nosec G304 -- flockPath is constructed from a fixed repository-contained transaction path.
		file, err = os.OpenFile(flockPath, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	}
	if os.IsNotExist(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, true, err
	}
	lockedFile, lockErr := lockOpenProcessLockFile(file)
	if lockErr != nil {
		return nil, true, lockErr
	}
	return lockedFile, true, nil
}

func releaseProcessLock(file *os.File) error {
	if file == nil {
		return nil
	}
	fd, err := flockFD(file)
	var unlockErr error
	if err != nil {
		unlockErr = err
	} else {
		unlockErr = syscall.Flock(fd, syscall.LOCK_UN)
	}
	return errors.Join(unlockErr, file.Close())
}
