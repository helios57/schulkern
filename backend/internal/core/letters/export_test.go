package letters

import (
	"time"

	"github.com/helios57/schulkern/backend/internal/core/schoolyear"
)

// Says is the fingerprint of a finished confirmation, for a test that stores more of them than it can finish one by one. Without a last day it is one of school.
func Says(student, first, last string, birth, lastDay time.Time, y schoolyear.Year, commune, communeName string) string {
	c := &confirmation{student: student, first: first, last: last, kind: kindSchool, year: y, birth: birth, lastDay: lastDay, commune: commune, communeName: communeName}
	if !lastDay.IsZero() {
		c.kind = kindExit
	}
	return c.fingerprint()
}
