// Package offerings serves the offering RPCs of schulkern.epochs.v1.CatalogService (slice 2A.4;
// REQ-CUST-ACAD-007, REQ-CUST-ACAD-012; UJ-14.S15, E5, E7; DATA-MODEL §4): a module offered for an
// epoch at a weekday and its one or two consecutive time windows (or without a fixed time), in a room,
// with a minimum and a maximum of places (slice 2A.5), a group, a topic, a pass mark, its weekly hours
// and a second teacher (slice 2A.6). A teacher offers any module of the catalog with herself as its
// teacher and changes, releases, copies and cancels the offerings she teaches; the school admin all
// (PROFILES §3, "Epochs: catalog and offerings"). A draft exists only for its teachers, the office and
// the school admin (NOT_FOUND for everyone else). Saving a draft, changing it and releasing an
// offering tell nobody (PROFILES §3, "live only"): each writes the live event OfferingChanged, to the
// teachers and the office for a draft, to everyone once released. A teacher added to or removed from
// an offering, and the other teachers of a cancelled one, get a notice. A release while a teacher of
// it already teaches then is the soft rule TEACHER_BUSY (UJ-14.E2), a release into a room another
// released offering has then the soft rule ROOM_BUSY (slice 2A.8, UJ-02.E7); a cancel is audited
// (UJ-14.S16). The feature's CatalogService
// joins these methods with those of package catalog.
package offerings

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/dbfail"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/override"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/covers"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/kinds"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/modules"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/series"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// EventType is the type of the live event of an offering.
const EventType = "schulkern.epochs.v1.OfferingChanged"

// MaxParticipants is the highest maximum of places.
const MaxParticipants = 999

// The limits of the further fields (migration 0104).
const (
	MaxGroup  = 20
	MaxTopic  = 120
	MaxReason = 500
	// maxWorkload is the highest workload in tenths of a WS (numeric(3,1)).
	maxWorkload = 995
)

// WarningTeacherBusy is the soft rule of a release while a teacher of the offering already teaches a
// released offering of the epoch at the same time (PROTO-CONTRACTS §4).
const WarningTeacherBusy = "TEACHER_BUSY"

// WarningRoomBusy is the soft rule of a release while another released offering of the epoch is in
// the same room at the same time (slice 2A.8, UJ-02.E7; REQ-CUST-ACAD-017).
const WarningRoomBusy = "ROOM_BUSY"

// WarningNoLead is the soft rule of a release while the offering has no lead teacher: a copy whose teacher left the school.
const WarningNoLead = "NO_LEAD"

// The kinds of notices of an offering (PROFILES §3, "Changes and who is informed"): subject the
// account told, related the offering, after the module's title (the list names who did it).
const (
	KindTeacherAdded   = "epochs.teacher_added"
	KindTeacherRemoved = "epochs.teacher_removed"
	// A hand-over that swaps the two teachers (slice 2D.8): the second teacher who becomes the lead teacher,
	// and the lead teacher who stays as the second one.
	KindTeacherLead       = "epochs.teacher_lead"
	KindTeacherSecond     = "epochs.teacher_second"
	KindOfferingCancelled = "epochs.offering_cancelled"
	// An offering with enrolments was cancelled (slice 2D.3; UJ-17.S40): the families of the enrolled students
	// and their coaches, one notice each (subject the reader's account, related the offering; Params.Before
	// the offering's title, Params.After its time as in KindOfferingChanged, Params.Message the message).
	KindOfferingCancelledPlan = "epochs.offering_cancelled_plan"
	// A personal offering was released (slice 2B.4; UJ-14.S13): its student, her guardians and her coach.
	KindPersonalOffering = "epochs.personal_offering"
	// The office made offerings for a teacher (slice 2A.7; one notice per run): related the epoch,
	// after the number of offerings; for a copy before the source epoch's number.
	KindOfferingsCreated = "epochs.offerings_created"
	KindOfferingsCopied  = "epochs.offerings_copied"
)

// The stored states (module_offerings.status).
const (
	Draft     = "DRAFT"
	Released  = "RELEASED"
	Cancelled = "CANCELLED"
)

var statuses = map[string]epochsv1.OfferingStatus{
	Draft: epochsv1.OfferingStatus_OFFERING_STATUS_DRAFT, Released: epochsv1.OfferingStatus_OFFERING_STATUS_RELEASED,
	Cancelled: epochsv1.OfferingStatus_OFFERING_STATUS_CANCELLED,
}

// Service implements the offering RPCs of CatalogService.
type Service struct {
	pool  Conn
	clock clock.Clock
	log   *slog.Logger
	// Places reaches the enrolments of the feature's plans (package plans; the feature's wiring sets it): a
	// cancel ends the enrolments of the offering, a raised maximum promotes its waitlist (slice 2D.3).
	Places Places
	// overrides holds the requests to the owners of soft rules (slice 2D.5: a teacher's cancel); UseOverrides sets it.
	overrides *override.Registry
}

// Places is what an offering change needs from the enrolments (package plans implements it; plans imports
// this package, so the feature's wiring hands it over).
type Places interface {
	// Promote gives the free places of a released offering whose places are settled to its waitlist in lottery
	// order, with the notices of a promotion (never to actor).
	Promote(ctx context.Context, tx pgx.Tx, now time.Time, actor, offeringID string) error
	// CancelEnrolments ends the enrolments of a cancelled offering (CANCELLED, OFFERING_CANCELLED), sends the
	// live events of the plans and returns the students, by ID.
	CancelEnrolments(ctx context.Context, tx pgx.Tx, now time.Time, offeringID string) ([]string, error)
	// LockPlans locks the plan rows of the offering's enrolments in plan_id order (only the waitlisted ones when
	// onlyWaitlisted), before the offering itself is locked: the lock order of DATA-MODEL §4, "Locks".
	LockPlans(ctx context.Context, tx pgx.Tx, offeringID string, onlyWaitlisted bool) error
	// JoinSeries enrols every student of a whole-year series in an offering that joined it, in the state of her series
	// enrolment (a clash it causes is only a warning), with the audit rows, the notices of the families and coaches (never
	// to p) and the live events of the plans (slice 2D.24).
	JoinSeries(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, seriesID, offeringID string) error
	// SeriesLoosened tells the students enrolled in the leaving offerings of a whole-year series, their families and coaches and
	// the teachers of the series' offerings (series), once each and never p, that their enrolments stay as plain ones: the mark
	// *Nur für alle Epochen* was cleared or the series dissolved (all), or these offerings left it (slice 2D.24).
	SeriesLoosened(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, series, leaving []string, all bool) error
	// Hours reads the plans that count the weekly hours of the offering (confirmed or asked for, no trial), by name, with what
	// they count and should count in tenths (REQ-CUST-ACAD-088).
	Hours(ctx context.Context, tx pgx.Tx, now time.Time, offeringID string) ([]PlanHours, error)
	// TakeAlong lists the children enrolled in the sources beside their fresh drafts where the level copies enrolments, and says how many come
	// along and how many do not; each coach is told once (REQ-CUST-ACAD-104).
	TakeAlong(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, epochID string, copied []Copied) (taken, not int, err error)
	// LockTaken locks the plans of the children a draft takes along, before the draft itself is locked.
	LockTaken(ctx context.Context, tx pgx.Tx, offeringID string) error
	// EnrolTaken enrols the children of a draft that this transaction has released. A warning needs the reason: without one Held names the
	// children concerned, and the caller rolls back.
	EnrolTaken(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, offeringID, reason string) (TakenResult, error)
}

// Copied is an offering and the draft copied from it.
type Copied struct{ From, To string }

// TakenResult is what the release of a draft did with the children taken along.
type TakenResult struct {
	Held              []*epochsv1.TakenWarning
	Enrolled, Dropped int
}

// WarningTakenAlong is the soft rule of a release while the enrolment of a child taken along has a warning.
const WarningTakenAlong = "TAKEN_ALONG"

// Conn is what the service needs from the database: a pool, or the transaction of a caller that runs
// the service inside it (the demo seed, whose reset is one transaction); a transaction nests as a
// savepoint.
type Conn interface {
	Begin(ctx context.Context) (pgx.Tx, error)
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

func principal(ctx context.Context) (session.Principal, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return session.Principal{}, status.Error(codes.Unauthenticated, "no session")
	}
	return p, nil
}

func isUUID(s string) bool {
	_, err := uuid.Parse(s)
	return err == nil
}

// done maps an error to the answer: a status error as it is, anything else is INTERNAL (logged
// without detail).
func (s *Service) done(what string, err error) error {
	if err == nil {
		return nil
	}
	if st, ok := status.FromError(err); ok {
		return st.Err()
	}
	// An Art removed while this write named it (slice 2D.11).
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23503" && pg.ConstraintName == "module_offerings_type_fkey" {
		return status.Error(codes.InvalidArgument, "type")
	}
	return dbfail.Internal(s.log, "offerings", what, err)
}

// querier reads in a transaction or the pool.
type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// office: the secretary and the school admin see every offering, drafts included.
func office(p session.Principal) bool { return p.Roles&authz.Office != 0 }

// selectOfferings reads offerings as the caller ($1) sees them on the day {today}, their numbers without the children {kept} from her; a condition adds $2, ….
var selectOfferings = `
	SELECT o.offering_id::text, o.module_id::text, m.title, m.code, o.epoch_id::text, e.number,
	       coalesce(o.weekday, 0), coalesce(o.first_window, 0), coalesce(o.last_window, 0),
	       coalesce(to_char(o.starts_at, 'HH24:MI'), to_char(fw.starts_at, 'HH24:MI'), ''), coalesce(to_char(o.ends_at, 'HH24:MI'), to_char(lw.ends_at, 'HH24:MI'), ''),
	       coalesce(o.room_id::text, ''), coalesce(r.name, ''), coalesce(o.max_participants, 0), coalesce(o.min_participants, 0), o.status,
	       coalesce((o.workload_ws * 10)::integer, 0), o.row_version,
	       coalesce((SELECT array_agg(u.first_name || ' ' || u.last_name ORDER BY u.last_name, u.first_name)
	                 FROM module_offering_teachers t JOIN users u ON u.user_id = t.user_id
	                 WHERE t.offering_id = o.offering_id), '{}'),
	       EXISTS (SELECT 1 FROM module_offering_teachers t WHERE t.offering_id = o.offering_id AND t.user_id = $1::uuid),
	       coalesce(o.group_label, ''), coalesce(o.topic, ''), coalesce(o.pass_percent, 0),
	       ` + OverriddenSQL("o", "{kept}") + `,
	       coalesce((SELECT t.user_id::text FROM module_offering_teachers t WHERE t.offering_id = o.offering_id AND NOT t.lead), ''),
	       coalesce(s.name, ''), ` + modules.LivedKind + `, coalesce(to_char(o.starts_at, 'HH24:MI'), ''), coalesce(to_char(o.ends_at, 'HH24:MI'), ''),
	       coalesce(o.personal_for_student_id::text, ''), coalesce(ps.first_name || ' ' || ps.last_name, ''),
	       -- the family of a personal offering: the student and her guardians (a guardian link that has an end is
	       -- over); her coach and every other teacher read it as a teacher (question 11, slice 2D.9)
	       o.grid_id::text, gr.name, o.kind IS NOT NULL AND NOT o.kind_chosen, CASE WHEN o.kind_chosen THEN coalesce(o.kind, '') ELSE '' END, o.type_from_module, m.excluded_from_evaluation,
	       o.personal_for_student_id IS NOT NULL AND (coalesce(ps.user_id = $1::uuid, false)
	         OR EXISTS (SELECT 1 FROM student_guardians sg JOIN guardians g ON g.guardian_id = sg.guardian_id
	                    WHERE sg.student_id = ps.student_id AND g.user_id = $1::uuid AND sg.valid_period @> {today}
	                      AND (sg.custody OR sg.academic_view) AND NOT sg.info_only)),
	       o.series_id IS NOT NULL, NOT EXISTS (SELECT 1 FROM module_offering_teachers t WHERE t.offering_id = o.offering_id AND t.lead),
	       grid_copies_enrolments(o.grid_id), CASE WHEN o.status = 'DRAFT' THEN (SELECT count(*)::integer FROM taken_along ta WHERE ta.offering_id = o.offering_id AND ta.state = 'LISTED' AND ta.student_id <> ALL({kept})
	         -- as many as the list shows her, which leaves out her own children
	         AND NOT EXISTS (SELECT 1 FROM student_guardians sg JOIN guardians g USING (guardian_id) WHERE sg.student_id = ta.student_id AND g.user_id = $1::uuid AND sg.valid_period @> {today})) ELSE 0 END
	FROM module_offerings o
	LEFT JOIN students ps ON ps.student_id = o.personal_for_student_id
	JOIN modules m ON m.module_id = o.module_id
	LEFT JOIN subjects s ON s.subject_id = m.subject_id
	JOIN epochs e ON e.epoch_id = o.epoch_id
	LEFT JOIN time_windows fw ON fw.weekday = o.weekday AND fw.grid_id = o.grid_id AND fw.position = o.first_window
	LEFT JOIN time_windows lw ON lw.weekday = o.weekday AND lw.grid_id = o.grid_id AND lw.position = o.last_window
	LEFT JOIN rooms r ON r.room_id = o.room_id
	JOIN time_grids gr ON gr.time_grid_id = o.grid_id`

// row is an offering with what decides who may see and change it.
type row struct {
	offering *epochsv1.Offering
	status   string
	teaches  bool
	// circle: the caller is the student of a personal offering or a guardian of hers.
	circle bool
	// inSeries: the offering belongs to a series, so the read of the series is needed.
	inSeries bool
}

// visible: a draft only for its teachers and the office; a personal offering only for them, every teacher
// (every teacher reads it, question 11, slice 2D.9) and the family of its student (slice 2B.4, UJ-14.E11):
// for everyone else it does not exist.
func (r row) visible(p session.Principal) bool {
	if r.offering.PersonalStudentId != "" && !r.circle && !r.teaches && !office(p) && !p.Roles.Has(authz.RoleTeacher) {
		return false
	}
	return r.status != Draft || r.teaches || office(p)
}

// read reads offerings as the caller sees them, without their series and without what they show for their Art.
func read(ctx context.Context, db querier, p session.Principal, now time.Time, where string, args ...any) ([]row, error) {
	args = append(append([]any{p.UserID}, args...), catalog.Day(now).Format(time.DateOnly), append([]string{}, people.KeptBack(ctx)...))
	rows, err := db.Query(ctx, strings.NewReplacer("{today}", "$"+strconv.Itoa(len(args)-1)+"::date", "{kept}", "$"+strconv.Itoa(len(args))+"::uuid[]").
		Replace(selectOfferings+` `+where), args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(cr pgx.CollectableRow) (row, error) {
		o := &epochsv1.Offering{Fields: &epochsv1.OfferingFields{}}
		f := o.Fields
		var r row
		var kind, chosen string
		if err := cr.Scan(&o.Id, &o.ModuleId, &o.ModuleTitle, &o.ModuleCode, &f.EpochId, &o.EpochNumber,
			&f.Weekday, &f.FirstWindow, &f.LastWindow, &o.StartsAt, &o.EndsAt, &f.RoomId, &o.RoomName,
			&f.MaxParticipants, &f.MinParticipants, &r.status, &o.WorkloadTenths, &o.RowVersion, &o.TeacherNames, &r.teaches,
			&f.GroupLabel, &f.Topic, &f.PassPercent, &o.Overridden, &f.SecondTeacherId, &o.SubjectName, &kind, &f.OwnStart, &f.OwnEnd,
			&o.PersonalStudentId, &o.PersonalStudentName, &f.GridId, &o.GridName, &o.KeepsPast, &chosen, &o.TypeFromModule, &o.ExcludedFromEvaluation, &r.circle, &r.inSeries, &o.NoLead, &o.CopiesEnrolments, &o.TakenAlong); err != nil {
			return r, err
		}
		// The children of a copy are the business of its teachers and the office.
		o.CopiesEnrolments = o.CopiesEnrolments && (office(p) || p.Roles.Has(authz.RoleTeacher))
		if !r.teaches && !office(p) {
			o.TakenAlong = 0
		}
		o.ModuleKind = modules.KindOf(kind)
		if chosen != "" {
			f.Kind = modules.KindOf(chosen)
		}
		f.WorkloadTenths = o.WorkloadTenths
		f.NoFixedTime = f.Weekday == 0
		o.Status = statuses[r.status]
		o.Editable = r.teaches || p.Roles.Has(authz.RoleSchoolAdmin)
		f.PersonalForStudentId = o.PersonalStudentId
		r.offering = o
		return r, nil
	})
}

// list reads offerings as read does, with their series and what each shows for its Art.
func list(ctx context.Context, db querier, p session.Principal, now time.Time, where string, args ...any) ([]row, error) {
	listed, err := read(ctx, db, p, now, where, args...)
	if err != nil {
		return nil, err
	}
	// The series of those that belong to one, and what each offering shows for its Art, in one read each (slice 2D.11).
	shown := make([]*epochsv1.Offering, len(listed))
	var inSeries []*epochsv1.Offering
	for i, r := range listed {
		shown[i] = r.offering
		if r.inSeries {
			inSeries = append(inSeries, r.offering)
		}
	}
	if err := series.Fill(ctx, db, series.Viewer{Count: p.Roles.Has(authz.RoleSchoolAdmin) || p.Roles.Has(authz.RoleTeacher)}, inSeries...); err != nil {
		return nil, err
	}
	return listed, kinds.Fill(ctx, db, shown...)
}

// one reads an offering as the caller sees it: NOT_FOUND for none and for a draft she may not see.
func one(ctx context.Context, db querier, p session.Principal, now time.Time, id string) (row, error) {
	return oneOf(ctx, db, p, now, id, list)
}

// known reads an offering of a copy, also a draft that the caller may not open: a person who prepares epochs copies those of others.
func known(ctx context.Context, db querier, p session.Principal, now time.Time, id string) (row, error) {
	rows, err := list(ctx, db, p, now, `WHERE o.offering_id = $2::uuid`, id)
	if err != nil {
		return row{}, err
	}
	if len(rows) == 0 {
		return row{}, status.Error(codes.NotFound, "offering")
	}
	return rows[0], nil
}

// oneOf is one with the read to use: list, or read where only the caller's right counts (no series, no Art).
func oneOf(ctx context.Context, db querier, p session.Principal, now time.Time, id string,
	from func(context.Context, querier, session.Principal, time.Time, string, ...any) ([]row, error)) (row, error) {
	if !isUUID(id) {
		return row{}, status.Error(codes.InvalidArgument, "offering_id")
	}
	rows, err := from(ctx, db, p, now, `WHERE o.offering_id = $2::uuid`, id)
	if err != nil {
		return row{}, err
	}
	if len(rows) == 0 || !rows[0].visible(p) {
		return row{}, status.Error(codes.NotFound, "offering")
	}
	return rows[0], nil
}

// seesGrid answers NOT_FOUND for a student or a guardian who may not see the offering's grid (REQ-CUST-ACAD-042):
// the offering must be one the student sees (student_sees_offering) for herself or for a child of the guardian
// with custody or academic view (not info-only). Teachers and the office read every offering.
func (s *Service) seesGrid(ctx context.Context, p session.Principal, r row) (string, error) {
	today := catalog.Day(s.clock.Now()).Format(time.DateOnly)
	// A personal offering says when and where one student is: whoever a pickup restriction names for her finds none, in no role
	// (REQ-CUST-SAFE-012).
	if student := r.offering.PersonalStudentId; student != "" {
		var withheld bool
		if err := s.pool.QueryRow(ctx, `SELECT pickup_restricted($1::uuid, $2::uuid, daterange($3::date, NULL))`, student, p.UserID, today).Scan(&withheld); err != nil {
			return "", err
		}
		if withheld {
			return "", status.Error(codes.NotFound, "offering")
		}
	}
	if office(p) || r.teaches || p.Roles.Has(authz.RoleTeacher) {
		return "", nil
	}
	var student string
	err := s.pool.QueryRow(ctx, `
		SELECT coalesce((
		    SELECT st.student_id::text FROM students st
		    WHERE (st.user_id = $1::uuid
		           OR EXISTS (SELECT 1 FROM student_guardians sg JOIN guardians g ON g.guardian_id = sg.guardian_id
		                      WHERE sg.student_id = st.student_id AND g.user_id = $1::uuid AND sg.valid_period @> $3::date
		                        AND (sg.custody OR sg.academic_view) AND NOT sg.info_only))
		      AND student_sees_offering(st.student_id, $2::uuid, $3::date) ORDER BY st.student_id LIMIT 1), '')`,
		p.UserID, r.offering.Id, today).Scan(&student)
	if err != nil {
		return "", err
	}
	if student == "" {
		return "", status.Error(codes.NotFound, "offering")
	}
	return student, nil
}

// ListMyOfferings returns the offerings the caller teaches and the epochs of the school year.
func (s *Service) ListMyOfferings(ctx context.Context, _ *epochsv1.ListMyOfferingsRequest) (*epochsv1.ListMyOfferingsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	rows, err := list(ctx, s.pool, p, now, `WHERE EXISTS (SELECT 1 FROM module_offering_teachers t
		WHERE t.offering_id = o.offering_id AND t.user_id = $1::uuid) ORDER BY lower(e.active_period), lower(m.title), m.code`)
	if err != nil {
		return nil, s.done("listing the own offerings", err)
	}
	out := &epochsv1.ListMyOfferingsResponse{}
	for _, r := range rows {
		out.Offerings = append(out.Offerings, r.offering)
	}
	teachers, err := s.pool.Query(ctx, `
		SELECT user_id::text, first_name || ' ' || last_name FROM users
		WHERE roles & $1 <> 0 AND user_id <> $2::uuid ORDER BY last_name, first_name, user_id`, int32(authz.RoleTeacher), p.UserID)
	if err != nil {
		return nil, s.done("listing the teachers", err)
	}
	if out.Teachers, err = pgx.CollectRows(teachers, func(row pgx.CollectableRow) (*epochsv1.TeacherOption, error) {
		var t epochsv1.TeacherOption
		return &t, row.Scan(&t.UserId, &t.Name)
	}); err != nil {
		return nil, s.done("listing the teachers", err)
	}
	year, ok, err := catalog.YearOf(ctx, s.pool, catalog.Day(now))
	if err != nil {
		return nil, s.done("reading the school year", err)
	}
	if ok {
		eps, err := catalog.List(ctx, s.pool, year.ID)
		if err != nil {
			return nil, s.done("listing the epochs", err)
		}
		for _, e := range eps {
			out.Epochs = append(out.Epochs, catalog.EpochProto(e, now))
		}
	}
	asked, err := catalog.ReadOverviewSettings(ctx, s.pool)
	if err != nil {
		return nil, s.done("reading what a completion asks for", err)
	}
	out.ProposedPassPercent = int32(asked.PassPercent)
	if err := s.startGrids(ctx, p, catalog.Day(now), out); err != nil {
		return nil, s.done("finding the grid of the students", err)
	}
	return out, nil
}

// GetOffering returns one offering.
func (s *Service) GetOffering(ctx context.Context, req *epochsv1.GetOfferingRequest) (*epochsv1.GetOfferingResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	r, err := one(ctx, s.pool, p, s.clock.Now(), req.GetOfferingId())
	student := ""
	if err == nil {
		student, err = s.seesGrid(ctx, p, r)
	}
	if err == nil && student != "" {
		// A family reads only the members of the series that her student sees.
		err = series.Fill(ctx, s.pool, series.Viewer{Student: student, Today: catalog.Day(s.clock.Now()).Format(time.DateOnly)}, r.offering)
	}
	if err != nil {
		return nil, s.done("reading an offering", err)
	}
	out := &epochsv1.GetOfferingResponse{Offering: r.offering}
	if r.offering.Editable && r.status != Cancelled && r.offering.PersonalStudentId == "" {
		if out.SeriesChoices, err = seriesChoices(ctx, s.pool, p, r.offering); err != nil {
			return nil, s.done("listing the series choices", err)
		}
	}
	return out, nil
}

// fields are the checked fields of the form; weekday 0 is *Ohne feste Zeit*, room "" none, max 0 none;
// group, topic and second "" none, pass 0 none; workload is the stored value (NULL for STUDY_TIME and OFFER).
type fields struct {
	epoch                string
	weekday, first, last int
	room                 string
	max, min             int
	group, topic         string
	pass                 int
	workload             *string
	second               string
	// ownStart and ownEnd are the own start and end time ("HH:MM", both or none) instead of windows.
	ownStart, ownEnd string
	// personal is the student a personal offering is for ("" for everyone).
	personal string
	// grid is the time grid (the default grid's ID when the request names none).
	grid string
	// typ is the chosen Art of the offering ("" none; slice 2D.11).
	typ string
	// kind is the offering's own Modulform ("": the module's); chosen says that somebody chose it here, else it is the one an ended
	// epoch was held with.
	kind   string
	chosen bool
	// priority are the grades of the offering's own rule: nil the school's default, empty nobody.
	priority []int32
}

// check checks the fields of the form against the school's epochs, time windows, rooms and teachers,
// and the module's kind (its weekly hours when none are given). lived is the kind an offering of an ended epoch keeps ("" for the
// module's).
func check(ctx context.Context, tx pgx.Tx, moduleID, lived string, in *epochsv1.OfferingFields) (fields, error) {
	f := fields{epoch: in.GetEpochId(), room: in.GetRoomId(), max: int(in.GetMaxParticipants()), min: int(in.GetMinParticipants()),
		group: strings.TrimSpace(in.GetGroupLabel()), topic: strings.TrimSpace(in.GetTopic()), pass: int(in.GetPassPercent()),
		second: in.GetSecondTeacherId(), personal: in.GetPersonalForStudentId(), grid: in.GetGridId(), typ: in.GetTypeId()}
	tenths := int(in.GetWorkloadTenths())
	if !in.GetNoFixedTime() {
		f.weekday, f.first, f.last = int(in.GetWeekday()), int(in.GetFirstWindow()), int(in.GetLastWindow())
	}
	f.ownStart, f.ownEnd = in.GetOwnStart(), in.GetOwnEnd()
	own := f.ownStart != "" || f.ownEnd != ""
	// Windows (or none) must be well formed; an own time stands with its weekday, without windows, and
	// ends after it starts (UJ-14.E17).
	badTime := in.GetNoFixedTime() && (in.GetWeekday() != 0 || in.GetFirstWindow() != 0 || in.GetLastWindow() != 0) ||
		!in.GetNoFixedTime() && (f.weekday < 1 || f.weekday > 5 || f.first < 1 || f.last < f.first || f.last > f.first+1)
	if own {
		badTime = in.GetNoFixedTime() || f.weekday < 1 || f.weekday > 5 || f.first != 0 || f.last != 0 || !validRange(f.ownStart, f.ownEnd)
	}
	switch {
	case !isUUID(f.epoch):
		return f, status.Error(codes.InvalidArgument, "epoch")
	case badTime:
		return f, status.Error(codes.InvalidArgument, "time")
	case f.room != "" && !isUUID(f.room):
		return f, status.Error(codes.InvalidArgument, "room")
	case f.max < 0 || f.max > MaxParticipants:
		return f, status.Error(codes.InvalidArgument, "max_participants")
	case f.min < 0 || f.min > MaxParticipants || (f.max > 0 && f.min > f.max):
		return f, status.Error(codes.InvalidArgument, "min_participants")
	case utf8.RuneCountInString(f.group) > MaxGroup:
		return f, status.Error(codes.InvalidArgument, "group_label")
	case utf8.RuneCountInString(f.topic) > MaxTopic:
		return f, status.Error(codes.InvalidArgument, "topic")
	case f.pass < 0 || f.pass > 100:
		return f, status.Error(codes.InvalidArgument, "pass_percent")
	case tenths < 0 || tenths > maxWorkload || tenths%5 != 0:
		return f, status.Error(codes.InvalidArgument, "workload")
	case f.second != "" && !isUUID(f.second):
		return f, status.Error(codes.InvalidArgument, "second_teacher")
	case f.personal != "" && !isUUID(f.personal):
		return f, status.Error(codes.InvalidArgument, "personal_for_student_id")
	case f.grid != "" && !isUUID(f.grid):
		return f, status.Error(codes.InvalidArgument, "grid")
	}
	// The module's weekly hours stand for none given; STUDY_TIME and OFFER have none. The module is held (FOR SHARE), so its
	// Modulform does not change until the offering is saved.
	var kind string
	err := tx.QueryRow(ctx, `SELECT kind, workload_ws::text FROM modules WHERE module_id = $1::uuid FOR SHARE`, moduleID).Scan(&kind, &f.workload)
	if err != nil {
		return f, err
	}
	form := modules.Kinds[in.GetKind()]
	if form == "" && in.GetKind() != epochsv1.ModuleKind_MODULE_KIND_UNSPECIFIED {
		return f, status.Error(codes.InvalidArgument, "kind")
	}
	if form != "" && form != kind && form != lived {
		// The module is only the template: this offering has a form of its own, with its hours, or the module's when it names none.
		f.kind, f.chosen, kind = form, true, form
		if modules.NoHours(in.GetKind()) {
			f.workload = nil
		} else if f.workload == nil && tenths == 0 {
			return f, status.Error(codes.InvalidArgument, "workload")
		}
	} else if f.kind = lived; lived != "" && lived != kind {
		// The module's hours belong to its new kind: the offering keeps the ones it was held with, which the form sends.
		kind, f.workload = lived, nil
		if tenths == 0 && !modules.NoHours(modules.KindOf(lived)) {
			return f, status.Error(codes.InvalidArgument, "workload")
		}
	}
	noHours := modules.NoHours(modules.KindOf(kind))
	switch {
	case kind == modules.Kinds[epochsv1.ModuleKind_MODULE_KIND_OFFER] && f.weekday == 0:
		// An *Angebot* always has a fixed time (REQ-CUST-ACAD-007).
		return f, status.Error(codes.InvalidArgument, "offer_needs_time")
	case noHours && tenths != 0:
		return f, status.Error(codes.InvalidArgument, "workload")
	case !noHours && tenths != 0:
		w := fmt.Sprintf("%d.%d", tenths/10, tenths%10)
		f.workload = &w
	}
	// The grid is held (FOR KEY SHARE) until the commit: a removal of it at the same time waits and then finds the offering
	// (grid_in_use), or has committed first and the grid is gone (InvalidArgument grid), never an INTERNAL foreign key error.
	// The epoch and the room exist; every window from first to last is a module window of that day
	// (not a fixed block).
	err = tx.QueryRow(ctx, `SELECT time_grid_id::text FROM time_grids WHERE time_grid_id::text = $1 OR ($1 = '' AND is_default) FOR KEY SHARE`, f.grid).Scan(&f.grid)
	if errors.Is(err, pgx.ErrNoRows) {
		return f, status.Error(codes.InvalidArgument, "grid")
	}
	if err != nil {
		return f, err
	}
	// The Art is one of this grid for the module's kind (slice 2D.11).
	if err := kinds.Check(ctx, tx, f.typ, f.grid, moduleID, kind); err != nil {
		return f, err
	}
	// Its windows are held too: one that is removed or made a fixed block at the same moment is found below, or its save finds the offering.
	if f.first != 0 {
		if err := settings.HoldWindows(ctx, tx, f.grid); err != nil {
			return f, err
		}
	}
	var epoch, room, windows, teacher, student bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM epochs WHERE epoch_id = $1::uuid),
		       $2 = '' OR EXISTS (SELECT 1 FROM rooms WHERE room_id::text = $2),
		       $4 = 0 OR (SELECT count(*) FROM time_windows WHERE grid_id = $9::uuid AND weekday = $3 AND position BETWEEN $4 AND $5 AND kind = 'MODULE') = $5 - $4 + 1,
		       $6 = '' OR EXISTS (SELECT 1 FROM users WHERE user_id::text = $6 AND roles & $7 <> 0),
		       $8 = '' OR EXISTS (SELECT 1 FROM students WHERE student_id::text = $8)`,
		f.epoch, f.room, f.weekday, f.first, f.last, f.second, int32(authz.RoleTeacher), f.personal, f.grid).Scan(&epoch, &room, &windows, &teacher, &student); err != nil {
		return f, err
	}
	switch {
	case !epoch:
		return f, status.Error(codes.InvalidArgument, "epoch")
	case !windows:
		return f, status.Error(codes.InvalidArgument, "time")
	case !room:
		return f, status.Error(codes.InvalidArgument, "room")
	case !teacher:
		return f, status.Error(codes.InvalidArgument, "second_teacher")
	case !student:
		return f, status.Error(codes.InvalidArgument, "personal_for_student_id")
	}
	return f, nil
}

// validRange: both are "HH:MM" of a day and the end is after the start.
func validRange(start, end string) bool {
	a, err1 := time.Parse("15:04", start)
	b, err2 := time.Parse("15:04", end)
	return err1 == nil && err2 == nil && start == a.Format("15:04") && end == b.Format("15:04") && b.After(a)
}

// orNull is the stored value of an optional number or ID: NULL for the zero value.
func orNull[T comparable](v T) any {
	var zero T
	if v == zero {
		return nil
	}
	return v
}

// command runs a change once per idempotency key (PROTO-CONTRACTS §4): the answer is stored in
// processed_commands in the change's own transaction, so a repeated request gets the first answer. A
// transaction PostgreSQL aborts for a deadlock or a serialization failure runs again from the start
// (catalog.Retried); everything it wrote, notices and events included, went with the abort.
func (s *Service) command(ctx context.Context, p session.Principal, key, method string, out proto.Message,
	do func(tx pgx.Tx, now time.Time) error) error {
	if !isUUID(key) {
		return status.Error(codes.InvalidArgument, "idempotency_key")
	}
	now := s.clock.Now()
	return catalog.Retried(func() error {
		proto.Reset(out)
		return s.once(ctx, p, key, method, out, now, do)
	})
}

// once is one attempt of a command.
func (s *Service) once(ctx context.Context, p session.Principal, key, method string, out proto.Message, now time.Time,
	do func(tx pgx.Tx, now time.Time) error) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('command:' || $1))`, key); err != nil {
			return err
		}
		var stored []byte
		var owner, storedMethod string
		err := tx.QueryRow(ctx, `SELECT response, user_id::text, method FROM processed_commands WHERE idempotency_key = $1::uuid`, key).
			Scan(&stored, &owner, &storedMethod)
		if err == nil {
			if owner != p.UserID || storedMethod != method {
				return status.Error(codes.InvalidArgument, "idempotency_key")
			}
			return proto.Unmarshal(stored, out)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err := do(tx, now); err != nil {
			return err
		}
		if err := finish(ctx, tx, now, p.UserID); err != nil {
			return err
		}
		if err := people.AskAgain(ctx, tx); err != nil {
			return err
		}
		response, err := proto.Marshal(out)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO processed_commands (idempotency_key, user_id, method, response, created_at)
			VALUES ($1::uuid, $2::uuid, $3, $4, $5)`, key, p.UserID, method, response, now)
		return err
	})
}

// finish is the last step of every transaction that changes offerings: the decisions about them are judged once, against what it leaves.
func finish(ctx context.Context, tx pgx.Tx, now time.Time, actor string) error {
	b := notify.NewBatch(actor, now)
	if err := covers.Finish(ctx, tx, now, b); err != nil {
		return err
	}
	return b.Close(ctx, tx)
}

// changed writes the live event of an offering: a draft to its teachers and the office, a released
// or cancelled one to everyone. A personal offering reaches only its teachers, the office and, once
// released, the circle of its student: she, her guardians and her coach (UJ-14.E11).
// What the school decided about it on a day of a special day follows at the end of the transaction (covers.Finish, REQ-CUST-ACAD-114).
// formerGrids are the grids it was on before a change of grid: their families hear of the change too.
func changed(ctx context.Context, tx pgx.Tx, now time.Time, o *epochsv1.Offering, formerGrids ...string) error {
	// A message of three strings always marshals.
	payload, _ := proto.Marshal(&epochsv1.OfferingChanged{OfferingId: o.Id, ModuleId: o.ModuleId, EpochId: o.Fields.EpochId})
	scopes, err := catalog.OfferingScopes(ctx, tx, now, o.Id, o.Status == epochsv1.OfferingStatus_OFFERING_STATUS_DRAFT, o.PersonalStudentId, formerGrids...)
	if err != nil {
		return err
	}
	if o.Status != epochsv1.OfferingStatus_OFFERING_STATUS_DRAFT {
		// Other teachers, or no lesson any more: other features show who teaches whom.
		if err := people.TeachingChanged(ctx, tx, now, scopes); err != nil {
			return err
		}
		if err := covers.Follow(ctx, tx, now, o.Id); err != nil {
			return err
		}
	}
	return events.Append(ctx, tx, now, events.New{Scopes: scopes, Type: EventType, EntityID: o.Id, RowVersion: o.RowVersion, Payload: payload})
}

// CreateOffering creates a draft of a module with the caller as its teacher.
func (s *Service) CreateOffering(ctx context.Context, req *epochsv1.CreateOfferingRequest) (*epochsv1.CreateOfferingResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !isUUID(req.GetModuleId()) {
		return nil, status.Error(codes.InvalidArgument, "module_id")
	}
	// The teacher it is for: the caller, or one the school admin names (UJ-14.S17).
	teacher := p.UserID
	if t := req.GetTeacherId(); t != "" && t != p.UserID {
		if !p.Roles.Has(authz.RoleSchoolAdmin) {
			return nil, status.Error(codes.PermissionDenied, "not_teacher")
		}
		if !isUUID(t) {
			return nil, status.Error(codes.InvalidArgument, "teacher")
		}
		teacher = t
	}
	out := &epochsv1.CreateOfferingResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "CreateOffering", out, func(tx pgx.Tx, now time.Time) error {
		var exists, isTeacher, locked bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM modules WHERE module_id = $1::uuid),
			       $2::uuid = $3::uuid OR EXISTS (SELECT 1 FROM users WHERE user_id = $2::uuid AND roles & $4 <> 0),
			       $2::uuid <> $3::uuid AND EXISTS (SELECT 1 FROM users WHERE user_id = $2::uuid AND status = 'LOCKED')`,
			req.GetModuleId(), teacher, p.UserID, int32(authz.RoleTeacher)).Scan(&exists, &isTeacher, &locked); err != nil {
			return err
		}
		if !exists {
			return status.Error(codes.NotFound, "module")
		}
		if err := notArchived(ctx, tx, req.GetModuleId()); err != nil {
			return err
		}
		if !isTeacher {
			return status.Error(codes.InvalidArgument, "teacher")
		}
		if locked {
			// A locked account cannot teach: the form names it, nothing is saved.
			return status.Error(codes.FailedPrecondition, "teacher_locked")
		}
		f, err := check(ctx, tx, req.GetModuleId(), "", req.GetFields())
		if err != nil {
			return err
		}
		if f.second == teacher {
			return status.Error(codes.InvalidArgument, "second_teacher")
		}
		if in := req.GetFields().GetPriority(); in != nil {
			if f.priority, err = ownPriority(in); err != nil {
				return err
			}
		}
		id, err := insertDraft(ctx, tx, now, req.GetModuleId(), teacher, f)
		if err != nil {
			return err
		}
		if err := s.setSecond(ctx, tx, p, now, id, "", f.second, false); err != nil {
			return err
		}
		if teacher != p.UserID {
			if err := made(ctx, tx, p, now, KindOfferingsCreated, f.epoch, "", map[string]int{teacher: 1}); err != nil {
				return err
			}
		}
		r, err := one(ctx, tx, p, now, id)
		if err != nil {
			return err
		}
		out.Offering = r.offering
		return changed(ctx, tx, now, r.offering)
	})
	if err != nil {
		return nil, s.done("creating an offering", err)
	}
	return out, nil
}

// insertDraft writes a draft of the module with the checked fields and the lead teacher; the second teacher, the notices and
// the event are the caller's.
func insertDraft(ctx context.Context, tx pgx.Tx, now time.Time, moduleID, teacher string, f fields) (string, error) {
	var id string
	err := tx.QueryRow(ctx, `
		WITH o AS (
		    INSERT INTO module_offerings (module_id, epoch_id, weekday, first_window, last_window, room_id, workload_ws,
		                                  max_participants, min_participants, created_at, updated_at, group_label, topic, pass_percent, starts_at, ends_at,
		                                  personal_for_student_id, grid_id, type_id, kind, kind_chosen, priority_grades)
		    VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6::uuid, $7::numeric, $8, $11, $9, $9, $12, $13, $14, $15::time, $16::time, $17::uuid, $18::uuid, $19::uuid, $20, $21, $22::smallint[])
		    RETURNING offering_id)
		INSERT INTO module_offering_teachers (offering_id, user_id) SELECT offering_id, $10::uuid FROM o
		RETURNING offering_id::text`,
		moduleID, f.epoch, orNull(f.weekday), orNull(f.first), orNull(f.last), orNull(f.room), f.workload,
		orNull(f.max), now, teacher, orNull(f.min), orNull(f.group), orNull(f.topic), orNull(f.pass), orNull(f.ownStart), orNull(f.ownEnd), orNull(f.personal), f.grid, orNull(f.typ), orNull(f.kind), f.chosen, f.priority).Scan(&id)
	return id, err
}

// notArchived refuses a new or copied offering of an archived module (slice 2A.9, UJ-14.E14):
// FAILED_PRECONDITION "module_archived". The module row is locked against a concurrent archiving.
func notArchived(ctx context.Context, tx pgx.Tx, moduleID string) error {
	var archived bool
	if err := tx.QueryRow(ctx, `SELECT archived_at IS NOT NULL FROM modules WHERE module_id = $1::uuid FOR SHARE`, moduleID).Scan(&archived); err != nil {
		return err
	}
	if archived {
		return status.Error(codes.FailedPrecondition, "module_archived")
	}
	return nil
}

// lockSeriesOf locks the offering and, when it is in a series, every offering of it, in offering_id order: the one lock order of
// the series commands and of the draw job (setSeriesMax, drawOneSeries), so a change of the maximum and the draw never wait for
// each other in a cycle. The series is read before the lock and again after it: once the offering's own row is locked its series
// cannot change any more, so a series that changed while the lock waited is locked again with its members.
func lockSeriesOf(ctx context.Context, tx pgx.Tx, id string) error {
	const lock = `SELECT 1 FROM module_offerings WHERE offering_id = $1::uuid OR (series_id IS NOT NULL AND series_id = $2::uuid) ORDER BY offering_id FOR UPDATE`
	const series = `SELECT coalesce(series_id::text, '') FROM module_offerings WHERE offering_id = $1::uuid`
	var locked string
	for attempt := 0; attempt < 2; attempt++ {
		var now string
		err := tx.QueryRow(ctx, series, id).Scan(&now)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // an offering that does not exist locks nothing (the caller answers NOT_FOUND)
		}
		if err == nil && attempt > 0 && now == locked {
			return nil
		}
		if err == nil {
			_, err = tx.Exec(ctx, lock, id, nullUUID(now))
		}
		if err != nil {
			return err
		}
		locked = now
	}
	// The second pass held the offering's own row: its series is the one just read.
	return nil
}

// nullUUID is the argument of a uuid parameter that is NULL for an empty text.
func nullUUID(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// lockFor reads an offering for a change by the caller: NOT_FOUND as for GetOffering,
// PERMISSION_DENIED for someone who neither teaches it nor is the school admin, FAILED_PRECONDITION
// "cancelled" for a cancelled one.
func lockFor(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, id string) (row, error) {
	if !isUUID(id) {
		return row{}, status.Error(codes.InvalidArgument, "offering_id")
	}
	// The right comes first, from a plain read: someone who may not change the offering locks nothing (neither it nor its series).
	r, err := oneOf(ctx, tx, p, now, id, read)
	if err != nil {
		return r, err
	}
	if !r.offering.Editable {
		return r, status.Error(codes.PermissionDenied, "not_teacher")
	}
	err = lockSeriesOf(ctx, tx, id)
	if err == nil {
		// Read again under the lock: the offering may have been cancelled or moved meanwhile.
		r, err = one(ctx, tx, p, now, id)
	}
	if err != nil {
		return r, err
	}
	if !r.offering.Editable {
		return r, status.Error(codes.PermissionDenied, "not_teacher")
	}
	if r.status == Cancelled {
		return r, status.Error(codes.FailedPrecondition, "cancelled")
	}
	return r, nil
}

// UpdateOffering changes an offering in any state (UJ-14.S15, E12, E13, UJ-17.S47). A draft tells nobody. A
// released offering tells the families of the enrolled students, their coaches and its teachers what changed
// in its time, room or teachers (tellChange); a maximum below the confirmed students is the soft rule CAPACITY:
// held back without a reason, saved with one (marked, audited); a raised maximum promotes the waitlist (UJ-17.E43). The school admin hands it to another lead
// teacher. A preview computes the effect and writes nothing.
func (s *Service) UpdateOffering(ctx context.Context, req *epochsv1.UpdateOfferingRequest) (*epochsv1.UpdateOfferingResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	message := strings.TrimSpace(req.GetMessage())
	reason := strings.TrimSpace(req.GetOverrideReason())
	switch {
	case utf8.RuneCountInString(message) > MaxMessage:
		return nil, status.Error(codes.InvalidArgument, "message")
	case utf8.RuneCountInString(reason) > MaxReason:
		return nil, status.Error(codes.InvalidArgument, "override_reason")
	case req.GetTeacherId() != "" && !p.Roles.Has(authz.RoleSchoolAdmin):
		return nil, status.Error(codes.PermissionDenied, "not_teacher")
	case req.GetTeacherId() != "" && !isUUID(req.GetTeacherId()):
		return nil, status.Error(codes.InvalidArgument, "teacher")
	}
	out := &epochsv1.UpdateOfferingResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "UpdateOffering", out, func(tx pgx.Tx, now time.Time) error {
		// A raised maximum promotes the waitlist, which rewrites enrolments of other plans: their plan rows come
		// before the offering (DATA-MODEL §4, "Locks"). Only a caller who may edit it gets that far. Another Modulform is judged
		// against every plan that holds the offering, so all of them are held.
		otherForm, err := wantsOtherForm(ctx, tx, req.GetOfferingId(), req.GetFields().GetKind())
		if err != nil {
			return err
		}
		if s.Places != nil && isUUID(req.GetOfferingId()) && (p.Roles.Has(authz.RoleSchoolAdmin) || p.Roles.Has(authz.RoleTeacher)) {
			if err := s.Places.LockPlans(ctx, tx, req.GetOfferingId(), !otherForm); err != nil {
				return err
			}
		}
		r, err := lockFor(ctx, tx, p, now, req.GetOfferingId())
		if err != nil {
			return err
		}
		// Settled places keep the priority they have before anything of the offering changes.
		if kept, err := SettlePriority(ctx, tx, now, r.offering.Id); err != nil {
			return err
		} else if kept {
			if r, err = one(ctx, tx, p, now, r.offering.Id); err != nil {
				return err
			}
		}
		in := req.GetFields()
		// A change of grid leaves the Art of the old grid behind (DATA-MODEL §4): it is cleared, not refused.
		if isUUID(in.GetTypeId()) {
			var stale bool
			if err := tx.QueryRow(ctx, `
				WITH g AS (SELECT coalesce(nullif($2, '')::uuid, default_time_grid_id()) AS id)
				SELECT g.id <> $3::uuid AND NOT EXISTS (SELECT 1 FROM offering_types t WHERE t.type_id = $1::uuid AND t.grid_id = g.id) FROM g`,
				in.GetTypeId(), in.GetGridId(), r.offering.Fields.GridId).Scan(&stale); err != nil {
				return err
			}
			if stale {
				in = proto.Clone(in).(*epochsv1.OfferingFields)
				in.TypeId = ""
			}
		}
		// An offering of an ended epoch keeps the kind it was held with, unless a draft moves to another epoch.
		lived := ""
		if in.GetEpochId() == r.offering.Fields.EpochId {
			var over bool
			if err := tx.QueryRow(ctx, `SELECT CASE WHEN o.kind_chosen THEN '' ELSE coalesce(o.kind, '') END, upper(e.active_period) <= $2::date
				FROM module_offerings o JOIN epochs e ON e.epoch_id = o.epoch_id WHERE o.offering_id = $1::uuid`,
				r.offering.Id, catalog.Day(now).Format(time.DateOnly)).Scan(&lived, &over); err != nil {
				return err
			}
			// What was held is held: the form of an ended epoch does not change any more.
			if k := in.GetKind(); over && k != r.offering.Fields.Kind && k != r.offering.ModuleKind {
				return status.Error(codes.FailedPrecondition, "kind_fixed")
			}
		}
		f, err := check(ctx, tx, r.offering.ModuleId, lived, in)
		if err != nil {
			return err
		}
		// A member of a series stays in its epoch and for everyone: leaving the series is the way forward.
		if r.offering.Series != nil && (f.epoch != r.offering.Fields.EpochId || f.personal != r.offering.PersonalStudentId) {
			return status.Error(codes.FailedPrecondition, "in_series")
		}
		wholeYear := r.offering.Series != nil && r.offering.Series.WholeYear
		if r.status != Draft && f.epoch != r.offering.Fields.EpochId {
			return status.Error(codes.FailedPrecondition, "epoch_fixed")
		}
		// Who a personal offering is for is fixed once it is released.
		if r.status != Draft && f.personal != r.offering.PersonalStudentId {
			return status.Error(codes.FailedPrecondition, "personal_fixed")
		}
		before := r.offering
		wasTeachers, err := teacherIDs(ctx, tx, before.Id)
		if err != nil {
			return err
		}
		lead, err := s.newLead(ctx, tx, before, req.GetTeacherId(), &f)
		if err != nil {
			return err
		}
		var oldLead string
		if lead != "" {
			// A copy may have none.
			if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT user_id::text FROM module_offering_teachers WHERE offering_id = $1::uuid AND lead), '')`, before.Id).Scan(&oldLead); err != nil {
				return err
			}
		}
		released := r.status == Released
		var switched []string // the former lead who stays as the second teacher
		if lead != "" && oldLead != "" && oldLead == f.second {
			switched = append(switched, oldLead)
		}
		var enrolled, confirmed, places int // places: every confirmed student; the other two without a child kept from the caller (REQ-CUST-SAFE-012)
		kept := people.KeptBack(ctx)
		var clashed map[string]bool
		if released {
			if _, places, err = counts(ctx, tx, before.Id, nil); err != nil {
				return err
			}
			if enrolled, confirmed, err = counts(ctx, tx, before.Id, kept); err != nil {
				return err
			}
			// The maximum of a whole-year series is the same for all its offerings: it is judged against the fullest one.
			if wholeYear {
				if places, err = seriesConfirmed(ctx, tx, before.Series.Id, nil); err != nil {
					return err
				}
				if confirmed, err = seriesConfirmed(ctx, tx, before.Series.Id, kept); err != nil {
					return err
				}
			}
			if clashed, err = clashingPlans(ctx, tx, before.Id); err != nil {
				return err
			}
		}
		var hours []PlanHours
		if released && otherForm && s.Places != nil {
			if hours, err = s.Places.Hours(ctx, tx, now, before.Id); err != nil {
				return err
			}
		}
		// A maximum lowered below the confirmed students: nobody loses a place, the change needs a reason.
		capacity := released && f.max > 0 && f.max < confirmed && int32(f.max) != before.Fields.MaxParticipants
		// Whoever a pickup restriction names is asked for a reason for every lower maximum: the numbers she reads do not say whether it is below the
		// confirmed students, and the office reads the exception where it is (REQ-CUST-SAFE-012).
		if was := int(before.Fields.MaxParticipants); released && len(kept) > 0 && f.max > 0 && (was == 0 || f.max < was) {
			capacity = true
		}
		if _, err := tx.Exec(ctx, `
			UPDATE module_offerings SET epoch_id = $2::uuid, weekday = $3, first_window = $4, last_window = $5,
			       room_id = $6::uuid, max_participants = $7, min_participants = $9, updated_at = $8, row_version = row_version + 1,
			       group_label = $10, topic = $11, pass_percent = $12, workload_ws = $13::numeric,
			       starts_at = $14::time, ends_at = $15::time, personal_for_student_id = $16::uuid, grid_id = $17::uuid, type_id = $18::uuid, kind = nullif($19, ''), kind_chosen = $20,
			       type_from_module = type_from_module AND $19 <> '' AND type_id IS NOT DISTINCT FROM $18::uuid
			WHERE offering_id = $1::uuid`,
			before.Id, f.epoch, orNull(f.weekday), orNull(f.first), orNull(f.last), orNull(f.room), orNull(f.max), now, orNull(f.min),
			orNull(f.group), orNull(f.topic), orNull(f.pass), f.workload, orNull(f.ownStart), orNull(f.ownEnd), orNull(f.personal), f.grid, orNull(f.typ), f.kind, f.chosen); err != nil {
			return err
		}
		// A whole-year series has one maximum for all its offerings: set on one, written on all (slice 2D.24; REQ-CUST-ACAD-047).
		if wholeYear && int32(f.max) != before.Fields.MaxParticipants {
			wrote, err := setSeriesMax(ctx, tx, now, before.Series.Id, int32(f.max), false)
			if err != nil {
				return err
			}
			if err := announce(ctx, tx, now, p, wrote); err != nil {
				return err
			}
		}
		if rule := in.GetPriority(); rule != nil {
			wrote, err := setPriority(ctx, tx, now, before, rule)
			if err != nil {
				return err
			}
			if err := announce(ctx, tx, now, p, wrote); err != nil {
				return err
			}
		}
		// A maximum that comes after the window finds its places settled.
		if _, err := SettlePriority(ctx, tx, now, before.Id); err != nil {
			return err
		}
		if lead != "" {
			if err := swapLead(ctx, tx, before.Id, lead); err != nil {
				return err
			}
		}
		was := before.Fields.SecondTeacherId
		if lead != "" && lead == was {
			was = ""
		}
		if err := s.setSecond(ctx, tx, p, now, before.Id, was, f.second, len(switched) > 0); err != nil {
			return err
		}
		after, err := one(ctx, tx, p, now, before.Id)
		if err != nil {
			return err
		}
		if released {
			nowTeachers, err := teacherIDs(ctx, tx, before.Id)
			if err != nil {
				return err
			}
			out.Effect = &epochsv1.OfferingEffect{Enrolments: int32(enrolled), Confirmed: int32(confirmed),
				Notifies: len(told(before, after.offering)) > 0}
			now2, err := clashingPlans(ctx, tx, before.Id)
			if err != nil {
				return err
			}
			for id := range now2 {
				if !clashed[id] {
					out.Effect.ClashPlans++
				}
			}
			if err := s.judgeForm(ctx, tx, now, before, after.offering, hours, out.Effect); err != nil {
				return err
			}
			low := len(out.Effect.Short) > 0
			if capacity {
				out.Warnings = append(out.Warnings, WarningCapacity)
			}
			if low {
				out.Warnings = append(out.Warnings, WarningWorkloadLow)
			}
			if (capacity || low) && reason == "" || req.GetPreview() {
				// Held back, or only computed: the offering as it was, nothing written.
				out.Offering = before
				return errHeld
			}
			if f.max == 0 || f.max >= places {
				// The maximum is no longer below the confirmed students: the capacity override ends (the audit rows
				// stay); a release override stays.
				if _, err := tx.Exec(ctx, `UPDATE module_offerings SET capacity_override_reason = NULL, capacity_override_by = NULL,
					capacity_override_at = NULL WHERE offering_id = $1::uuid AND capacity_override_reason IS NOT NULL`, before.Id); err != nil {
					return err
				}
			}
			if capacity {
				if _, err := tx.Exec(ctx, `UPDATE module_offerings SET capacity_override_reason = $2, capacity_override_by = $3::uuid,
					capacity_override_at = $4 WHERE offering_id = $1::uuid`, before.Id, reason, p.UserID, now); err != nil {
					return err
				}
			}
			out.Warnings = nil
			// Told of their own place instead: the former lead who stays as the second teacher, and the second
			// teacher who becomes the lead.
			placed := slices.Clone(switched)
			if lead != "" && lead == before.Fields.SecondTeacherId {
				placed = append(placed, lead)
			}
			if err := tellChange(ctx, tx, p, now, before, after.offering, wasTeachers, nowTeachers, placed, message); err != nil {
				return err
			}
			overReason := ""
			if capacity || low {
				overReason = reason
			}
			if err := auditChange(ctx, tx, p, now, before, after.offering, overReason); err != nil {
				return err
			}
			// A raised maximum (or none any more) gives the new places to the waitlist in lottery order, as a freed place
			// does (slice 2D.3, UJ-17.E43); before the places are settled there is no waitlist.
			if was := before.Fields.MaxParticipants; was > 0 && (f.max == 0 || int32(f.max) > was) && s.Places != nil {
				if err := s.Places.Promote(ctx, tx, now, p.UserID, before.Id); err != nil {
					return err
				}
			}
		} else if req.GetPreview() {
			out.Offering = before
			return errHeld
		}
		// The hand-over is told in every state: the draft's teachers too.
		if err := leadNotices(ctx, tx, p, now, before.Id, oldLead, lead, before.Fields.SecondTeacherId, f.second); err != nil {
			return err
		}
		if after, err = one(ctx, tx, p, now, before.Id); err != nil {
			return err
		}
		out.Offering = after.offering
		return changed(ctx, tx, now, after.offering, before.Fields.GridId)
	})
	if err != nil && !errors.Is(err, errHeld) {
		return nil, s.done("changing an offering", err)
	}
	return out, nil
}

// newLead checks the teacher the school admin hands the offering to and returns her ID; "" keeps the lead
// teacher. A second teacher who becomes the lead leaves the second place.
func (s *Service) newLead(ctx context.Context, tx pgx.Tx, o *epochsv1.Offering, teacher string, f *fields) (string, error) {
	if teacher == "" {
		return "", nil
	}
	var isTeacher, locked, same bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM users WHERE user_id = $2::uuid AND roles & $3 <> 0),
		       EXISTS (SELECT 1 FROM users WHERE user_id = $2::uuid AND status = 'LOCKED'),
		       EXISTS (SELECT 1 FROM module_offering_teachers WHERE offering_id = $1::uuid AND user_id = $2::uuid AND lead)`,
		o.Id, teacher, int32(authz.RoleTeacher)).Scan(&isTeacher, &locked, &same); err != nil {
		return "", err
	}
	switch {
	case !isTeacher:
		return "", status.Error(codes.InvalidArgument, "teacher")
	case same:
		return "", nil
	case locked:
		// A locked account cannot teach: the form names it and keeps the lead teacher.
		return "", status.Error(codes.FailedPrecondition, "teacher_locked")
	}
	if f.second == teacher {
		f.second = ""
	}
	return teacher, nil
}

// swapLead makes a teacher the lead teacher of an offering: the former lead leaves, and the new one leaves the
// second place when she held it.
func swapLead(ctx context.Context, tx pgx.Tx, offeringID, teacher string) error {
	if _, err := tx.Exec(ctx, `DELETE FROM module_offering_teachers WHERE offering_id = $1::uuid AND (lead OR user_id = $2::uuid)`,
		offeringID, teacher); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO module_offering_teachers (offering_id, user_id, lead) VALUES ($1::uuid, $2::uuid, true)`, offeringID, teacher)
	return err
}

// leadNotices tells both lead teachers of a hand-over, one notice each (the second teacher's own notices come
// from setSecond): the former lead that she left, or that she is the second teacher now; the new lead that she
// teaches it, or that she leads it now when she was the second teacher.
func leadNotices(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, offeringID, oldLead, lead, wasSecond, second string) error {
	if lead == "" {
		return nil
	}
	kind := KindTeacherRemoved
	if oldLead == second && oldLead != "" {
		kind = KindTeacherSecond
	}
	if oldLead != "" {
		if err := notice(ctx, tx, p, now, kind, offeringID, oldLead); err != nil {
			return err
		}
	}
	if lead == wasSecond {
		return notice(ctx, tx, p, now, KindTeacherLead, offeringID, lead)
	}
	return notice(ctx, tx, p, now, KindTeacherAdded, offeringID, lead)
}

// ReleaseOffering releases a draft; a released offering stays as it is.
func (s *Service) ReleaseOffering(ctx context.Context, req *epochsv1.ReleaseOfferingRequest) (*epochsv1.ReleaseOfferingResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	reason := strings.TrimSpace(req.GetOverrideReason())
	if utf8.RuneCountInString(reason) > MaxReason {
		return nil, status.Error(codes.InvalidArgument, "override_reason")
	}
	out := &epochsv1.ReleaseOfferingResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "ReleaseOffering", out, func(tx pgx.Tx, now time.Time) error {
		if may, err := mayChangeOffering(ctx, tx, p, req.GetOfferingId()); err != nil {
			return err
		} else if may && s.Places != nil {
			if err := s.Places.LockTaken(ctx, tx, req.GetOfferingId()); err != nil {
				return err
			}
		}
		r, err := lockFor(ctx, tx, p, now, req.GetOfferingId())
		if err != nil {
			return err
		}
		if r.status != Draft {
			out.Offering = r.offering
			return nil
		}
		busy, err := busyAt(ctx, tx, r.offering)
		if err != nil {
			return err
		}
		booked, err := roomBusyAt(ctx, tx, r.offering)
		if err != nil {
			return err
		}
		warned := len(busy) > 0 || len(booked) > 0 || r.offering.NoLead
		if warned && reason == "" {
			out.Busy, out.RoomBusy = busy, booked
			if len(busy) > 0 {
				out.Warnings = append(out.Warnings, WarningTeacherBusy)
			}
			if len(booked) > 0 {
				out.Warnings = append(out.Warnings, WarningRoomBusy)
			}
			if r.offering.NoLead {
				out.Warnings = append(out.Warnings, WarningNoLead)
			}
			// A draft without children is held back at once; else the release goes on, so the page asks for one reason for everything.
			if r.offering.TakenAlong == 0 {
				out.Offering = r.offering
				return errHeld
			}
		}
		draft := r.offering
		warned = warned && reason != ""
		// Released over the rules: the reason, who gave it and when; else none.
		var overrideReason, by, at any
		if warned {
			overrideReason, by, at = reason, p.UserID, now
		}
		if _, err := tx.Exec(ctx, `
			UPDATE module_offerings SET status = $2, released_at = $3, updated_at = $3, row_version = row_version + 1,
			       override_reason = $4, override_by = $5::uuid, override_at = $6
			WHERE offering_id = $1::uuid`, r.offering.Id, Released, now, overrideReason, by, at); err != nil {
			return err
		}
		if warned {
			if err := audit.Append(ctx, tx, now, audit.Entry{
				ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.OfferingReleased, SubjectKind: audit.KindSchool,
				SubjectID: audit.SchoolID, RelatedID: r.offering.Id, Field: "offering",
				After: r.offering.ModuleTitle, Reason: reason, Override: true,
			}); err != nil {
				return err
			}
		}
		// The children a copy took along are enrolled now, by the rules of this moment (REQ-CUST-ACAD-104).
		if s.Places != nil {
			taken, err := s.Places.EnrolTaken(ctx, tx, now, p, draft.Id, reason)
			if err != nil {
				return err
			}
			if len(taken.Held) > 0 {
				out.Warnings, out.TakenAlong = append(out.Warnings, WarningTakenAlong), taken.Held
			}
			out.Enrolled, out.NotTaken = int32(taken.Enrolled), int32(taken.Dropped)
		}
		if len(out.Warnings) > 0 {
			out.Offering, out.Enrolled, out.NotTaken = draft, 0, 0
			return errHeld
		}
		// Released after the window, its places are settled at once.
		if _, err := SettlePriority(ctx, tx, now, r.offering.Id); err != nil {
			return err
		}
		if r, err = one(ctx, tx, p, now, r.offering.Id); err != nil {
			return err
		}
		out.Offering = r.offering
		if err := tellCircle(ctx, tx, p, now, r.offering); err != nil {
			return err
		}
		return changed(ctx, tx, now, r.offering)
	})
	if err != nil && !errors.Is(err, errHeld) {
		return nil, s.done("releasing an offering", err)
	}
	return out, nil
}

// tellCircle tells the circle of a personal offering that it is released: its student, her guardians and
// her coach, nobody else (PROFILES §3, "Personal offering released"). It is about the student, so the coach's
// link leads to her (plans.StaffLinks); the text names the module, not the child.
func tellCircle(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, o *epochsv1.Offering) error {
	if o.PersonalStudentId == "" {
		return nil
	}
	circle, err := catalog.OfferingCircle(ctx, tx, catalog.Day(now), o.Id, o.PersonalStudentId)
	if err != nil || len(circle) == 0 {
		return err
	}
	b := notify.NewBatch(p.UserID, now)
	if _, err := b.Add(ctx, tx, notify.Notice{Kind: KindPersonalOffering, SubjectKind: notify.SubjectStudent, SubjectID: o.PersonalStudentId,
		RelatedID: o.Id, Params: notify.Params{After: o.ModuleTitle}}, circle...); err != nil {
		return err
	}
	return b.Close(ctx, tx)
}

// errHeld ends the transaction of a release that a warning held back: nothing is written.
var errHeld = errors.New("offerings: held back by a warning")

// busyAt lists the released offerings of the epoch that a teacher of o teaches at an overlapping time
// on the same weekday (TEACHER_BUSY), by real intervals: a window's start and end, or an offering's
// own times (touching ends are no clash). Each is named with its own times, or with the windows that
// overlap o.
func busyAt(ctx context.Context, tx pgx.Tx, o *epochsv1.Offering) ([]*epochsv1.BusyOffering, error) {
	return overlapping(ctx, tx, o, true, "")
}

// roomBusyAt lists the released offerings of the epoch in o's room at an overlapping time of the same
// weekday (ROOM_BUSY), by real intervals. An offering without a room or without a fixed time books no
// room.
func roomBusyAt(ctx context.Context, tx pgx.Tx, o *epochsv1.Offering) ([]*epochsv1.BusyOffering, error) {
	if o.Fields.RoomId == "" {
		return nil, nil
	}
	return overlapping(ctx, tx, o, false, o.Fields.RoomId)
}

// overlapping lists the released offerings of o's epoch and weekday whose pieces (each window of x, or
// x's own time) overlap o's interval; with sameTeacher only those a teacher of o teaches, with a room
// only those in it. For a teacher's other offerings the interval of o is widened by the travel time between the site of o and the site
// of the other offering (slice 2E.9, REQ-CUST-ACAD-050), so a gap shorter than the drive is TEACHER_BUSY too.
func overlapping(ctx context.Context, tx pgx.Tx, o *epochsv1.Offering, sameTeacher bool, room string) ([]*epochsv1.BusyOffering, error) {
	f := o.Fields
	if f.NoFixedTime || o.StartsAt == "" {
		return nil, nil
	}
	rows, err := tx.Query(ctx, `
		SELECT m.title || coalesce(' · ' || x.group_label, ''), x.weekday, to_char(min(p.s), 'HH24:MI'), to_char(max(p.e), 'HH24:MI')
		FROM module_offerings x
		JOIN modules m ON m.module_id = x.module_id
		JOIN LATERAL (
		    SELECT coalesce(x.starts_at, w.starts_at) AS s, coalesce(x.ends_at, w.ends_at) AS e
		    FROM (SELECT 1) one LEFT JOIN time_windows w ON x.starts_at IS NULL AND w.weekday = x.weekday AND w.grid_id = x.grid_id
		         AND w.position BETWEEN x.first_window AND x.last_window) p ON p.s < $5::time + make_interval(mins => site_travel_minutes(offering_site_id(x.grid_id, x.room_id), offering_site_id($8::uuid, $9::uuid)))
		   AND p.e > $4::time - make_interval(mins => site_travel_minutes(offering_site_id(x.grid_id, x.room_id), offering_site_id($8::uuid, $9::uuid)))
		WHERE x.offering_id <> $1::uuid AND x.epoch_id = $2::uuid AND x.status = 'RELEASED' AND x.weekday = $3
		  AND ($6::uuid IS NULL OR x.room_id = $6::uuid)
		  AND (NOT $7::boolean OR EXISTS (SELECT 1 FROM module_offering_teachers a JOIN module_offering_teachers b ON a.user_id = b.user_id
		                                  WHERE a.offering_id = x.offering_id AND b.offering_id = $1::uuid))
		GROUP BY x.offering_id, m.title, x.group_label, x.weekday
		ORDER BY min(p.s), lower(m.title)`, o.Id, f.EpochId, f.Weekday, o.StartsAt, o.EndsAt, orNull(room), sameTeacher, f.GridId, orNull(f.RoomId))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (*epochsv1.BusyOffering, error) {
		var b epochsv1.BusyOffering
		return &b, row.Scan(&b.ModuleTitle, &b.Weekday, &b.StartsAt, &b.EndsAt)
	})
}

// notice tells one teacher about an offering: the kind and the module's title.
// The person who made the change gets none (notify.Batch).
// SoleTeacher marks the notice KindTeacherAdded to the only teacher of an offering (Params.Before).
const SoleTeacher = "sole"

func notice(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, kind, offeringID, teacherID string) error {
	var title string
	if err := tx.QueryRow(ctx, `
		SELECT m.title FROM module_offerings o JOIN modules m ON m.module_id = o.module_id WHERE o.offering_id = $1::uuid`,
		offeringID).Scan(&title); err != nil {
		return err
	}
	// A teacher added as the only teacher of the offering teaches it, not "also" (Params.Before "sole").
	sole := ""
	if kind == KindTeacherAdded {
		var others bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM module_offering_teachers WHERE offering_id = $1::uuid AND user_id <> $2::uuid)`,
			offeringID, teacherID).Scan(&others); err != nil {
			return err
		}
		if !others {
			sole = SoleTeacher
		}
	}
	b := notify.NewBatch(p.UserID, now)
	if _, err := b.Add(ctx, tx, notify.Notice{Kind: kind, SubjectKind: notify.SubjectAccount, SubjectID: teacherID, RelatedID: offeringID,
		Params: notify.Params{Before: sole, After: title}}, teacherID); err != nil {
		return err
	}
	return b.Close(ctx, tx)
}

// setSecond makes second the offering's second teacher instead of was ("" for none) and tells the
// teacher added and the teacher removed. A lead teacher cannot be the second one.
func (s *Service) setSecond(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, offeringID, was, second string, quiet bool) error {
	if was == second {
		return nil
	}
	if second != "" {
		var lead, locked bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM module_offering_teachers WHERE offering_id = $1::uuid AND user_id = $2::uuid AND lead),
			       EXISTS (SELECT 1 FROM users WHERE user_id = $2::uuid AND status = 'LOCKED')`,
			offeringID, second).Scan(&lead, &locked); err != nil {
			return err
		}
		switch {
		case lead:
			return status.Error(codes.InvalidArgument, "second_teacher")
		case locked && !quiet:
			// A locked account cannot teach (the former lead who stays as the second teacher already did).
			return status.Error(codes.FailedPrecondition, "teacher_locked")
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM module_offering_teachers WHERE offering_id = $1::uuid AND NOT lead`, offeringID); err != nil {
		return err
	}
	if was != "" {
		if err := notice(ctx, tx, p, now, KindTeacherRemoved, offeringID, was); err != nil {
			return err
		}
	}
	if second == "" {
		return nil
	}
	if _, err := tx.Exec(ctx, `INSERT INTO module_offering_teachers (offering_id, user_id, lead) VALUES ($1::uuid, $2::uuid, false)`,
		offeringID, second); err != nil {
		return err
	}
	if quiet {
		// The former lead teacher who stays as the second one: leadNotices tells her.
		return nil
	}
	return notice(ctx, tx, p, now, KindTeacherAdded, offeringID, second)
}

// CopyOffering copies an offering into another epoch as a draft, without its topic and enrolments.
func (s *Service) CopyOffering(ctx context.Context, req *epochsv1.CopyOfferingRequest) (*epochsv1.CopyOfferingResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !isUUID(req.GetEpochId()) {
		return nil, status.Error(codes.InvalidArgument, "epoch")
	}
	out := &epochsv1.CopyOfferingResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "CopyOffering", out, func(tx pgx.Tx, now time.Time) error {
		src, err := one(ctx, tx, p, now, req.GetOfferingId())
		if err != nil {
			return err
		}
		if !src.offering.Editable {
			return status.Error(codes.PermissionDenied, "not_teacher")
		}
		if err := notArchived(ctx, tx, src.offering.ModuleId); err != nil {
			return err
		}
		id, ids, dropped, weeks, err := copyInto(ctx, tx, p, now, src.offering.Id, req.GetEpochId())
		if errors.Is(err, pgx.ErrNoRows) {
			return status.Error(codes.InvalidArgument, "epoch")
		}
		if err != nil {
			return err
		}
		for _, t := range ids {
			if err := notice(ctx, tx, p, now, KindTeacherAdded, id, t); err != nil {
				return err
			}
		}
		r, err := one(ctx, tx, p, now, id)
		if err != nil {
			return err
		}
		out.DroppedWeeks, out.TargetWeeks = dropped, int32(weeks)
		if req.GetWithEnrolments() && s.Places != nil && r.offering.CopiesEnrolments {
			if err := s.takeAlong(ctx, tx, now, p, req.GetEpochId(), []Copied{{From: src.offering.Id, To: id}}, &out.Taken, &out.NotTaken); err != nil {
				return err
			}
			if r, err = one(ctx, tx, p, now, id); err != nil {
				return err
			}
		}
		out.Offering = r.offering
		return nil
	})
	if err != nil {
		return nil, s.done("copying an offering", err)
	}
	return out, nil
}

// takeAlong lists the children beside the drafts and writes the two numbers of the answer.
func (s *Service) takeAlong(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, epochID string, copied []Copied, taken, not *int32) error {
	a, b, err := s.Places.TakeAlong(ctx, tx, now, p, epochID, copied)
	*taken, *not = int32(a), int32(b)
	return err
}

// errNeedsTime refuses to copy an offering without a fixed time of an *Angebot*; a copy of an epoch leaves it out and names it.
var errNeedsTime = status.Error(codes.InvalidArgument, "offer_needs_time")

// keepsForm is the SQL condition that a copy of the offering o into the epoch $2 has its own Modulform too: beside it in the same epoch,
// as a further group. In another epoch the module is the template again.
const keepsForm = `(o.kind_chosen AND o.kind IS NOT NULL AND o.epoch_id = $2::uuid)`

// copyInto copies an offering into an epoch as a draft of the module as it is today (an offering held with another kind takes the
// module's hours; an Art nobody chose is not copied, so the module's of today is taken over) with its teachers who still teach (whoever
// left stays behind: without a lead the draft is a to-do of the school admin, WarningNoLead) and its week programme (by
// position) and writes its live event; pgx.ErrNoRows when there is no such epoch, errNeedsTime when the offering has no fixed time and
// its module has become an *Angebot*. It returns the
// draft, its teachers, the programme weeks that did not fit and the number of weeks of the epoch.
func copyInto(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, offeringID, epochID string) (string, []string, []*epochsv1.DroppedWeek, int, error) {
	// An offering of an ended epoch, or a cancelled one, may be older than its module's change to an *Angebot*. The module is held, as
	// in a save.
	var untimed bool
	err := tx.QueryRow(ctx, `SELECT CASE WHEN `+keepsForm+` THEN o.kind ELSE m.kind END = 'OFFER' AND o.weekday IS NULL
		FROM module_offerings o JOIN modules m ON m.module_id = o.module_id
		WHERE o.offering_id = $1::uuid FOR SHARE OF m`, offeringID, epochID).Scan(&untimed)
	if err == nil && untimed {
		err = errNeedsTime
	}
	if err != nil {
		return "", nil, nil, 0, err
	}
	var id string
	err = tx.QueryRow(ctx, `
		INSERT INTO module_offerings (module_id, epoch_id, weekday, first_window, last_window, room_id, workload_ws,
		                              max_participants, min_participants, group_label, pass_percent, created_at, updated_at, starts_at, ends_at,
		                              personal_for_student_id, grid_id, type_id, kind, kind_chosen, priority_grades)
		SELECT o.module_id, e.epoch_id, o.weekday, o.first_window, o.last_window, o.room_id,
		       CASE WHEN `+keepsForm+` OR coalesce(o.kind, m.kind) = m.kind THEN o.workload_ws ELSE m.workload_ws END,
		       o.max_participants, o.min_participants, o.group_label, o.pass_percent, $3, $3, o.starts_at, o.ends_at,
		       o.personal_for_student_id, o.grid_id, CASE WHEN `+keepsForm+` OR coalesce(o.kind, m.kind) = m.kind AND NOT o.type_from_module THEN o.type_id END,
		       CASE WHEN `+keepsForm+` THEN o.kind END, `+keepsForm+`, (SELECT r.priority_grades FROM module_offerings r WHERE r.offering_id = priority_offering(o.offering_id))
		FROM module_offerings o JOIN modules m ON m.module_id = o.module_id, epochs e
		WHERE o.offering_id = $1::uuid AND e.epoch_id = $2::uuid
		RETURNING offering_id::text`, offeringID, epochID, now).Scan(&id)
	if err != nil {
		return "", nil, nil, 0, err
	}
	teachers, err := tx.Query(ctx, `
		INSERT INTO module_offering_teachers (offering_id, user_id, lead)
		SELECT $2::uuid, t.user_id, t.lead FROM module_offering_teachers t JOIN users u USING (user_id)
		WHERE t.offering_id = $1::uuid AND u.roles & $3 <> 0 AND u.status <> 'LOCKED'
		RETURNING user_id::text`, offeringID, id, int32(authz.RoleTeacher))
	if err != nil {
		return "", nil, nil, 0, err
	}
	ids, err := pgx.CollectRows(teachers, pgx.RowTo[string])
	if err != nil {
		return "", nil, nil, 0, err
	}
	dropped, weeks, err := copyWeeks(ctx, tx, offeringID, epochID, id)
	if err != nil {
		return "", nil, nil, 0, err
	}
	r, err := known(ctx, tx, p, now, id)
	if err != nil {
		return "", nil, nil, 0, err
	}
	return id, ids, dropped, weeks, changed(ctx, tx, now, r.offering)
}

// leadLeft is whether the lead teacher of an offering does not teach any more, so a copy has none.
func leadLeft(ctx context.Context, tx pgx.Tx, offeringID string) (bool, error) {
	var left bool
	err := tx.QueryRow(ctx, `SELECT NOT EXISTS (SELECT 1 FROM module_offering_teachers t JOIN users u USING (user_id)
		WHERE t.offering_id = $1::uuid AND t.lead AND u.roles & $2 <> 0 AND u.status <> 'LOCKED')`, offeringID, int32(authz.RoleTeacher)).Scan(&left)
	return left, err
}

// made tells each teacher how many offerings someone else made for her in one run (PROFILES §3, one
// notice per run): related the epoch, after the number, before the source epoch's number of a copy.
func made(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, kind, epochID, source string, counts map[string]int) error {
	teachers := make([]string, 0, len(counts))
	for t := range counts {
		teachers = append(teachers, t)
	}
	slices.Sort(teachers)
	b := notify.NewBatch(p.UserID, now)
	for _, t := range teachers {
		if _, err := b.Add(ctx, tx, notify.Notice{Kind: kind, SubjectKind: notify.SubjectAccount, SubjectID: t, RelatedID: epochID,
			Params: notify.Params{Before: source, After: strconv.Itoa(counts[t])}}, t); err != nil {
			return err
		}
	}
	return b.Close(ctx, tx)
}

// ListEpochOfferings lists the epochs of the year and the offerings of one of them the caller may see.
func (s *Service) ListEpochOfferings(ctx context.Context, req *epochsv1.ListEpochOfferingsRequest) (*epochsv1.ListEpochOfferingsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	id := req.GetEpochId()
	if id != "" && !isUUID(id) {
		return nil, status.Error(codes.InvalidArgument, "epoch_id")
	}
	now := s.clock.Now()
	out := &epochsv1.ListEpochOfferingsResponse{}
	if out.PreparesEpochs, err = catalog.IsPreparer(ctx, s.pool, p); err != nil {
		return nil, s.done("reading who prepares the epochs", err)
	}
	year, ok, err := catalog.YearOf(ctx, s.pool, catalog.Day(now))
	if err != nil {
		return nil, s.done("reading the school year", err)
	}
	if ok {
		eps, err := catalog.List(ctx, s.pool, year.ID)
		if err != nil {
			return nil, s.done("listing the epochs", err)
		}
		for _, e := range eps {
			out.Epochs = append(out.Epochs, catalog.EpochProto(e, now))
		}
		if id == "" {
			// The catalogue opens on the epoch being planned, like the enrolment overview and the dashboard.
			if e, found := catalog.Planning(eps, now); found {
				id = e.ID
			}
		}
	}
	out.EpochId = id
	// A teacher and the school admin see the offerings of the grids of their level and site (slice 2E.8, REQ-CUST-ACAD-049).
	scope, has, err := catalog.ScopeOf(ctx, s.pool, p, catalog.Day(now))
	if err != nil {
		return nil, s.done("reading the catalog scope", err)
	}
	var grids []string
	if has {
		out.Scope = scope.Proto()
		if grids, err = catalog.ScopeGrids(ctx, s.pool, scope); err != nil {
			return nil, s.done("reading the grids of the catalog scope", err)
		}
		out.ScopeGridIds = grids
	}
	if id == "" {
		return out, nil
	}
	rows, err := list(ctx, s.pool, p, now, `WHERE o.epoch_id = $2::uuid
		ORDER BY o.weekday NULLS LAST, o.first_window NULLS LAST, lower(m.title), o.group_label NULLS FIRST, m.code, o.offering_id`, id)
	if err != nil {
		return nil, s.done("listing the offerings of an epoch", err)
	}
	for _, r := range rows {
		if req.GetApplyScope() && grids != nil && !slices.Contains(grids, r.offering.GetFields().GetGridId()) {
			continue
		}
		if r.visible(p) {
			out.Offerings = append(out.Offerings, r.offering)
		}
	}
	if err := FillCounts(ctx, s.pool, s.clock.Now(), out.Offerings); err != nil {
		return nil, s.done("counting the enrolments", err)
	}
	return out, nil
}

// CopyEpochOfferings copies the offerings of one epoch that are not cancelled into another as drafts.
func (s *Service) CopyEpochOfferings(ctx context.Context, req *epochsv1.CopyEpochOfferingsRequest) (*epochsv1.CopyEpochOfferingsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	source, target := req.GetSourceEpochId(), req.GetTargetEpochId()
	switch {
	case !isUUID(source):
		return nil, status.Error(codes.InvalidArgument, "source_epoch_id")
	case !isUUID(target) || target == source:
		return nil, status.Error(codes.InvalidArgument, "target_epoch_id")
	}
	out := &epochsv1.CopyEpochOfferingsResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "CopyEpochOfferings", out, func(tx pgx.Tx, now time.Time) error {
		admin, err := catalog.Prepares(ctx, tx, p)
		if err != nil {
			return err
		}
		var number int
		var targetExists bool
		if err := tx.QueryRow(ctx, `
			SELECT coalesce((SELECT number FROM epochs WHERE epoch_id = $1::uuid), 0),
			       EXISTS (SELECT 1 FROM epochs WHERE epoch_id = $2::uuid)`, source, target).Scan(&number, &targetExists); err != nil {
			return err
		}
		switch {
		case number == 0:
			return status.Error(codes.InvalidArgument, "source_epoch_id")
		case !targetExists:
			return status.Error(codes.InvalidArgument, "target_epoch_id")
		}
		if e, err := catalog.Get(ctx, tx, target); err != nil {
			return err
		} else if !admin && !e.YearReleased {
			return status.Error(codes.FailedPrecondition, "year_not_released")
		}
		// Once per epoch: of two copies at the same moment the second waits for the first here, and then finds its row.
		tag, err := tx.Exec(ctx, `INSERT INTO epoch_copies (epoch_id, source_epoch_id, with_enrolments, copied_by, copied_at)
			VALUES ($1::uuid, $2::uuid, $3, $4::uuid, $5) ON CONFLICT (epoch_id) DO NOTHING`, target, source, req.GetWithEnrolments(), p.UserID, now)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return status.Error(codes.FailedPrecondition, "copied")
		}
		rows, err := tx.Query(ctx, `
			SELECT o.offering_id::text FROM module_offerings o JOIN modules m ON m.module_id = o.module_id
			WHERE o.epoch_id = $1::uuid AND o.status <> 'CANCELLED' AND m.archived_at IS NULL
			ORDER BY o.weekday NULLS LAST, o.first_window NULLS LAST, lower(m.title), o.offering_id`, source)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		if len(ids) == 0 {
			return status.Error(codes.FailedPrecondition, "no_offerings")
		}
		counts := map[string]int{}
		var copied []Copied
		for _, id := range ids {
			draft, teachers, _, _, err := copyInto(ctx, tx, p, now, id, target)
			if errors.Is(err, errNeedsTime) {
				r, err := known(ctx, tx, p, now, id)
				if err != nil {
					return err
				}
				out.LeftOut = append(out.LeftOut, &epochsv1.LeftOutOffering{OfferingId: id, ModuleTitle: r.offering.ModuleTitle,
					GroupLabel: r.offering.Fields.GroupLabel, TeacherNames: r.offering.TeacherNames, Reason: "offer_needs_time"})
				continue
			}
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO epoch_copy_offerings (offering_id, epoch_id, row_version)
				SELECT offering_id, epoch_id, row_version FROM module_offerings WHERE offering_id = $1::uuid`, draft); err != nil {
				return err
			}
			copied = append(copied, Copied{From: id, To: draft})
			for _, t := range teachers {
				counts[t]++
			}
			left, err := leadLeft(ctx, tx, id)
			if err != nil {
				return err
			}
			if left {
				r, err := known(ctx, tx, p, now, id)
				if err != nil {
					return err
				}
				out.WithoutLead = append(out.WithoutLead, &epochsv1.LeftOutOffering{OfferingId: id, ModuleTitle: r.offering.ModuleTitle,
					GroupLabel: r.offering.Fields.GroupLabel, Reason: "teacher_left"})
			}
		}
		out.Copied = int32(len(ids) - len(out.LeftOut))
		if req.GetWithEnrolments() && s.Places != nil {
			if err := s.takeAlong(ctx, tx, now, p, target, copied, &out.Taken, &out.NotTaken); err != nil {
				return err
			}
		}
		return made(ctx, tx, p, now, KindOfferingsCopied, target, strconv.Itoa(number), counts)
	})
	if err != nil {
		return nil, s.done("copying the offerings of an epoch", err)
	}
	return out, nil
}

// CircleOf lists the accounts of a student's circle (catalog.CircleOf).
func CircleOf(ctx context.Context, db querier, today time.Time, studentID string) ([]string, error) {
	return catalog.CircleOf(ctx, db, today, studentID)
}

// searchStudentsLimit is the most students the person picker lists.
const searchStudentsLimit = 20

// SearchStudents lists the students enrolled today whose name contains the text, for the person picker
// of a personal offering (slice 2B.4, UJ-14.S13).
func (s *Service) SearchStudents(ctx context.Context, req *epochsv1.SearchStudentsRequest) (*epochsv1.SearchStudentsResponse, error) {
	if _, err := principal(ctx); err != nil {
		return nil, err
	}
	out := &epochsv1.SearchStudentsResponse{}
	query := strings.TrimSpace(req.GetQuery())
	if query == "" {
		return out, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT st.student_id::text, st.first_name || ' ' || st.last_name, coalesce(c.name, '')
		FROM students st
		JOIN student_enrollments se ON se.student_id = st.student_id AND se.active_period @> $1::date
		LEFT JOIN classes c ON c.class_id = se.class_id
		WHERE position(lower($2) IN lower(st.first_name || ' ' || st.last_name)) > 0
		ORDER BY st.last_name, st.first_name, st.student_id LIMIT $3`,
		catalog.Day(s.clock.Now()).Format(time.DateOnly), query, searchStudentsLimit)
	if err != nil {
		return nil, s.done("searching the students", err)
	}
	out.Students, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (*epochsv1.StudentOption, error) {
		var o epochsv1.StudentOption
		return &o, r.Scan(&o.StudentId, &o.Name, &o.ClassName)
	})
	if err != nil {
		return nil, s.done("searching the students", err)
	}
	return out, nil
}
