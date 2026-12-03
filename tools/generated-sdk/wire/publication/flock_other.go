//go:build !unix

package publication

import (
	"errors"
	"os"
)

var errLiveWireTransaction = errors.New("another Wire publication transaction is currently running")

func acquireProcessLock(string) (*os.File, error) {
	return nil, nil
}

func probeExistingProcessLock(string) (*os.File, bool, error) {
	return nil, false, nil
}

func releaseProcessLock(*os.File) error {
	return nil
}
