package notify

import (
	"strings"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// RolesText is a stored list of roles with their days (authz.FormatTerms) as a person reads it: "Lehrperson, Betreuung (ab 01.02.2027 bis
// 31.03.2027)", with the school's own names; "keine" for none.
func RolesText(l i18n.Locale, own i18n.RoleNames, stored string) string {
	if stored == "" {
		return i18n.T(l, i18n.RoleNone, nil)
	}
	parts := strings.Split(stored, ",")
	for i, p := range parts {
		name, from, until := authz.SplitTerm(p)
		key := i18n.RoleSpan
		switch {
		case from == "" && until == "":
			parts[i] = own.Of(l, name)
			continue
		case until == "":
			key = i18n.RoleFrom
		case from == "":
			key = i18n.RoleUntil
		}
		parts[i] = i18n.T(l, key, map[string]string{"role": own.Of(l, name), "from": swissDay(from), "until": swissDay(until)})
	}
	return strings.Join(parts, ", ")
}

func swissDay(iso string) string {
	d, err := time.Parse(time.DateOnly, iso)
	if err != nil {
		return iso
	}
	return d.Format("02.01.2006")
}
