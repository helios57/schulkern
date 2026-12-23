package adapters

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/sealed"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/crypto"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// MaxFileBytes is the largest roster file: about 600 students with two guardians each. Both files
// travel in one message, which wsgrpc caps at 256 KiB (AGENTS.md §5).
const MaxFileBytes = 120 << 10

// Service implements AdapterService.
type Service struct {
	corev1.UnimplementedAdapterServiceServer
	pool  *pgxpool.Pool
	clock clock.Clock
	log   *slog.Logger
	// domain is the public demo's mail domain ("" elsewhere): every address of the files must be on it.
	domain notify.MailDomain
	// factsChanged tells the live streams of these accounts that their authorization facts changed
	// (AuthzFactsChanged), after a commit (OnFactsChanged).
	factsChanged func(userIDs []string)
	// wake starts the job runner after a dry run queued the expiry of its files (Attach).
	wake func()
	// keys seal the AHV numbers of the optional column (SCHULKERN_FIELD_KEYS; WithFieldKeys).
	keys *crypto.Keys
	// hooks let the enabled features follow a coach that changed with a class or a class teacher.
	hooks *people.Hooks
}

// WithFieldKeys gives the service the field keys that seal the stored files of a dry run and the
// AHV numbers a file brings. Without them no dry run can be stored (FAILED_PRECONDITION).
func (s *Service) WithFieldKeys(keys *crypto.Keys) *Service {
	s.keys = keys
	return s
}

// JobExpireFiles removes the stored files of a dry run nobody committed, a day after it ran.
const JobExpireFiles = "adapters.expire_files"

// FilesKept is how long a dry run keeps its files for the commit (the AHV numbers and addresses of
// the families must not rest longer than needed, slice 1A.10).
const FilesKept = 24 * time.Hour

// fieldFiles is the field name of the stored files in the AAD of their seal.
const fieldFiles = "roster_file"

// Sealed is the column of the uploaded roster files, which wait for their commit (`schulkern rotate-keys`).
var Sealed = sealed.Column{Table: "sync_runs", ID: "run_id", Column: "files", Field: fieldFiles}

// Attach registers the job that removes the files of an uncommitted dry run after FilesKept; wake
// starts the job runner after a commit. Call it before the first request.
func (s *Service) Attach(runner *jobs.Runner) *Service {
	s.wake = runner.Wake
	runner.Register(JobExpireFiles, s.expireFiles)
	return s
}

// expireFiles empties the files of a dry run that was not committed: it can no longer be
// committed, the office uploads the files again.
func (s *Service) expireFiles(ctx context.Context, job jobs.Job) error {
	var req corev1.GetSyncRunRequest
	if err := proto.Unmarshal(job.Payload, &req); err != nil {
		return jobs.Classify("payload", err)
	}
	_, err := s.pool.Exec(ctx, `
		UPDATE sync_runs SET files = NULL, committable = false WHERE run_id = $1::uuid AND status = 'DRY_RUN' AND files IS NOT NULL`,
		req.GetRunId())
	return jobs.Classify("database", err)
}

// NewService returns the service. hooks are those of the people service (nil: no feature follows a coach change).
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger, domain notify.MailDomain, hooks *people.Hooks) *Service {
	return &Service{pool: pool, clock: c, log: log, domain: domain, hooks: hooks, factsChanged: func([]string) {}, wake: func() {}}
}

// OnFactsChanged sets what runs after a commit changed classes, class teachers or guardian links:
// the live streams of the accounts concerned revise their scopes (events.Service.FactsChanged).
func (s *Service) OnFactsChanged(fn func(userIDs []string)) *Service {
	if fn != nil {
		s.factsChanged = fn
	}
	return s
}

// today is the date of the school in Zurich on the injected clock.
func (s *Service) today() time.Time {
	now := s.clock.Now().In(clock.Zurich)
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
}

// internal logs a failure by its kind only (never names or file contents) and answers INTERNAL.
func (s *Service) internal(what string) error {
	s.log.Error("adapters: "+what+" failed", "class", "database")
	return status.Error(codes.Internal, "internal")
}

func principal(ctx context.Context) (session.Principal, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return session.Principal{}, status.Error(codes.Unauthenticated, "no session")
	}
	return p, nil
}

// DryRunRoster compares the files with the people and stores the run; nothing else changes.
func (s *Service) DryRunRoster(ctx context.Context, req *corev1.DryRunRosterRequest) (*corev1.DryRunRosterResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if len(req.GetStudentsCsv()) == 0 || len(req.GetStaffCsv()) == 0 {
		return nil, status.Error(codes.InvalidArgument, "files")
	}
	if len(req.GetStudentsCsv()) > MaxFileBytes || len(req.GetStaffCsv()) > MaxFileBytes {
		return nil, status.Error(codes.InvalidArgument, "too_large")
	}
	files, err := proto.Marshal(req)
	if err != nil {
		return nil, s.internal("storing the files")
	}
	now, today := s.clock.Now(), s.today()
	var id string
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		id, err = dryRun(ctx, tx, req, files, Actor{UserID: p.UserID, Roles: p.Roles}, s.domain, s.keys, now, today)
		return err
	})
	if errors.Is(err, people.ErrNoFieldKeys) {
		return nil, status.Error(codes.FailedPrecondition, "no_field_keys")
	}
	if err != nil {
		return nil, s.internal("a dry run")
	}
	s.wake()
	run, err := s.load(ctx, s.pool, id)
	if err != nil {
		return nil, s.internal("reading a run")
	}
	return &corev1.DryRunRosterResponse{Run: run}, nil
}

// ApplyRoster commits a dry run in one transaction; a committed run answers with its report.
func (s *Service) ApplyRoster(ctx context.Context, req *corev1.ApplyRosterRequest) (*corev1.ApplyRosterResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := uuid.Parse(req.GetRunId()); err != nil {
		return nil, status.Error(codes.NotFound, "no such run")
	}
	// A roster commit creates staff with the roles of the file: a sensitive action like CreateStaff
	// (REQ-TECH-SEC-010). The retry after the code carries the same run_id and commits once.
	if err := auth.StepUp(ctx, s.pool, p.SessionID, s.clock.Now()); err != nil {
		switch {
		case errors.Is(err, auth.ErrStepUpRequired):
			return nil, status.Error(codes.FailedPrecondition, auth.StepUpRequired)
		case errors.Is(err, auth.ErrNoSession):
			return nil, status.Error(codes.Unauthenticated, "no session")
		}
		return nil, s.internal("checking the step-up")
	}
	now, today := s.clock.Now(), s.today()
	var facts []string
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// The new accounts get the school's default language: held until the commit (settings.HoldLanguages).
		if _, err := settings.HoldLanguages(ctx, tx); err != nil {
			return err
		}
		var err error
		facts, err = applyRun(ctx, tx, req.GetRunId(), Actor{UserID: p.UserID, Roles: p.Roles}, s.domain, s.keys, s.hooks, now, today)
		if err != nil {
			return err
		}
		// Last (the lock order): still her session, still within the step-up, and held until the commit.
		return auth.StepUpHeld(ctx, tx, p.SessionID, now)
	})
	switch {
	case errors.Is(err, auth.ErrStepUpRequired):
		return nil, status.Error(codes.FailedPrecondition, auth.StepUpRequired)
	case errors.Is(err, auth.ErrNoSession):
		return nil, status.Error(codes.Unauthenticated, "no session")
	case errors.Is(err, errNotFound):
		return nil, status.Error(codes.NotFound, "no such run")
	case errors.Is(err, people.ErrNoFieldKeys):
		return nil, status.Error(codes.FailedPrecondition, "no_field_keys")
	case errors.Is(err, errNotCommittable):
		return nil, status.Error(codes.FailedPrecondition, "not_committable")
	case errors.Is(err, people.ErrConflict):
		return nil, status.Error(codes.Aborted, "conflict")
	case err != nil:
		return nil, s.internal("committing a run")
	}
	if len(facts) > 0 {
		s.factsChanged(facts)
	}
	run, err := s.load(ctx, s.pool, req.GetRunId())
	if err != nil {
		return nil, s.internal("reading a run")
	}
	return &corev1.ApplyRosterResponse{Run: run}, nil
}

// GetSyncRun returns a run, or the newest committed one.
func (s *Service) GetSyncRun(ctx context.Context, req *corev1.GetSyncRunRequest) (*corev1.GetSyncRunResponse, error) {
	id := req.GetRunId()
	if id == "" {
		err := s.pool.QueryRow(ctx, `
			SELECT run_id::text FROM sync_runs WHERE kind = $1 AND status = 'APPLIED' ORDER BY applied_at DESC, run_id DESC LIMIT 1`,
			KindRoster).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return &corev1.GetSyncRunResponse{}, nil
		}
		if err != nil {
			return nil, s.internal("reading the newest run")
		}
	} else if _, err := uuid.Parse(id); err != nil {
		return nil, status.Error(codes.NotFound, "no such run")
	}
	run, err := s.load(ctx, s.pool, id)
	if errors.Is(err, errNotFound) {
		return nil, status.Error(codes.NotFound, "no such run")
	}
	if err != nil {
		return nil, s.internal("reading a run")
	}
	return &corev1.GetSyncRunResponse{Run: run}, nil
}

// viaAPIKey is the name of the API key the call came through, "" for a call of the browser.
func viaAPIKey(ctx context.Context) string {
	p, _ := session.PrincipalFrom(ctx)
	return p.APIKeyName
}

// dryRun compares the files in the transaction and stores the run with its files; it returns the
// run's ID. A person's earlier dry runs are replaced: only her newest one can be committed.
func dryRun(ctx context.Context, tx pgx.Tx, req *corev1.DryRunRosterRequest, files []byte, actor Actor, domain notify.MailDomain, keys *crypto.Keys, now, today time.Time) (string, error) {
	snap, err := readSnapshot(ctx, tx, today, false)
	if err != nil {
		return "", err
	}
	run := &rosterRun{ctx: ctx, tx: tx, now: now, actor: actor, domain: domain, keys: keys, snap: snap}
	if err := runRoster(run, req.GetStudentsCsv(), req.GetStaffCsv()); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM sync_runs WHERE kind = $1 AND status = 'DRY_RUN' AND created_by = $2::uuid`, KindRoster, actor.UserID); err != nil {
		return "", err
	}
	return storeRun(ctx, tx, run.report, run.issues, files, keys, actor.UserID, viaAPIKey(ctx), now)
}

// applyRun commits a dry run in the transaction: compared again with the people as they are now
// (locked), written, the run marked committed, the open pages told. A committed run is left as it is.
func applyRun(ctx context.Context, tx pgx.Tx, id string, actor Actor, domain notify.MailDomain, keys *crypto.Keys, hooks *people.Hooks, now, today time.Time) (facts []string, err error) {
	// One sync at a time: two commits never interleave their writes.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('sync:' || $1))`, KindRoster); err != nil {
		return nil, err
	}
	var state string
	var files []byte
	var committable bool
	err = tx.QueryRow(ctx, `SELECT status, files, committable FROM sync_runs WHERE run_id = $1::uuid AND kind = $2 FOR UPDATE`,
		id, KindRoster).Scan(&state, &files, &committable)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return nil, errNotFound
	case err != nil:
		return nil, err
	case state == "APPLIED":
		return nil, nil // committed before: the same answer, nothing changes
	case !committable || len(files) == 0:
		return nil, errNotCommittable
	}
	// The files are what the dry run read; the same files give the same readable result. They are
	// sealed to their run (an expired run has none and is not committable). Files that do not open
	// (another run's, a key that is gone, a dry run of an older binary in clear text) are not
	// committed either: the office uploads the files again.
	if keys == nil {
		return nil, people.ErrNoFieldKeys
	}
	plain, err := keys.Open(files, crypto.AAD(id, fieldFiles))
	if errors.Is(err, crypto.ErrOpen) {
		return nil, errNotCommittable
	}
	if err != nil {
		return nil, err
	}
	var in corev1.DryRunRosterRequest
	if err := proto.Unmarshal(plain, &in); err != nil {
		return nil, err
	}
	snap, err := readSnapshot(ctx, tx, today, true)
	if err != nil {
		return nil, err
	}
	coaches, err := people.CoachesOf(ctx, tx, today)
	if err != nil {
		return nil, err
	}
	texts, err := people.ReportTexts(ctx, tx)
	if err != nil {
		return nil, err
	}
	run := &rosterRun{ctx: ctx, tx: tx, write: true, now: now, actor: actor, domain: domain, keys: keys, snap: snap}
	if err := runRoster(run, in.GetStudentsCsv(), in.GetStaffCsv()); err != nil {
		return nil, err
	}
	if err := commitRun(ctx, tx, id, run.report, run.issues, actor.UserID, now); err != nil {
		return nil, err
	}
	// A new class or class teacher may change a student's coach: the trail has it, and the features follow, as after a move.
	if err := people.AuditCoaches(ctx, tx, now, today, people.Actor(actor), coaches); err != nil {
		return nil, err
	}
	if err := hooks.CoachesChanged(ctx, tx, now, today, people.Actor(actor), coaches); err != nil {
		return nil, err
	}
	// So do the texts about a student whose name or days the files changed (REQ-CUST-GOV-046).
	if err := hooks.ReportTextsChanged(ctx, tx, now, texts); err != nil {
		return nil, err
	}
	// The office's pages and the families' start pages follow live; nobody is told personally.
	for _, student := range run.changedStudents {
		if err := people.AnnounceStudentChanged(ctx, tx, now, today, student); err != nil {
			return nil, err
		}
	}
	moved, err := people.MovedSince(ctx, tx, today, coaches)
	if err != nil {
		return nil, err
	}
	if err := hooks.PeopleChanged(ctx, tx, now, append(moved, run.changedStudents...)...); err != nil {
		return nil, err
	}
	if err := people.AnnounceChanged(ctx, tx, now, id); err != nil {
		return nil, err
	}
	// A changed student's account, guardians, class teachers and coach may now see more or less
	// (AuthzFactsChanged, REALTIME-AND-TRANSPORT §3); so may the old and new class teacher of a class.
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT u::text FROM students s
		LEFT JOIN student_enrollments e ON e.student_id = s.student_id
		LEFT JOIN classes c ON c.class_id = e.class_id
		LEFT JOIN student_guardians sg ON sg.student_id = s.student_id
		LEFT JOIN guardians g ON g.guardian_id = sg.guardian_id
		CROSS JOIN LATERAL unnest(ARRAY[s.user_id, c.class_teacher_user_id, e.coach_user_id, g.user_id]) AS u
		WHERE s.student_id = ANY($1::uuid[]) AND u IS NOT NULL`, run.changedStudents)
	if err != nil {
		return nil, err
	}
	facts, err = pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	for _, u := range run.factUsers {
		if u != "" && !slices.Contains(facts, u) {
			facts = append(facts, u)
		}
	}
	return facts, nil
}

var (
	errNotFound       = errors.New("adapters: no such run")
	errNotCommittable = errors.New("adapters: the run cannot be committed")
)

// storeRun stores a dry run with its files, report and problems and returns its ID. The files hold
// the families' addresses and the AHV numbers, so they never rest in clear text: they are sealed
// with the field keys to their run (AAD = run_id ":" "roster_file"), and a job removes them after
// FilesKept unless the run is committed first (which empties them).
func storeRun(ctx context.Context, tx pgx.Tx, report *corev1.SyncRun, issues []issue, files []byte, keys *crypto.Keys, by, via string, now time.Time) (string, error) {
	if keys == nil {
		return "", people.ErrNoFieldKeys
	}
	data, err := proto.Marshal(reportOnly(report))
	if err != nil {
		return "", err
	}
	var id string
	if err := tx.QueryRow(ctx, `
		INSERT INTO sync_runs (kind, status, report, committable, created_by, created_via_api_key, created_at)
		VALUES ($1, 'DRY_RUN', $2, $3, $4::uuid, $5, $6) RETURNING run_id::text`,
		KindRoster, data, report.GetCommittable(), by, via, now).Scan(&id); err != nil {
		return "", err
	}
	sealed, err := keys.Seal(files, crypto.AAD(id, fieldFiles))
	if err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `UPDATE sync_runs SET files = $2 WHERE run_id = $1::uuid`, id, sealed); err != nil {
		return "", err
	}
	payload, err := proto.Marshal(&corev1.GetSyncRunRequest{RunId: id})
	if err != nil {
		return "", err
	}
	if err := jobs.Enqueue(ctx, tx, now, jobs.New{Feature: jobs.FeatureCore, Kind: JobExpireFiles, Payload: payload,
		RunAt: now.Add(FilesKept), IdempotencyKey: JobExpireFiles + ":" + id}); err != nil {
		return "", err
	}
	return id, storeIssues(ctx, tx, id, issues)
}

// commitRun marks a run committed with the report of the commit; the files are no longer kept.
func commitRun(ctx context.Context, tx pgx.Tx, id string, report *corev1.SyncRun, issues []issue, by string, now time.Time) error {
	data, err := proto.Marshal(reportOnly(report))
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE sync_runs SET status = 'APPLIED', files = NULL, report = $2, committable = true, applied_by = $3::uuid, applied_at = $4
		WHERE run_id = $1::uuid`, id, data, by, now); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM sync_issues WHERE run_id = $1::uuid`, id); err != nil {
		return err
	}
	return storeIssues(ctx, tx, id, issues)
}

// storeIssues writes the problems in the order of the report (sorted by runRoster).
func storeIssues(ctx context.Context, tx pgx.Tx, id string, issues []issue) error {
	rows := make([][]any, len(issues))
	for i, is := range issues {
		rows[i] = []any{id, i, is.file, is.line, is.column, is.code, is.externalID}
	}
	_, err := tx.CopyFrom(ctx, pgx.Identifier{"sync_issues"},
		[]string{"run_id", "position", "file", "line", "column_name", "code", "external_id"}, pgx.CopyFromRows(rows))
	return err
}

// reportOnly is the report as stored: the problems are rows of sync_issues.
func reportOnly(r *corev1.SyncRun) *corev1.SyncRun {
	out := proto.Clone(r).(*corev1.SyncRun)
	out.Issues = nil
	return out
}

// load reads a run with its report, its problems and the names of who ran it.
func (s *Service) load(ctx context.Context, db people.Querier, id string) (*corev1.SyncRun, error) {
	var state, via, createdBy, appliedBy string
	var report []byte
	var created time.Time
	var applied *time.Time
	err := db.QueryRow(ctx, `
		SELECT r.status, r.report, r.created_at, r.applied_at, r.created_via_api_key,
		       coalesce(c.first_name || ' ' || c.last_name, ''), coalesce(a.first_name || ' ' || a.last_name, '')
		FROM sync_runs r LEFT JOIN users c ON c.user_id = r.created_by LEFT JOIN users a ON a.user_id = r.applied_by
		WHERE r.run_id = $1::uuid AND r.kind = $2`, id, KindRoster).Scan(&state, &report, &created, &applied, &via, &createdBy, &appliedBy)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, err
	}
	out := &corev1.SyncRun{}
	if err := proto.Unmarshal(report, out); err != nil {
		return nil, err
	}
	out.Id, out.CreatedAt, out.CreatedByName, out.AppliedByName, out.CreatedViaApiKey = id, timestamppb.New(created), createdBy, appliedBy, via
	out.Status = corev1.SyncRunStatus_SYNC_RUN_STATUS_DRY_RUN
	if state == "APPLIED" {
		out.Status, out.AppliedAt = corev1.SyncRunStatus_SYNC_RUN_STATUS_APPLIED, timestamppb.New(*applied)
	}
	rows, err := db.Query(ctx, `
		SELECT file, line, column_name, code, external_id FROM sync_issues WHERE run_id = $1::uuid ORDER BY position`, id)
	if err != nil {
		return nil, err
	}
	out.Issues, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (*corev1.SyncIssue, error) {
		i := &corev1.SyncIssue{}
		err := row.Scan(&i.File, &i.Line, &i.Column, &i.Code, &i.ExternalId)
		return i, err
	})
	return out, err
}
