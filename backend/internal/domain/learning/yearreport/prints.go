package yearreport

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"maps"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/blob"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/people"
	learningv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/learning/v1"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

// Printing all finished reports of a site or class (YEAR-REPORT §6; slice 6B.3; UJ-02.S95, E97): a job makes one PDF, another deletes it after a
// day.

// The jobs of a print; the payload is its ID.
const (
	JobPrint        = "learning.year_report_print"
	JobPrintExpired = "learning.year_report_print_expired"
)

// printKept is how long a print stays; markTimeout is how long marking a failed one may take.
const (
	printKept   = 24 * time.Hour
	markTimeout = 10 * time.Second
)

// EventPrint is the live event of a print, for who asked for it.
var EventPrint = string((&learningv1.YearReportPrintChanged{}).ProtoReflect().Descriptor().FullName())

// toPrint selects the last versions of the finished reports of a filter: of the children of a class, or of the classes of a site, each
// child in the class her report names (loadChildren): that of the day, not one she joins later. A report under correction is not among them, nor that
// of a child about whom who prints reads only as a guardian does (people.OwnChildren).
const toPrint = `
	WITH en AS (SELECT DISTINCT ON (se.student_id) se.student_id, c.class_id, c.name AS class_name, coalesce(c.site_id, (SELECT site_id FROM sites ORDER BY site_id LIMIT 1)) AS site_id
	            FROM student_enrollments se JOIN classes c USING (class_id) WHERE c.academic_year_id = $1::uuid
	              AND lower(se.active_period) <= greatest($5::date, (SELECT lower(period) FROM academic_years WHERE academic_year_id = $1::uuid))
	            ORDER BY se.student_id, lower(se.active_period) DESC)
	SELECT r.report_id::text, r.row_version
	FROM year_reports r JOIN en USING (student_id) JOIN students s USING (student_id)
	WHERE r.academic_year_id = $1::uuid AND r.state = 'FINISHED' AND ($2 = '' OR en.site_id = NULLIF($2, '')::uuid) AND ($3 = '' OR en.class_id = NULLIF($3, '')::uuid)
	  AND ($4 = '' OR r.template_id = NULLIF($4, '')::uuid) AND NOT r.student_id = ANY($6::uuid[])
	ORDER BY en.class_name COLLATE "und-x-icu", s.last_name COLLATE "und-x-icu", s.first_name COLLATE "und-x-icu", s.student_id`

func reportsToPrint(ctx context.Context, db Querier, today time.Time, by, year, site, class, template string) ([]string, error) {
	own, err := people.OwnChildren(ctx, db, today, by)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, toPrint, year, site, class, template, iso(today), slices.AppendSeq([]string{}, maps.Keys(own)))
	if err != nil {
		return nil, err
	}
	var id string
	var ids []string
	var version int64
	_, err = pgx.ForEachRow(rows, []any{&id, &version}, func() error { ids = append(ids, id); return nil })
	return ids, err
}

// printLabel is what a print p was asked for, "2026/27 · Lernwil · Mittelstufe", with the tables it comes from.
const printLabel = `concat_ws(' · ', y.name, s.name, c.name, l.name)
		FROM year_report_prints p JOIN academic_years y USING (academic_year_id) LEFT JOIN sites s ON s.site_id = p.site_id LEFT JOIN classes c ON c.class_id = p.class_id
		LEFT JOIN year_report_templates t ON t.template_id = p.template_id LEFT JOIN school_levels l ON l.level_id = t.level_id`

// printOutdated says whether a print p holds a version that was withdrawn since (YEAR-REPORT §6): the one rule for the list and for the file, asked at
// every read. A print from before its versions were kept is taken for one that holds every version of its school year.
const printOutdated = `EXISTS (SELECT 1 FROM year_report_versions v JOIN year_reports r USING (report_id) WHERE v.withdrawn_at IS NOT NULL
	AND CASE WHEN p.holds IS NULL THEN r.academic_year_id = p.academic_year_id ELSE v.report_id::text || '/' || v.version = ANY(p.holds) END)`

// RequestYearReportPrint asks for a print. Two clicks make one: a print of the same filter that is still being made is answered again.
func (s *Reports) RequestYearReportPrint(ctx context.Context, req *learningv1.RequestYearReportPrintRequest) (*learningv1.RequestYearReportPrintResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	for field, id := range map[string]string{"site_id": req.GetSiteId(), "class_id": req.GetClassId(), "template_id": req.GetTemplateId()} {
		if id != "" && !isUUID(id) {
			return nil, bad(field)
		}
	}
	if !isUUID(req.GetAcademicYearId()) {
		return nil, bad("academic_year_id")
	}
	out := &learningv1.RequestYearReportPrintResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "RequestYearReportPrint", out, func(tx pgx.Tx, now time.Time) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('year_report_print:' || $1))`, p.UserID); err != nil {
			return err
		}
		err := tx.QueryRow(ctx, `
			SELECT print_id::text FROM year_report_prints WHERE requested_by = $1::uuid AND state = 'QUEUED' AND academic_year_id = $2::uuid
			  AND site_id IS NOT DISTINCT FROM NULLIF($3, '')::uuid AND class_id IS NOT DISTINCT FROM NULLIF($4, '')::uuid AND template_id IS NOT DISTINCT FROM NULLIF($5, '')::uuid`,
			p.UserID, req.GetAcademicYearId(), req.GetSiteId(), req.GetClassId(), req.GetTemplateId()).Scan(&out.PrintId)
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		ids, err := reportsToPrint(ctx, tx, dayOf(now), p.UserID, req.GetAcademicYearId(), req.GetSiteId(), req.GetClassId(), req.GetTemplateId())
		if err != nil {
			return err
		}
		if len(ids) == 0 {
			return status.Error(codes.FailedPrecondition, "none_finished")
		}
		// What failed before is over once she asks again.
		if _, err := tx.Exec(ctx, `DELETE FROM year_report_prints WHERE requested_by = $1::uuid AND state = 'FAILED'`, p.UserID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO year_report_prints (requested_by, academic_year_id, site_id, class_id, template_id, created_at)
			VALUES ($1::uuid, $2::uuid, NULLIF($3, '')::uuid, NULLIF($4, '')::uuid, NULLIF($5, '')::uuid, $6) RETURNING print_id::text`,
			p.UserID, req.GetAcademicYearId(), req.GetSiteId(), req.GetClassId(), req.GetTemplateId(), now).Scan(&out.PrintId); err != nil {
			return err
		}
		return jobs.Enqueue(ctx, tx, now, jobs.New{Feature: feature, Kind: JobPrint, Payload: []byte(out.PrintId), IdempotencyKey: JobPrint + ":" + out.PrintId})
	})
	if err != nil {
		return nil, s.done("asking for a print", err)
	}
	return out, nil
}

// RunPrint is the handler of JobPrint. A run that fails is tried again; the last one marks the print as failed and tells who asked.
func (s *Reports) RunPrint(ctx context.Context, job jobs.Job) error {
	err := s.makePrint(ctx, string(job.Payload))
	if err == nil {
		return nil
	}
	if job.Attempt >= jobs.MaxAttempts {
		// The time of the job may be what was too short: saying so has a moment of its own, else the print would be made for ever.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), markTimeout)
		defer cancel()
		now := s.Clock.Now()
		if failed := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
			var by string
			err := tx.QueryRow(ctx, `UPDATE year_report_prints SET state = 'FAILED' WHERE print_id = $1::uuid AND state = 'QUEUED' RETURNING requested_by::text`, string(job.Payload)).Scan(&by)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			if err != nil {
				return err
			}
			return printChanged(ctx, tx, now, by, string(job.Payload), 2)
		}); failed != nil {
			return jobs.Classify("database", failed)
		}
	}
	return jobs.Classify("print", err)
}

// makePrint draws every report from its frozen copy, each beginning on a front page, and stores the file.
func (s *Reports) makePrint(ctx context.Context, id string) error {
	now := s.Clock.Now()
	var by, year, site, class, template, label string
	err := s.Pool.QueryRow(ctx, `
		SELECT p.requested_by::text, p.academic_year_id::text, coalesce(p.site_id::text, ''), coalesce(p.class_id::text, ''), coalesce(p.template_id::text, ''), `+printLabel+`
		WHERE p.print_id = $1::uuid AND p.state = 'QUEUED'`, id).Scan(&by, &year, &site, &class, &template, &label)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // made already, or gone with its year
	}
	if err != nil {
		return err
	}
	ids, err := reportsToPrint(ctx, s.Pool, dayOf(now), by, year, site, class, template)
	if err != nil {
		return err
	}
	if len(ids) == 0 {
		return errors.New("no finished report is left to print")
	}
	logos, signatures, language := map[string]image.Image{}, map[string]*pdf.Picture{}, ""
	var pages []*pdf.Page
	holds := []string{}   // the versions in it, as printOutdated reads them
	leftOut := []string{} // whose signature does not open: never printed as if nobody had signed
	for _, report := range ids {
		// One report at a time: only its pages stay in memory.
		versions, err := loadVersions(ctx, s.Pool, []string{report})
		if err != nil {
			return err
		}
		all := versions[report]
		v := all[len(all)-1]
		logo, err := s.logo(logos, v.content.GetLogoSha256())
		if err != nil {
			return err
		}
		sign := v.content.GetEnd().GetSignatureSha256()
		if signatures[sign] == nil {
			if signatures[sign], err = s.signature(ctx, s.Pool, report, v); err != nil {
				return err
			}
		}
		if sign != "" && signatures[sign] == nil {
			leftOut = append(leftOut, report)
			continue
		}
		holds = append(holds, report+"/"+strconv.Itoa(v.number))
		language = v.content.GetLanguage()
		if len(pages)%2 == 1 {
			pages = append(pages, pdf.NewPage())
		}
		pages = append(pages, drawPages(v.content, logo, signatures[sign], false, footer(v.content, v, all))...)
	}
	if len(pages) == 0 {
		return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, `UPDATE year_report_prints SET state = 'FAILED', left_out = $2::uuid[] WHERE print_id = $1::uuid AND state = 'QUEUED'`, id, leftOut)
			if err != nil || tag.RowsAffected() == 0 {
				return err
			}
			return printChanged(ctx, tx, now, by, id, 2)
		})
	}
	printed := len(ids) - len(leftOut)
	file := pdf.ComposeAbout(pages, pdf.About{Title: label, Language: language})
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := blob.LockWrite(ctx, tx); err != nil {
			return err
		}
		sha, err := s.Blobs.Put(file)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE year_report_prints SET state = 'READY', reports = $2, pdf_sha256 = $3, expires_at = $4, left_out = $5::uuid[], holds = $6 WHERE print_id = $1::uuid AND state = 'QUEUED'`,
			id, printed, sha, now.Add(printKept), leftOut, holds)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		var roles int32
		if err := tx.QueryRow(ctx, `SELECT roles FROM users WHERE user_id = $1::uuid`, by).Scan(&roles); err != nil {
			return err
		}
		if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: by, ActorRoles: authz.Role(roles), Action: audit.ReportExported, SubjectKind: audit.KindSchool,
			SubjectID: audit.SchoolID, RelatedID: year, Field: "report", After: fmt.Sprintf("year-reports=%s (%d)", label, printed)}); err != nil {
			return err
		}
		if err := jobs.Enqueue(ctx, tx, now, jobs.New{Feature: feature, Kind: JobPrintExpired, Payload: []byte(id), RunAt: now.Add(printKept), IdempotencyKey: JobPrintExpired + ":" + id}); err != nil {
			return err
		}
		return printChanged(ctx, tx, now, by, id, 2)
	})
}

// logo decodes a logo once per print.
func (s base) logo(have map[string]image.Image, sha string) (image.Image, error) {
	if sha == "" {
		return nil, nil
	}
	if img, ok := have[sha]; ok {
		return img, nil
	}
	raw, err := s.Blobs.Get(sha)
	if err != nil {
		return nil, err
	}
	img, err := png.Decode(bytes.NewReader(raw))
	have[sha] = img
	return img, err
}

// RunPrintExpired is the handler of JobPrintExpired: the print goes, and its file unless a report has the same one (a print of one report is
// that report's PDF). The file does not wait like the others: she was told that it is deleted.
func (s *Reports) RunPrintExpired(ctx context.Context, job jobs.Job) error {
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := blob.LockRemove(ctx, tx); err != nil {
			return err
		}
		var sha *string
		err := tx.QueryRow(ctx, `DELETE FROM year_report_prints WHERE print_id = $1::uuid RETURNING pdf_sha256`, string(job.Payload)).Scan(&sha)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && sha == nil {
			return nil
		}
		if err != nil {
			return err
		}
		var kept bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM year_report_prints WHERE pdf_sha256 = $1) OR EXISTS (SELECT 1 FROM year_report_versions WHERE pdf_sha256 = $1)`, *sha).Scan(&kept); err != nil || kept {
			return err
		}
		return s.Blobs.Remove(*sha)
	})
	return jobs.Classify("database", err)
}

func printChanged(ctx context.Context, tx pgx.Tx, now time.Time, userID, id string, version int64) error {
	payload, err := proto.Marshal(&learningv1.YearReportPrintChanged{PrintId: id})
	if err != nil {
		return err
	}
	return events.Append(ctx, tx, now, events.New{Scopes: []string{events.UserScope(userID)}, Type: EventPrint, EntityID: id, RowVersion: version, Payload: payload})
}

// GetYearReportPrintFile reads a part of a print of the caller; every part asks again whether the print still holds.
func (s *Reports) GetYearReportPrintFile(ctx context.Context, req *learningv1.GetYearReportPrintFileRequest) (*learningv1.GetYearReportPrintFileResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !isUUID(req.GetPrintId()) {
		return nil, bad("print_id")
	}
	var sha, label string
	var outdated bool
	err = s.Pool.QueryRow(ctx, `SELECT p.pdf_sha256, `+printOutdated+`, `+printLabel+`
		WHERE p.print_id = $1::uuid AND p.requested_by = $2::uuid AND p.state = 'READY' AND p.expires_at > $3`, req.GetPrintId(), p.UserID, s.Clock.Now()).Scan(&sha, &outdated, &label)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, status.Error(codes.NotFound, "print")
	}
	if outdated {
		return nil, status.Error(codes.FailedPrecondition, "outdated")
	}
	out := &learningv1.GetYearReportPrintFileResponse{}
	if err == nil {
		out.Part, err = s.part(fileName("jahresberichte", label), sha, req.GetOffset())
	}
	if err != nil {
		return nil, s.done("reading a print", err)
	}
	return out, nil
}

// lastPrint is the last print the caller asked for in a school year, until it is deleted; nil without one.
func lastPrint(ctx context.Context, db Querier, now time.Time, userID, yearID string) (*learningv1.YearReportPrint, error) {
	out := &learningv1.YearReportPrint{}
	var state string
	err := db.QueryRow(ctx, `
		SELECT p.print_id::text, p.state, p.reports, ARRAY(SELECT s.first_name || ' ' || s.last_name FROM year_reports r JOIN students s USING (student_id)
			WHERE r.report_id = ANY(p.left_out) ORDER BY s.last_name COLLATE "und-x-icu", s.first_name COLLATE "und-x-icu", s.student_id), coalesce(p.site_id::text, ''), coalesce(p.class_id::text, ''), coalesce(p.template_id::text, ''),
			p.state = 'READY' AND `+printOutdated+`, `+printLabel+`
		WHERE p.requested_by = $1::uuid AND p.academic_year_id = $2::uuid AND coalesce(p.expires_at, p.created_at + interval '1 day') > $3 ORDER BY p.created_at DESC, p.print_id DESC LIMIT 1`,
		userID, yearID, now).Scan(&out.PrintId, &state, &out.Reports, &out.LeftOut, &out.SiteId, &out.ClassId, &out.TemplateId, &out.Outdated, &out.Label)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	out.State = map[string]learningv1.YearReportPrintState{"QUEUED": learningv1.YearReportPrintState_YEAR_REPORT_PRINT_STATE_QUEUED,
		"READY": learningv1.YearReportPrintState_YEAR_REPORT_PRINT_STATE_READY, "FAILED": learningv1.YearReportPrintState_YEAR_REPORT_PRINT_STATE_FAILED}[state]
	return out, err
}
