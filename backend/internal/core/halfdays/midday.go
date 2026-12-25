package halfdays

import "github.com/helios57/schulkern/backend/internal/i18n"

// The midday of a school day (REQ-CUST-ACAD-003): with both half-days it is included by itself, with one of them it can be added, alone it does
// not exist. It is no half-day, so no rule counts it, and a Mask says nothing about it.

// Middays is a set of added middays: bit 0 Monday to bit 4 Friday.
type Middays uint8

// weekdays is the number of school days of a week.
const weekdays = 5

// allMiddays are Monday to Friday.
const allMiddays Middays = 1<<weekdays - 1

// ParseMiddays reads the stored form (bit(5)): five characters, Monday to Friday.
func ParseMiddays(s string) (Middays, error) {
	if len(s) != weekdays {
		return 0, ErrMask
	}
	var m Middays
	for i := range weekdays {
		switch s[i] {
		case '1':
			m |= 1 << i
		case '0':
		default:
			return 0, ErrMask
		}
	}
	return m, nil
}

// String is the stored form of m.
func (m Middays) String() string {
	b := []byte("00000")
	for i := range b {
		if m&(1<<i) != 0 {
			b[i] = '1'
		}
	}
	return string(b)
}

// mornings and afternoons are the weekdays of a week on which the student attends that half-day.
func (m Mask) mornings() Middays   { return Middays(m) & allMiddays }
func (m Mask) afternoons() Middays { return Middays(m>>weekdays) & allMiddays }

// Keep are those of the added middays that the week can have: on the days with exactly one half-day.
func (m Mask) Keep(added Middays) Middays { return added & (m.mornings() ^ m.afternoons()) }

// Middays are the weekdays on which she is there at midday: those with both half-days and the added ones.
func (m Mask) Middays(added Middays) Middays { return m.mornings()&m.afternoons() | m.Keep(added) }

// Has reports whether the weekday (1 Monday) is in the set.
func (m Middays) Has(weekday int) bool {
	return weekday >= 1 && weekday <= weekdays && m&(1<<(weekday-1)) != 0
}

// MiddayName is the midday of a weekday (1 Monday) in a language: "Mo Mittag".
func MiddayName(l i18n.Locale, weekday int) string {
	if weekday < 1 || weekday > weekdays {
		return ""
	}
	return i18n.T(l, i18n.HalfDayMidday, map[string]string{"day": i18n.T(l, dayKeys[weekday-1], nil)})
}

// Misses are the half-days of a weekday that a block needs and this period leaves out: Touched, but on a day whose midday she attends only what lies
// before or after the midday (from and until of the school, empty in one without) asks for a half-day (REQ-CUST-ACAD-003).
func (p Period) Misses(weekday int, starts, ends, noon, from, until string) Mask {
	needs := Touched(weekday, starts, ends, noon)
	if from != "" && p.Attends.Middays(p.Added).Has(weekday) {
		if starts >= from {
			needs &^= HalfDay{Weekday: weekday}.Mask()
		}
		if ends <= until {
			needs &^= HalfDay{Weekday: weekday, Afternoon: true}.Mask()
		}
	}
	return needs &^ p.Attends
}

// Away reports whether a block of a weekday lies outside this period altogether: she attends no part of the day it touches (REQ-CUST-ACAD-089,
// -091). A block she could attend in part is not away.
func (p Period) Away(weekday int, starts, ends, noon, from, until string) bool {
	needs := Touched(weekday, starts, ends, noon)
	return needs != 0 && p.Misses(weekday, starts, ends, noon, from, until) == needs
}

// EveryHalfDay is the week of a student of whom nothing else is known.
func EveryHalfDay() Period { return Period{Attends: All} }
