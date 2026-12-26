package plans

// The timetable of all offerings of an epoch on one time grid (wish #356; REQ-CUST-ACAD-059, REQ-CUST-ACAD-023; UJ-16.S67,
// UJ-15.S58, E57, UJ-17.S98, E96): staff read every grid with the participants; a student and her guardians read the grids she sees
// without any participant, while the school shows it to families. Personal offerings are never in it: it hangs on the wall.

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/printouts"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// TimetableEventType is the live event of a changed setting (scope school).
const TimetableEventType = "schulkern.epochs.v1.TimetableSettingsChanged"

// TimetableAuditField is the field of the audit row of the setting (action SETTINGS_CHANGED, subject the school): "true"/"false".
const TimetableAuditField = "epoch_timetable_families"

// TimetableService implements TimetableService on the feature's plans.
type TimetableService struct {
	epochsv1.UnimplementedTimetableServiceServer
	s *Service
}

// NewTimetableService returns the service.
func NewTimetableService(s *Service) *TimetableService { return &TimetableService{s: s} }

// familiesSeeTimetable reads the setting; without a row they see it.
func familiesSeeTimetable(ctx context.Context, db interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}) (bool, error) {
	var on bool
	err := db.QueryRow(ctx, `SELECT coalesce((SELECT families FROM epoch_timetable_settings), true)`).Scan(&on)
	return on, err
}

// timetable builds the answer of GetTimetable, the basis of the PDF too.
func (t *TimetableService) timetable(ctx context.Context, p session.Principal, req *epochsv1.GetTimetableRequest) (*epochsv1.GetTimetableResponse, catalog.Epoch, error) {
	s := t.s
	now := s.clock.Now()
	staff := p.Roles&(authz.RoleTeacher|authz.Office) != 0 && req.GetStudentId() == ""
	student := ""
	if !staff {
		var err error
		if student, err = s.printable(ctx, p, req.GetStudentId()); err != nil {
			return nil, catalog.Epoch{}, err
		}
		on, err := familiesSeeTimetable(ctx, s.pool)
		if err != nil {
			return nil, catalog.Epoch{}, err
		}
		if !on {
			return nil, catalog.Epoch{}, status.Error(codes.FailedPrecondition, "timetable_off")
		}
	}
	if g := req.GetGridId(); g != "" && !isUUID(g) {
		return nil, catalog.Epoch{}, status.Error(codes.InvalidArgument, "grid")
	}
	e, err := epochByID(ctx, s.pool, now, req.GetEpochId())
	if err != nil {
		return nil, e, err
	}
	out := &epochsv1.GetTimetableResponse{Epoch: catalog.EpochProto(e, now), Participants: staff}
	year, err := catalog.List(ctx, s.pool, e.YearID)
	if err != nil {
		return nil, e, err
	}
	for _, y := range year {
		out.Epochs = append(out.Epochs, catalog.EpochProto(y, now))
	}
	all, err := listReleased(ctx, s.pool, e.ID, `o.personal_for_student_id IS NULL`)
	if err != nil {
		return nil, e, err
	}
	if staff {
		out.Grids, out.GridId, err = gridsFor(ctx, s.pool, req.GetGridId(), all)
	} else {
		out.Grids, out.GridId, err = gridsSeenBy(ctx, s.pool, student, e, now, req.GetGridId())
	}
	if err != nil {
		return nil, e, err
	}
	if g := req.GetGridId(); g != "" && out.GridId != g {
		return nil, e, status.Error(codes.NotFound, "grid")
	}
	for _, o := range all {
		if o.Fields.GridId != out.GridId {
			continue
		}
		if !staff {
			// Neither the number nor the names of the participants for a family.
			o.Enrolled, o.Requested = 0, 0
		}
		out.Offerings = append(out.Offerings, o)
	}
	windows, err := windowsOfGrid(ctx, s.pool, out.GridId)
	if err != nil {
		return nil, e, err
	}
	if !staff {
		if err := addOtherGrids(ctx, s.pool, now, out, student, e); err != nil {
			return nil, e, err
		}
		if err := markEnrolments(ctx, s.pool, out, student, p.UserID); err != nil {
			return nil, e, err
		}
	}
	placeTimetable(out, windows)
	return out, e, nil
}

// gridsSeenBy lists the grids whose offerings a student sees in an epoch, with the level she has in it (a level from a day on leaves
// an epoch that has begun as it was), her own one first, and picks the wanted one, else her own.
func gridsSeenBy(ctx context.Context, db catalog.DB, student string, e catalog.Epoch, now time.Time, wanted string) ([]*epochsv1.GridOption, string, error) {
	own, _, err := studentGrid(ctx, db, student, e, now)
	if err != nil {
		return nil, "", err
	}
	rows, err := db.Query(ctx, `
		SELECT g.time_grid_id::text, g.name FROM time_grids g
		WHERE student_sees_grid($1::uuid, g.time_grid_id, $2::uuid, $3::date, $4::date)
		ORDER BY g.time_grid_id = $5::uuid DESC, g.name COLLATE "und-x-icu", g.time_grid_id`,
		student, e.YearID, epochDay(e, now).Format(time.DateOnly), e.First.Format(time.DateOnly), own)
	if err != nil {
		return nil, "", err
	}
	grids, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*epochsv1.GridOption, error) {
		var g epochsv1.GridOption
		return &g, r.Scan(&g.Id, &g.Name)
	})
	if err != nil {
		return nil, "", err
	}
	if slices.ContainsFunc(grids, func(g *epochsv1.GridOption) bool { return g.Id == wanted }) {
		own = wanted
	}
	return grids, own, nil
}

// addOtherGrids adds to the timetable of a student's own grid what she sees of other grids with a time, by its real times and marked, as
// her week planner shows it (REQ-CUST-ACAD-059, REQ-CUST-ACAD-065); the timetable of another grid stays that grid's alone.
func addOtherGrids(ctx context.Context, db catalog.DB, now time.Time, out *epochsv1.GetTimetableResponse, student string, e catalog.Epoch) error {
	own, _, err := studentGrid(ctx, db, student, e, now)
	if err != nil || own != out.GridId {
		return err
	}
	seen, err := listReleased(ctx, db, e.ID, `o.personal_for_student_id IS NULL AND o.weekday IS NOT NULL AND o.grid_id <> $4::uuid
		AND `+sees("$2::uuid", "$3::date"), student, catalog.Day(now).Format(time.DateOnly), own)
	if err != nil {
		return err
	}
	markOtherGrid(seen, own)
	placeByGrid(seen, own)
	for _, o := range seen {
		o.Enrolled, o.Requested = 0, 0
	}
	out.Offerings = append(out.Offerings, seen...)
	return nil
}

// markEnrolments names the student's own enrolments in the offerings of her timetable (REQ-CUST-ACAD-087).
func markEnrolments(ctx context.Context, db catalog.DB, out *epochsv1.GetTimetableResponse, student, caller string) error {
	shown := make([]string, 0, len(out.Offerings))
	for _, o := range out.Offerings {
		shown = append(shown, o.Id)
	}
	if err := db.QueryRow(ctx, `SELECT CASE WHEN user_id IS NOT DISTINCT FROM $2::uuid THEN '' ELSE first_name END FROM students WHERE student_id = $1::uuid`,
		student, caller).Scan(&out.ChildName); err != nil {
		return err
	}
	rows, err := db.Query(ctx, `
		SELECT en.offering_id::text, en.status, en.trial FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
		WHERE pl.student_id = $1::uuid AND en.offering_id = ANY ($2::uuid[]) AND en.status IN ('PENDING', 'REQUESTED', 'WAITLISTED', 'CONFIRMED')
		ORDER BY en.offering_id`, student, shown)
	if err != nil {
		return err
	}
	out.Enrolments, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (*epochsv1.TimetableEnrolment, error) {
		var state string
		x := &epochsv1.TimetableEnrolment{}
		err := r.Scan(&x.OfferingId, &state, &x.Trial)
		x.Status = enrolmentStatuses[state]
		return x, err
	})
	return err
}

// placeTimetable puts each offering into every window it takes: by the windows it names, or, with an own time, by every window of
// its weekday that it overlaps (touching ends do not), also an extra one (REQ-CUST-ACAD-064); an offering without a fixed time is
// unplaced (DATA-MODEL §4, *Placement on a grid*).
func placeTimetable(out *epochsv1.GetTimetableResponse, windows []*epochsv1.GridWindow) {
	placed := map[string]bool{}
	windows = append(windows, extraWindows(windows, timesOf(out.Offerings, nil, nil))...)
	slices.SortStableFunc(windows, func(a, b *epochsv1.GridWindow) int {
		return cmp.Or(cmp.Compare(a.Weekday, b.Weekday), cmp.Compare(a.Row, b.Row))
	})
	for _, w := range windows {
		slot := &epochsv1.TimetableSlot{Weekday: w.Weekday, Position: w.Position, Row: w.Row, StartsAt: w.StartsAt, EndsAt: w.EndsAt}
		out.Slots = append(out.Slots, slot)
		if w.Fixed {
			slot.FixedLabel = w.Label
			continue
		}
		for _, o := range out.Offerings {
			f := o.Fields
			if f.Weekday == w.Weekday && printouts.StandsIn(w, f.FirstWindow, f.LastWindow, o.StartsAt, o.EndsAt, f.OwnStart != "") {
				slot.OfferingIds = append(slot.OfferingIds, o.Id)
				placed[o.Id] = true
			}
		}
	}
	for _, o := range out.Offerings {
		if !placed[o.Id] {
			out.UnplacedOfferingIds = append(out.UnplacedOfferingIds, o.Id)
		}
	}
}

// GetTimetable returns the timetable of one epoch and one grid.
func (t *TimetableService) GetTimetable(ctx context.Context, req *epochsv1.GetTimetableRequest) (*epochsv1.GetTimetableResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	out, _, err := t.timetable(ctx, p, req)
	if err != nil {
		return nil, t.s.done("reading the timetable", err)
	}
	return out, nil
}

// GetTimetablePdf is the timetable as an A4 PDF, without participants.
func (t *TimetableService) GetTimetablePdf(ctx context.Context, req *epochsv1.GetTimetablePdfRequest) (*epochsv1.GetTimetablePdfResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	view, e, err := t.timetable(ctx, p, &epochsv1.GetTimetableRequest{EpochId: req.GetEpochId(), GridId: req.GetGridId(), StudentId: req.GetStudentId()})
	if err != nil {
		return nil, t.s.done("reading the timetable", err)
	}
	pc, err := printouts.LoadContext(ctx, t.s.pool, p.UserID, t.s.clock.Now())
	if err != nil {
		return nil, t.s.done("reading the school", err)
	}
	if !view.Participants {
		student, err := t.s.printable(ctx, p, req.GetStudentId())
		if err != nil {
			return nil, t.s.done("reading the student", err)
		}
		if err := t.s.pool.QueryRow(ctx, `SELECT first_name || ' ' || last_name FROM students WHERE student_id = $1::uuid`, student).Scan(&pc.Student); err != nil {
			return nil, t.s.done("reading the student", err)
		}
	}
	f, err := file("angebote-nach-zeitfenstern-epoche-"+strconv.Itoa(e.Number)+".pdf", printouts.Timetable(pc, e, view), len(view.Offerings))
	if err != nil {
		return nil, err
	}
	return &epochsv1.GetTimetablePdfResponse{File: f}, nil
}

// ListTimetableParticipants names the participants of a released offering for everyone: staff only (authz).
func (t *TimetableService) ListTimetableParticipants(ctx context.Context, req *epochsv1.ListTimetableParticipantsRequest) (*epochsv1.ListTimetableParticipantsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if p.Roles&(authz.RoleTeacher|authz.Office) == 0 {
		return nil, status.Error(codes.PermissionDenied, "participants")
	}
	id := req.GetOfferingId()
	if !isUUID(id) {
		return nil, status.Error(codes.InvalidArgument, "offering_id")
	}
	var found bool
	if err := t.s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM module_offerings WHERE offering_id = $1::uuid AND status = 'RELEASED'
		AND personal_for_student_id IS NULL)`, id).Scan(&found); err != nil {
		return nil, t.s.done("finding the offering", err)
	}
	if !found {
		return nil, status.Error(codes.NotFound, "offering")
	}
	rows, err := t.s.pool.Query(ctx, `
		SELECT st.first_name || ' ' || st.last_name, coalesce(c.name, ''), en.status = 'REQUESTED'
		FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id JOIN students st ON st.student_id = pl.student_id
		LEFT JOIN student_enrollments se ON se.student_id = st.student_id AND se.active_period @> $2::date
		LEFT JOIN classes c ON c.class_id = se.class_id
		WHERE en.offering_id = $1::uuid AND en.status IN ('CONFIRMED', 'REQUESTED') AND NOT en.trial
		ORDER BY st.last_name COLLATE "und-x-icu", st.first_name COLLATE "und-x-icu", st.student_id`, id, catalog.Day(t.s.clock.Now()).Format(time.DateOnly))
	if err != nil {
		return nil, t.s.done("listing the participants", err)
	}
	out := &epochsv1.ListTimetableParticipantsResponse{}
	if out.Participants, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (*epochsv1.TimetableParticipant, error) {
		var x epochsv1.TimetableParticipant
		return &x, r.Scan(&x.Name, &x.ClassName, &x.Requested)
	}); err != nil {
		return nil, t.s.done("listing the participants", err)
	}
	return out, nil
}

// StudyTimeAuditField is the field of the audit row of the own name of the Modulform Blockzeit, before and after; "" is the built-in one.
const StudyTimeAuditField = "epoch_study_time_name"

// maxStudyTimeName is how long the own name is at most, as a label of an Art.
const maxStudyTimeName = 30

// GetTimetableSettings tells whether students and guardians see the timetable, and the school's own name of the Modulform Blockzeit.
func (t *TimetableService) GetTimetableSettings(ctx context.Context, _ *epochsv1.GetTimetableSettingsRequest) (*epochsv1.GetTimetableSettingsResponse, error) {
	on, err := familiesSeeTimetable(ctx, t.s.pool)
	if err != nil {
		return nil, t.s.done("reading the timetable setting", err)
	}
	own, err := printouts.StudyTimeName(ctx, t.s.pool)
	if err != nil {
		return nil, t.s.done("reading the name of the study time", err)
	}
	return &epochsv1.GetTimetableSettingsResponse{Families: on, StudyTimeName: own}, nil
}

// SaveTimetableSettings changes one of the two settings (the school admin, authz), once per idempotency key: the own name when the request names
// it, else whether the families see the timetable. INVALID_ARGUMENT study_time_name for a name over 30 characters or with a control character.
func (t *TimetableService) SaveTimetableSettings(ctx context.Context, req *epochsv1.SaveTimetableSettingsRequest) (*epochsv1.SaveTimetableSettingsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	name := strings.Join(strings.Fields(req.GetStudyTimeName()), " ")
	if utf8.RuneCountInString(name) > maxStudyTimeName || strings.ContainsFunc(name, unicode.IsControl) {
		return nil, status.Error(codes.InvalidArgument, "study_time_name")
	}
	out := &epochsv1.SaveTimetableSettingsResponse{}
	err = t.s.command(ctx, p, req.GetIdempotencyKey(), "SaveTimetableSettings", out, func(tx pgx.Tx, now time.Time) error {
		// Two saves at the same time run one after the other, so the audit row names the true value before.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('epoch_timetable_settings'))`); err != nil {
			return err
		}
		var err error
		if out.Families, err = familiesSeeTimetable(ctx, tx); err != nil {
			return err
		}
		if out.StudyTimeName, err = printouts.StudyTimeName(ctx, tx); err != nil {
			return err
		}
		entry := audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.SettingsChanged, SubjectKind: audit.KindSchool, SubjectID: audit.SchoolID}
		if req.StudyTimeName != nil {
			entry.Field, entry.Before, entry.After = StudyTimeAuditField, out.StudyTimeName, name
			out.StudyTimeName = name
		} else {
			entry.Field, entry.Before, entry.After = TimetableAuditField, strconv.FormatBool(out.Families), strconv.FormatBool(req.GetFamilies())
			out.Families = req.GetFamilies()
		}
		if entry.Before == entry.After {
			return nil
		}
		if _, err := tx.Exec(ctx, `INSERT INTO epoch_timetable_settings (families, study_time_name) VALUES ($1, $2)
			ON CONFLICT (only_row) DO UPDATE SET families = excluded.families, study_time_name = excluded.study_time_name`, out.Families, out.StudyTimeName); err != nil {
			return err
		}
		if err := audit.Append(ctx, tx, now, entry); err != nil {
			return err
		}
		// A message of one bool always marshals.
		payload, _ := proto.Marshal(&epochsv1.TimetableSettingsChanged{Families: out.Families})
		return events.Append(ctx, tx, now, events.New{Scopes: []string{events.ScopeSchool}, Type: TimetableEventType,
			EntityID: audit.SchoolID, RowVersion: now.UnixMicro(), Payload: payload})
	})
	if err != nil {
		return nil, t.s.done("saving the timetable setting", err)
	}
	return out, nil
}
