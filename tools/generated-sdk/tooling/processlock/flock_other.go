//go:build !unix

package processlock

// Acquire is a no-op on platforms without Unix flock support.
func Acquire(string) (*Lock, error) {
	return nil, nil
}

// ProbeExisting is a no-op on platforms without Unix flock support.
func ProbeExisting(string) (*Lock, bool, error) {
	return nil, false, nil
}

// Release is a no-op on platforms without Unix flock support.
func (*Lock) Release() error {
	return nil
}
