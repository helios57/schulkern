package letters_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/letters"
	"github.com/helios57/schulkern/backend/internal/core/schoolyear"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
)

// The last school days of the sequences: none, one that is over, one ahead, and one in the last month of the school year, which is the regular end of the last grade.
const (
	attends = ""
	over    = "2027-02-19"
	march   = "2027-03-31"
	june    = "2027-06-25"
)

// told is a confirmation that was finished: of leaving on a day, or of school (attends). The numbers are the steps in which it was finished and noted as sent, 0 for not yet.
type told struct {
	day            string
	finished, sent int
}

// story is what happened to a child and her confirmations so far.
type story struct {
	lastGrade bool
	back      bool   // she left on the day that is over and came back
	day       string // her last school day now
	told      []told // in the order of finishing
	steps     []string
}

func (s story) then(step string, change func(*story)) story {
	s.told, s.steps = slices.Clone(s.told), append(slices.Clone(s.steps), step)
	change(&s)
	return s
}

// same is equal for two stories that differ only in how they came to where they are.
func (s story) same() string {
	steps := []int{0}
	for _, x := range s.told {
		steps = append(steps, x.finished, x.sent)
	}
	slices.Sort(steps)
	steps = slices.Compact(steps)
	out := fmt.Sprint(s.lastGrade, s.back, s.day)
	for _, x := range s.told {
		out += fmt.Sprintf(" %s/%d/%d", x.day, slices.Index(steps, x.finished), slices.Index(steps, x.sent))
	}
	return out
}

// wants is what the commune still has to hear, by the rule in plain words (REQ-CUST-COMM-038): what it heard last is compared with what is true. asked is whether the school asks for
// the confirmation of school of a child about whom the commune heard nothing.
func (s story) wants(asked bool) []string {
	heard, at := "nothing", 0
	sent := slices.DeleteFunc(slices.Clone(s.told), func(x told) bool { return x.sent == 0 })
	slices.SortFunc(sent, func(a, b told) int { return a.sent - b.sent })
	for _, x := range sent {
		if x.day != attends {
			heard, at = x.day, x.sent
		} else if x.finished > at {
			heard = attends
		}
	}
	regular := s.lastGrade && s.day == june
	switch {
	case heard == s.day || heard == attends && regular:
		return nil
	case heard != "nothing":
		return []string{s.day}
	}
	var out []string
	if s.day != over && (asked || s.back) {
		out = append(out, attends)
	}
	if s.day != attends && !regular {
		out = append(out, s.day)
	}
	return out
}

// Every sequence of up to nine steps of entering, correcting and taking back a last school day, coming back, finishing and noting as sent, in any order: after each step what the commune
// still has to hear is due or finished and waiting, and nothing else is due (REQ-CUST-COMM-036, -038). Each story is a child of its own; what the commands do with a single one is tested elsewhere.
func TestConfirmations_everySequence(t *testing.T) {
	const steps = 9
	for name, day := range map[string][2]int32{"prepared": {2, 9}, "not prepared": {9, 1}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o := newOffice(t)
			o.day(day[0], day[1])
			o.clock.Set(time.Date(2027, 3, 2, 9, 0, 0, 0, clock.Zurich))
			year := schoolyear.Year{Name: "2026/27", ID: o.text(`SELECT academic_year_id::text FROM academic_years WHERE name = '2026/27'`)}
			sending := o.text(`INSERT INTO commune_sendings (commune_id, commune_name, finished_at) VALUES ($1::uuid, $2, $3) RETURNING sending_id::text`, o.talwil, talwil, o.clock.Now())

			seen, wrong, count := map[string]bool{}, 0, 0
			now := []story{{}, {lastGrade: true}}
			for depth := 0; len(now) > 0; depth++ {
				ids := o.children(now, year, sending)
				count += len(now)
				due, waits := map[string][]string{}, map[string][]string{}
				for _, g := range o.list().Communes {
					for _, c := range g.Due {
						due[c.StudentId] = append(due[c.StudentId], dayOf(c.LastDay))
					}
					for _, x := range g.Sendings {
						for _, c := range x.Confirmations {
							if c.SentAt == nil && !c.Outdated {
								waits[c.StudentId] = append(waits[c.StudentId], dayOf(c.LastDay))
							}
						}
					}
				}
				var next []story
				for i, s := range now {
					due, waits := due[ids[i]], waits[ids[i]]
					wants := s.wants(name == "prepared")
					ok := !slices.ContainsFunc(due, func(d string) bool { return !slices.Contains(wants, d) || slices.Contains(waits, d) })
					for _, d := range wants {
						ok = ok && (slices.Contains(due, d) || slices.Contains(waits, d))
					}
					if !ok {
						if wrong++; wrong <= 5 {
							t.Errorf("last grade %v, %s: due %q, waiting %q, the commune has to hear %q", s.lastGrade, strings.Join(s.steps, ", "), due, waits, wants)
						}
						continue
					}
					if depth == steps {
						continue
					}
					for _, n := range s.next(due, waits, depth+1) {
						if k := n.same(); !seen[k] {
							seen[k] = true
							next = append(next, n)
						}
					}
				}
				now = next
			}
			t.Logf("%d stories, %d wrong", count, wrong)
			if count < 1000 {
				t.Errorf("only %d stories", count)
			}
		})
	}
}

// next is every step that somebody can do now.
func (s story) next(due, waits []string, step int) (out []story) {
	word := func(day string) string {
		if day == attends {
			return "of school"
		}
		return "of leaving on " + day
	}
	for _, day := range []string{attends, over, march, june} {
		if day != s.day && (day != over || !s.back) {
			out = append(out, s.then("last day "+day, func(n *story) { n.day = day }))
		}
	}
	if s.day == over {
		out = append(out, s.then("comes back", func(n *story) { n.day, n.back = attends, true }))
	}
	for _, day := range due {
		out = append(out, s.then("finish the one "+word(day), func(n *story) {
			// It takes the place of the one of the same kind that did not go out.
			n.told = slices.DeleteFunc(n.told, func(x told) bool { return x.sent == 0 && (x.day == attends) == (day == attends) })
			n.told = append(n.told, told{day: day, finished: step})
		}))
	}
	for _, day := range waits {
		out = append(out, s.then("send the one "+word(day), func(n *story) {
			n.told[slices.IndexFunc(n.told, func(x told) bool { return x.sent == 0 && x.day == day })].sent = step
		}))
	}
	return out
}

// children stores a child for each story in the place of the ones before.
func (o *office) children(list []story, year schoolyear.Year, sending string) []string {
	o.t.Helper()
	const first, last = "Kind", "Muster"
	birth := isoDay(o.t, "2017-04-02")
	o.exec(`DELETE FROM commune_confirmations`)
	o.exec(`DELETE FROM student_enrollments e USING students s WHERE s.student_id = e.student_id AND s.last_name = $1`, last)
	o.exec(`DELETE FROM students WHERE last_name = $1`, last)
	ids := strings.Fields(o.text(`WITH s AS (INSERT INTO students (preferred_locale, first_name, last_name, birth_date, created_at, updated_at) SELECT 'de-CH', $1, $2, $3::date, '2026-08-01', '2026-08-01'
		FROM generate_series(1, $4::int) RETURNING student_id) SELECT string_agg(student_id::text, ' ') FROM s`, first, last, "2017-04-02", len(list)))
	o.exec(`INSERT INTO student_communes (student_id, commune_id) SELECT unnest($1::uuid[]), $2::uuid`, ids, o.talwil)

	var child, from, until, of, kind, day, says []string
	var grade []int32
	var finished, sent []*time.Time
	enrol := func(id string, s story, a, b string) {
		child, from, until, grade = append(child, id), append(from, a), append(until, b), append(grade, map[bool]int32{false: 4, true: 11}[s.lastGrade])
	}
	at := func(step int) *time.Time {
		if step == 0 {
			return nil
		}
		x := time.Date(2027, 3, 1, 9, step, 0, 0, clock.Zurich)
		return &x
	}
	for i, s := range list {
		start, end := "2026-08-24", "2027-07-02"
		if s.back {
			enrol(ids[i], s, start, over)
			start = "2027-03-01"
		}
		if s.day != attends {
			end = s.day
		}
		enrol(ids[i], s, start, end)
		for _, x := range s.told {
			k, leaves := "SCHOOL", time.Time{}
			if x.day != attends {
				k, leaves = "EXIT", isoDay(o.t, x.day)
			}
			of, kind, day = append(of, ids[i]), append(kind, k), append(day, x.day)
			says = append(says, letters.Says(ids[i], first, last, birth, leaves, year, o.talwil, talwil))
			finished, sent = append(finished, at(x.finished)), append(sent, at(x.sent))
		}
	}
	o.exec(`INSERT INTO student_enrollments (student_id, active_period, grade, class_id) SELECT x.id, daterange(x.a, x.b, '[]'), x.grade, (SELECT class_id FROM student_enrollments WHERE student_id = $5::uuid LIMIT 1)
		FROM unnest($1::uuid[], $2::date[], $3::date[], $4::int[]) x (id, a, b, grade)`, child, from, until, grade, o.leo)
	o.exec(`INSERT INTO commune_confirmations (student_id, kind, academic_year_id, last_day, sending_id, commune_id, says, decided_at, sent_at)
		SELECT x.id, x.kind, $7::uuid, nullif(x.day, '')::date, $8::uuid, $9::uuid, x.says, x.finished, x.sent
		FROM unnest($1::uuid[], $2::text[], $3::text[], $4::text[], $5::timestamptz[], $6::timestamptz[]) x (id, kind, day, says, finished, sent)`, of, kind, day, says, finished, sent, year.ID, sending, o.talwil)
	return ids
}

func isoDay(t *testing.T, day string) time.Time {
	t.Helper()
	d, err := time.Parse(time.DateOnly, day)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func dayOf(d *commonv1.LocalDate) string {
	if d == nil {
		return attends
	}
	return fmt.Sprintf("%04d-%02d-%02d", d.Year, d.Month, d.Day)
}
