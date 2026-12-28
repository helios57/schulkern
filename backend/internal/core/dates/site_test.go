package dates_test

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/dates"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/core/settings/settingsrpc"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
	"github.com/helios57/schulkern/backend/internal/testfx/namedfx"
)

var (
	karin, office       = seed.Karin.Email, seed.Andrea.Email
	mirjam, nora, lukas = seed.Mirjam.Email, seed.Nora.Email, seed.Lukas.Email
	petra, sandra       = "petra.lang@example.ch", "sandra@example.ch"
)

// site is the school on Monday 2027-01-11 with two sites: the *Basisstufe* and the *3./4. Klasse* in Spielhausen, the others in Lernwil. Leo (primary school) is
// in Spielhausen, his sister Nora (OS) in Lernwil; Mael is in Leo's class.
type site struct {
	t                                       *testing.T
	pool                                    *pgxpool.Pool
	clock                                   *clocktest.FakeClock
	svc                                     *dates.Service
	settings                                *settingsrpc.Service
	year, lernwil, spielhausen, primary, os string
	evening, talk, holidays, dayOff         string // kinds
}

func newSite(t *testing.T) *site {
	t.Helper()
	pool := testfx.NewPool(t)
	s := &site{t: t, pool: pool, clock: clocktest.NewFakeClock(time.Date(2027, 1, 11, 8, 0, 0, 0, clock.Zurich))}
	s.with(pool)
	s.exec(`INSERT INTO sites (name) VALUES ('Lernwil')`)
	s.exec(`INSERT INTO sites (name) VALUES ('Spielhausen')`)
	s.exec(`UPDATE classes SET site_id = (SELECT site_id FROM sites WHERE name = CASE WHEN classes.name IN ('Basisstufe', '3./4. Klasse') THEN 'Spielhausen' ELSE 'Lernwil' END)`)
	s.year = s.text(`SELECT academic_year_id::text FROM academic_years`)
	s.lernwil, s.spielhausen = s.text(`SELECT site_id::text FROM sites WHERE name = 'Lernwil'`), s.text(`SELECT site_id::text FROM sites WHERE name = 'Spielhausen'`)
	s.primary, s.os = s.text(`SELECT level_id::text FROM school_levels WHERE name = 'Primarschule'`), s.text(`SELECT level_id::text FROM school_levels WHERE name = 'Orientierungsschule'`)
	s.kinds()
	return s
}

func (s *site) kinds() {
	kind := func(name string) string { return s.text(`SELECT kind_id::text FROM date_kinds WHERE name = $1`, name) }
	s.evening, s.talk, s.holidays, s.dayOff = kind("Elternabend"), kind("Elterngespräche"), kind("Ferien"), kind("schulfreier Tag")
}

func (s *site) with(pool *pgxpool.Pool) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	s.settings = settingsrpc.NewService(pool, s.clock, log, "").OnDaysOffChanged(func(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, year string, before, after []settings.DayOff) error {
		return s.svc.DaysOffChanged(ctx, tx, now, p, year, before, after)
	}).OnYearMoved(func(ctx context.Context, tx pgx.Tx, now time.Time, actor, year string, was, is settings.Calendar) error {
		days := func(c settings.Calendar) people.Days { return people.Days{From: c.First, To: c.Last.AddDate(0, 0, 1)} }
		return people.MoveYear(ctx, tx, people.YearMove{YearID: year, Was: days(was), Is: days(is), At: now, ActorID: actor})
	})
	s.svc = dates.NewService(pool, s.clock, log, s.settings, func() {})
}

func (s *site) text(sql string, args ...any) (v string) {
	s.t.Helper()
	if err := s.pool.QueryRow(context.Background(), sql, args...).Scan(&v); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
	return v
}

func (s *site) exec(sql string, args ...any) {
	s.t.Helper()
	if _, err := s.pool.Exec(context.Background(), sql, args...); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
}

func (s *site) as(address string) context.Context { return testfx.As(s.t, s.pool, address) }

func (s *site) user(address string) string {
	return s.text(`SELECT user_id::text FROM users WHERE email = $1`, address)
}

func (s *site) student(name string) string {
	return s.text(`SELECT student_id::text FROM students WHERE first_name || ' ' || last_name = $1`, name)
}

func key() string { return uuid.NewV7().String() }

func day(text string) *commonv1.LocalDate {
	d, err := time.Parse(time.DateOnly, text)
	if err != nil {
		panic(err)
	}
	return &commonv1.LocalDate{Year: int32(d.Year()), Month: int32(d.Month()), Day: int32(d.Day())}
}

func iso(d *commonv1.LocalDate) string {
	if d == nil {
		return ""
	}
	return time.Date(int(d.Year), time.Month(d.Month), int(d.Day), 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
}

func at(places ...string) (out []*corev1.SchoolPlace) { // site, level, site, level …
	for i := 0; i < len(places); i += 2 {
		out = append(out, &corev1.SchoolPlace{SiteId: places[i], LevelId: places[i+1]})
	}
	return out
}

// try stores a date as the school admin.
func (s *site) try(d *corev1.SchoolDate) (*corev1.SaveSchoolDateResponse, error) {
	return s.svc.SaveSchoolDate(s.as(karin), &corev1.SaveSchoolDateRequest{IdempotencyKey: key(), YearId: s.year, Date: d})
}

// save stores a date and returns it as the school admin reads it then, with how many people were told.
func (s *site) save(d *corev1.SchoolDate) (*corev1.SchoolDate, int32) {
	s.t.Helper()
	out, err := s.try(d)
	if err != nil {
		s.t.Fatalf("%s: %v", d.GetTitle(), err)
	}
	for _, x := range s.list(karin, "").GetDates() {
		if x.GetId() == out.GetId() {
			return x, out.GetTold()
		}
	}
	s.t.Fatalf("%s is not there", d.GetTitle())
	return nil, 0
}

// REQ-CUST-SAFE-012: how many were told leaves out who is told only about a child kept from the person who saves; they are told all the same.
func TestSaveSchoolDate_countsNoFamilyOfAKeptChild(t *testing.T) {
	s := newSite(t)
	mael := s.text(`SELECT sg.student_id::text FROM student_guardians sg JOIN guardians g USING (guardian_id) JOIN users u ON u.user_id = g.user_id WHERE u.email = 'reto@example.ch'`)
	forest := func() *corev1.SchoolDate {
		return &corev1.SchoolDate{Title: "Waldtag", KindId: s.evening, FirstDay: day("2027-03-10"), LastDay: day("2027-03-10")}
	}
	_, all := s.save(forest())
	names := s.told(dates.KindNew)
	s.forget()
	_, guard := namedfx.Named(t, s.as(karin), s.pool, s.clock, mael)
	req := &corev1.SaveSchoolDateRequest{IdempotencyKey: key(), YearId: s.year, Date: forest()}
	out, err := s.svc.SaveSchoolDate(guard(s.as(karin), "/schulkern.core.v1.SchoolDatesService/SaveSchoolDate", req), req)
	if err != nil || out.Told == 0 || out.Told >= all || s.told(dates.KindNew) != names {
		t.Errorf("%d told, of %d: %v", out.GetTold(), all, err)
	}
}

func (s *site) remove(d *corev1.SchoolDate) (*corev1.RemoveSchoolDateResponse, error) {
	return s.svc.RemoveSchoolDate(s.as(karin), &corev1.RemoveSchoolDateRequest{IdempotencyKey: key(), Id: d.Id, RowVersion: d.RowVersion})
}

func (s *site) list(address, year string) *corev1.ListSchoolDatesResponse {
	s.t.Helper()
	out, err := s.svc.ListSchoolDates(s.as(address), &corev1.ListSchoolDatesRequest{YearId: year})
	if err != nil {
		s.t.Fatalf("%s: %v", address, err)
	}
	return out
}

// titles are the titles somebody sees, without the holidays, with the names of her children after a colon.
func (s *site) titles(address string) string {
	s.t.Helper()
	var out []string
	for _, d := range s.list(address, "").GetDates() {
		text := d.GetTitle()
		if len(d.GetChildren()) > 0 {
			text += ":" + strings.Join(d.GetChildren(), "+")
		}
		if !d.GetDayOff() {
			out = append(out, text)
		}
	}
	return strings.Join(out, " ")
}

// told are the people who got a notice of the kind, by address; forget takes every notice away.
func (s *site) told(kind string) string {
	s.t.Helper()
	return s.text(`SELECT coalesce(string_agg(u.email::text, ' ' ORDER BY u.email), '') FROM notifications n JOIN users u USING (user_id) WHERE n.kind = $1`, kind)
}

func (s *site) forget() { s.exec(`DELETE FROM notifications`) }

func (s *site) refused(what string, err error, code codes.Code, why string) {
	s.t.Helper()
	if status.Code(err) != code || status.Convert(err).Message() != why {
		s.t.Errorf("%s: %v, want %s %q", what, err, code, why)
	}
}

func has(list, one string) bool { return slices.Contains(strings.Fields(list), one) }

func (s *site) guardian(address string) string {
	return s.text(`SELECT guardian_id::text FROM guardians WHERE user_id = $1::uuid`, s.user(address))
}

// find returns a date as the school admin reads it.
func (s *site) find(id string) *corev1.SchoolDate {
	s.t.Helper()
	list := s.list(karin, "").GetDates()
	i := slices.IndexFunc(list, func(d *corev1.SchoolDate) bool { return d.Id == id })
	if i < 0 {
		s.t.Fatalf("the date %s is not there", id)
	}
	return list[i]
}
