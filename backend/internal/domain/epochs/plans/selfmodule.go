package plans

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// SelfModuleService (slice 2D.1; REQ-CUST-ACAD-010; UJ-02.S3, UJ-15.S21, S23, E10, UJ-16.E5; DATA-MODEL §4,
// "Self modules"; PROFILES §3, "Self modules: propose / decide"): the student, or a guardian for a child
// without a login, proposes a self module; the coach of the day or the school admin approves it or sends it
// back for a revision with a comment; the student revises and resubmits. Only an approved one counts in the
// plan: its weekly hours in the total, its window as occupied. The proposal tells the coach, each decision
// tells the student and her guardians (and the coach when the school admin decided), in the same
// transaction as the change.
type SelfModuleService struct {
	epochsv1.UnimplementedSelfModuleServiceServer
	s *Service
}

// NewSelfModuleService returns the service; it shares the planner's database, clock and command store.
func NewSelfModuleService(s *Service) *SelfModuleService { return &SelfModuleService{s: s} }

// The notices of a self module (subject the student, related the self module; Params.Before the title,
// After the epoch's number, Message the comment).
const (
	KindSelfProposed    = "epochs.self_module_proposed"
	KindSelfResubmitted = "epochs.self_module_resubmitted"
	KindSelfApproved    = "epochs.self_module_approved"
	KindSelfRevision    = "epochs.self_module_revision"
)

// The stored states of a self module (self_modules.state).
const (
	SelfProposed = "PROPOSED"
	SelfRevision = "REVISION_REQUESTED"
	SelfApproved = "APPROVED"
)

// The limits of a proposal.
const (
	MaxSelfTitle = 120
	MaxSelfText  = 2000
)

var selfStates = map[string]epochsv1.SelfModuleState{
	SelfProposed: epochsv1.SelfModuleState_SELF_MODULE_STATE_PROPOSED,
	SelfRevision: epochsv1.SelfModuleState_SELF_MODULE_STATE_REVISION_REQUESTED,
	SelfApproved: epochsv1.SelfModuleState_SELF_MODULE_STATE_APPROVED,
}

// selfWorkloads are the weekly hours a proposal may name, in tenths of a WS (board SelfModule).
var selfWorkloads = []int32{10, 15, 20, 30}

// selfColumns reads a self module with the real times of its window; $1 is the filter's value (see the callers).
const selfColumns = `
	SELECT sm.self_module_id::text, sm.student_id::text, sm.epoch_id::text, sm.title, sm.goals, sm.commitments,
	       (sm.workload_ws * 10)::integer, coalesce(sm.weekday, 0), coalesce(sm.window_position, 0), sm.state,
	       coalesce(to_char(tw.starts_at, 'HH24:MI'), ''), coalesce(to_char(tw.ends_at, 'HH24:MI'), ''), sm.submitted_at,
	       coalesce((SELECT u.first_name || ' ' || u.last_name FROM users u WHERE u.user_id = sm.decided_by), ''),
	       sm.decided_at, coalesce(sm.decision_comment, ''), coalesce(sart.label, ''), coalesce(sart.colour, 0)
	FROM self_modules sm
	LEFT JOIN time_windows tw ON tw.weekday = sm.weekday AND tw.grid_id = sm.grid_id AND tw.position = sm.window_position
	-- the first Art of the kind SELF in the student's grid (slice 2D.11)
	LEFT JOIN LATERAL (SELECT t.label, t.colour FROM offering_types t WHERE t.grid_id = sm.grid_id AND t.kind = 'SELF'
	                   ORDER BY t.position, t.type_id LIMIT 1) sart ON true`

func localDate(t time.Time) *commonv1.LocalDate {
	z := t.In(clock.Zurich)
	return &commonv1.LocalDate{Year: int32(z.Year()), Month: int32(z.Month()), Day: int32(z.Day())}
}

func scanSelf(r pgx.CollectableRow) (*epochsv1.SelfModule, error) {
	m := &epochsv1.SelfModule{Fields: &epochsv1.SelfModuleFields{}}
	var state string
	var submitted time.Time
	var decided *time.Time
	if err := r.Scan(&m.Id, &m.StudentId, &m.EpochId, &m.Fields.Title, &m.Fields.Goals, &m.Fields.Commitments, &m.Fields.WorkloadTenths,
		&m.Fields.Weekday, &m.Fields.Window, &state, &m.StartsAt, &m.EndsAt, &submitted, &m.DecidedByName, &decided, &m.DecisionComment, &m.TypeLabel, &m.TypeColour); err != nil {
		return nil, err
	}
	m.State = selfStates[state]
	m.SubmittedOn, m.SubmittedAt = localDate(submitted), submitted.In(clock.Zurich).Format("15:04")
	if decided != nil {
		m.DecidedOn, m.DecidedAt = localDate(*decided), decided.In(clock.Zurich).Format("15:04")
	}
	return m, nil
}

// selfModulesOf lists the self modules of the students in an epoch, the oldest first.
func selfModulesOf(ctx context.Context, db interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}, epoch string, students ...string) ([]*epochsv1.SelfModule, error) {
	rows, err := db.Query(ctx, selfColumns+` WHERE sm.student_id = ANY($1::uuid[]) AND sm.epoch_id = $2::uuid ORDER BY sm.created_at, sm.self_module_id`, students, epoch)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanSelf)
}

// selfModuleOf reads one self module; PERMISSION_DENIED for an ID that does not exist (the same answer as for a
// self module of someone the caller may not see).
func selfModuleOf(ctx context.Context, db interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}, id string) (*epochsv1.SelfModule, error) {
	rows, err := db.Query(ctx, selfColumns+` WHERE sm.self_module_id = $1::uuid`, id)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, scanSelf)
	if err != nil {
		return nil, err
	}
	if len(list) != 1 {
		return nil, status.Error(codes.PermissionDenied, "self_module")
	}
	return list[0], nil
}

// withSelfModules adds the self modules of the epoch to the plans of the students: every state is listed, an
// approved one counts its weekly hours in the total.
func withSelfModules(ctx context.Context, db interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}, plans map[string]*epochsv1.Plan, students []string, epoch string) error {
	list, err := selfModulesOf(ctx, db, epoch, students...)
	if err != nil {
		return err
	}
	for _, m := range list {
		plan := plans[m.StudentId]
		plan.SelfModules = append(plan.SelfModules, m)
		if m.State == epochsv1.SelfModuleState_SELF_MODULE_STATE_APPROVED {
			plan.TotalTenths += m.Fields.WorkloadTenths
			plan.ModuleCount++
		}
	}
	return nil
}

// selfBusy lists the approved self modules of the plan's student and epoch that hold a window, as choices
// with the real times of the window (they clash with a pick like any other choice, DATA-MODEL §4).
func selfBusy(ctx context.Context, db interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}, planID string) ([]choice, error) {
	rows, err := db.Query(ctx, `
		SELECT 'self:' || sm.self_module_id::text, sm.weekday, to_char(tw.starts_at, 'HH24:MI'), to_char(tw.ends_at, 'HH24:MI'), sm.title
		FROM epoch_plans pl JOIN self_modules sm ON sm.student_id = pl.student_id AND sm.epoch_id = pl.epoch_id
		JOIN time_windows tw ON tw.weekday = sm.weekday AND tw.grid_id = sm.grid_id AND tw.position = sm.window_position
		WHERE pl.plan_id = $1::uuid AND sm.state = 'APPROVED'`, planID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (c choice, err error) {
		c.status = Confirmed
		err = r.Scan(&c.id, &c.weekday, &c.starts, &c.ends, &c.title)
		c.offeringID = c.id
		return c, err
	})
}

// selfAsOffering is an approved self module with a window as the offering it clashes like: the title, the
// weekday and the real times.
func selfAsOffering(m *epochsv1.SelfModule) *epochsv1.Offering {
	return &epochsv1.Offering{Id: "self:" + m.Id, ModuleTitle: m.Fields.Title, StartsAt: m.StartsAt, EndsAt: m.EndsAt,
		Fields: &epochsv1.OfferingFields{Weekday: m.Fields.Weekday}}
}

// selfActor is the student a proposal or a revision is for and checks that the caller may make it: the
// student herself or a guardian with custody or academic view, by the rule of her level (enrolledByOf), the school admin, and
// her coach where only the coach enrols her (PROFILES §3); the secretary only reads. `at once` is staff who decide in the same step:
// the coach and the school admin for such a student.
func selfActor(ctx context.Context, db interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}, now time.Time, p session.Principal, requested string) (id string, staff, atOnce bool, err error) {
	id, canAct, staff, err := studentFor(ctx, db, now, p, requested)
	if err != nil {
		return "", false, false, err
	}
	if canAct && staff {
		if atOnce, err = decidesAlone(ctx, db, now, p, id); err != nil {
			return "", false, false, err
		}
	}
	if !canAct || staff && !atOnce && !p.Roles.Has(authz.RoleSchoolAdmin) {
		return "", false, false, status.Error(codes.PermissionDenied, "student")
	}
	return id, staff, atOnce, nil
}

// decidesAlone tells whether the caller decides the self modules of a student whom only the coach enrols.
func decidesAlone(ctx context.Context, db interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}, now time.Time, p session.Principal, student string) (bool, error) {
	coach, err := onlyCoach(ctx, db, now, student)
	if err != nil || !coach {
		return false, err
	}
	return decidesFor(ctx, db, now, p, student)
}

// checkSelfFields validates a proposal's fields (the title, the texts, the weekly hours) and returns them
// trimmed.
func checkSelfFields(f *epochsv1.SelfModuleFields) (title, goals, commitments string, err error) {
	title = strings.TrimSpace(f.GetTitle())
	if title == "" || utf8.RuneCountInString(title) > MaxSelfTitle {
		return "", "", "", status.Error(codes.InvalidArgument, "title")
	}
	goals, commitments = strings.TrimSpace(f.GetGoals()), strings.TrimSpace(f.GetCommitments())
	if utf8.RuneCountInString(goals) > MaxSelfText {
		return "", "", "", status.Error(codes.InvalidArgument, "goals")
	}
	if utf8.RuneCountInString(commitments) > MaxSelfText {
		return "", "", "", status.Error(codes.InvalidArgument, "commitments")
	}
	for _, w := range selfWorkloads {
		if w == f.GetWorkloadTenths() {
			return title, goals, commitments, nil
		}
	}
	return "", "", "", status.Error(codes.InvalidArgument, "workload")
}

// checkSelfWindow checks that the window a proposal names exists and is no fixed block; no window at all
// (*Ohne feste Zeit*) is weekday 0 and window 0. The grid and its windows are held until the commit (settings.HoldWindows).
func checkSelfWindow(ctx context.Context, tx pgx.Tx, f *epochsv1.SelfModuleFields, gridID string) error {
	if f.GetWeekday() == 0 && f.GetWindow() == 0 {
		return nil
	}
	if err := settings.HoldWindows(ctx, tx, gridID); err != nil {
		return err
	}
	var free bool
	err := tx.QueryRow(ctx, `SELECT kind <> 'FIXED' FROM time_windows WHERE grid_id = $3::uuid AND weekday = $1 AND position = $2`, f.GetWeekday(), f.GetWindow(), gridID).Scan(&free)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !free {
		return status.Error(codes.InvalidArgument, "window")
	}
	return err
}

// ProposeSelfModule proposes a self module for an epoch.
func (c *SelfModuleService) ProposeSelfModule(ctx context.Context, req *epochsv1.ProposeSelfModuleRequest) (*epochsv1.ProposeSelfModuleResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	title, goals, commitments, err := checkSelfFields(req.GetFields())
	if err != nil {
		return nil, err
	}
	out := &epochsv1.ProposeSelfModuleResponse{}
	err = c.s.command(ctx, p, req.GetIdempotencyKey(), "ProposeSelfModule", out, func(tx pgx.Tx, now time.Time) error {
		student, staff, atOnce, err := selfActor(ctx, tx, now, p, req.GetStudentId())
		if err != nil {
			return err
		}
		e, err := epochOf(ctx, tx, now, req.GetEpochId())
		if err != nil {
			return err
		}
		// A self module is part of the plan: the student and her guardians do not add one to a plan the coach
		// confirmed (slice 2D.6); the school admin proposes on her behalf. Like the other commands, the binding
		// plan answers before the epoch's end and the window.
		if !staff {
			if err := notBound(ctx, tx, `SELECT state FROM epoch_plans WHERE student_id = $1::uuid AND epoch_id = $2::uuid FOR UPDATE`, student, e.ID); err != nil {
				return err
			}
		}
		if e.StatusAt(now).State == catalog.Done {
			return status.Error(codes.FailedPrecondition, "epoch_over")
		}
		// The window is one of the student's grid; the self module keeps that grid (slice 2D.10).
		gridID, _, err := studentGrid(ctx, tx, student, e, now)
		if err != nil {
			return err
		}
		if err := checkSelfWindow(ctx, tx, req.GetFields(), gridID); err != nil {
			return err
		}
		f := req.GetFields()
		var id string
		if err := tx.QueryRow(ctx, `
			INSERT INTO self_modules (student_id, epoch_id, title, goals, commitments, workload_ws, weekday, window_position, state,
			                          proposed_by, submitted_at, created_at, updated_at, grid_id, decided_by, decided_at)
			VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6::numeric / 10, NULLIF($7, 0), NULLIF($8, 0), CASE WHEN $12 THEN 'APPROVED' ELSE 'PROPOSED' END,
			        $9::uuid, $10, $10, $10, $11::uuid, CASE WHEN $12 THEN $9::uuid END, CASE WHEN $12 THEN $10::timestamptz END)
			RETURNING self_module_id::text`,
			student, e.ID, title, goals, commitments, f.GetWorkloadTenths(), f.GetWeekday(), f.GetWindow(), p.UserID, now, gridID, atOnce).Scan(&id); err != nil {
			return err
		}
		actor, err := actorName(ctx, tx, p, staff)
		if err != nil {
			return err
		}
		kind := KindSelfProposed
		if atOnce {
			kind, actor = KindSelfApproved, ""
		}
		if err := c.tell(ctx, tx, p, now, student, id, kind, title, e.Number, actor, staff); err != nil {
			return err
		}
		out.SelfModule, err = selfModuleOf(ctx, tx, id)
		return err
	})
	if err != nil {
		return nil, c.s.done("proposing a self module", err)
	}
	return out, nil
}

// ownerOf reads the student of a self module without locking it; PERMISSION_DENIED for an ID that does not
// exist.
func ownerOf(ctx context.Context, tx pgx.Tx, id string) (student string, err error) {
	err = tx.QueryRow(ctx, `SELECT student_id::text FROM self_modules WHERE self_module_id = $1::uuid`, id).Scan(&student)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", status.Error(codes.PermissionDenied, "self_module")
	}
	return student, err
}

// locked reads the state, title and epoch's number of a self module under a row lock.
func locked(ctx context.Context, tx pgx.Tx, now time.Time, id string) (state, title string, epoch int, err error) {
	var epochID string
	if err = tx.QueryRow(ctx, `
		SELECT sm.state, sm.title, e.number, e.epoch_id::text FROM self_modules sm JOIN epochs e ON e.epoch_id = sm.epoch_id
		WHERE sm.self_module_id = $1::uuid FOR UPDATE OF sm`, id).Scan(&state, &title, &epoch, &epochID); err != nil {
		return "", "", 0, err
	}
	// Like a proposal, a revision and a decision take no epoch that is over.
	e, err := epochByID(ctx, tx, now, epochID)
	if err == nil && e.StatusAt(now).State == catalog.Done {
		err = status.Error(codes.FailedPrecondition, "epoch_over")
	}
	return state, title, epoch, err
}

// selfClashes lists the pending, requested and confirmed choices of the student's plan in the epoch and her other
// approved self modules that overlap the window of a self module in real time (touching ends do not overlap).
func selfClashes(ctx context.Context, db interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}, m *epochsv1.SelfModule) ([]*epochsv1.SelfClash, error) {
	if m.Fields.Weekday == 0 {
		return nil, nil
	}
	rows, err := db.Query(ctx, `
		SELECT mo.title || coalesce(' · ' || o.group_label, ''), o.weekday,
		       to_char(coalesce(o.starts_at, fw.starts_at), 'HH24:MI'), to_char(coalesce(o.ends_at, lw.ends_at), 'HH24:MI')
		FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
		JOIN module_offerings o ON o.offering_id = en.offering_id JOIN modules mo ON mo.module_id = o.module_id
		LEFT JOIN time_windows fw ON fw.weekday = o.weekday AND fw.grid_id = o.grid_id AND fw.position = o.first_window
		LEFT JOIN time_windows lw ON lw.weekday = o.weekday AND lw.grid_id = o.grid_id AND lw.position = o.last_window
		WHERE pl.student_id = $1::uuid AND pl.epoch_id = $2::uuid AND en.status IN ('PENDING', 'REQUESTED', 'CONFIRMED')
		  AND o.weekday = $3 AND coalesce(o.starts_at, fw.starts_at) < $5::time AND $4::time < coalesce(o.ends_at, lw.ends_at)
		UNION ALL
		-- another approved self module of the student in the epoch whose window overlaps
		SELECT o2.title, o2.weekday, to_char(w.starts_at, 'HH24:MI'), to_char(w.ends_at, 'HH24:MI')
		FROM self_modules o2 JOIN time_windows w ON w.weekday = o2.weekday AND w.grid_id = o2.grid_id AND w.position = o2.window_position
		WHERE o2.student_id = $1::uuid AND o2.epoch_id = $2::uuid AND o2.state = 'APPROVED' AND o2.self_module_id <> $6::uuid
		  AND o2.weekday = $3 AND w.starts_at < $5::time AND $4::time < w.ends_at
		ORDER BY 3, 1`, m.StudentId, m.EpochId, m.Fields.Weekday, m.StartsAt, m.EndsAt, m.Id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (*epochsv1.SelfClash, error) {
		var c epochsv1.SelfClash
		return &c, r.Scan(&c.Title, &c.Weekday, &c.StartsAt, &c.EndsAt)
	})
}

// ResubmitSelfModule changes a self module the coach sent back and resubmits it.
func (c *SelfModuleService) ResubmitSelfModule(ctx context.Context, req *epochsv1.ResubmitSelfModuleRequest) (*epochsv1.ResubmitSelfModuleResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !isUUID(req.GetId()) {
		return nil, status.Error(codes.InvalidArgument, "id")
	}
	title, goals, commitments, err := checkSelfFields(req.GetFields())
	if err != nil {
		return nil, err
	}
	out := &epochsv1.ResubmitSelfModuleResponse{}
	err = c.s.command(ctx, p, req.GetIdempotencyKey(), "ResubmitSelfModule", out, func(tx pgx.Tx, now time.Time) error {
		owner, err := ownerOf(ctx, tx, req.GetId())
		if err != nil {
			return err
		}
		student, staff, atOnce, err := selfActor(ctx, tx, now, p, owner)
		if err != nil {
			return err
		}
		// The plan first (the lock order of lock.go), then the self module; the binding plan answers before the
		// epoch's end and the window.
		if !staff {
			if err := notBound(ctx, tx, `
				SELECT pl.state FROM epoch_plans pl JOIN self_modules sm ON sm.student_id = pl.student_id AND sm.epoch_id = pl.epoch_id
				WHERE sm.self_module_id = $1::uuid FOR UPDATE OF pl`, req.GetId()); err != nil {
				return err
			}
		}
		state, _, epoch, err := locked(ctx, tx, now, req.GetId())
		if err != nil {
			return err
		}
		var gridID string
		if err := tx.QueryRow(ctx, `SELECT grid_id::text FROM self_modules WHERE self_module_id = $1::uuid`, req.GetId()).Scan(&gridID); err != nil {
			return err
		}
		if err := checkSelfWindow(ctx, tx, req.GetFields(), gridID); err != nil {
			return err
		}
		if state != SelfRevision {
			return status.Error(codes.FailedPrecondition, "not_revision")
		}
		f := req.GetFields()
		if _, err := tx.Exec(ctx, `
			UPDATE self_modules SET title = $2, goals = $3, commitments = $4, workload_ws = $5::numeric / 10, weekday = NULLIF($6, 0),
			       window_position = NULLIF($7, 0), state = CASE WHEN $9 THEN 'APPROVED' ELSE 'PROPOSED' END, submitted_at = $8,
			       decided_by = CASE WHEN $9 THEN $10::uuid END, decided_at = CASE WHEN $9 THEN $8::timestamptz END,
			       decision_comment = NULL, updated_at = $8, row_version = row_version + 1
			WHERE self_module_id = $1::uuid`, req.GetId(), title, goals, commitments, f.GetWorkloadTenths(), f.GetWeekday(), f.GetWindow(), now, atOnce, p.UserID); err != nil {
			return err
		}
		actor, err := actorName(ctx, tx, p, staff)
		if err != nil {
			return err
		}
		kind := KindSelfResubmitted
		if atOnce {
			kind, actor = KindSelfApproved, ""
		}
		if err := c.tell(ctx, tx, p, now, student, req.GetId(), kind, title, epoch, actor, staff); err != nil {
			return err
		}
		out.SelfModule, err = selfModuleOf(ctx, tx, req.GetId())
		return err
	})
	if err != nil {
		return nil, c.s.done("resubmitting a self module", err)
	}
	return out, nil
}

// DecideSelfModule approves a proposal or sends it back for a revision.
func (c *SelfModuleService) DecideSelfModule(ctx context.Context, req *epochsv1.DecideSelfModuleRequest) (*epochsv1.DecideSelfModuleResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !isUUID(req.GetId()) {
		return nil, status.Error(codes.InvalidArgument, "id")
	}
	comment := strings.TrimSpace(req.GetComment())
	if utf8.RuneCountInString(comment) > MaxReason || (!req.GetApprove() && comment == "") {
		return nil, status.Error(codes.InvalidArgument, "comment")
	}
	out := &epochsv1.DecideSelfModuleResponse{}
	err = c.s.command(ctx, p, req.GetIdempotencyKey(), "DecideSelfModule", out, func(tx pgx.Tx, now time.Time) error {
		student, err := ownerOf(ctx, tx, req.GetId())
		if err != nil {
			return err
		}
		ok, err := decidesFor(ctx, tx, now, p, student)
		if err != nil {
			return err
		}
		if !ok {
			return status.Error(codes.PermissionDenied, "self_module")
		}
		state, title, epoch, err := locked(ctx, tx, now, req.GetId())
		if err != nil {
			return err
		}
		if state != SelfProposed {
			return status.Error(codes.FailedPrecondition, "not_proposed")
		}
		next, kind := SelfRevision, KindSelfRevision
		if req.GetApprove() {
			next, kind = SelfApproved, KindSelfApproved
		}
		if _, err := tx.Exec(ctx, `
			UPDATE self_modules SET state = $2, decided_by = $3::uuid, decided_at = $4, decision_comment = NULLIF($5, ''), updated_at = $4,
			       row_version = row_version + 1
			WHERE self_module_id = $1::uuid`, req.GetId(), next, p.UserID, now, comment); err != nil {
			return err
		}
		if err := c.tell(ctx, tx, p, now, student, req.GetId(), kind, title, epoch, comment, true); err != nil {
			return err
		}
		if out.SelfModule, err = selfModuleOf(ctx, tx, req.GetId()); err != nil {
			return err
		}
		// An approved self module in a window other choices hold is the warning CLASH: said, never a block.
		if req.GetApprove() {
			out.ClashWith, err = selfClashes(ctx, tx, out.SelfModule)
		}
		return err
	})
	if err != nil {
		return nil, c.s.done("deciding a self module", err)
	}
	return out, nil
}

// actorName is the name of the staff member who proposed or revised on a student's behalf, "" for the student
// or a guardian: the notice then names who made the change (AGENTS §5).
func actorName(ctx context.Context, tx pgx.Tx, p session.Principal, staff bool) (string, error) {
	if !staff {
		return "", nil
	}
	var name string
	err := tx.QueryRow(ctx, `SELECT first_name || ' ' || last_name FROM users WHERE user_id = $1::uuid`, p.UserID).Scan(&name)
	return name, err
}

// tell writes the notice of a change to a self module and sends the live event: a proposal or a revision
// tells the coach, and the whole circle when staff made it on the student's behalf; a decision tells the student's circle (herself, her guardians with custody or academic view,
// her coach), never the actor. The office and the whole circle follow live.
func (c *SelfModuleService) tell(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, student, id, kind, title string,
	epoch int, comment string, circleToo bool) error {
	coach, err := coachOf(ctx, tx, student, now)
	if err != nil {
		return err
	}
	circle, err := catalog.CircleOf(ctx, tx, catalog.Day(now), student)
	if err != nil {
		return err
	}
	to := circle
	if !circleToo {
		to = nil
		if coach != "" {
			to = []string{coach}
			// The coach's deputy of the day decides it as well (slice 2D.19).
			deputy, err := deputyOf(ctx, tx, now, coach, student)
			if err != nil {
				return err
			}
			if deputy != "" {
				to = append(to, deputy)
			}
		}
	}
	n := notify.Notice{Kind: kind, SubjectKind: notify.SubjectStudent, SubjectID: student, RelatedID: id,
		Params: notify.Params{Before: title, After: strconv.Itoa(epoch), Message: comment}}
	b := notify.NewBatch(p.UserID, now)
	// While only the coach enrols her, the family hears of the plan when the coach confirms it, not of each part.
	if to, err = c.s.hearing(ctx, tx, now, student, id, to); err != nil {
		return err
	}
	if len(to) > 0 {
		if _, err := b.Add(ctx, tx, n, to...); err != nil {
			return err
		}
	}
	if err := b.Close(ctx, tx); err != nil {
		return err
	}
	scopes := []string{events.ScopeOffice}
	for _, u := range append(circle, coach) {
		if sc := events.UserScope(u); u != "" && !contains(scopes, sc) {
			scopes = append(scopes, sc)
		}
	}
	return planChanged(ctx, tx, now, scopes, student)
}

// GetSelfModule reads one self module with the figures of the plan.
func (c *SelfModuleService) GetSelfModule(ctx context.Context, req *epochsv1.GetSelfModuleRequest) (*epochsv1.GetSelfModuleResponse, error) {
	s := c.s
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !isUUID(req.GetId()) {
		return nil, status.Error(codes.InvalidArgument, "id")
	}
	now := s.clock.Now()
	m, err := selfModuleOf(ctx, s.pool, req.GetId())
	if err != nil {
		return nil, s.done("reading the self module", err)
	}
	// Whoever may read the student's plan reads her self module: herself, her guardians, her coach, the office.
	e, err := epochByID(ctx, s.pool, now, m.EpochId)
	if err != nil {
		return nil, s.done("finding the epoch", err)
	}
	_, canAct, staff, err := studentFor(ctx, s.pool, now, p, m.StudentId)
	if status.Code(err) == codes.PermissionDenied {
		// In the summer her coach at the end of the school year records the completion here (slice 2F.10).
		var ok bool
		if ok, err = summerCoach(ctx, s.pool, now, p, m.StudentId); err == nil && !ok {
			err = status.Error(codes.PermissionDenied, "student")
		}
		canAct, staff = false, true
	}
	if err != nil {
		return nil, s.done("finding the student", err)
	}
	out := &epochsv1.GetSelfModuleResponse{SelfModule: m, Epoch: catalog.EpochProto(e, now),
		CanAct: canAct && (!staff || p.Roles.Has(authz.RoleSchoolAdmin))}
	if canAct && staff && !out.CanAct {
		if out.CanAct, err = decidesAlone(ctx, s.pool, now, p, m.StudentId); err != nil {
			return nil, s.done("reading who enrols", err)
		}
	}
	if err := s.pool.QueryRow(ctx, `
		SELECT st.first_name || ' ' || st.last_name, st.first_name, coalesce((
		    SELECT c.name FROM student_enrollments se JOIN classes c ON c.class_id = se.class_id
		    WHERE se.student_id = st.student_id ORDER BY (se.active_period @> $2::date) DESC, lower(se.active_period) DESC LIMIT 1), '')
		FROM students st WHERE st.student_id = $1::uuid`, m.StudentId, catalog.Day(now).Format(time.DateOnly)).
		Scan(&out.StudentName, &out.FirstName, &out.ClassName); err != nil {
		return nil, s.done("reading the student", err)
	}
	if out.CoachName, err = coachNameOf(ctx, s.pool, m.StudentId, now); err != nil {
		return nil, s.done("reading the coach", err)
	}
	plan, err := planOf(ctx, s.pool, now, m.StudentId, m.EpochId)
	if err != nil {
		return nil, s.done("reading the plan", err)
	}
	out.TotalTenths, out.TargetMinTenths, out.TargetMaxTenths = plan.TotalTenths, plan.TargetMinTenths, plan.TargetMaxTenths
	_, lowest, err := bandsOf(ctx, s.pool, now, m.StudentId, m.EpochId)
	if err != nil {
		return nil, s.done("reading the bands", err)
	}
	out.MinimumTenths = minimumOf(plan, lowest)
	if out.CanDecide, err = decidesFor(ctx, s.pool, now, p, m.StudentId); err != nil {
		return nil, s.done("reading the right to decide", err)
	}
	if out.ClashWith, err = selfClashes(ctx, s.pool, m); err != nil {
		return nil, s.done("reading the clashes", err)
	}
	return out, nil
}

// summerCoach tells whether the caller is the student's coach (or that coach's deputy of today), in the summer the one at the end of the school
// year that ended (catalog.SchoolDay).
func summerCoach(ctx context.Context, db catalog.DB, now time.Time, p session.Principal, student string) (bool, error) {
	if !p.Roles.Has(authz.RoleTeacher) {
		return false, nil
	}
	day, err := catalog.SchoolDay(ctx, db, catalog.Day(now))
	if err != nil {
		return false, err
	}
	return asCoachAt(ctx, db, day, now, student, p.UserID)
}

// pendingSelfModules lists the proposals the caller may decide in the epochs: those of her coachees, for the
// school admin all.
func pendingSelfModules(ctx context.Context, db catalog.DB, p session.Principal, now time.Time, epochs []catalog.Epoch) ([]*epochsv1.PendingSelfModule, error) {
	ids := make([]string, len(epochs))
	for i, e := range epochs {
		ids[i] = e.ID
	}
	coachees, err := coacheeIDs(ctx, db, now, p.UserID)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, selfColumns+`
		JOIN students st ON st.student_id = sm.student_id
		LEFT JOIN student_enrollments se ON se.student_id = st.student_id AND se.active_period @> $2::date
		LEFT JOIN classes c ON c.class_id = se.class_id
		WHERE sm.state = 'PROPOSED' AND sm.epoch_id = ANY($1::uuid[])
		  AND ($3 OR st.student_id = ANY($4::uuid[]))
		ORDER BY sm.submitted_at, sm.self_module_id`, ids, catalog.Day(now).Format(time.DateOnly), p.Roles.Has(authz.RoleSchoolAdmin), coachees)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, scanSelf)
	if err != nil {
		return nil, err
	}
	out := make([]*epochsv1.PendingSelfModule, 0, len(list))
	for _, m := range list {
		x := &epochsv1.PendingSelfModule{SelfModule: m}
		if err := db.QueryRow(ctx, `
			SELECT st.first_name || ' ' || st.last_name, coalesce((SELECT c.name FROM student_enrollments se JOIN classes c ON c.class_id = se.class_id
			       WHERE se.student_id = st.student_id AND se.active_period @> $2::date LIMIT 1), ''),
			       `+deputyForSQL("$1::uuid", catalog.CoachSQL("$1::uuid", "$2::date"), "$3::uuid", "$2::date")+`
			FROM students st WHERE st.student_id = $1::uuid`, m.StudentId, catalog.Day(now).Format(time.DateOnly), p.UserID).Scan(&x.StudentName, &x.ClassName, &x.DeputyFor); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, nil
}

// SelfRenderers are the texts of the four notices of a self module in the notification list: about a student,
// listed only while the reader may see her. The family reads the child's first name and opens the self module
// in the plan, the coach and the office on the coach screen.
func SelfRenderers() map[string]notify.Renderer {
	staff := map[i18n.Key]i18n.Key{i18n.NoticeSelfProposed: i18n.NoticeSelfProposedStaff, i18n.NoticeSelfResubmitted: i18n.NoticeSelfResubmittedStaff}
	text := func(key i18n.Key) notify.Renderer {
		return notify.Renderer{AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			t := notify.Text{Topic: i18n.T(l, i18n.NoticeTopicSelfModule, nil), Link: "/plan/self-module/" + v.RelatedID}
			if v.Student == nil {
				return t
			}
			name := v.Student.Name()
			if v.Student.Sight.Own || v.Student.Sight.Guardian {
				name = v.Student.FirstName
			} else {
				t.Link = "/coachees/self-modules/" + v.RelatedID
			}
			note := ""
			if v.Params.Message != "" {
				note = " «" + v.Params.Message + "»"
			}
			// A proposal or resubmission by staff carries the staff member's name instead of a comment. The key
			// is this notice's own: the renderer is shared by every list that is read at the same time.
			k := key
			if staff[k] != "" && v.Params.Message != "" {
				k, note = staff[k], ""
			}
			t.What = i18n.T(l, k, map[string]string{"student": name, "module": v.Params.Before, "note": note, "actor": v.Params.Message})
			return t
		}}
	}
	return map[string]notify.Renderer{
		KindSelfProposed:    text(i18n.NoticeSelfProposed),
		KindSelfResubmitted: text(i18n.NoticeSelfResubmitted),
		KindSelfApproved:    text(i18n.NoticeSelfApproved),
		KindSelfRevision:    text(i18n.NoticeSelfRevision),
	}
}
