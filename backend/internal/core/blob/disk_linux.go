//go:build linux

package blob

import "syscall"

// FreeFraction is the share of the blob volume that is still free (the /readyz check: above 10 %).
func (s *Store) FreeFraction() (float64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(s.root.Name(), &st); err != nil {
		return 0, err
	}
	if st.Blocks == 0 {
		return 1, nil
	}
	return float64(st.Bavail) / float64(st.Blocks), nil
}
