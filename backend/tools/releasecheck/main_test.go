package main

import (
	"strings"
	"testing"
)

func TestResidentBytes(t *testing.T) {
	const status = "Name:\tschulkern\nVmHWM:\t   44352 kB\nVmRSS:\t   32640 kB\nRssAnon:\t    8832 kB\n"
	if n, err := residentBytes(status); err != nil || n != 32640<<10 {
		t.Errorf("%d, %v", n, err)
	}
	// Without the line nothing is measured; it is never zero bytes and fine.
	if _, err := residentBytes(strings.ReplaceAll(status, "VmRSS", "Other")); err == nil {
		t.Error("a status without VmRSS counts as measured")
	}
}

func TestFeatureList(t *testing.T) {
	if got := featureList("# every feature\nepochs\n\n  schedules # half-days\n"); got != "epochs,schedules" {
		t.Errorf("%q", got)
	}
}
