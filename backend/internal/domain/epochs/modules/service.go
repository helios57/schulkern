// Package modules serves schulkern.epochs.v1.ModuleService, the module catalog of the epochs feature
// (slice 2A.2; REQ-CUST-ACAD-007, REQ-CUST-ACAD-012; UJ-14.S1, S14, E1, E6, E21; DATA-MODEL §4) with
// the texts of *Mehr zum Modul* (slice 2A.6, UJ-14.E10: at most 15 learning goals). A
// teacher creates and edits her own modules, the school admin every one (PROFILES §3, "Epochs:
// catalog and offerings"); every teacher, the secretary and the school admin read the whole catalog.
// The code is generated once from the subject's prefix (MOD without a subject) and the next running
// number of that prefix, and never changes or is given again. Nobody is told of a new module: no
// student sees a module before one of its offerings is released (slice 2A.4).
package modules

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The limits of a module's fields (migration 0101).
const (
	MaxTitle       = 120
	MaxDescription = 4000
	// MaxText is the longest completion criteria and additional information (migration 0104).
	MaxText = 2000
	// MaxGoals and MaxGoal bound the learning goals: at most 15 lines of at most 200 characters.
	MaxGoals = 15
	MaxGoal  = 200
	// NoSubjectPrefix is the code prefix of a module without a subject (*ohne Fach*).
	NoSubjectPrefix = "MOD"
	// maxWorkload is the highest workload in tenths of a WS (numeric(3,1)).
	maxWorkload = 995
)

// Kinds maps the proto kinds to the stored ones (modules.kind).
var Kinds = map[epochsv1.ModuleKind]string{
	epochsv1.ModuleKind_MODULE_KIND_GUIDED:       "GUIDED",
	epochsv1.ModuleKind_MODULE_KIND_GUIDED_TASKS: "GUIDED_TASKS",
	epochsv1.ModuleKind_MODULE_KIND_TASKS:        "TASKS",
	epochsv1.ModuleKind_MODULE_KIND_SELF:         "SELF",
	epochsv1.ModuleKind_MODULE_KIND_STUDY_TIME:   "STUDY_TIME",
}

// KindOf is the proto kind of a stored one (UNSPECIFIED for none).
func KindOf(stored string) epochsv1.ModuleKind { return kindOf(stored) }

func kindOf(stored string) epochsv1.ModuleKind {
	for k, s := range Kinds {
		if s == stored {
			return k
		}
	}
	return epochsv1.ModuleKind_MODULE_KIND_UNSPECIFIED
}

// Fields are a module's fields as its author enters them.
type Fields struct {
	Title       string
	SubjectID   string // "" for *ohne Fach*
	Kind        epochsv1.ModuleKind
	Workload    int // tenths of a WS; 0 for STUDY_TIME
	Description string
	// The texts of *Mehr zum Modul* (slice 2A.6), all optional.
	CompletionCriteria string
	LearningGoals      []string
	AdditionalInfo     string
	// Code is the code the form shows (UpdateModule only): it must be the module's own.
	Code string
}

// clean trims the fields and checks them; the error is INVALID_ARGUMENT naming the first wrong field.
func clean(f Fields) (Fields, error) {
	f.Title, f.Description, f.SubjectID = strings.TrimSpace(f.Title), strings.TrimSpace(f.Description), strings.TrimSpace(f.SubjectID)
	f.CompletionCriteria, f.AdditionalInfo = strings.TrimSpace(f.CompletionCriteria), strings.TrimSpace(f.AdditionalInfo)
	goals := make([]string, 0, len(f.LearningGoals))
	for _, g := range f.LearningGoals {
		if g = strings.TrimSpace(g); g != "" {
			goals = append(goals, g)
		}
	}
	f.LearningGoals = goals
	switch {
	case f.Title == "" || utf8.RuneCountInString(f.Title) > MaxTitle:
		return f, status.Error(codes.InvalidArgument, "title")
	case f.Description == "" || utf8.RuneCountInString(f.Description) > MaxDescription:
		return f, status.Error(codes.InvalidArgument, "description")
	case Kinds[f.Kind] == "":
		return f, status.Error(codes.InvalidArgument, "kind")
	case f.SubjectID != "" && !isUUID(f.SubjectID):
		return f, status.Error(codes.InvalidArgument, "subject")
	case utf8.RuneCountInString(f.CompletionCriteria) > MaxText:
		return f, status.Error(codes.InvalidArgument, "completion_criteria")
	case utf8.RuneCountInString(f.AdditionalInfo) > MaxText:
		return f, status.Error(codes.InvalidArgument, "additional_info")
	case len(f.LearningGoals) > MaxGoals || slices.ContainsFunc(f.LearningGoals, func(g string) bool { return utf8.RuneCountInString(g) > MaxGoal }):
		return f, status.Error(codes.InvalidArgument, "learning_goals")
	}
	if f.Kind == epochsv1.ModuleKind_MODULE_KIND_STUDY_TIME {
		if f.Workload != 0 {
			return f, status.Error(codes.InvalidArgument, "workload")
		}
	} else if f.Workload < 5 || f.Workload > maxWorkload || f.Workload%5 != 0 {
		return f, status.Error(codes.InvalidArgument, "workload")
	}
	return f, nil
}

// workload is the stored value of a workload in tenths: NULL for none.
func workload(tenths int) any {
	if tenths == 0 {
		return nil
	}
	return fmt.Sprintf("%d.%d", tenths/10, tenths%10)
}

// Create adds a module of the owner with a new code: the subject's prefix (MOD without one) and the
// next running number of that prefix. f must be clean (the service checks it; the seed is).
func Create(ctx context.Context, tx pgx.Tx, now time.Time, ownerID string, f Fields) (string, error) {
	f, err := clean(f)
	if err != nil {
		return "", err
	}
	prefix := NoSubjectPrefix
	if f.SubjectID != "" {
		err := tx.QueryRow(ctx, `SELECT prefix FROM subjects WHERE subject_id = $1::uuid`, f.SubjectID).Scan(&prefix)
		if errors.Is(err, pgx.ErrNoRows) {
			return "", status.Error(codes.InvalidArgument, "subject")
		}
		if err != nil {
			return "", err
		}
	}
	var number int
	if err := tx.QueryRow(ctx, `
		INSERT INTO module_code_numbers (prefix, last_number) VALUES ($1, 1)
		ON CONFLICT (prefix) DO UPDATE SET last_number = module_code_numbers.last_number + 1
		RETURNING last_number`, prefix).Scan(&number); err != nil {
		return "", err
	}
	var id string
	err = tx.QueryRow(ctx, `
		INSERT INTO modules (code, title, subject_id, kind, workload_ws, description, owner_user_id, created_at, updated_at,
		                     completion_criteria, learning_goals, additional_info)
		VALUES ($1, $2, NULLIF($3, '')::uuid, $4, $5::numeric, $6, $7::uuid, $8, $8, $9, $10, $11)
		RETURNING module_id::text`,
		fmt.Sprintf("%s-%03d", prefix, number), f.Title, f.SubjectID, Kinds[f.Kind], workload(f.Workload), f.Description, ownerID, now,
		f.CompletionCriteria, f.LearningGoals, f.AdditionalInfo).Scan(&id)
	return id, err
}

// Service implements ModuleService.
type Service struct {
	epochsv1.UnimplementedModuleServiceServer
	pool  *pgxpool.Pool
	clock clock.Clock
	log   *slog.Logger
}

// NewService returns the service.
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger) *Service {
	return &Service{pool: pool, clock: c, log: log}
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
	s.log.Error("modules: "+what+" failed", "class", "database")
	return status.Error(codes.Internal, "internal")
}

// Querier reads in a transaction or the pool.
type Querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

const selectModules = `
	SELECT m.module_id::text, m.code, m.title, coalesce(m.subject_id::text, ''), coalesce(s.name, ''), m.kind,
	       coalesce((m.workload_ws * 10)::integer, 0), m.description, coalesce(u.first_name || ' ' || u.last_name, ''),
	       coalesce(m.owner_user_id::text, ''),
	       (SELECT count(DISTINCT o.epoch_id) FROM module_offerings o WHERE o.module_id = m.module_id AND o.status = 'RELEASED')::integer,
	       m.completion_criteria, m.learning_goals, m.additional_info, m.archived_at IS NOT NULL,
	       EXISTS (SELECT 1 FROM module_offerings o WHERE o.module_id = m.module_id AND o.released_at IS NOT NULL),
	       coalesce(s.colour, 0)
	FROM modules m
	LEFT JOIN subjects s ON s.subject_id = m.subject_id
	LEFT JOIN users u ON u.user_id = m.owner_user_id`

// list reads the modules a condition selects, by title, as the caller sees them.
func list(ctx context.Context, db Querier, p session.Principal, where string, args ...any) ([]*epochsv1.Module, error) {
	rows, err := db.Query(ctx, selectModules+` `+where+` ORDER BY lower(m.title), m.code`, args...)
	if err != nil {
		return nil, err
	}
	mods, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*epochsv1.Module, error) {
		var m epochsv1.Module
		var kind, owner string
		var tenths int32
		if err := row.Scan(&m.Id, &m.Code, &m.Title, &m.SubjectId, &m.SubjectName, &kind, &tenths, &m.Description, &m.OwnerName, &owner, &m.TimesOffered,
			&m.CompletionCriteria, &m.LearningGoals, &m.AdditionalInfo, &m.Archived, &m.EverOffered, &m.SubjectColour); err != nil {
			return nil, err
		}
		m.Kind, m.WorkloadTenths, m.OwnerUserId = kindOf(kind), tenths, owner
		m.Editable = mayEdit(p, owner)
		return &m, nil
	})
	if err != nil {
		return nil, err
	}
	return mods, loadRules(ctx, db, mods)
}

// mayEdit: the author edits her own module, the school admin every one (PROFILES §3).
func mayEdit(p session.Principal, owner string) bool {
	return owner == p.UserID || p.Roles.Has(authz.RoleSchoolAdmin)
}

// ListMyModules returns the caller's own modules in use (archived = true: the archived ones): the modules she
// owns and those with an offering she teaches that is not cancelled.
func (s *Service) ListMyModules(ctx context.Context, req *epochsv1.ListMyModulesRequest) (*epochsv1.ListMyModulesResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	mods, err := list(ctx, s.pool, p, `WHERE (m.owner_user_id = $1::uuid OR EXISTS (SELECT 1 FROM module_offerings o JOIN module_offering_teachers t ON t.offering_id = o.offering_id
		WHERE o.module_id = m.module_id AND o.status <> 'CANCELLED' AND t.user_id = $1::uuid)) AND (m.archived_at IS NOT NULL) = $2`, p.UserID, req.GetArchived())
	if err != nil {
		return nil, s.done("listing the own modules", err)
	}
	return &epochsv1.ListMyModulesResponse{Modules: mods}, nil
}

// ListAllModules returns every module of the school in use (archived = true: the archived ones).
func (s *Service) ListAllModules(ctx context.Context, req *epochsv1.ListAllModulesRequest) (*epochsv1.ListAllModulesResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	// A teacher and the school admin see the modules with an offering on the grids of their level and site, and their own
	// (slice 2E.8, REQ-CUST-ACAD-049).
	scope, has, err := catalog.ScopeOf(ctx, s.pool, p, catalog.Day(s.clock.Now()))
	if err != nil {
		return nil, s.done("reading the catalog scope", err)
	}
	where, args := `WHERE (m.archived_at IS NOT NULL) = $1`, []any{req.GetArchived()}
	var grids []string
	if req.GetApplyScope() {
		if grids, err = catalog.ScopeGrids(ctx, s.pool, scope); err != nil {
			return nil, s.done("reading the grids of the catalog scope", err)
		}
	}
	if has && grids != nil {
		// Her own modules stay: the ones she wrote and the ones she teaches (as in Meine Module); the others count by an offering
		// of the school year that holds today that is not cancelled.
		where += ` AND (m.owner_user_id = $2::uuid
			OR EXISTS (SELECT 1 FROM module_offerings o JOIN module_offering_teachers t ON t.offering_id = o.offering_id
			           WHERE o.module_id = m.module_id AND o.status <> 'CANCELLED' AND t.user_id = $2::uuid)
			OR EXISTS (SELECT 1 FROM module_offerings o JOIN epochs e ON e.epoch_id = o.epoch_id
			           JOIN academic_years y ON y.academic_year_id = e.academic_year_id
			           WHERE o.module_id = m.module_id AND o.status <> 'CANCELLED' AND o.grid_id = ANY($3::uuid[])
			             AND y.period @> $4::date))`
		args = append(args, p.UserID, grids, catalog.Day(s.clock.Now()).Format(time.DateOnly))
	}
	mods, err := list(ctx, s.pool, p, where, args...)
	if err != nil {
		return nil, s.done("listing the modules", err)
	}
	out := &epochsv1.ListAllModulesResponse{Modules: mods}
	if has {
		out.Scope = scope.Proto()
	}
	rows, err := s.pool.Query(ctx, `
		SELECT o.offering_id::text, o.module_id::text, e.number::integer, coalesce(o.group_label, ''),
		       coalesce(o.weekday, 0), coalesce(to_char(o.starts_at, 'HH24:MI'), to_char(fw.starts_at, 'HH24:MI'), '')
		FROM module_offerings o JOIN epochs e ON e.epoch_id = o.epoch_id JOIN academic_years y ON y.academic_year_id = e.academic_year_id
		LEFT JOIN time_windows fw ON fw.weekday = o.weekday AND fw.grid_id = o.grid_id AND fw.position = o.first_window
		WHERE o.status = 'RELEASED' AND o.personal_for_student_id IS NULL AND y.period @> $1::date
		ORDER BY e.number, o.group_label NULLS FIRST, o.offering_id`, catalog.Day(s.clock.Now()).Format(time.DateOnly))
	if err != nil {
		return nil, s.done("listing the offerings", err)
	}
	if out.Offerings, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (*epochsv1.OfferingLink, error) {
		var x epochsv1.OfferingLink
		return &x, r.Scan(&x.OfferingId, &x.ModuleId, &x.EpochNumber, &x.GroupLabel, &x.Weekday, &x.StartsAt)
	}); err != nil {
		return nil, s.done("listing the offerings", err)
	}
	return out, nil
}

// one reads a module; NOT_FOUND for none.
func one(ctx context.Context, db Querier, p session.Principal, id string) (*epochsv1.Module, error) {
	if !isUUID(id) {
		return nil, status.Error(codes.InvalidArgument, "module_id")
	}
	mods, err := list(ctx, db, p, `WHERE m.module_id = $1::uuid`, id)
	if err != nil {
		return nil, err
	}
	if len(mods) == 0 {
		return nil, status.Error(codes.NotFound, "module")
	}
	return mods[0], nil
}

// GetModule returns one module.
func (s *Service) GetModule(ctx context.Context, req *epochsv1.GetModuleRequest) (*epochsv1.GetModuleResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	m, err := one(ctx, s.pool, p, req.GetModuleId())
	if err != nil {
		return nil, s.done("reading a module", err)
	}
	return &epochsv1.GetModuleResponse{Module: m}, nil
}

func fieldsOf(f *epochsv1.ModuleFields) Fields {
	return Fields{Title: f.GetTitle(), SubjectID: f.GetSubjectId(), Kind: f.GetKind(), Workload: int(f.GetWorkloadTenths()), Description: f.GetDescription(),
		CompletionCriteria: f.GetCompletionCriteria(), LearningGoals: f.GetLearningGoals(), AdditionalInfo: f.GetAdditionalInfo(), Code: f.GetCode()}
}

// command runs a change once per idempotency key (PROTO-CONTRACTS §4): the answer is stored in
// processed_commands in the change's own transaction, so a repeated request gets the first answer.
func (s *Service) command(ctx context.Context, p session.Principal, key, method string, out proto.Message,
	do func(tx pgx.Tx, now time.Time) error) error {
	if !isUUID(key) {
		return status.Error(codes.InvalidArgument, "idempotency_key")
	}
	now := s.clock.Now()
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

// CreateModule creates a module of the caller.
func (s *Service) CreateModule(ctx context.Context, req *epochsv1.CreateModuleRequest) (*epochsv1.CreateModuleResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	f, err := clean(fieldsOf(req.GetFields()))
	if err != nil {
		return nil, err
	}
	out := &epochsv1.CreateModuleResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "CreateModule", out, func(tx pgx.Tx, now time.Time) error {
		id, err := Create(ctx, tx, now, p.UserID, f)
		if err != nil {
			return err
		}
		out.Module, err = one(ctx, tx, p, id)
		return err
	})
	if err != nil {
		return nil, s.done("creating a module", err)
	}
	return out, nil
}

// UpdateModule changes a module's fields; its code stays.
func (s *Service) UpdateModule(ctx context.Context, req *epochsv1.UpdateModuleRequest) (*epochsv1.UpdateModuleResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !isUUID(req.GetModuleId()) {
		return nil, status.Error(codes.InvalidArgument, "module_id")
	}
	f, err := clean(fieldsOf(req.GetFields()))
	if err != nil {
		return nil, err
	}
	out := &epochsv1.UpdateModuleResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "UpdateModule", out, func(tx pgx.Tx, now time.Time) error {
		var owner, code string
		err := tx.QueryRow(ctx, `SELECT coalesce(owner_user_id::text, ''), code FROM modules WHERE module_id = $1::uuid FOR UPDATE`, req.GetModuleId()).Scan(&owner, &code)
		if errors.Is(err, pgx.ErrNoRows) {
			return status.Error(codes.NotFound, "module")
		}
		if err != nil {
			return err
		}
		if !mayEdit(p, owner) {
			return status.Error(codes.PermissionDenied, "not_owner")
		}
		if f.Code != "" && f.Code != code {
			return status.Error(codes.InvalidArgument, "code")
		}
		if f.SubjectID != "" {
			var exists bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM subjects WHERE subject_id = $1::uuid)`, f.SubjectID).Scan(&exists); err != nil {
				return err
			}
			if !exists {
				return status.Error(codes.InvalidArgument, "subject")
			}
		}
		if _, err := tx.Exec(ctx, `
			UPDATE modules SET title = $2, subject_id = NULLIF($3, '')::uuid, kind = $4, workload_ws = $5::numeric,
			       description = $6, updated_at = $7, row_version = row_version + 1,
			       completion_criteria = $8, learning_goals = $9, additional_info = $10
			WHERE module_id = $1::uuid`,
			req.GetModuleId(), f.Title, f.SubjectID, Kinds[f.Kind], workload(f.Workload), f.Description, now,
			f.CompletionCriteria, f.LearningGoals, f.AdditionalInfo); err != nil {
			return err
		}
		// An Art belongs to a kind: a changed kind leaves the offerings without a chosen Art (slice 2D.11).
		if _, err := tx.Exec(ctx, `
			UPDATE module_offerings SET type_id = NULL
			WHERE module_id = $1::uuid AND type_id IN (SELECT type_id FROM offering_types WHERE kind <> $2)`,
			req.GetModuleId(), Kinds[f.Kind]); err != nil {
			return err
		}
		if err := touchOfferings(ctx, tx, now, req.GetModuleId()); err != nil {
			return err
		}
		out.Module, err = one(ctx, tx, p, req.GetModuleId())
		return err
	})
	if err != nil {
		return nil, s.done("changing a module", err)
	}
	return out, nil
}

// offeringEvent is the live event of an offering (offerings.EventType; the package cannot be imported
// here).
const offeringEvent = "schulkern.epochs.v1.OfferingChanged"

// touchOfferings tells the screens that show a released offering of the module that its texts or rules
// changed: the offering page of a student shows them (slice 2B.3; UJ-14.S2, S20). It tells nobody, only
// the live event (IDs) goes out.
func touchOfferings(ctx context.Context, tx pgx.Tx, now time.Time, moduleID string) error {
	rows, err := tx.Query(ctx, `
		UPDATE module_offerings SET row_version = row_version + 1
		WHERE module_id = $1::uuid AND status = 'RELEASED' RETURNING offering_id::text, epoch_id::text, row_version, coalesce(personal_for_student_id::text, '')`, moduleID)
	if err != nil {
		return err
	}
	type touched struct {
		offering, epoch, personal string
		version                   int64
	}
	all, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (t touched, err error) {
		return t, r.Scan(&t.offering, &t.epoch, &t.version, &t.personal)
	})
	if err != nil {
		return err
	}
	for _, t := range all {
		// A message of three strings always marshals.
		payload, _ := proto.Marshal(&epochsv1.OfferingChanged{OfferingId: t.offering, ModuleId: moduleID, EpochId: t.epoch})
		scopes, err := catalog.OfferingScopes(ctx, tx, now, t.offering, false, t.personal)
		if err != nil {
			return err
		}
		if err := events.Append(ctx, tx, now, events.New{Scopes: scopes, Type: offeringEvent,
			EntityID: t.offering, RowVersion: t.version, Payload: payload}); err != nil {
			return err
		}
	}
	return nil
}
