package special

import (
	"testing"

	"google.golang.org/grpc/status"
)

// The one table of what an enrolment becomes (REQ-CUST-ACAD-112).
func TestOutcome(t *testing.T) {
	for _, x := range []struct {
		what string
		e    entry
		want string
	}{
		{"the teacher, without a maximum", entry{holds: true}, confirmed},
		{"the teacher before the window, a place is free", entry{holds: true, before: true, max: 2, free: 1}, confirmed},
		{"the teacher, no place is free", entry{holds: true, inside: true, max: 2}, "full"},
		{"the teacher beside another offering of hers", entry{holds: true, inside: true, clash: true}, confirmed},
		{"the family before the window", entry{family: true, before: true}, "not_open"},
		{"the family in the window", entry{family: true, inside: true}, confirmed},
		{"the family in the window, with a maximum", entry{family: true, inside: true, max: 1, free: 1}, requested},
		{"the family in the window, beside another offering", entry{family: true, inside: true, clash: true, max: 1, free: 1}, pending},
		{"the family after the window", entry{family: true, max: 1, free: 1}, pending},
		{"the coach before the window", entry{before: true}, confirmed},
		{"the coach before the window, with a maximum", entry{before: true, max: 1, free: 1}, requested},
		{"the coach after the window, before the draw has run", entry{waits: true, max: 1, free: 1}, requested},
		{"the coach after the draw, a place is free", entry{max: 1, free: 1}, confirmed},
		{"the coach after the draw, no place is free", entry{max: 1}, waitlisted},
	} {
		got, err := outcome(x.e)
		if err != nil {
			got = status.Convert(err).Message()
		}
		if got != x.want {
			t.Errorf("%s: %q, want %q", x.what, got, x.want)
		}
	}
}
