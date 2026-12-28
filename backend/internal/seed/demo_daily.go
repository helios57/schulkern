package seed

// The daily life of the public demo (features absences, bus, care and safety, who is there, and the pickup restriction; REQ-TECH-QA-012, REQ-CUST-OPS-001, -006, -010,
// REQ-CUST-SAFE-012): a few invented examples for each page, written with the commands of the features. The tables exist whether a feature is on or
// not, and with it off nobody sees them. In the summer, without a school day ahead, there are the lines, the groups and the messages alone.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/override"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/domain/absences"
	"github.com/helios57/schulkern/backend/internal/domain/bus"
	"github.com/helios57/schulkern/backend/internal/domain/care"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/special"
	"github.com/helios57/schulkern/backend/internal/domain/meals"
	"github.com/helios57/schulkern/backend/internal/domain/safety"
	absencesv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/absences/v1"
	busv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/bus/v1"
	carev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/care/v1"
	safetyv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/safety/v1"
)

const (
	// demoPhone is the invented number of the school's office.
	demoPhone = "+41440003344"
	// riderEvery: every n-th child of the roster takes the bus; the children of the demo's parent always do.
	riderEvery = 9
	// demoAbsent is how many other children are reported absent on the first school day.
	demoAbsent = 3
)

// daily is one writing of the examples.
type daily struct {
	ctx   context.Context
	tx    pgx.Tx
	now   time.Time
	today string
	keys  *crypto.Keys // nil: nothing that is sealed
	run   func(feature string) command.Runner
	users map[string]string // persona → account
}

// WriteDemoDaily gives a demo that Reset has just restored the examples of the daily features, in one transaction. Nobody is told of them.
// Without keys the conferences have no notes.
func WriteDemoDaily(ctx context.Context, conn *pgx.Conn, keys *crypto.Keys, now time.Time) error {
	return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		d := &daily{ctx: ctx, tx: tx, now: now, keys: keys, today: now.In(clock.Zurich).Format(time.DateOnly), users: map[string]string{}, run: func(name string) command.Runner {
			return command.Runner{Feature: name, Pool: command.InTx(tx), Clock: instant{now}, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
		}}
		rows, err := tx.Query(ctx, `SELECT persona, user_id::text FROM demo_personas`)
		if err != nil {
			return err
		}
		var persona, id string
		if _, err := pgx.ForEachRow(rows, []any{&persona, &id}, func() error { d.users[persona] = id; return nil }); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE school_settings SET phone = $1`, demoPhone); err != nil {
			return err
		}
		for _, x := range []struct {
			what  string
			write func() error
		}{{"the messages", d.messages}, {"the care", d.care}, {"the bus", d.bus}, {"the absences", d.absences}, {"who is there", d.onsite}, {"the assembly point", d.alarm}, {"the conferences", d.conferences}, {"the notes", d.conferenceNotes}, {"the check-in", d.checkIn}, {"the special week", d.special}, {"the day sheet of the team", d.teamDay}} {
			if err := x.write(); err != nil {
				return fmt.Errorf("%s: %w", x.what, err)
			}
		}
		return d.silent()
	})
}

func (d *daily) as(p Person) context.Context {
	return session.WithPrincipal(d.ctx, session.Principal{UserID: d.users[p.Persona], SessionID: "demo-seed", Roles: p.Roles})
}

func (d *daily) key() string { return uuid.New().String() }

// demoMessages are the prepared messages besides the one of a new school.
var demoMessages = []struct {
	name  string
	texts [][3]string
}{{"Unwetter", [][3]string{
	{"de-CH", "Unwetter: Die Kinder bleiben im Schulhaus", "Wegen des Unwetters bleiben alle Kinder im Schulhaus, bis es vorbei ist. Bitte holt sie erst ab, wenn wir uns wieder melden."},
	{"fr-CH", "Intempéries : les enfants restent à l'école", "En raison des intempéries, tous les enfants restent à l'école jusqu'à la fin. Merci de venir les chercher seulement après notre prochain message."},
	{"it-CH", "Maltempo: i bambini restano a scuola", "A causa del maltempo tutti i bambini restano a scuola finché non è passato. Venite a prenderli solo dopo il nostro prossimo messaggio."},
	{"en", "Severe weather: the children stay at school", "Because of the severe weather all children stay at school until it is over. Please pick them up only after our next message."},
}}, {"Schulbus fällt aus", [][3]string{
	{"de-CH", "Der Schulbus fährt heute nicht", "Der Schulbus fällt heute aus. Bitte bringt und holt die Kinder selbst. Morgen fährt er wieder."},
	{"fr-CH", "Le bus scolaire ne circule pas aujourd'hui", "Le bus scolaire est supprimé aujourd'hui. Merci d'amener et de venir chercher les enfants. Il circule de nouveau demain."},
	{"it-CH", "Oggi lo scuolabus non circola", "Lo scuolabus oggi è soppresso. Portate e venite a prendere voi i bambini. Domani circola di nuovo."},
	{"en", "The school bus does not run today", "The school bus is cancelled today. Please bring and collect the children yourselves. It runs again tomorrow."},
}}}

func (d *daily) messages() error {
	svc := safety.NewTemplates(d.run(safety.Name))
	for _, m := range demoMessages {
		t := &safetyv1.BroadcastTemplate{Name: m.name}
		for _, x := range m.texts {
			t.Texts = append(t.Texts, &safetyv1.BroadcastText{Locale: x[0], Title: x[1], Body: x[2]})
		}
		if _, err := svc.SaveBroadcastTemplate(d.as(Karin), &safetyv1.SaveBroadcastTemplateRequest{IdempotencyKey: d.key(), Template: t}); err != nil {
			return err
		}
	}
	return nil
}

func (d *daily) care() error {
	svc := care.NewService(d.run(care.Name))
	groups := []*carev1.CareOffer{
		{Name: "Morgenhort", Weekdays: []int32{1, 2, 3, 4, 5}, StartsAt: "06:45", EndsAt: "08:00", Places: 12, PriceRappen: 800},
		{Name: "Nachmittagshort", Weekdays: []int32{1, 2, 4, 5}, StartsAt: "15:30", EndsAt: "18:00", Places: 20, PriceRappen: 2200},
		{Name: "Mittwochnachmittag", Weekdays: []int32{3}, StartsAt: "12:00", EndsAt: "18:00", Places: 16, PriceRappen: 4500},
	}
	for _, g := range groups {
		g.Kind = carev1.CareOfferKind_CARE_OFFER_KIND_TERM
	}
	// A block in the next holidays that have five days or more.
	var first, last time.Time
	err := d.tx.QueryRow(d.ctx, `SELECT first_day, first_day + 4 FROM school_holidays WHERE first_day > $1::date AND last_day - first_day >= 4 ORDER BY first_day LIMIT 1`, d.today).Scan(&first, &last)
	switch {
	case err == nil:
		groups = append(groups, &carev1.CareOffer{Name: "Ferienhort", Kind: carev1.CareOfferKind_CARE_OFFER_KIND_HOLIDAY, Weekdays: []int32{1, 2, 3, 4, 5}, StartsAt: "08:00", EndsAt: "17:30",
			Places: 15, PriceRappen: 7500, FirstDay: localDate(first), LastDay: localDate(last)})
	case !errors.Is(err, pgx.ErrNoRows):
		return err
	}
	for _, g := range groups {
		if _, err := svc.SaveCareOffer(d.as(Karin), &carev1.SaveCareOfferRequest{IdempotencyKey: d.key(), Offer: g}); err != nil {
			return fmt.Errorf("%s: %w", g.Name, err)
		}
	}
	return nil
}

// children are the children of the demo's parent and every n-th other one, in the order of the roster.
func (d *daily) children(every int) ([]string, error) {
	rows, err := d.tx.Query(d.ctx, `
		WITH here AS (SELECT st.student_id, st.last_name, st.first_name, row_number() OVER (ORDER BY st.last_name, st.first_name, st.student_id) AS n,
		                     EXISTS (SELECT 1 FROM student_guardians sg JOIN guardians g USING (guardian_id) WHERE sg.student_id = st.student_id AND g.user_id = $1::uuid) AS hers
		              FROM students st WHERE EXISTS (SELECT 1 FROM student_enrollments e WHERE e.student_id = st.student_id AND e.active_period @> $2::date))
		SELECT student_id::text FROM here WHERE hers OR n % $3 = 0 ORDER BY hers DESC, n`, d.users[Mirjam.Persona], d.today, every)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func (d *daily) bus() error {
	svc := bus.NewService(d.run(bus.Name))
	week, short := []int32{1, 2, 3, 4, 5}, []int32{1, 2, 4, 5}
	var stops [][]*busv1.BusStop
	for _, r := range []*busv1.BusRoute{
		{Name: "Route Nord", Seats: 16, DriverUserId: d.users[Beat.Persona], Timetables: []*busv1.BusTimetable{{OutWeekdays: week, ArrivesAt: "07:50", HomeWeekdays: short, DepartsAt: "15:50",
			Stops: []*busv1.BusStop{{Name: "Hofmatt Abzweigung", OutTime: "07:20", HomeTime: "16:18"}, {Name: "Dorfplatz", OutTime: "07:28", HomeTime: "16:10"}, {Name: "Bahnhof", OutTime: "07:35", HomeTime: "16:02"}}}}},
		{Name: "Route Süd", Seats: 8, Timetables: []*busv1.BusTimetable{{OutWeekdays: week, ArrivesAt: "07:55", HomeWeekdays: short, DepartsAt: "15:50",
			Stops: []*busv1.BusStop{{Name: "Waldegg", OutTime: "07:25", HomeTime: "16:15"}, {Name: "Sonnenrain", OutTime: "07:38", HomeTime: "16:04"}}}}},
	} {
		res, err := svc.SaveBusRoute(d.as(Karin), &busv1.SaveBusRouteRequest{IdempotencyKey: d.key(), Route: r})
		if err != nil {
			return fmt.Errorf("%s: %w", r.Name, err)
		}
		stops = append(stops, res.Route.Timetables[0].Stops)
	}
	day, ok, err := presence.NextSchoolDay(d.ctx, d.tx, d.now)
	if err != nil || !ok {
		return err
	}
	riders, err := d.children(riderEvery)
	if err != nil {
		return err
	}
	for i, id := range riders {
		line := stops[0]
		if i%3 == 2 {
			line = stops[1]
		}
		stop := line[i%len(line)].Id
		req := &busv1.SetStudentRidesRequest{IdempotencyKey: d.key(), StudentId: id, FromDay: localDate(day)}
		for _, wd := range [][]int32{{1, 2, 4, 5}, {1, 4}, {2, 5}}[i%3] {
			req.Rides = append(req.Rides, &busv1.StudentRide{Weekday: wd, Direction: busv1.BusDirection_BUS_DIRECTION_OUT, StopId: stop},
				&busv1.StudentRide{Weekday: wd, Direction: busv1.BusDirection_BUS_DIRECTION_HOME, StopId: stop})
		}
		if _, err := svc.SetStudentRides(d.as(Andrea), req); err != nil {
			return fmt.Errorf("a child on the bus: %w", err)
		}
	}
	return nil
}

// absences are reported by the guardians for the next school day; the demo's parent reports one child for a day after it and asks for one that is over, and a
// guardian whom a pickup restriction names has reported his child, so the office has one request of each kind.
func (d *daily) absences() error {
	hooks, reg := &presence.Hooks{}, override.NewRegistry()
	hooks.SetAttends(presence.ByWeek(nil))
	hooks.AddSource(absences.Source())
	lunch := meals.NewServiceOn(d.tx, instant{d.now}, slog.New(slog.NewTextHandler(io.Discard, nil))).WithPresence(hooks)
	svc := absences.NewService(d.run(absences.Name), absences.Options{Presence: hooks, Requests: reg,
		Publish: func(ctx context.Context, tx pgx.Tx, f feature.Fact) error { return lunch.AbsenceChanged(ctx, tx, f) }})
	svc.RegisterRequests(reg)

	guardian := func(student string) (context.Context, bool, error) {
		var id string
		err := d.tx.QueryRow(d.ctx, `
			SELECT g.user_id::text FROM student_guardians sg JOIN guardians g USING (guardian_id)
			WHERE sg.student_id = $1::uuid AND sg.valid_period @> $2::date AND sg.custody AND NOT sg.info_only ORDER BY g.user_id = $3::uuid DESC, g.user_id LIMIT 1`, student, d.today, d.users[Mirjam.Persona]).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, false, nil
		}
		return session.WithPrincipal(d.ctx, session.Principal{UserID: id, SessionID: "demo-seed", Roles: authz.RoleGuardian}), err == nil, err
	}
	report := func(who context.Context, student, why, note string, day time.Time, half absencesv1.AbsenceHalf) error {
		var category string
		if err := d.tx.QueryRow(d.ctx, `SELECT category_id::text FROM absence_categories WHERE builtin = $1`, why).Scan(&category); err != nil {
			return err
		}
		_, err := svc.ReportAbsence(who, &absencesv1.ReportAbsenceRequest{IdempotencyKey: d.key(), StudentId: student, CategoryId: category, Note: note, SendRequest: true,
			Days: &absencesv1.AbsenceDays{FirstDay: localDate(day), LastDay: localDate(day), Half: half}})
		if status.Code(err) == codes.FailedPrecondition {
			return nil // she has no school on that day
		}
		return err
	}

	day, ok, err := presence.NextSchoolDay(d.ctx, d.tx, d.now)
	if err != nil || !ok {
		return err
	}
	ahead, err := presence.SchoolDays(d.ctx, d.tx, day.AddDate(0, 0, 1), day.AddDate(0, 0, 40))
	if err != nil {
		return err
	}
	over, err := presence.SchoolDays(d.ctx, d.tx, day.AddDate(0, 0, -30), day.AddDate(0, 0, -1))
	if err != nil {
		return err
	}
	children, err := d.children(riderEvery + 2)
	if err != nil {
		return err
	}
	reasons := []struct {
		why, note string
		half      absencesv1.AbsenceHalf
	}{{"ILLNESS", "Hat Fieber.", absencesv1.AbsenceHalf_ABSENCE_HALF_DAY}, {"APPOINTMENT", "Zahnarzt", absencesv1.AbsenceHalf_ABSENCE_HALF_AFTERNOON}, {"FAMILY", "", absencesv1.AbsenceHalf_ABSENCE_HALF_DAY}}
	hers, others := 0, 0
	for _, id := range children {
		who, ok, err := guardian(id)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		if p, _ := session.PrincipalFrom(who); p.UserID == d.users[Mirjam.Persona] {
			if hers++; hers == 1 {
				if len(ahead) > 0 {
					if err := report(who, id, "APPOINTMENT", "Kontrolle beim Kinderarzt", ahead[0], absencesv1.AbsenceHalf_ABSENCE_HALF_MORNING); err != nil {
						return err
					}
				}
				if len(over) > 0 {
					if err := report(who, id, "ILLNESS", "Wir haben es vergessen zu melden.", over[len(over)-1], absencesv1.AbsenceHalf_ABSENCE_HALF_DAY); err != nil {
						return err
					}
				}
			}
			continue
		}
		if others == demoAbsent {
			break
		}
		r := reasons[others]
		if err := report(who, id, r.why, r.note, day, r.half); err != nil {
			return err
		}
		others++
	}
	return d.restriction(func(who context.Context, student string) error {
		return report(who, student, "FAMILY", "Ausflug mit mir", day, absencesv1.AbsenceHalf_ABSENCE_HALF_DAY)
	})
}

// restriction names the father of a child who lives in two homes: the pages of the office and the care show it in red, and what he reports waits.
func (d *daily) restriction(report func(who context.Context, student string) error) error {
	var student, user string
	err := d.tx.QueryRow(d.ctx, `
		INSERT INTO pickup_restrictions (student_id, guardian_id, reference, valid_period, recorded_by, recorded_at)
		SELECT s.student_id, g.guardian_id, 'KESB 2026-114', daterange($1::date, NULL), $2::uuid, $3
		FROM students s JOIN student_guardians sg USING (student_id) JOIN guardians g USING (guardian_id) JOIN users u ON u.user_id = g.user_id
		WHERE s.first_name = 'Mael' AND s.last_name = 'Wyss' AND u.first_name = 'Reto' AND sg.valid_period @> $1::date
		RETURNING student_id::text, (SELECT x.user_id::text FROM guardians x WHERE x.guardian_id = pickup_restrictions.guardian_id)`, d.today, d.users[Karin.Persona], d.now).Scan(&student, &user)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return report(session.WithPrincipal(d.ctx, session.Principal{UserID: user, SessionID: "demo-seed", Roles: authz.RoleGuardian}), student)
}

// silent takes back what the commands would tell: the notices, their neutral emails and the live events. The trail begins empty, as after Reset.
func (d *daily) silent() error {
	for _, sql := range []string{
		`DELETE FROM notifications WHERE kind LIKE 'safety.%' OR created_at = $1 AND (kind LIKE 'absences.%' OR kind LIKE 'bus.%' OR kind LIKE 'meals.%' OR kind LIKE 'comm.%' OR kind LIKE 'core.staff\_%' OR kind LIKE 'epochs.special\_%' OR kind IN ('core.visit', 'epochs.substitute', 'dates.entered'))`,
		`DELETE FROM domain_events WHERE created_at = $1 AND type ~ '^schulkern\.(absences|bus|care|comm|meals|core)\.|^schulkern\.epochs\.v1\.TeamDay' OR type = '` + special.EventType + `' AND created_at = $1 OR type LIKE 'schulkern.safety.%' AND created_at <= $1`,
	} {
		if _, err := d.tx.Exec(d.ctx, sql, d.now); err != nil {
			return err
		}
	}
	if _, err := d.tx.Exec(d.ctx, `TRUNCATE admin_audit_log`); err != nil {
		return err
	}
	// The reminders and emails of the drill were due on its day.
	_, err := d.tx.Exec(d.ctx, `DELETE FROM background_jobs WHERE status = 'QUEUED' AND (feature = $4 OR feature = $1 AND kind = $2 AND
		(encode(payload, 'escape') ~ 'safety\.' OR created_at = $3 AND encode(payload, 'escape') ~ '(absences|bus|comm|meals)\.|core\.(staff_|visit)|epochs\.(special_|substitute)|dates\.entered'))`,
		jobs.FeatureCore, notify.JobNoticeEmail, d.now, safety.Name)
	return err
}
