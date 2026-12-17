//go:build unix

package processlock

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"syscall"
)

func flockFD(file *os.File) (int, error) {
	rawFD := file.Fd()
	if rawFD > uintptr(math.MaxInt) {
		return 0, errors.New("invalid process lock file descriptor")
	}
	return int(rawFD), nil
}

func lockOpenFile(file *os.File) (*Lock, error) {
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	if !info.Mode().IsRegular() {
		_ = file.Close()
		return nil, errors.New("process lock path is not a regular file")
	}
	fd, err := flockFD(file)
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	if err := syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = file.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			return nil, ErrLocked
		}
		return nil, err
	}
	return &Lock{file: file}, nil
}

// Acquire creates lockPath if needed and acquires a non-blocking exclusive advisory lock.
func Acquire(lockPath string) (*Lock, error) {
	if err := os.MkdirAll(filepath.Dir(lockPath), 0o750); err != nil {
		return nil, err
	}
	// #nosec G304 -- lockPath is constructed from a fixed repository-contained transaction path.
	file, err := os.OpenFile(lockPath, os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil, err
	}
	return lockOpenFile(file)
}

// ProbeExisting acquires a non-blocking exclusive advisory lock on lockPath only if it already exists.
func ProbeExisting(lockPath string) (*Lock, bool, error) {
	// #nosec G304 -- lockPath is constructed from a fixed repository-contained transaction path.
	file, err := os.OpenFile(lockPath, os.O_RDWR|syscall.O_NOFOLLOW, 0)
	if errors.Is(err, os.ErrPermission) || errors.Is(err, syscall.EROFS) {
		// #nosec G304 -- lockPath is constructed from a fixed repository-contained transaction path.
		file, err = os.OpenFile(lockPath, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	}
	if os.IsNotExist(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, true, err
	}
	lock, lockErr := lockOpenFile(file)
	if lockErr != nil {
		return nil, true, lockErr
	}
	return lock, true, nil
}

// Release unlocks and closes the underlying advisory lock file.
func (l *Lock) Release() error {
	if l == nil || l.file == nil {
		return nil
	}
	file := l.file
	l.file = nil
	fd, err := flockFD(file)
	var unlockErr error
	if err != nil {
		unlockErr = err
	} else {
		unlockErr = syscall.Flock(fd, syscall.LOCK_UN)
	}
	return errors.Join(unlockErr, file.Close())
}
