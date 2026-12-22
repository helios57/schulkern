package comm_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/domain/comm"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
)

// Who reads on the place of a teacher, and when (readers.go; REQ-CUST-COMM-003, -014): the one decision that the form, the page, the delivery
// and the automatic answer share.

func november(d, h, min int) time.Time { return zurich(2026, 11, d, h, min) }

// waits says for whom the newest message of its author still waits: "name dd. hh:mm", with a star over an absence.
func (s *site) waits(who, thread string) string {
	s.t.Helper()
	got, err := s.thread(who, thread)
	if err != nil {
		s.t.Fatal(err)
	}
	var out []string
	for _, m := range got.Messages {
		if !m.Own || m.Automatic {
			continue
		}
		out = nil
		for _, w := range m.Waiting {
			star := ""
			if w.Away {
				star = "*"
			}
			out = append(out, star+w.Name+" "+w.Until.AsTime().In(clock.Zurich).Format("02. 15:04"))
		}
	}
	return strings.Join(out, ", ")
}

// parent makes a teacher the guardian of a child, for information alone.
func (s *site) parent(teacher, first, last string) {
	s.t.Helper()
	s.exec(`INSERT INTO guardians (user_id, created_at, updated_at) VALUES ($1::uuid, $2, $2)`, s.user(teacher), s.clock.Now())
	s.exec(`INSERT INTO student_guardians (student_id, guardian_id, custody, academic_view, billing, pickup, consent_authority, info_only, valid_period)
		SELECT $2::uuid, guardian_id, false, false, false, false, false, true, '[2026-08-01,)' FROM guardians WHERE user_id = $1::uuid`, s.user(teacher), s.student(first, last))
}

// linkedForAnHour leaves what a link that is taken back on its first day leaves: no link, only its history.
func (s *site) linkedForAnHour(teacher, first, last string) {
	s.t.Helper()
	s.parent(teacher, first, last)
	s.unlinked(teacher, first, last)
}

func (s *site) unlinked(teacher, first, last string) {
	s.t.Helper()
	s.exec(`WITH gone AS (DELETE FROM student_guardians WHERE student_id = $1::uuid AND guardian_id = (SELECT guardian_id FROM guardians WHERE user_id = $2::uuid) RETURNING student_id, guardian_id)
		INSERT INTO guardian_link_history (student_id, guardian_id, change, flags_before, flags_after, changed_at) SELECT student_id, guardian_id, 'UNLINKED', 32, NULL, $3 FROM gone`,
		s.student(first, last), s.user(teacher), s.clock.Now())
}

func (s *site) ownHours(teacher string, own *commv1.QuietHours) {
	s.t.Helper()
	if _, err := s.messages.SetQuietHours(s.as(teacher), &commv1.SetQuietHoursRequest{IdempotencyKey: key(), Own: own}); err != nil {
		s.t.Fatal(err)
	}
}

func TestReaders(t *testing.T) {
	absent := func(s *site) { s.mustAway(lukas, ruth, 9, 12, nil) }
	status := func(s *site, sql string) { absent(s); s.exec(sql, s.user(ruth)) }
	for _, c := range []struct {
		what string
		// from is when the message is written, in November 2026 (the 6th is a Friday).
		from time.Time
		set  func(s *site)
		// reader, at and waits are the arrival at Lukas's place for Leo; "" as reader when he takes no part.
		reader string
		at     time.Time
		waits  bool
	}{
		{"nobody is away", november(10, 10, 0), func(*site) {}, "Lukas Meier", november(10, 10, 0), false},
		{"before the first day", november(6, 12, 0), absent, "Lukas Meier", november(6, 12, 0), false},
		{"written on Friday evening, read on Monday", november(6, 20, 0), absent, "Ruth Ammann", november(9, 7, 30), false},
		{"on the first day", november(9, 10, 0), absent, "Ruth Ammann", november(9, 10, 0), false},
		{"in the quiet hours of the stand-in", november(10, 20, 30), func(s *site) {
			absent(s)
			s.ownHours(ruth, &commv1.QuietHours{From: "20:00", Until: "06:00"})
		}, "Ruth Ammann", november(11, 6, 0), false},
		{"on the last evening he is back in the morning", november(12, 20, 0), absent, "Lukas Meier", november(13, 7, 30), false},
		{"the stand-in is the child's other parent", november(10, 10, 0), func(s *site) { absent(s); s.parent(ruth, "Leo", "Keller") }, "Lukas Meier", november(13, 7, 30), true},
		{"the stand-in was a guardian until yesterday", november(10, 10, 0), func(s *site) {
			absent(s)
			s.parent(ruth, "Leo", "Keller")
			s.exec(`UPDATE student_guardians SET valid_period = daterange(lower(valid_period), '2026-11-10') WHERE info_only AND guardian_id = (SELECT guardian_id FROM guardians WHERE user_id = $1::uuid)`, s.user(ruth))
		}, "Lukas Meier", november(13, 7, 30), true},
		{"the stand-in was linked and unlinked on one day", november(10, 10, 0), func(s *site) {
			absent(s)
			s.linkedForAnHour(ruth, "Leo", "Keller")
		}, "Lukas Meier", november(13, 7, 30), true},
		{"a pickup restriction names the stand-in", november(10, 10, 0), func(s *site) {
			absent(s)
			s.exec(`INSERT INTO pickup_restrictions (student_id, person_name, user_id, reference, valid_period, recorded_at) VALUES ($1::uuid, 'Ruth Ammann', $2::uuid, 'KESB 1', '[2026-12-01,)', $3)`,
				s.student("Leo", "Keller"), s.user(ruth), s.clock.Now())
		}, "Lukas Meier", november(13, 7, 30), true},
		{"the stand-in is away herself for a day", november(10, 10, 0), func(s *site) { absent(s); s.mustAway(ruth, petra, 10, 10, nil) }, "Ruth Ammann", november(11, 7, 30), true},
		{"the stand-in is away for longer", november(10, 10, 0), func(s *site) { absent(s); s.mustAway(ruth, petra, 10, 20, nil) }, "Lukas Meier", november(13, 7, 30), true},
		{"her account is locked", november(10, 10, 0), func(s *site) { status(s, `UPDATE users SET status = 'LOCKED' WHERE user_id = $1::uuid`) }, "Lukas Meier", november(13, 7, 30), true},
		{"she is no teacher any more", november(10, 10, 0), func(s *site) { status(s, `UPDATE users SET roles = 1 WHERE user_id = $1::uuid`) }, "Lukas Meier", november(13, 7, 30), true},
		{"her account is deleted", november(10, 10, 0), func(s *site) {
			status(s, `UPDATE out_of_office SET delegate_user_id = NULL WHERE delegate_user_id = $1::uuid`)
		}, "Lukas Meier", november(13, 7, 30), true},
		{"two absences in a row", november(12, 20, 0), func(s *site) { absent(s); s.mustAway(lukas, hofer, 13, 16, nil) }, "Miriam Hofer", november(13, 7, 30), false},
		{"his account is locked", november(10, 10, 0), func(s *site) { s.exec(`UPDATE users SET status = 'LOCKED' WHERE user_id = $1::uuid`, s.user(lukas)) }, "", time.Time{}, false},
	} {
		t.Run(c.what, func(t *testing.T) {
			t.Parallel()
			s := newSite(t)
			s.clock.Set(november(2, 9, 0))
			c.set(s)
			s.clock.Set(c.from)
			leo := s.student("Leo", "Keller")
			reader, at, waits, err := comm.ArrivalOf(s.pool, s.hooks, c.from, s.user(lukas), leo)
			if err != nil || reader != c.reader || !at.Equal(c.at) || waits != c.waits {
				t.Errorf("%q at %v, waits %v, %v; want %q at %v, %v", reader, at.In(clock.Zurich), waits, err, c.reader, c.at, c.waits)
			}
			form, err := s.messages.GetThreadForm(s.as(mirjam), &commv1.GetThreadFormRequest{StudentId: leo})
			if err != nil {
				t.Fatal(err)
			}
			i := slices.IndexFunc(form.Recipients, func(r *commv1.Recipient) bool { return r.UserId == s.user(lukas) })
			if (i < 0) != (c.reader == "") {
				t.Fatalf("the form: %v", form.Recipients)
			}
			if i < 0 {
				return
			}
			// What the form promises is what happens: who gets it in the end, also when nobody can read for a while.
			to, deputy := form.Recipients[i], c.reader
			if deputy == "Lukas Meier" {
				deputy = ""
			}
			if to.Waits != c.waits || to.Deputy != deputy || to.QuietUntil.IsValid() != c.at.After(c.from) || (to.QuietUntil.IsValid() && !to.QuietUntil.AsTime().Equal(c.at)) {
				t.Errorf("the form says %v", to)
			}
			him := len(s.told(lukas))
			before := map[string]int{}
			who := map[string]string{"Lukas Meier": lukas, "Ruth Ammann": ruth, "Miriam Hofer": hofer}[c.reader]
			before[who] = len(s.told(who))
			id := s.begin(mirjam, leo, s.to(toTeacher, lukas), "Darf Leo danach direkt nach Hause?")
			want := ""
			if c.at.After(c.from) {
				want = c.reader + " " + c.at.Format("02. 15:04")
				if c.waits {
					want = "*" + want
				}
			}
			if got := s.waits(mirjam, id); got != want {
				t.Errorf("the message waits for %q, want %q", got, want)
			}
			// He learns that a message waits for him, and only for him.
			if n := len(s.told(lukas)) - him; c.at.After(c.from) && (n == 1) != (c.waits && who == lukas) {
				t.Errorf("he was told %d things", n)
			}
			s.clock.Set(c.at)
			s.run()
			if got := s.reads(who, id); !strings.HasPrefix(got, question) {
				t.Errorf("%s reads %q", c.reader, got)
			}
			if n := s.count(`notifications WHERE related_id = $1::uuid AND user_id = $2::uuid`, id, s.user(who)); n != 1 {
				t.Errorf("%s has %d notices of it", c.reader, n)
			}
			if who != ruth {
				s.wantReads("not the stand-in", ruth, id, noThread)
			}
		})
	}
}

// What waits follows every change: the message goes to whoever reads now, once, and is never lost between two.
func TestReaders_changeWhileAMessageWaits(t *testing.T) {
	absent := func(s *site) { s.mustAway(lukas, ruth, 9, 12, nil) }
	account := func(s *site, status string) {
		s.exec(`UPDATE users SET status = $2 WHERE user_id = $1::uuid`, s.user(ruth), status)
		s.changed(s.user(ruth))
	}
	for _, c := range []struct {
		what   string
		before func(s *site)
		sent   time.Time
		change func(s *site)
		// waits is what the mother reads after the change; reader gets it at the instant.
		waits, reader string
		at            time.Time
	}{
		{"he comes back early", absent, november(6, 20, 0), func(s *site) { s.mustAway(lukas, ruth, 9, 12, s.of(lukas, remove)) }, "Lukas Meier 09. 07:30", lukas, november(9, 7, 30)},
		{"he enters it in the evening", func(*site) {}, november(8, 18, 0), absent, "Ruth Ammann 09. 07:30", ruth, november(9, 7, 30)},
		{"he chooses somebody else", absent, november(9, 20, 0), func(s *site) { s.mustAway(lukas, hofer, 9, 12, s.of(lukas)) }, "Miriam Hofer 10. 07:30", hofer, november(10, 7, 30)},
		{"his stand-in is locked", absent, november(9, 20, 0), func(s *site) { account(s, "LOCKED") }, "*Lukas Meier 13. 07:30", lukas, november(13, 7, 30)},
		{"his stand-in is unlinked from the child, and never reads about her", func(s *site) { absent(s); s.parent(ruth, "Leo", "Keller") }, november(9, 20, 0), func(s *site) {
			s.unlinked(ruth, "Leo", "Keller")
			s.changed(s.user(ruth))
		}, "*Lukas Meier 13. 07:30", lukas, november(13, 7, 30)},
		{"his stand-in goes away herself", absent, november(9, 20, 0), func(s *site) { s.mustAway(ruth, petra, 10, 10, nil) }, "*Ruth Ammann 11. 07:30", ruth, november(11, 7, 30)},
		{"his stand-in can read again", func(s *site) { absent(s); account(s, "LOCKED") }, november(9, 20, 0), func(s *site) { account(s, "ACTIVE") }, "Ruth Ammann 10. 07:30", ruth, november(10, 7, 30)},
		{"he is back at once", func(s *site) { absent(s); s.parent(ruth, "Leo", "Keller") }, november(9, 10, 0), func(s *site) { s.mustAway(lukas, ruth, 9, 12, s.of(lukas, remove)) }, "", lukas, november(9, 10, 0)},
	} {
		t.Run(c.what, func(t *testing.T) {
			t.Parallel()
			s := newSite(t)
			s.clock.Set(november(6, 12, 0))
			c.before(s)
			s.clock.Set(c.sent)
			id := s.begin(mirjam, s.student("Leo", "Keller"), s.to(toTeacher, lukas), "Darf Leo danach direkt nach Hause?")
			c.change(s)
			if got := s.waits(mirjam, id); got != c.waits {
				t.Errorf("it waits for %q, want %q", got, c.waits)
			}
			notices := func(when string, want int) {
				t.Helper()
				if n := s.count(`notifications WHERE related_id = $1::uuid AND user_id <> $2::uuid`, id, s.user(mirjam)); n != want {
					t.Errorf("%s: %d notices, want %d", when, n, want)
				}
			}
			if c.waits != "" {
				s.clock.Set(c.at.Add(-time.Minute))
				s.run()
				notices("a minute before", 0)
			}
			s.clock.Set(c.at)
			s.run()
			notices("then", 1)
			if got := s.reads(c.reader, id); !strings.HasPrefix(got, question) {
				t.Errorf("she reads %q", got)
			}
			s.clock.Set(november(20, 10, 0))
			s.run()
			notices("in the end", 1)
		})
	}
}

// The teacher loses her account while a message waits for her: whoever wrote it learns it at once, not only when it would have arrived.
func TestReaders_theTeacherLeaves(t *testing.T) {
	s := newSite(t)
	s.clock.Set(november(10, 20, 0))
	id := s.begin(mirjam, s.student("Leo", "Keller"), s.to(toTeacher, lukas), "Darf Leo danach direkt nach Hause?")
	if got := s.waits(mirjam, id); got != "Lukas Meier 11. 07:30" {
		t.Fatalf("it waits for %q", got)
	}
	s.exec(`UPDATE users SET status = 'LOCKED' WHERE user_id = $1::uuid`, s.user(lukas))
	s.changed(s.user(lukas))
	if got := s.told(mirjam); len(got) != 1 || !strings.HasPrefix(got[0], "Deine Nachricht zu Leo ist nicht angekommen: Lukas Meier ist nicht mehr zuständig.") {
		t.Errorf("at once: %v", got)
	}
	if got := s.waits(mirjam, id); got != "" {
		t.Errorf("it still waits for %q", got)
	}
	s.clock.Set(november(11, 8, 0))
	s.run()
	if got := s.told(mirjam); len(got) != 1 {
		t.Errorf("and once: %v", got)
	}
}

// Only messages from before the absence are "earlier": a message that waits for the teacher in the middle of it is not.
func TestReaders_earlierMessages(t *testing.T) {
	s := newSite(t)
	leo := s.student("Leo", "Keller")
	s.clock.Set(november(6, 12, 0))
	old := s.begin(mirjam, leo, s.to(toTeacher, lukas), "Vorher")
	s.mustAway(lukas, ruth, 9, 13, nil)
	s.clock.Set(november(9, 10, 0))
	if err := s.reply(mirjam, old, "Dazu noch etwas"); err != nil {
		t.Fatal(err)
	}
	fresh := s.begin(mirjam, leo, s.to(toTeacher, lukas), "Neu")
	// In her quiet hours another one comes, which she reads in the morning.
	s.clock.Set(november(9, 20, 0))
	if err := s.reply(mirjam, fresh, "Und am Abend"); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{old: "Lukas Meier", fresh: ""} {
		got, err := s.thread(ruth, id)
		if err != nil || got.EarlierOnly != want {
			t.Errorf("earlier messages are seen by %q, want %q (%v)", got.GetEarlierOnly(), want, err)
		}
	}
}
