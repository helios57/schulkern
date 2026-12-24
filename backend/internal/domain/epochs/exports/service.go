// Package exports serves schulkern.epochs.v1.ExportService (slice 2E.1; REQ-CUST-ACAD-009, REQ-TECH-SYS-009,
// REQ-TECH-SYS-011, REQ-CUST-GOV-021; UJ-16.S9, S10, UJ-17.S34, S42, E19, UJ-13.S3): the participant lists of the
// released offerings as CSV and A4 PDF, the enrolments of an epoch as CSV and the history of the downloads. The
// rows come from the epochs data, the CSV writer and the history from core (adapters.ExportSink).
package exports

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/adapters"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/dbfail"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// MaxReason is the longest reason of an override.
const MaxReason = 500

// maxFile is the largest file one answer carries (the transport's payload limit is 256 KiB).
var maxFile = 240 << 10

// historyLimit is the number of downloads the history lists.
const historyLimit = 100

// Service implements ExportService.
type Service struct {
	epochsv1.UnimplementedExportServiceServer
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

func (s *Service) done(what string, err error) error {
	if st, ok := status.FromError(err); ok {
		return st.Err()
	}
	return dbfail.Internal(s.log, "exports", what, err)
}

// forOffice refuses everyone but the secretary and the school admin.
func forOffice(p session.Principal) error {
	if p.Roles&authz.Office == 0 {
		return status.Error(codes.PermissionDenied, "office")
	}
	return nil
}

// epochFor is the epoch asked for, else the epoch being planned; ok is false while the school has no school year.
func (s *Service) epochFor(ctx context.Context, now time.Time, id string) (e catalog.Epoch, list []catalog.Epoch, ok bool, err error) {
	if id != "" && !isUUID(id) {
		return e, nil, false, status.Error(codes.InvalidArgument, "epoch_id")
	}
	var yearID string
	if id != "" {
		e, err = catalog.Find(ctx, s.pool, id)
		if errors.Is(err, catalog.ErrNotFound) {
			return e, nil, false, status.Error(codes.NotFound, "epoch")
		}
		if err != nil {
			return e, nil, false, err
		}
		yearID = e.YearID
	} else {
		year, found, err := catalog.YearOf(ctx, s.pool, catalog.Day(now))
		if err != nil || !found {
			return e, nil, false, err
		}
		yearID = year.ID
	}
	if list, err = catalog.List(ctx, s.pool, yearID); err != nil || len(list) == 0 {
		return e, nil, false, err
	}
	if id == "" {
		e, _ = catalog.Planning(list, now)
	}
	return e, list, true, nil
}

// GetExports reads the screen *Exporte*.
func (s *Service) GetExports(ctx context.Context, req *epochsv1.GetExportsRequest) (*epochsv1.GetExportsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if err := forOffice(p); err != nil {
		return nil, err
	}
	now := s.clock.Now()
	out := &epochsv1.GetExportsResponse{}
	e, list, ok, err := s.epochFor(ctx, now, req.GetEpochId())
	if err != nil {
		return nil, s.done("finding the epoch", err)
	}
	if ok {
		for _, x := range list {
			out.Epochs = append(out.Epochs, catalog.EpochProto(x, now))
		}
		out.Epoch = catalog.EpochProto(e, now)
		offs, err := plans.ReleasedOfferings(ctx, s.pool, e.ID, "")
		if err != nil {
			return nil, s.done("listing the offerings", err)
		}
		counts, err := s.participantCounts(ctx, e.ID)
		if err != nil {
			return nil, s.done("counting the participants", err)
		}
		for _, o := range offs {
			out.Offerings = append(out.Offerings, &epochsv1.ExportOffering{Offering: o, Participants: counts[o.Id]})
		}
		rows, err := s.enrolmentRows(ctx, e.ID)
		if err != nil {
			return nil, s.done("reading the enrolments", err)
		}
		out.EnrolmentRows = int32(len(rows))
		out.MissingExternalIds = int32(missingIDs(rows))
	}
	history, err := adapters.ExportHistory(ctx, s.pool, historyLimit)
	if err != nil {
		return nil, s.done("reading the history", err)
	}
	teachers, err := s.teacherNames(ctx, history)
	if err != nil {
		return nil, s.done("reading the teachers of the history", err)
	}
	for _, h := range history {
		out.History = append(out.History, &epochsv1.ExportRun{Id: h.ID, Kind: kindProto(h.Kind), Subject: h.Label, ByName: h.ByName,
			At: timestamppb.New(h.At), Rows: int32(h.Rows), Override: h.Override, TeacherName: teachers[h.Subject]})
	}
	return out, nil
}

// teacherNames are the names of today of the teachers whose lists stand in the history, by account.
func (s *Service) teacherNames(ctx context.Context, history []adapters.ExportRun) (map[string]string, error) {
	var ids []string
	for _, h := range history {
		if h.Kind == adapters.ExportTeacherYearCSV {
			ids = append(ids, h.Subject)
		}
	}
	rows, err := s.pool.Query(ctx, `SELECT user_id::text, first_name || ' ' || last_name FROM users WHERE user_id = ANY($1::uuid[])`, ids)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	var id, name string
	_, err = pgx.ForEachRow(rows, []any{&id, &name}, func() error { out[id] = name; return nil })
	return out, err
}

func kindProto(k string) epochsv1.ExportKind {
	switch k {
	case adapters.ExportParticipantsCSV:
		return epochsv1.ExportKind_EXPORT_KIND_PARTICIPANTS_CSV
	case adapters.ExportParticipantsPDF:
		return epochsv1.ExportKind_EXPORT_KIND_PARTICIPANTS_PDF
	case adapters.ExportTeacherYearCSV:
		return epochsv1.ExportKind_EXPORT_KIND_TEACHER_YEAR_CSV
	case adapters.ExportMealLinesCSV:
		return epochsv1.ExportKind_EXPORT_KIND_MEAL_LINES_CSV
	case adapters.ExportYearReportsPDF:
		return epochsv1.ExportKind_EXPORT_KIND_YEAR_REPORTS_PDF
	default:
		return epochsv1.ExportKind_EXPORT_KIND_ENROLMENTS_CSV
	}
}

// participantCounts is the number of confirmed enrolments per released offering of the epoch.
func (s *Service) participantCounts(ctx context.Context, epochID string) (map[string]int32, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT en.offering_id::text, count(*)::integer
		FROM enrolments en JOIN module_offerings o ON o.offering_id = en.offering_id
		WHERE o.epoch_id = $1::uuid AND o.status = 'RELEASED' AND en.status = 'CONFIRMED'
		GROUP BY en.offering_id`, epochID)
	if err != nil {
		return nil, err
	}
	counts := map[string]int32{}
	for rows.Next() {
		var id string
		var n int32
		if err := rows.Scan(&id, &n); err != nil {
			rows.Close()
			return nil, err
		}
		counts[id] = n
	}
	return counts, rows.Err()
}

// enrolmentRow is one line of the enrolments CSV.
type enrolmentRow struct {
	student    string
	externalID string
	code       string
	group      string
	weekday    string
	window     string
	status     string
	trial      bool
}

var weekdays = [...]string{"", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"}

// enrolmentRows are the active enrolments of the released offerings of an epoch, by student and module: the rows of the
// enrolment overview (pending, requested, confirmed and waitlisted ones).
func (s *Service) enrolmentRows(ctx context.Context, epochID string) ([]enrolmentRow, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT st.student_id::text, coalesce(st.external_id, ''), m.code, coalesce(o.group_label, ''), coalesce(o.weekday, 0),
		       coalesce(to_char(coalesce(o.starts_at, fw.starts_at), 'HH24:MI'), '') || '-' || coalesce(to_char(coalesce(o.ends_at, lw.ends_at), 'HH24:MI'), ''),
		       en.status, en.trial
		FROM enrolments en
		JOIN epoch_plans pl ON pl.plan_id = en.plan_id
		JOIN students st ON st.student_id = pl.student_id
		JOIN module_offerings o ON o.offering_id = en.offering_id
		JOIN modules m ON m.module_id = o.module_id
		LEFT JOIN time_windows fw ON fw.weekday = o.weekday AND fw.grid_id = o.grid_id AND fw.position = o.first_window
		LEFT JOIN time_windows lw ON lw.weekday = o.weekday AND lw.grid_id = o.grid_id AND lw.position = o.last_window
		WHERE o.epoch_id = $1::uuid AND o.status = 'RELEASED' AND en.status IN ('PENDING', 'REQUESTED', 'CONFIRMED', 'WAITLISTED')
		ORDER BY st.last_name, st.first_name, st.student_id, m.code, coalesce(o.group_label, ''), o.offering_id`, epochID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (enrolmentRow, error) {
		var x enrolmentRow
		var wd int
		err := r.Scan(&x.student, &x.externalID, &x.code, &x.group, &wd, &x.window, &x.status, &x.trial)
		if wd >= 1 && wd < len(weekdays) {
			x.weekday = weekdays[wd]
		}
		if wd < 1 || x.window == "-" {
			x.window = ""
		}
		return x, err
	})
}

// missingIDs is the number of students in the rows without an external ID.
func missingIDs(rows []enrolmentRow) int {
	seen := map[string]bool{}
	for _, r := range rows {
		if r.externalID == "" {
			seen[r.student] = true
		}
	}
	return len(seen)
}

// ExportEnrolments writes the enrolments of an epoch as CSV (UJ-13.S3, UJ-17.E19).
func (s *Service) ExportEnrolments(ctx context.Context, req *epochsv1.ExportEnrolmentsRequest) (*epochsv1.ExportEnrolmentsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if err := forOffice(p); err != nil {
		return nil, err
	}
	if !isUUID(req.GetEpochId()) {
		return nil, status.Error(codes.InvalidArgument, "epoch_id")
	}
	reason := strings.TrimSpace(req.GetOverrideReason())
	if utf8.RuneCountInString(reason) > MaxReason {
		return nil, status.Error(codes.InvalidArgument, "reason")
	}
	now := s.clock.Now()
	e, err := catalog.Find(ctx, s.pool, req.GetEpochId())
	if errors.Is(err, catalog.ErrNotFound) {
		return nil, status.Error(codes.NotFound, "epoch")
	}
	if err != nil {
		return nil, s.done("finding the epoch", err)
	}
	rows, err := s.enrolmentRows(ctx, e.ID)
	if err != nil {
		return nil, s.done("reading the enrolments", err)
	}
	missing := missingIDs(rows)
	override := missing > 0
	switch {
	case override && reason == "":
		return nil, status.Error(codes.FailedPrecondition, "missing_external_id")
	case !override:
		reason = ""
	}
	lines := make([][]string, len(rows))
	for i, r := range rows {
		lines[i] = []string{r.externalID, r.code, r.group, r.weekday, r.window, r.status, fmt.Sprint(r.trial)}
	}
	data, err := adapters.WriteCSV([]string{"external_id", "module_code", "group", "weekday", "time_window", "status", "trial"}, lines)
	if err != nil {
		return nil, s.done("writing the file", err)
	}
	if len(data) > maxFile {
		return nil, status.Error(codes.FailedPrecondition, "too_large")
	}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := adapters.RecordExport(ctx, tx, now, adapters.ExportRun{Kind: adapters.ExportEnrolmentsCSV, Subject: e.ID,
			Label: fmt.Sprint(e.Number), Rows: len(rows), By: p.UserID, Override: override, Reason: reason}); err != nil {
			return err
		}
		if !override {
			return nil
		}
		return audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.EnrolmentsExported,
			SubjectKind: audit.KindSchool, SubjectID: audit.SchoolID, RelatedID: e.ID, Field: "enrolments",
			After: fmt.Sprintf("epoch=%d; rows=%d; missing=%d", e.Number, len(rows), missing), Reason: reason, Override: true})
	})
	if err != nil {
		return nil, s.done("recording the export", err)
	}
	return &epochsv1.ExportEnrolmentsResponse{File: &epochsv1.ExportFile{FileName: fmt.Sprintf("einschreibungen-epoche-%d.csv", e.Number), ContentType: "text/csv; charset=utf-8",
		Data: data, Rows: int32(len(rows))}}, nil
}

// participant is one row of a participant list.
type participant struct {
	externalID, name, class, coach string
	trial                          bool
}

// participants are the confirmed enrolments of an offering, by class and name (the order of the teacher's list).
func (s *Service) participants(ctx context.Context, offeringID string, today time.Time) ([]participant, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT coalesce(st.external_id, ''), st.first_name || ' ' || st.last_name, coalesce(c.name, ''),
		       coalesce((SELECT u.first_name || ' ' || u.last_name FROM users u WHERE u.user_id = coalesce(se.coach_user_id, c.class_teacher_user_id)), ''),
		       en.trial
		FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id JOIN students st ON st.student_id = pl.student_id
		LEFT JOIN student_enrollments se ON se.student_id = st.student_id AND se.active_period @> $2::date
		LEFT JOIN classes c ON c.class_id = se.class_id
		WHERE en.offering_id = $1::uuid AND en.status = 'CONFIRMED'
		ORDER BY c.name, st.last_name, st.first_name, st.student_id`, offeringID, today.Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (participant, error) {
		var x participant
		err := r.Scan(&x.externalID, &x.name, &x.class, &x.coach, &x.trial)
		return x, err
	})
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// ExportParticipants writes the participant list of an offering (UJ-16.S9, S10, UJ-17.S34, S42).
func (s *Service) ExportParticipants(ctx context.Context, req *epochsv1.ExportParticipantsRequest) (*epochsv1.ExportParticipantsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	// Every teacher reads every list (ADR-27), the office too; students, guardians and the rest never.
	if p.Roles&(authz.Office|authz.RoleTeacher) == 0 {
		return nil, status.Error(codes.PermissionDenied, "participants")
	}
	if !isUUID(req.GetOfferingId()) {
		return nil, status.Error(codes.InvalidArgument, "offering_id")
	}
	if f := req.GetFormat(); f != epochsv1.ExportFormat_EXPORT_FORMAT_CSV && f != epochsv1.ExportFormat_EXPORT_FORMAT_PDF {
		return nil, status.Error(codes.InvalidArgument, "format")
	}
	now := s.clock.Now()
	o, e, err := s.releasedOffering(ctx, req.GetOfferingId())
	if err != nil {
		return nil, s.done("reading the offering", err)
	}
	list, err := s.participants(ctx, o.Id, clampDay(catalog.Day(now), e))
	if err != nil {
		return nil, s.done("listing the participants", err)
	}
	title := o.ModuleTitle
	if g := o.Fields.GetGroupLabel(); g != "" {
		title += " · " + g
	}
	name := "teilnehmende-" + unsafeName.ReplaceAllString(o.ModuleCode, "-")
	if g := o.Fields.GetGroupLabel(); g != "" {
		name += "-" + unsafeName.ReplaceAllString(g, "-")
	}
	file := &epochsv1.ExportFile{Rows: int32(len(list))}
	kind := adapters.ExportParticipantsCSV
	if req.GetFormat() == epochsv1.ExportFormat_EXPORT_FORMAT_PDF {
		kind = adapters.ExportParticipantsPDF
		if file.Data, err = s.listPDF(ctx, p, now, e, o, title, list); err != nil {
			return nil, s.done("writing the PDF", err)
		}
		file.FileName, file.ContentType = name+".pdf", "application/pdf"
	} else {
		lines := make([][]string, len(list))
		for i, x := range list {
			lines[i] = []string{x.externalID, x.name, x.class, x.coach, o.ModuleCode, "CONFIRMED", fmt.Sprint(x.trial)}
		}
		if file.Data, err = adapters.WriteCSV([]string{"external_id", "name", "class", "coach", "module_code", "status", "trial"}, lines); err != nil {
			return nil, s.done("writing the file", err)
		}
		file.FileName, file.ContentType = name+".csv", "text/csv; charset=utf-8"
	}
	if len(file.Data) > maxFile {
		return nil, status.Error(codes.FailedPrecondition, "too_large")
	}
	err = adapters.RecordExport(ctx, s.pool, now, adapters.ExportRun{Kind: kind, Subject: o.Id, Label: title, Rows: len(list), By: p.UserID})
	if err != nil {
		return nil, s.done("recording the export", err)
	}
	return &epochsv1.ExportParticipantsResponse{File: file}, nil
}

// listPDF is the A4 portrait participant list in the language of the reader, with the school's mark in its theme
// colour (UJ-16.S10).
func (s *Service) listPDF(ctx context.Context, p session.Principal, now time.Time, e catalog.Epoch, o *epochsv1.Offering, title string, list []participant) ([]byte, error) {
	var tag string
	if err := s.pool.QueryRow(ctx, `SELECT preferred_locale FROM users WHERE user_id = $1::uuid`, p.UserID).Scan(&tag); err != nil {
		return nil, err
	}
	school, err := settings.ReadSchool(ctx, s.pool)
	if err != nil {
		return nil, err
	}
	css, err := settings.ThemeCSS(ctx, s.pool)
	if err != nil {
		return nil, err
	}
	logo, err := settings.LogoImage(ctx, s.pool)
	if err != nil {
		return nil, err
	}
	return listTable(i18n.Parse(tag), school, css, logo, now, e, o, title, list).Render()
}

// clampDay is today inside the epoch: its first day while it lies ahead, its last day once it is over.
func clampDay(today time.Time, e catalog.Epoch) time.Time {
	switch {
	case today.Before(e.First):
		return e.First
	case today.After(e.Last):
		return e.Last
	}
	return today
}

// releasedOffering is a released offering with its epoch; NOT_FOUND "offering" for one that is unknown or not released.
func (s *Service) releasedOffering(ctx context.Context, id string) (*epochsv1.Offering, catalog.Epoch, error) {
	var epochID string
	if err := s.pool.QueryRow(ctx, `SELECT epoch_id::text FROM module_offerings WHERE offering_id = $1::uuid AND status = 'RELEASED'`, id).Scan(&epochID); errors.Is(err, pgx.ErrNoRows) {
		return nil, catalog.Epoch{}, status.Error(codes.NotFound, "offering")
	} else if err != nil {
		return nil, catalog.Epoch{}, err
	}
	offs, err := plans.ReleasedOfferings(ctx, s.pool, epochID, id)
	if err != nil {
		return nil, catalog.Epoch{}, err
	}
	if len(offs) != 1 {
		return nil, catalog.Epoch{}, status.Error(codes.NotFound, "offering")
	}
	e, err := catalog.Find(ctx, s.pool, epochID)
	return offs[0], e, err
}
