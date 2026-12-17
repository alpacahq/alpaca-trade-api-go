package processlock

import (
	"errors"
	"os"
)

// ErrLocked is returned when another process currently holds the advisory lock.
var ErrLocked = errors.New("process lock is already held")

// Lock holds an acquired advisory process lock file.
type Lock struct {
	file *os.File
}
