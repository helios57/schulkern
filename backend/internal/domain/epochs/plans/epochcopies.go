package plans

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The copies of whole epochs, the lists of the children taken along and the persons who prepare epochs (issue #559; REQ-CUST-ACAD-104, -105;
// PROFILES §3, "Epochs: prepare, copy, take the children along").

const (
	// KindEpochCopyUndone tells the teachers of the drafts and the coaches of the children once that the copy was taken back: related the epoch,
	// Params.Before the number of the epoch copied, After that of the epoch filled.
	KindEpochCopyUndone = "epochs.copy_undone"
	// KindPreparerNamed and KindPreparerRemoved tell a person that she prepares epochs, or does so no more.
	KindPreparerNamed   = "epochs.preparer_named"
	KindPreparerRemoved = "epochs.preparer_removed"

	// PreparersAuditField is the field of the audit row of the named persons (SETTINGS_CHANGED): their names.
	PreparersAuditField = "epoch_preparers"
	// EpochCopyAuditField is the field of the audit row of a copy taken back: "3 → 4".
	EpochCopyAuditField = "epoch_copy"
)

// EpochCopyService implements EpochCopyService on the feature's plans and offerings.
type EpochCopyService struct {
	epochsv1.UnimplementedEpochCopyServiceServer
	s   *Service
	off *offerings.Service
}

// ListEpochCopies lists the epochs filled by a copy, and who prepares epochs.
func (c *EpochCopyService) ListEpochCopies(ctx context.Context, _ *epochsv1.ListEpochCopiesRequest) (*epochsv1.ListEpochCopiesResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	admin, err := catalog.Prepares(ctx, c.s.pool, p)
	if err != nil {
		return nil, c.s.done("reading who prepares the epochs", err)
	}
	out := &epochsv1.ListEpochCopiesResponse{Admin: admin}
	rows, err := c.s.pool.Query(ctx, `
		SELECT c.epoch_id::text, se.number, coalesce(u.first_name || ' ' || u.last_name, ''), c.copied_at, c.with_enrolments, count(o.offering_id)::integer,
		       (count(*) FILTER (WHERE o.row_version <> x.row_version))::integer, coalesce(bool_or(o.status <> 'DRAFT'), false),
		       $1 OR c.copied_by = $2::uuid, c.copy_id::text
		FROM epoch_copies c JOIN epochs e ON e.epoch_id = c.epoch_id JOIN epochs se ON se.epoch_id = c.source_epoch_id
		LEFT JOIN users u ON u.user_id = c.copied_by
		LEFT JOIN epoch_copy_offerings x ON x.epoch_id = c.epoch_id LEFT JOIN module_offerings o ON o.offering_id = x.offering_id
		WHERE $1 OR year_released(e.academic_year_id)
		GROUP BY c.copy_id, c.epoch_id, se.number, u.first_name, u.last_name, c.copied_at, c.with_enrolments, c.copied_by ORDER BY c.copied_at, c.epoch_id`, admin, p.UserID)
	if err != nil {
		return nil, c.s.done("listing the copies", err)
	}
	if out.Copies, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (*epochsv1.EpochCopy, error) {
		var x epochsv1.EpochCopy
		var at time.Time
		var may *bool
		err := r.Scan(&x.EpochId, &x.SourceNumber, &x.CopiedByName, &at, &x.WithEnrolments, &x.Offerings, &x.Edited, &x.Released, &may, &x.CopyId)
		at = at.In(clock.Zurich)
		x.CopiedOn, x.CopiedAt = &commonv1.LocalDate{Year: int32(at.Year()), Month: int32(at.Month()), Day: int32(at.Day())}, at.Format("15:04")
		x.CanUndo = may != nil && *may && !x.Released
		return &x, err
	}); err != nil {
		return nil, c.s.done("listing the copies", err)
	}
	if err := c.s.pool.QueryRow(ctx, `SELECT row_version FROM epoch_preparers_version`).Scan(&out.PreparersVersion); err != nil {
		return nil, c.s.done("listing who prepares the epochs", err)
	}
	if out.Preparers, err = preparers(ctx, c.s.pool, `u.user_id IN (SELECT user_id FROM epoch_preparers)`); err != nil {
		return nil, c.s.done("listing who prepares the epochs", err)
	}
	if admin {
		if out.Candidates, err = preparers(ctx, c.s.pool, teamSQL, teamRoles, c.s.clock.Now()); err != nil {
			return nil, c.s.done("listing the team", err)
		}
	}
	if err := c.s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM level_enrolment_rules WHERE copy_enrolments)`).Scan(&out.EnrolmentsPossible); err != nil {
		return nil, c.s.done("reading the levels", err)
	}
	return out, nil
}

// teamSQL are the persons who can be named: teachers and the office, with an active account. $1 are the roles, $2 the instant.
const teamSQL = `u.status = 'ACTIVE' AND roles_at(u.user_id, u.roles, $2) & $1 <> 0`

const teamRoles = int32(authz.RoleTeacher | authz.Office)

func preparers(ctx context.Context, db querier, where string, args ...any) ([]*epochsv1.EpochPreparer, error) {
	rows, err := db.Query(ctx, `SELECT u.user_id::text, u.first_name || ' ' || u.last_name FROM users u WHERE `+where+`
		ORDER BY u.last_name COLLATE "und-x-icu", u.first_name COLLATE "und-x-icu", u.user_id`, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (*epochsv1.EpochPreparer, error) {
		var x epochsv1.EpochPreparer
		return &x, r.Scan(&x.UserId, &x.Name)
	})
}

// UndoEpochCopy takes the copy of a whole epoch back.
func (c *EpochCopyService) UndoEpochCopy(ctx context.Context, req *epochsv1.UndoEpochCopyRequest) (*epochsv1.UndoEpochCopyResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	epochID := req.GetEpochId()
	if !isUUID(epochID) {
		return nil, status.Error(codes.InvalidArgument, "epoch_id")
	}
	seen := offerings.SeenCopy{Edited: int(req.GetEdited())}
	if id, err := uuid.Parse(req.GetCopyId()); err == nil {
		seen.ID = id.String()
	}
	out := &epochsv1.UndoEpochCopyResponse{}
	err = c.s.command(ctx, p, req.GetIdempotencyKey(), "UndoEpochCopy", out, func(tx pgx.Tx, now time.Time) error {
		admin, err := catalog.Prepares(ctx, tx, p)
		if err != nil {
			return err
		}
		e, err := catalog.Find(ctx, tx, epochID)
		if errors.Is(err, catalog.ErrNotFound) {
			return status.Error(codes.NotFound, "copy")
		}
		if err != nil {
			return err
		}
		// The coaches of the children, before the lists go.
		rows, err := tx.Query(ctx, `SELECT DISTINCT t.student_id::text FROM taken_along t JOIN epoch_copy_offerings c USING (offering_id)
			WHERE c.epoch_id = $1::uuid ORDER BY 1`, epochID)
		if err != nil {
			return err
		}
		students, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		gone, err := c.off.RemoveCopy(ctx, tx, now, p, epochID, seen, func(by string) error {
			if admin || by == p.UserID {
				return nil
			}
			return status.Error(codes.PermissionDenied, "preparer")
		})
		if err != nil {
			return err
		}
		told := gone.Teachers
		for _, st := range students {
			coach, err := coachOf(ctx, tx, st, now)
			if err != nil {
				return err
			}
			if coach != "" && !slices.Contains(told, coach) {
				told = append(told, coach)
			}
		}
		slices.Sort(told)
		b := notify.NewBatch(p.UserID, now)
		for _, u := range told {
			if _, err := b.Add(ctx, tx, notify.Notice{Kind: KindEpochCopyUndone, SubjectKind: notify.SubjectAccount, SubjectID: u, RelatedID: epochID,
				Params: notify.Params{Before: strconv.Itoa(gone.Source), After: strconv.Itoa(e.Number)}}, u); err != nil {
				return err
			}
		}
		if err := b.Close(ctx, tx); err != nil {
			return err
		}
		if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.SettingsChanged, SubjectKind: audit.KindSchool,
			SubjectID: audit.SchoolID, RelatedID: epochID, Field: EpochCopyAuditField, Before: strconv.Itoa(gone.Source) + " → " + strconv.Itoa(e.Number)}); err != nil {
			return err
		}
		out.Removed, out.Edited = int32(gone.Removed), int32(gone.Edited)
		return copyChanged(ctx, tx, now, epochID)
	})
	if err != nil {
		return nil, c.s.done("taking a copy back", err)
	}
	return out, nil
}

// SaveEpochPreparers names the persons who prepare epochs, the whole list at once.
func (c *EpochCopyService) SaveEpochPreparers(ctx context.Context, req *epochsv1.SaveEpochPreparersRequest) (*epochsv1.SaveEpochPreparersResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	want := slices.Clone(req.GetUserIds())
	slices.Sort(want)
	want = slices.Compact(want)
	if slices.ContainsFunc(want, func(id string) bool { return !isUUID(id) }) {
		return nil, status.Error(codes.InvalidArgument, "user_ids")
	}
	out := &epochsv1.SaveEpochPreparersResponse{}
	err = c.s.command(ctx, p, req.GetIdempotencyKey(), "SaveEpochPreparers", out, func(tx pgx.Tx, now time.Time) error {
		if err := tx.QueryRow(ctx, `SELECT row_version FROM epoch_preparers_version FOR UPDATE`).Scan(&out.RowVersion); err != nil {
			return err
		}
		if out.RowVersion != req.GetRowVersion() {
			return catalog.ErrStale
		}
		before, err := preparers(ctx, tx, `u.user_id IN (SELECT user_id FROM epoch_preparers)`)
		if err != nil {
			return err
		}
		had := map[string]bool{}
		for _, x := range before {
			had[x.UserId] = true
		}
		var added, removed []string
		for _, id := range want {
			if !had[id] {
				added = append(added, id)
			}
		}
		for _, x := range before {
			if !slices.Contains(want, x.UserId) {
				removed = append(removed, x.UserId)
			}
		}
		team, err := preparers(ctx, tx, teamSQL+` AND u.user_id = ANY($3::uuid[])`, teamRoles, now, added)
		if err != nil {
			return err
		}
		if len(team) != len(added) {
			return status.Error(codes.InvalidArgument, "user_ids")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM epoch_preparers WHERE user_id = ANY($1::uuid[])`, removed); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO epoch_preparers (user_id, named_by, named_at) SELECT x, $2::uuid, $3 FROM unnest($1::uuid[]) x`, added, p.UserID, now); err != nil {
			return err
		}
		if out.Preparers, err = preparers(ctx, tx, `u.user_id IN (SELECT user_id FROM epoch_preparers)`); err != nil || len(added)+len(removed) == 0 {
			return err
		}
		if err := tx.QueryRow(ctx, `UPDATE epoch_preparers_version SET row_version = row_version + 1 RETURNING row_version`).Scan(&out.RowVersion); err != nil {
			return err
		}
		b := notify.NewBatch(p.UserID, now)
		for _, x := range []struct {
			kind string
			who  []string
		}{{KindPreparerNamed, added}, {KindPreparerRemoved, removed}} {
			for _, u := range x.who {
				if _, err := b.Add(ctx, tx, notify.Notice{Kind: x.kind, SubjectKind: notify.SubjectAccount, SubjectID: u}, u); err != nil {
					return err
				}
			}
		}
		if err := b.Close(ctx, tx); err != nil {
			return err
		}
		if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.SettingsChanged, SubjectKind: audit.KindSchool,
			SubjectID: audit.SchoolID, Field: PreparersAuditField, Before: namesOf(before), After: namesOf(out.Preparers)}); err != nil {
			return err
		}
		return copyChanged(ctx, tx, now, "")
	})
	if err != nil {
		return nil, c.s.done("naming who prepares the epochs", err)
	}
	return out, nil
}

func namesOf(list []*epochsv1.EpochPreparer) string {
	names := make([]string, len(list))
	for i, x := range list {
		names[i] = x.Name
	}
	return strings.Join(names, ", ")
}

// takenRows reads the children of the drafts ($1 offerings, $2 the day, $3 one student or "").
func takenRows(ctx context.Context, db querier, today time.Time, offeringIDs []string, student string) (map[string][]*epochsv1.TakenChild, error) {
	rows, err := db.Query(ctx, `
		SELECT t.offering_id::text, st.student_id::text, st.first_name || ' ' || st.last_name, coalesce(c.name, ''), t.state, coalesce(t.reason, ''),
		       coalesce(t.weekday, 0)::integer, coalesce(t.afternoon, false)
		FROM taken_along t JOIN students st ON st.student_id = t.student_id
		LEFT JOIN student_enrollments se ON se.student_id = st.student_id AND se.active_period @> $2::date LEFT JOIN classes c ON c.class_id = se.class_id
		WHERE t.offering_id = ANY($1::uuid[]) AND ($3 = '' OR t.student_id = NULLIF($3, '')::uuid)
		ORDER BY t.offering_id, st.last_name COLLATE "und-x-icu", st.first_name COLLATE "und-x-icu", st.student_id`,
		offeringIDs, today.Format(time.DateOnly), student)
	if err != nil {
		return nil, err
	}
	out := map[string][]*epochsv1.TakenChild{}
	_, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (struct{}, error) {
		var x epochsv1.TakenChild
		var offering, state, reason string
		err := r.Scan(&offering, &x.StudentId, &x.Name, &x.ClassName, &state, &reason, &x.Weekday, &x.Afternoon)
		x.State, x.Reason = takenStates[state], notTaken[reason]
		out[offering] = append(out[offering], &x)
		return struct{}{}, err
	})
	return out, err
}

var takenStates = map[string]epochsv1.TakenState{
	takenListed: epochsv1.TakenState_TAKEN_STATE_LISTED, takenRemoved: epochsv1.TakenState_TAKEN_STATE_REMOVED,
	takenDropped: epochsv1.TakenState_TAKEN_STATE_DROPPED, takenEnrolled: epochsv1.TakenState_TAKEN_STATE_ENROLLED,
}

var notTaken = map[string]epochsv1.NotTakenReason{
	notLeft: epochsv1.NotTakenReason_NOT_TAKEN_REASON_LEFT, notGrid: epochsv1.NotTakenReason_NOT_TAKEN_REASON_OTHER_GRID,
	notHalfDay: epochsv1.NotTakenReason_NOT_TAKEN_REASON_HALF_DAY, notGrade: epochsv1.NotTakenReason_NOT_TAKEN_REASON_GRADE,
	notClash: epochsv1.NotTakenReason_NOT_TAKEN_REASON_CLASH, notLevel: epochsv1.NotTakenReason_NOT_TAKEN_REASON_LEVEL,
	notSeries: epochsv1.NotTakenReason_NOT_TAKEN_REASON_SERIES, notConfirmed: epochsv1.NotTakenReason_NOT_TAKEN_REASON_PLAN_CONFIRMED,
}

// GetTakenAlong lists the children taken along with the offerings of an epoch, as far as the reader sees them.
func (c *EpochCopyService) GetTakenAlong(ctx context.Context, req *epochsv1.GetTakenAlongRequest) (*epochsv1.GetTakenAlongResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !isUUID(req.GetEpochId()) {
		return nil, status.Error(codes.InvalidArgument, "epoch_id")
	}
	db, now := c.s.pool, c.s.clock.Now()
	e, err := catalog.Find(ctx, db, req.GetEpochId())
	if errors.Is(err, catalog.ErrNotFound) {
		return nil, status.Error(codes.NotFound, "epoch")
	}
	if err != nil {
		return nil, c.s.done("finding the epoch", err)
	}
	all, err := seesAll(ctx, db, p)
	if err != nil {
		return nil, c.s.done("reading who prepares the epochs", err)
	}
	mine, err := coacheeIDs(ctx, db, now, p.UserID)
	if err != nil {
		return nil, c.s.done("listing the coachees", err)
	}
	own, err := people.OwnChildren(ctx, db, catalog.Day(now), p.UserID)
	if err != nil {
		return nil, c.s.done("listing her own children", err)
	}
	rows, err := db.Query(ctx, `
		SELECT o.offering_id::text, m.title || coalesce(' · ' || o.group_label, ''), coalesce(o.weekday, 0)::integer,
		       coalesce(to_char(coalesce(o.starts_at, fw.starts_at), 'HH24:MI'), ''), coalesce(to_char(coalesce(o.ends_at, lw.ends_at), 'HH24:MI'), ''),
		       coalesce((SELECT array_agg(u.first_name || ' ' || u.last_name ORDER BY t.lead DESC, u.last_name, u.first_name) FROM module_offering_teachers t
		                 JOIN users u ON u.user_id = t.user_id WHERE t.offering_id = o.offering_id), '{}'),
		       o.status <> 'DRAFT',
		       $2 OR EXISTS (SELECT 1 FROM module_offering_teachers t WHERE t.offering_id = o.offering_id AND t.user_id = $3::uuid)
		FROM module_offerings o JOIN modules m ON m.module_id = o.module_id
		LEFT JOIN time_windows fw ON fw.weekday = o.weekday AND fw.grid_id = o.grid_id AND fw.position = o.first_window
		LEFT JOIN time_windows lw ON lw.weekday = o.weekday AND lw.grid_id = o.grid_id AND lw.position = o.last_window
		WHERE o.epoch_id = $1::uuid AND (EXISTS (SELECT 1 FROM taken_along t WHERE t.offering_id = o.offering_id)
		                                 OR o.status = 'DRAFT' AND grid_copies_enrolments(o.grid_id))
		ORDER BY o.weekday NULLS LAST, coalesce(o.starts_at, fw.starts_at), m.title COLLATE "und-x-icu", o.group_label, o.offering_id`, e.ID, all, p.UserID)
	if err != nil {
		return nil, c.s.done("listing the offerings", err)
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*epochsv1.TakenOffering, error) {
		var x epochsv1.TakenOffering
		return &x, r.Scan(&x.OfferingId, &x.Title, &x.Weekday, &x.StartsAt, &x.EndsAt, &x.TeacherNames, &x.Released, &x.CanAdd)
	})
	if err != nil {
		return nil, c.s.done("listing the offerings", err)
	}
	ids := make([]string, len(list))
	for i, o := range list {
		ids[i] = o.OfferingId
	}
	children, err := takenRows(ctx, db, catalog.Day(now), ids, "")
	if err != nil {
		return nil, c.s.done("listing the children taken along", err)
	}
	out := &epochsv1.GetTakenAlongResponse{EpochNumber: int32(e.Number)}
	for _, o := range list {
		whole := o.CanAdd
		o.CanAdd = whole && !o.Released
		for _, x := range children[o.OfferingId] {
			if !own[x.StudentId] && (whole || slices.Contains(mine, x.StudentId)) {
				o.Children = append(o.Children, x)
			}
		}
		if o.CanAdd || len(o.Children) > 0 {
			out.Offerings = append(out.Offerings, o)
		}
	}
	return out, nil
}

// seesAll is whether the person sees the children of every offering: the school admin and the named persons.
func seesAll(ctx context.Context, db querier, p session.Principal) (bool, error) {
	if p.Roles.Has(authz.RoleSchoolAdmin) {
		return true, nil
	}
	return catalog.IsPreparer(ctx, db, p)
}

// ChangeTakenAlong takes a child out of a draft or adds one. Nobody is told: it is preparation.
func (c *EpochCopyService) ChangeTakenAlong(ctx context.Context, req *epochsv1.ChangeTakenAlongRequest) (*epochsv1.ChangeTakenAlongResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	offering, student := req.GetOfferingId(), req.GetStudentId()
	switch {
	case !isUUID(offering):
		return nil, status.Error(codes.InvalidArgument, "offering_id")
	case !isUUID(student):
		return nil, status.Error(codes.InvalidArgument, "student_id")
	}
	out := &epochsv1.ChangeTakenAlongResponse{}
	err = c.s.command(ctx, p, req.GetIdempotencyKey(), "ChangeTakenAlong", out, func(tx pgx.Tx, now time.Time) error {
		if err := lockTaken(ctx, tx, offering); err != nil {
			return err
		}
		var epochID, state string
		var teaches, level bool
		err := tx.QueryRow(ctx, `SELECT o.epoch_id::text, o.status, grid_copies_enrolments(o.grid_id),
			       EXISTS (SELECT 1 FROM module_offering_teachers t WHERE t.offering_id = o.offering_id AND t.user_id = $2::uuid)
			FROM module_offerings o WHERE o.offering_id = $1::uuid`, offering, p.UserID).Scan(&epochID, &state, &level, &teaches)
		if errors.Is(err, pgx.ErrNoRows) {
			return status.Error(codes.NotFound, "offering")
		}
		if err != nil {
			return err
		}
		all, err := seesAll(ctx, tx, p)
		if err != nil {
			return err
		}
		coach, err := asCoach(ctx, tx, now, student, p.UserID)
		if err != nil {
			return err
		}
		if !all && !teaches && !coach {
			return status.Error(codes.NotFound, "offering")
		}
		own, err := people.OwnChildren(ctx, tx, catalog.Day(now), p.UserID)
		if err != nil {
			return err
		}
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM students WHERE student_id = $1::uuid)`, student).Scan(&exists); err != nil {
			return err
		}
		if own[student] || !exists {
			return status.Error(codes.NotFound, "student")
		}
		if state != offerings.Draft {
			return status.Error(codes.FailedPrecondition, "released")
		}
		before, err := takenRows(ctx, tx, catalog.Day(now), []string{offering}, student)
		if err != nil {
			return err
		}
		listed := len(before[offering]) > 0 && before[offering][0].State == epochsv1.TakenState_TAKEN_STATE_LISTED
		switch {
		case req.GetTaken() && !level:
			return status.Error(codes.FailedPrecondition, "level_off")
		case !req.GetTaken() && len(before[offering]) == 0:
			return status.Error(codes.NotFound, "student")
		case req.GetTaken() == listed:
			out.Child = before[offering][0]
			return nil
		}
		to := takenRemoved
		if req.GetTaken() {
			to = takenListed
			check, err := c.s.newChecker(ctx, tx, now, epochID)
			if err != nil {
				return err
			}
			verdicts, err := check.check(ctx, offering, []string{student}, true)
			if err != nil {
				return err
			}
			if v := verdicts[student]; v.reason != "" {
				out.Child = &epochsv1.TakenChild{StudentId: student, State: epochsv1.TakenState_TAKEN_STATE_DROPPED, Reason: notTaken[v.reason],
					Weekday: int32(v.weekday), Afternoon: v.afternoon}
				return tx.QueryRow(ctx, `SELECT first_name || ' ' || last_name FROM students WHERE student_id = $1::uuid`, student).Scan(&out.Child.Name)
			}
		}
		if err := setTaken(ctx, tx, now, p.UserID, offering, student, to, verdict{}); err != nil {
			return err
		}
		after, err := takenRows(ctx, tx, catalog.Day(now), []string{offering}, student)
		if err != nil {
			return err
		}
		out.Child = after[offering][0]
		return copyChanged(ctx, tx, now, epochID)
	})
	if err != nil {
		return nil, c.s.done("changing the children taken along", err)
	}
	return out, nil
}
