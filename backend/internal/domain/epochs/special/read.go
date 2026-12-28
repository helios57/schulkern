package special

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// day is a special day as the database holds it.
type day struct {
	id, epoch, name string
	first, last     time.Time
	opens, closes   time.Time
	inReport        bool
	seed            int64
	drawn, released bool
	version         int64
	yearReleased    bool
}

const selectDay = `
	SELECT d.special_day_id::text, d.epoch_id::text, d.name, d.first_day, d.last_day, d.window_opens, d.window_closes, d.in_year_report, d.draw_seed,
	       d.drawn_at IS NOT NULL, d.released_at IS NOT NULL, d.row_version, year_released(e.academic_year_id)
	FROM special_days d JOIN epochs e ON e.epoch_id = d.epoch_id `

func scanDay(r pgx.CollectableRow) (d day, err error) {
	return d, r.Scan(&d.id, &d.epoch, &d.name, &d.first, &d.last, &d.opens, &d.closes, &d.inReport, &d.seed, &d.drawn, &d.released, &d.version, &d.yearReleased)
}

// all runs a query and scans every row.
func all[T any](ctx context.Context, tx pgx.Tx, scan func(pgx.CollectableRow) (T, error), sql string, args ...any) ([]T, error) {
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scan)
}

func ids(ctx context.Context, tx pgx.Tx, sql string, args ...any) ([]string, error) {
	return all(ctx, tx, pgx.RowTo[string], sql, args...)
}

// lockDay reads a special day and holds it until the end of the transaction: every change of a special day, its offerings and enrolments goes through it,
// one after the other. NOT_FOUND "special_day".
func lockDay(ctx context.Context, tx pgx.Tx, id string) (day, error) {
	return findDay(ctx, tx, id, " FOR UPDATE OF d")
}

// seen reads what a command answers with once more for somebody a pickup restriction names: a command sees every child, its answer must not (people.Again).
func (s *Service) seen(ctx context.Context, err error, read func(tx pgx.Tx, now time.Time) error) error {
	if err != nil {
		return err
	}
	kept, named := people.Again(ctx)
	if !named {
		return nil
	}
	return s.run.Read(kept, "reading a special day again", read)
}

func findDay(ctx context.Context, tx pgx.Tx, id, lock string) (day, error) {
	if !command.IsUUID(id) {
		return day{}, command.Missing("special_day")
	}
	found, err := all(ctx, tx, scanDay, selectDay+`WHERE d.special_day_id = $1::uuid`+lock, id)
	if err == nil && len(found) == 0 {
		err = command.Missing("special_day")
	}
	if err != nil {
		return day{}, err
	}
	return found[0], nil
}

// open tells whether the window is open.
func (d day) open(now time.Time) bool { return !now.Before(d.opens) && now.Before(d.closes) }

// wireDay is a special day as the staff read it.
func wireDay(ctx context.Context, tx pgx.Tx, now time.Time, d day) (*epochsv1.SpecialDay, error) {
	out := &epochsv1.SpecialDay{Id: d.id, Released: d.released, RowVersion: d.version, WindowOpen: d.open(now), Drawn: d.drawn, Fields: &epochsv1.SpecialDayFields{
		EpochId: d.epoch, Name: d.name, FirstDay: command.WireDay(d.first), LastDay: command.WireDay(d.last),
		WindowOpens: timestamppb.New(d.opens), WindowCloses: timestamppb.New(d.closes), InYearReport: d.inReport}}
	f := out.Fields
	type named struct{ a, b, name string }
	scan := func(r pgx.CollectableRow) (n named, err error) { return n, r.Scan(&n.a, &n.b, &n.name) }
	places, err := all(ctx, tx, scan, `
		SELECT coalesce(p.site_id::text, ''), coalesce(p.level_id::text, ''), concat_ws(', ', l.name, s.name)
		FROM special_day_places p LEFT JOIN sites s ON s.site_id = p.site_id LEFT JOIN school_levels l ON l.level_id = p.level_id
		WHERE p.special_day_id = $1::uuid ORDER BY l.grade_from NULLS LAST, s.name COLLATE "und-x-icu"`, d.id)
	if err != nil {
		return nil, err
	}
	for _, p := range places {
		f.Places = append(f.Places, &epochsv1.SpecialDayPlace{SiteId: p.a, LevelId: p.b})
		out.Audience = append(out.Audience, p.name)
	}
	classes, err := all(ctx, tx, scan, `SELECT c.class_id::text, '', c.name FROM special_day_classes x JOIN classes c ON c.class_id = x.class_id
		WHERE x.special_day_id = $1::uuid ORDER BY c.name COLLATE "und-x-icu"`, d.id)
	if err != nil {
		return nil, err
	}
	for _, c := range classes {
		f.ClassIds, out.Audience = append(f.ClassIds, c.a), append(out.Audience, c.name)
	}
	students, err := all(ctx, tx, scan, `SELECT st.student_id::text, '', st.first_name || ' ' || st.last_name FROM special_day_students x JOIN students st ON st.student_id = x.student_id
		WHERE x.special_day_id = $1::uuid ORDER BY st.first_name COLLATE "und-x-icu", st.last_name COLLATE "und-x-icu"`, d.id)
	if err != nil {
		return nil, err
	}
	for _, c := range students {
		f.StudentIds, out.Audience = append(f.StudentIds, c.a), append(out.Audience, c.name)
	}
	if f.Times, err = all(ctx, tx, func(r pgx.CollectableRow) (*epochsv1.SpecialDayTime, error) {
		var t epochsv1.SpecialDayTime
		return &t, r.Scan(&t.Weekday, &t.StartsAt, &t.EndsAt)
	}, `SELECT weekday, to_char(starts_at, 'HH24:MI'), to_char(ends_at, 'HH24:MI') FROM special_day_times WHERE special_day_id = $1::uuid ORDER BY weekday, starts_at`, d.id); err != nil {
		return nil, err
	}
	children, err := audience(ctx, tx, d)
	out.Children = int32(len(children))
	return out, err
}

// audience are the children a special day holds for on one of its days, released or not.
func audience(ctx context.Context, tx pgx.Tx, d day) ([]string, error) {
	return ids(ctx, tx, `
		SELECT DISTINCT se.student_id::text FROM student_enrollments se CROSS JOIN generate_series($2::date, $3::date, interval '1 day') g
		WHERE se.active_period @> g::date AND special_day_rank($1::uuid, se.student_id, g::date) IS NOT NULL ORDER BY 1`, d.id, command.ISO(d.first), command.ISO(d.last))
}

// offering is an offering of a special day as the database holds it.
type offering struct {
	id, day            string
	title, description string
	starts, ends       string
	room, roomName     string
	max                int
	released           bool
	version            int64
	days               []time.Time
	teachers, names    []string
	enrolled, waiting  int32
}

const selectOffering = `
	SELECT o.offering_id::text, o.special_day_id::text, o.title, o.description, to_char(o.starts_at, 'HH24:MI'), to_char(o.ends_at, 'HH24:MI'), coalesce(o.room_id::text, ''),
	       coalesce(r.name, ''), coalesce(o.max_participants, 0), o.released, o.row_version,
	       ARRAY(SELECT x.day FROM special_offering_days x WHERE x.offering_id = o.offering_id ORDER BY x.day),
	       ARRAY(SELECT t.user_id::text FROM special_offering_teachers t JOIN users u ON u.user_id = t.user_id WHERE t.offering_id = o.offering_id ORDER BY u.last_name COLLATE "und-x-icu", u.first_name, u.user_id),
	       ARRAY(SELECT u.first_name || ' ' || u.last_name FROM special_offering_teachers t JOIN users u ON u.user_id = t.user_id WHERE t.offering_id = o.offering_id ORDER BY u.last_name COLLATE "und-x-icu", u.first_name, u.user_id),
	       (SELECT count(*) FROM special_enrolments en WHERE en.offering_id = o.offering_id AND en.status = 'CONFIRMED')::integer,
	       (SELECT count(*) FROM special_enrolments en WHERE en.offering_id = o.offering_id AND en.status <> 'CONFIRMED')::integer
	FROM special_offerings o LEFT JOIN rooms r ON r.room_id = o.room_id `

func scanOffering(r pgx.CollectableRow) (o offering, err error) {
	return o, r.Scan(&o.id, &o.day, &o.title, &o.description, &o.starts, &o.ends, &o.room, &o.roomName, &o.max, &o.released, &o.version, &o.days, &o.teachers, &o.names, &o.enrolled, &o.waiting)
}

// offeringsOf are the offerings of a special day by their first day and time.
func offeringsOf(ctx context.Context, tx pgx.Tx, id string) ([]offering, error) {
	return all(ctx, tx, scanOffering, selectOffering+`WHERE o.special_day_id = $1::uuid
		ORDER BY (SELECT min(x.day) FROM special_offering_days x WHERE x.offering_id = o.offering_id), o.starts_at, o.title COLLATE "und-x-icu", o.offering_id`, id)
}

// lockOffering finds an offering with its special day, which it holds until the end of the transaction. NOT_FOUND "offering".
func lockOffering(ctx context.Context, tx pgx.Tx, id string) (offering, day, error) {
	if !command.IsUUID(id) {
		return offering{}, day{}, command.Missing("offering")
	}
	var of string
	err := tx.QueryRow(ctx, `SELECT special_day_id::text FROM special_offerings WHERE offering_id = $1::uuid`, id).Scan(&of)
	if errors.Is(err, pgx.ErrNoRows) {
		return offering{}, day{}, command.Missing("offering")
	}
	if err != nil {
		return offering{}, day{}, err
	}
	d, err := lockDay(ctx, tx, of)
	if err != nil {
		return offering{}, day{}, err
	}
	o, err := findOffering(ctx, tx, id)
	return o, d, err
}

func findOffering(ctx context.Context, tx pgx.Tx, id string) (offering, error) {
	if !command.IsUUID(id) {
		return offering{}, command.Missing("offering")
	}
	found, err := all(ctx, tx, scanOffering, selectOffering+`WHERE o.offering_id = $1::uuid`, id)
	if err == nil && len(found) == 0 {
		err = command.Missing("offering")
	}
	if err != nil {
		return offering{}, err
	}
	return found[0], nil
}

// changes tells whether the person changes an offering: whoever holds it, and the school admin.
func (o offering) changes(p session.Principal) bool {
	if p.Roles.Has(authz.RoleSchoolAdmin) {
		return true
	}
	for _, t := range o.teachers {
		if t == p.UserID && p.Roles.Has(authz.RoleTeacher) {
			return true
		}
	}
	return false
}

func (o offering) wire(p session.Principal) *epochsv1.SpecialOffering {
	f := &epochsv1.SpecialOfferingFields{Title: o.title, Description: o.description, StartsAt: o.starts, EndsAt: o.ends, RoomId: o.room, MaxParticipants: int32(o.max), TeacherIds: o.teachers}
	for _, d := range o.days {
		f.Days = append(f.Days, command.WireDay(d))
	}
	return &epochsv1.SpecialOffering{Id: o.id, SpecialDayId: o.day, Fields: f, Released: o.released, RowVersion: o.version, RoomName: o.roomName, TeacherNames: o.names,
		Enrolled: o.enrolled, Waiting: o.waiting, CanEdit: o.changes(p)}
}

// staff lets the team read: teachers and the office.
func staff(p session.Principal) error {
	if !authz.Allow(command.Subject(p), authz.ActionModulesRead) {
		return command.Denied("staff")
	}
	return nil
}

// prepares tells whether the person makes special days: the school admin and who prepares epochs.
func prepares(ctx context.Context, tx pgx.Tx, p session.Principal) (bool, error) {
	if p.Roles.Has(authz.RoleSchoolAdmin) {
		return true, nil
	}
	return catalog.IsPreparer(ctx, tx, p)
}

func options(ctx context.Context, tx pgx.Tx, sql string, args ...any) ([]*epochsv1.SpecialDayOption, error) {
	return all(ctx, tx, func(r pgx.CollectableRow) (*epochsv1.SpecialDayOption, error) {
		var o epochsv1.SpecialDayOption
		return &o, r.Scan(&o.Id, &o.Name)
	}, sql, args...)
}

// ListSpecialDays implements the RPC. See the contract in special_days.proto.
func (s *Service) ListSpecialDays(ctx context.Context, req *epochsv1.ListSpecialDaysRequest) (*epochsv1.ListSpecialDaysResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	if err := staff(p); err != nil {
		return nil, err
	}
	if req.GetEpochId() != "" && !command.IsUUID(req.GetEpochId()) {
		return nil, command.Invalid("epoch_id")
	}
	out := &epochsv1.ListSpecialDaysResponse{}
	err = s.run.Read(ctx, "listing the special days", func(tx pgx.Tx, now time.Time) error {
		year, err := yearOf(ctx, tx, now, req.GetEpochId())
		if err != nil || year == "" {
			return err
		}
		epochs, err := catalog.List(ctx, tx, year)
		if err != nil {
			return err
		}
		for _, e := range epochs {
			out.Epochs = append(out.Epochs, &epochsv1.SpecialEpoch{Id: e.ID, Number: int32(e.Number), FirstDay: command.WireDay(e.First), LastDay: command.WireDay(e.Last)})
		}
		days, err := all(ctx, tx, scanDay, selectDay+`WHERE e.academic_year_id = $1::uuid ORDER BY d.first_day, d.name COLLATE "und-x-icu", d.special_day_id`, year)
		if err != nil {
			return err
		}
		for _, d := range days {
			w, err := wireDay(ctx, tx, now, d)
			if err != nil {
				return err
			}
			out.Days = append(out.Days, w)
		}
		if out.CanEdit, err = prepares(ctx, tx, p); err != nil || !out.CanEdit {
			return err
		}
		return choices(ctx, tx, year, epochs, out)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// yearOf is the school year of an epoch, or the one of today; "" while there is none.
func yearOf(ctx context.Context, tx pgx.Tx, now time.Time, epoch string) (string, error) {
	if epoch == "" {
		year, _, err := catalog.YearOf(ctx, tx, command.Today(now))
		return year.ID, err
	}
	e, err := catalog.Find(ctx, tx, epoch)
	if errors.Is(err, catalog.ErrNotFound) {
		err = command.Missing("epoch")
	}
	return e.YearID, err
}

// choices are what the form of a special day offers.
func choices(ctx context.Context, tx pgx.Tx, year string, epochs []catalog.Epoch, out *epochsv1.ListSpecialDaysResponse) (err error) {
	if out.Sites, err = options(ctx, tx, `SELECT site_id::text, name FROM sites ORDER BY name COLLATE "und-x-icu"`); err != nil {
		return err
	}
	if out.Levels, err = options(ctx, tx, `SELECT level_id::text, name FROM school_levels ORDER BY grade_from, level_id`); err != nil {
		return err
	}
	if out.Classes, err = options(ctx, tx, `SELECT class_id::text, name FROM classes WHERE academic_year_id = $1::uuid AND archived_at IS NULL ORDER BY name COLLATE "und-x-icu"`, year); err != nil {
		return err
	}
	if len(epochs) > 0 {
		if out.Students, err = options(ctx, tx, `
			SELECT DISTINCT ON (st.first_name COLLATE "und-x-icu", st.last_name COLLATE "und-x-icu", st.student_id) st.student_id::text, st.first_name || ' ' || st.last_name || ' (' || c.name || ')'
			FROM student_enrollments se JOIN students st ON st.student_id = se.student_id JOIN classes c ON c.class_id = se.class_id
			WHERE c.academic_year_id = $1::uuid AND upper(se.active_period) - 1 >= lower(se.active_period)
			ORDER BY st.first_name COLLATE "und-x-icu", st.last_name COLLATE "und-x-icu", st.student_id, lower(se.active_period) DESC`, year); err != nil {
			return err
		}
	}
	grids, err := options(ctx, tx, `SELECT time_grid_id::text, name FROM time_grids ORDER BY is_default DESC, name COLLATE "und-x-icu"`)
	if err != nil {
		return err
	}
	for _, g := range grids {
		w := &epochsv1.SpecialGrid{Id: g.Id, Name: g.Name}
		if w.Times, err = all(ctx, tx, func(r pgx.CollectableRow) (*epochsv1.SpecialDayTime, error) {
			var t epochsv1.SpecialDayTime
			return &t, r.Scan(&t.Weekday, &t.StartsAt, &t.EndsAt)
		}, `SELECT weekday, to_char(starts_at, 'HH24:MI'), to_char(ends_at, 'HH24:MI') FROM time_windows WHERE grid_id = $1::uuid AND kind <> 'FIXED' ORDER BY weekday, starts_at`, g.Id); err != nil {
			return err
		}
		out.Grids = append(out.Grids, w)
	}
	return nil
}

// GetSpecialDay implements the RPC. See the contract in special_days.proto.
func (s *Service) GetSpecialDay(ctx context.Context, req *epochsv1.GetSpecialDayRequest) (*epochsv1.GetSpecialDayResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	if err := staff(p); err != nil {
		return nil, err
	}
	out := &epochsv1.GetSpecialDayResponse{CanDecide: p.Roles.Has(authz.RoleSchoolAdmin)}
	out.CanOffer = out.CanDecide || p.Roles.Has(authz.RoleTeacher)
	err = s.run.Read(ctx, "reading a special day", func(tx pgx.Tx, now time.Time) error {
		d, err := findDay(ctx, tx, req.GetSpecialDayId(), "")
		if err != nil {
			return err
		}
		if out.Day, err = wireDay(ctx, tx, now, d); err != nil {
			return err
		}
		if out.CanEdit, err = prepares(ctx, tx, p); err != nil {
			return err
		}
		list, err := offeringsOf(ctx, tx, d.id)
		if err != nil {
			return err
		}
		for _, o := range list {
			if o.released || o.changes(p) || out.CanEdit || p.Roles&authz.Office != 0 {
				out.Offerings = append(out.Offerings, o.wire(p))
			}
		}
		if out.CanEdit {
			if out.Clashes, err = clashes(ctx, tx, d); err != nil {
				return err
			}
		}
		if !out.CanOffer {
			return nil
		}
		if out.Rooms, err = options(ctx, tx, `SELECT room_id::text, name FROM rooms ORDER BY name COLLATE "und-x-icu"`); err != nil {
			return err
		}
		out.Teachers, err = options(ctx, tx, `SELECT user_id::text, first_name || ' ' || last_name FROM users
			WHERE roles_at(user_id, roles, $2) & $1 <> 0 AND status <> 'LOCKED' ORDER BY last_name COLLATE "und-x-icu", first_name, user_id`, int32(authz.RoleTeacher), now)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// clashes are what the school admin decides about: the offerings of the epoch that a teacher of this special day holds at the same time while they go on for
// other children or for nobody else (UJ-17.S233), and those without children that the special day covers.
func clashes(ctx context.Context, tx pgx.Tx, d day) ([]*epochsv1.SpecialClash, error) {
	return all(ctx, tx, func(r pgx.CollectableRow) (*epochsv1.SpecialClash, error) {
		var c epochsv1.SpecialClash
		var on time.Time
		var decision string
		err := r.Scan(&c.OfferingId, &on, &c.Title, &c.StartsAt, &c.EndsAt, &c.TeacherNames, &c.Children, &c.Covered, &decision, &c.SubstituteId, &c.SubstituteName)
		c.Date, c.Dropped, c.Kept = command.WireDay(on), decision == coverDropped, decision == coverKept
		return &c, err
	}, `
		WITH busy AS (
		    SELECT o.offering_id, x.day, array_agg(DISTINCT u.first_name || ' ' || u.last_name) AS names
		    FROM special_offerings so JOIN special_offering_days x ON x.offering_id = so.offering_id JOIN special_offering_teachers st ON st.offering_id = so.offering_id
		    JOIN users u ON u.user_id = st.user_id JOIN module_offering_teachers t ON t.user_id = st.user_id
		    JOIN module_offerings o ON o.offering_id = t.offering_id AND o.epoch_id = $2::uuid AND o.status = 'RELEASED' AND o.weekday = extract(isodow FROM x.day)
		    JOIN LATERAL lesson_details(ARRAY[o.offering_id]) l ON l.starts_at < so.ends_at AND so.starts_at < l.ends_at
		    WHERE so.special_day_id = $1::uuid GROUP BY o.offering_id, x.day),
		empty AS (
		    SELECT o.offering_id, g::date AS day, special_day_covers($1::uuid, o.offering_id) AS covered
		    FROM generate_series($3::date, $4::date, interval '1 day') g JOIN module_offerings o ON o.epoch_id = $2::uuid AND o.status = 'RELEASED' AND o.weekday = extract(isodow FROM g)
		    WHERE NOT EXISTS (SELECT 1 FROM enrolments en WHERE en.offering_id = o.offering_id AND en.status = 'CONFIRMED')),
		list AS (
		    SELECT offering_id, day, coalesce(b.names, '{}') AS names, e.offering_id IS NOT NULL AS without, coalesce(e.covered, false) AS covered,
		           (SELECT count(*) FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
		            WHERE en.offering_id = b.offering_id AND en.status = 'CONFIRMED' AND special_day_of(pl.student_id, b.day) IS NULL
		              AND special_day_rank($1::uuid, pl.student_id, b.day) IS NULL)::integer AS children
		    FROM busy b FULL JOIN (SELECT * FROM empty) e USING (offering_id, day) WHERE b.names IS NOT NULL OR e.covered)
		SELECT o.offering_id::text, o.day, l.title, coalesce(to_char(l.starts_at, 'HH24:MI'), ''), coalesce(to_char(l.ends_at, 'HH24:MI'), ''), o.names, o.children, o.covered,
		       coalesce(c.decision, ''), coalesce(b.user_id::text, ''), coalesce(s.first_name || ' ' || s.last_name, '')
		FROM list o JOIN LATERAL lesson_details(ARRAY[o.offering_id]) l ON true
		LEFT JOIN offering_covers c ON c.offering_id = o.offering_id AND c.day = o.day
		LEFT JOIN offering_substitutes b ON b.offering_id = o.offering_id AND b.day = o.day LEFT JOIN users s ON s.user_id = b.user_id
		WHERE o.children > 0 OR o.without ORDER BY o.day, l.starts_at, l.title COLLATE "und-x-icu", o.offering_id`, d.id, d.epoch, command.ISO(d.first), command.ISO(d.last))
}

var states = map[string]epochsv1.SpecialEnrolmentState{
	"PENDING": epochsv1.SpecialEnrolmentState_SPECIAL_ENROLMENT_STATE_PENDING, "REQUESTED": epochsv1.SpecialEnrolmentState_SPECIAL_ENROLMENT_STATE_REQUESTED,
	"CONFIRMED": epochsv1.SpecialEnrolmentState_SPECIAL_ENROLMENT_STATE_CONFIRMED, "WAITLISTED": epochsv1.SpecialEnrolmentState_SPECIAL_ENROLMENT_STATE_WAITLISTED,
}

// ListSpecialParticipants implements the RPC. See the contract in special_days.proto.
func (s *Service) ListSpecialParticipants(ctx context.Context, req *epochsv1.ListSpecialParticipantsRequest) (*epochsv1.ListSpecialParticipantsResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	if err := staff(p); err != nil {
		return nil, err
	}
	out := &epochsv1.ListSpecialParticipantsResponse{}
	err = s.run.Read(ctx, "reading the children of an offering", func(tx pgx.Tx, now time.Time) error {
		o, err := findOffering(ctx, tx, req.GetOfferingId())
		if err != nil {
			return err
		}
		mine, office := o.changes(p), p.Roles&authz.Office != 0
		if !o.released && !mine && !office {
			ok, err := prepares(ctx, tx, p)
			if err != nil {
				return err
			}
			if !ok {
				return command.Missing("offering")
			}
		}
		var status string
		var coached bool
		out.Children, err = all(ctx, tx, func(r pgx.CollectableRow) (*epochsv1.SpecialParticipant, error) {
			var c epochsv1.SpecialParticipant
			err := r.Scan(&c.StudentId, &c.Name, &c.ClassName, &status, &c.Elsewhere, &coached)
			c.State, c.CanChange = states[status], mine || office || coached
			return &c, err
		}, `
			SELECT st.student_id::text, st.first_name || ' ' || st.last_name, c.name, coalesce(en.status, ''),
			       coalesce((SELECT string_agg(DISTINCT x.title, ', ') FROM special_enrolments e2 JOIN special_offerings x ON x.offering_id = e2.offering_id AND x.offering_id <> o.offering_id
			                 AND x.special_day_id = o.special_day_id AND x.starts_at < o.ends_at AND o.starts_at < x.ends_at
			                 JOIN special_offering_days a ON a.offering_id = x.offering_id JOIN special_offering_days b ON b.offering_id = o.offering_id AND b.day = a.day
			                 WHERE e2.student_id = st.student_id), ''),
			       coalesce(acts_as_coach_of(st.student_id, `+catalog.CoachSQL("st.student_id", "$3::date")+`, $2::uuid, $3::date), false)
			FROM special_offerings o CROSS JOIN LATERAL (SELECT min(day) AS first, max(day) AS last FROM special_offering_days WHERE offering_id = o.offering_id) d
			JOIN student_enrollments se ON se.active_period @> d.first JOIN students st ON st.student_id = se.student_id JOIN classes c ON c.class_id = se.class_id
			LEFT JOIN special_enrolments en ON en.offering_id = o.offering_id AND en.student_id = st.student_id
			WHERE o.offering_id = $1::uuid AND (en.status IS NOT NULL OR special_day_rank(o.special_day_id, st.student_id, d.first) IS NOT NULL)
			ORDER BY en.status IS NULL, c.name COLLATE "und-x-icu", st.first_name COLLATE "und-x-icu", st.last_name COLLATE "und-x-icu", st.student_id`,
			o.id, p.UserID, command.ISO(command.Today(now)))
		if err != nil {
			return err
		}
		// Of her own child she reads what a guardian reads.
		own, err := people.OwnChildren(ctx, tx, command.Today(now), p.UserID)
		out.Children = slices.DeleteFunc(out.Children, func(c *epochsv1.SpecialParticipant) bool { return own[c.StudentId] })
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// GetSpecialWeek implements the RPC. See the contract in special_days.proto.
func (s *Service) GetSpecialWeek(ctx context.Context, req *epochsv1.GetSpecialWeekRequest) (*epochsv1.GetSpecialWeekResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	if !command.IsUUID(req.GetEpochId()) {
		return nil, command.Invalid("epoch_id")
	}
	out := &epochsv1.GetSpecialWeekResponse{}
	err = s.run.Read(ctx, "reading the special days of a week", func(tx pgx.Tx, now time.Time) error {
		if req.GetStudentId() == "" && p.Roles.Has(authz.RoleTeacher) {
			return ownWeeks(ctx, tx, now, p, req.GetEpochId(), out)
		}
		student, canAct, _, err := plans.StudentFor(ctx, tx, now, p, req.GetStudentId())
		if err != nil {
			return err
		}
		days, err := all(ctx, tx, scanDay, selectDay+`WHERE d.epoch_id = $1::uuid AND d.released_at IS NOT NULL AND EXISTS (
			SELECT 1 FROM generate_series(d.first_day, d.last_day, interval '1 day') g WHERE special_day_of($2::uuid, g::date) = d.special_day_id)
			ORDER BY d.first_day, d.special_day_id`, req.GetEpochId(), student)
		if err != nil {
			return err
		}
		// What changes in her usual week, from today on.
		e, err := catalog.Find(ctx, tx, req.GetEpochId())
		if errors.Is(err, catalog.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		from := command.Today(now)
		if from.Before(e.First) {
			from = e.First
		}
		usual, err := lessons(ctx, tx, ofStudent, student, from, e.Last)
		if err != nil {
			return err
		}
		for _, x := range usual {
			if x.other {
				out.Changes = append(out.Changes, x.DayLesson)
			}
		}
		for _, d := range days {
			mine := map[string]epochsv1.SpecialEnrolmentState{}
			var offering, status string
			rows, err := tx.Query(ctx, `SELECT en.offering_id::text, en.status FROM special_enrolments en JOIN special_offerings o ON o.offering_id = en.offering_id
				WHERE o.special_day_id = $1::uuid AND en.student_id = $2::uuid`, d.id, student)
			if err != nil {
				return err
			}
			if _, err := pgx.ForEachRow(rows, []any{&offering, &status}, func() error { mine[offering] = states[status]; return nil }); err != nil {
				return err
			}
			w := week(d, now)
			hers, err := lessons(ctx, tx, ofStudent, student, d.first, d.last)
			if err != nil {
				return err
			}
			if hers, err = withCoaching(ctx, tx, hers, student, "", d.first, d.last); err != nil {
				return err
			}
			w.Lessons = between(hers, d)
			w.CanEnrol = canAct && !command.Today(now).After(d.last)
			list, err := offeringsOf(ctx, tx, d.id)
			if err != nil {
				return err
			}
			for _, o := range list {
				if !o.released {
					continue
				}
				x := o.wire(p)
				x.State, x.Enrolled, x.Waiting, x.CanEdit = mine[o.id], 0, 0, false
				w.Offerings = append(w.Offerings, x)
			}
			out.Weeks = append(out.Weeks, w)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// lesson is something of a day with what the pages need besides.
type lesson struct {
	*epochsv1.DayLesson
	on time.Time
	// other: it is not as usual: it does not take place, somebody stands in, or she stands in. special is the special day behind it.
	other   bool
	special string
}

// The two sources of lessons: the SQL functions that the calendars, the day sheet and the emergency list ask as well (migration 0650).
const (
	ofStudent = `SELECT day, lesson_id, kind, state, false AS stands_in FROM student_days(ARRAY[$1::uuid], $2::date, $3::date)`
	ofTeacher = `SELECT day, lesson_id, kind, state, stands_in FROM teacher_days(ARRAY[$1::uuid], $2::date, $3::date)`
)

var lessonStates = map[string]epochsv1.DayLessonState{
	"HELD": epochsv1.DayLessonState_DAY_LESSON_STATE_HELD, "DROPPED": epochsv1.DayLessonState_DAY_LESSON_STATE_DROPPED,
	"AWAY": epochsv1.DayLessonState_DAY_LESSON_STATE_AWAY, "COVERED": epochsv1.DayLessonState_DAY_LESSON_STATE_COVERED,
}

// lessons is what somebody has on the days from first to last, by day and time.
func lessons(ctx context.Context, tx pgx.Tx, source, who string, first, last time.Time) ([]lesson, error) {
	return all(ctx, tx, func(r pgx.CollectableRow) (lesson, error) {
		x := lesson{DayLesson: &epochsv1.DayLesson{}}
		var state string
		err := r.Scan(&x.on, &x.LessonId, &x.Title, &x.StartsAt, &x.EndsAt, &x.RoomName, &x.Special, &state, &x.SubstituteName, &x.other, &x.special)
		x.Date, x.State = command.WireDay(x.on), lessonStates[state]
		return x, err
	}, `
		WITH theirs AS MATERIALIZED (`+source+`), details AS MATERIALIZED (SELECT * FROM lesson_details(ARRAY(SELECT DISTINCT lesson_id FROM theirs)))
		SELECT t.day, t.lesson_id::text, l.title, coalesce(to_char(l.starts_at, 'HH24:MI'), ''), coalesce(to_char(l.ends_at, 'HH24:MI'), ''), l.room, t.kind = 'SPECIAL', t.state,
		       coalesce(u.first_name || ' ' || u.last_name, ''), o.other,
		       coalesce(so.special_day_id::text, CASE WHEN o.other THEN special_day_behind(t.lesson_id, t.day)::text END, '')
		FROM theirs t JOIN details l ON l.lesson_id = t.lesson_id LEFT JOIN special_offerings so ON so.offering_id = t.lesson_id
		LEFT JOIN offering_substitutes b ON b.offering_id = t.lesson_id AND b.day = t.day LEFT JOIN users u ON u.user_id = b.user_id
		CROSS JOIN LATERAL (SELECT t.state <> 'HELD' OR t.stands_in OR b.user_id IS NOT NULL AS other) o
		ORDER BY t.day, l.starts_at NULLS LAST, l.title COLLATE "und-x-icu", t.lesson_id`, who, command.ISO(first), command.ISO(last))
}

// blocksOf are the fixed blocks of a teacher (teacher_blocks, which her calendar asks as well).
func blocksOf(ctx context.Context, tx pgx.Tx, user string, first, last time.Time) ([]lesson, error) {
	return all(ctx, tx, func(r pgx.CollectableRow) (lesson, error) {
		x := lesson{DayLesson: &epochsv1.DayLesson{Kind: epochsv1.DayLessonKind_DAY_LESSON_KIND_BLOCK, State: lessonStates["HELD"]}}
		var held bool
		err := r.Scan(&x.on, &x.LessonId, &x.Title, &x.StartsAt, &x.EndsAt, &held)
		if x.Date = command.WireDay(x.on); !held {
			x.State, x.other = lessonStates["DROPPED"], true
		}
		return x, err
	}, `SELECT b.day, w.time_window_id::text, coalesce(w.label, ''), to_char(w.starts_at, 'HH24:MI'), to_char(w.ends_at, 'HH24:MI'), b.held
		FROM teacher_blocks($1::uuid, $2::date, $3::date) b JOIN time_windows w ON w.time_window_id = b.window_id`, user, command.ISO(first), command.ISO(last))
}

// withCoaching adds the agreed appointments of a child or of a coach, which hold on a special day too, and puts all in the order of day and time.
func withCoaching(ctx context.Context, tx pgx.Tx, list []lesson, student, coach string, first, last time.Time) ([]lesson, error) {
	agreed, err := plans.CoachingDays(ctx, tx, student, coach, first, last)
	if err != nil {
		return nil, err
	}
	for _, a := range agreed {
		list = append(list, lesson{on: a.Day, DayLesson: &epochsv1.DayLesson{Date: command.WireDay(a.Day), LessonId: a.ID, Title: a.With, StartsAt: a.Starts, EndsAt: a.Ends,
			State: lessonStates["HELD"], Kind: epochsv1.DayLessonKind_DAY_LESSON_KIND_COACHING}})
	}
	slices.SortStableFunc(list, func(a, b lesson) int { return cmp.Or(a.on.Compare(b.on), cmp.Compare(a.StartsAt, b.StartsAt)) })
	return list, nil
}

// between are the lessons of the days of a special day.
func between(list []lesson, d day) (out []*epochsv1.DayLesson) {
	for _, x := range list {
		if !x.on.Before(d.first) && !x.on.After(d.last) {
			out = append(out, x.DayLesson)
		}
	}
	return out
}

// ownWeeks are the released special days of an epoch that change the week of a teacher, with everything she has on their days.
func ownWeeks(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, epoch string, out *epochsv1.GetSpecialWeekResponse) error {
	days, err := all(ctx, tx, scanDay, selectDay+`WHERE d.epoch_id = $1::uuid AND d.released_at IS NOT NULL ORDER BY d.first_day, d.special_day_id`, epoch)
	if err != nil || len(days) == 0 {
		return err
	}
	first, last := days[0].first, days[0].last
	for _, d := range days {
		if d.last.After(last) {
			last = d.last
		}
	}
	list, err := lessons(ctx, tx, ofTeacher, p.UserID, first, last)
	if err != nil {
		return err
	}
	blocks, err := blocksOf(ctx, tx, p.UserID, first, last)
	if err != nil {
		return err
	}
	if list, err = withCoaching(ctx, tx, append(list, blocks...), "", p.UserID, first, last); err != nil {
		return err
	}
	for _, d := range days {
		if slices.ContainsFunc(list, func(x lesson) bool {
			return x.special == d.id && (x.Special || x.other) || x.Kind == epochsv1.DayLessonKind_DAY_LESSON_KIND_BLOCK && x.other && !x.on.Before(d.first) && !x.on.After(d.last)
		}) {
			w := week(d, now)
			w.Lessons = between(list, d)
			out.Weeks = append(out.Weeks, w)
		}
	}
	return nil
}

func week(d day, now time.Time) *epochsv1.SpecialWeek {
	return &epochsv1.SpecialWeek{Id: d.id, Name: d.name, FirstDay: command.WireDay(d.first), LastDay: command.WireDay(d.last),
		WindowOpens: timestamppb.New(d.opens), WindowCloses: timestamppb.New(d.closes), WindowOpen: d.open(now)}
}

// wireDate reads the days of a request.
func wireDate(field string, d *commonv1.LocalDate) (time.Time, error) {
	t, ok := command.Day(d)
	if !ok {
		return t, command.Invalid(field)
	}
	return t, nil
}
