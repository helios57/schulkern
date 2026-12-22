package testfx

import (
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Stale reports whether a save was refused because somebody else saved since its form was opened (DATA-MODEL §1.6).
func Stale(err error) bool {
	return status.Code(err) == codes.Aborted && status.Convert(err).Message() == "stale"
}

// OneSaves runs the saves of two admins who opened the same state at the same moment: one is saved, the other is refused as
// stale, whichever comes first. It returns the number of the one that was saved (0 or 1).
func OneSaves(t *testing.T, saves [2]func() error) int {
	t.Helper()
	var errs [2]error
	done := make(chan struct{}, len(saves))
	for i, save := range saves {
		go func() {
			errs[i] = save()
			done <- struct{}{}
		}()
	}
	for range saves {
		<-done
	}
	switch {
	case errs[0] == nil && Stale(errs[1]):
		return 0
	case errs[1] == nil && Stale(errs[0]):
		return 1
	}
	t.Fatalf("one save goes through, the other is stale: %v, %v", errs[0], errs[1])
	return -1
}
