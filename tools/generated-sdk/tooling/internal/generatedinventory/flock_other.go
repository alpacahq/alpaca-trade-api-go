//go:build !unix

package generatedinventory

import (
	"errors"
	"os"
)

var errLiveInventoryTransaction = errors.New("another generated SDK inventory transaction is currently running")

func acquireInventoryProcessLock(string) (*os.File, error) {
	return nil, nil
}

func probeExistingInventoryProcessLock(string) (*os.File, bool, error) {
	return nil, false, nil
}

func releaseInventoryProcessLock(*os.File) error {
	return nil
}
