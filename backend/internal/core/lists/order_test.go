package lists

import (
	"slices"
	"testing"
)

// The classes stand in the order a person expects (REQ-CUST-GOV-052).
func TestNaturally(t *testing.T) {
	want := []string{"", "1. Klasse", "2. Klasse", "2. Klasse a", "10. Klasse", "Basisstufe", "OS 7/8", "OS 7/10", "os 8/9", "Ä"}
	got := slices.Clone(want)
	slices.Reverse(got)
	slices.SortFunc(got, naturally)
	if !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
}
