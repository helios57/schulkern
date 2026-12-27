package comm

// yearOver is whether the school year of a day is over on the day $1: the latest one that had begun by then has ended.
func yearOver(day string) string {
	return `coalesce((SELECT upper(y.period) <= $1::date FROM released_years y WHERE lower(y.period) <= ` + day + ` ORDER BY lower(y.period) DESC LIMIT 1), false)`
}

const slotDay = `(lower(s.period) AT TIME ZONE 'Europe/Zurich')::date`
