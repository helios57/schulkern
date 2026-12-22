package catalog

import (
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// ErrStale refuses a save of the settings whose form was opened on another state than the one stored now (issue 364,
// REQ-CUST-GOV-024, DATA-MODEL §1.6): the request carries what the form was opened with, and the save compares it with what is
// stored after it has locked the row, so of two admins the second is told instead of overwriting the first.
var ErrStale = status.Error(codes.Aborted, "stale")
