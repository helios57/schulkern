package i18n

import (
	"strconv"
	"strings"
)

// GradeName is a grade as a notice keeps it (settings.GradeSubject) in the reader's language: the school's own label, else the built-in name.
func GradeName(l Locale, subject string) string {
	num, own, _ := strings.Cut(subject, ":")
	if own != "" {
		return own
	}
	g, _ := strconv.Atoi(num)
	n := map[string]string{"n": strconv.Itoa(g - 2)}
	switch {
	case g == 0:
		return T(l, GradeNamePlaygroup, nil)
	case g <= 2:
		return T(l, GradeNameKindergarten, nil)
	case g <= 8:
		return T(l, GradeNamePrimary, n)
	case g <= 11:
		return T(l, GradeNameOS, n)
	}
	return T(l, GradeNameTenth, nil)
}
