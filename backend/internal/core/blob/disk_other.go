//go:build !linux

package blob

// FreeFraction is measured only on Linux, where the installation runs; elsewhere it reports free.
func (s *Store) FreeFraction() (float64, error) { return 1, nil }
