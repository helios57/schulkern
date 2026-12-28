package yearreport

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/blob"
	"github.com/helios57/schulkern/backend/internal/core/session"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	learningv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/learning/v1"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

// Finishing a report and correcting it (YEAR-REPORT §6; slice 6B.3; UJ-02.S93, E87).

// maxReason is the most characters of the reason for an exception.
const maxReason = 500

// gap is something that is still empty.
type gap struct {
	name        string
	responsible []string
	// draft: there is a text, but nobody confirmed it; feedback: one of an offering that is neither in the running text nor set aside.
	draft, feedback bool
	end             learningv1.YearReportEndGap
}

func (v *view) gaps() []gap {
	var out []gap
	for _, ch := range v.chapters {
		for _, f := range ch.fields {
			if (f.aside && !f.pending()) || (!f.aside && !f.waits()) {
				continue
			}
			g := gap{name: f.name(), draft: f.state == draft && !f.aside, feedback: f.aside}
			for _, p := range f.responsible {
				g.responsible = append(g.responsible, p.name)
			}
			out = append(out, g)
		}
	}
	for _, x := range v.end.missing {
		out = append(out, gap{end: x})
	}
	return out
}

// firstVisible is the first day the family reads a report that is finished today.
func (t *template) firstVisible(today time.Time) time.Time {
	if t.visibleFrom != nil && t.visibleFrom.After(today) {
		return *t.visibleFrom
	}
	return today
}

// finishing opens the draft of a report for whoever may finish it.
func (s *Reports) finishing(ctx context.Context, db pgx.Tx, p session.Principal, now time.Time, studentID, yearID string) (*view, error) {
	v, err := s.open(ctx, db, p, now, studentID, yearID)
	switch {
	case err != nil:
		return nil, err
	case !v.rights.coach:
		return nil, errDenied
	case v.final:
		return nil, errFinished
	}
	if err := s.ends(ctx, db, now, v); err != nil {
		return nil, err
	}
	return v, s.enclose(ctx, db, now, v)
}

// PreviewYearReport makes the PDF the report would be, with *Entwurf* across every page, and says what is empty and who will read it.
func (s *Reports) PreviewYearReport(ctx context.Context, req *learningv1.PreviewYearReportRequest) (*learningv1.PreviewYearReportResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &learningv1.PreviewYearReportResponse{}
	err = s.read(ctx, func(db pgx.Tx, now time.Time) error {
		v, err := s.finishing(ctx, db, p, now, req.GetStudentId(), req.GetAcademicYearId())
		if err != nil {
			return err
		}
		sc, err := loadSchool(ctx, db)
		if err != nil {
			return err
		}
		content := v.freeze(sc)
		if _, out.ContentSha256, err = checksum(content); err != nil {
			return err
		}
		out.Pdf = pdf.ComposeAbout(drawPages(content, sc.logo, v.end.picture, true, put(wordDraftOf.in(localeOf(content)), "{date}", day(now))), about(content))
		for _, g := range v.gaps() {
			out.Gaps = append(out.Gaps, &learningv1.YearReportGap{Name: g.name, Responsible: g.responsible, Draft: g.draft, Feedback: g.feedback, End: g.end})
		}
		out.WithdrawsEarlier = v.child.report != nil && v.child.report.withdraws
		out.NotRead, out.NoSignature = v.notRead(), v.end.stored.GetName() != "" && v.end.picture == nil
		today := dayOf(now)
		families, err := familiesOf(ctx, db, today, v.child.id)
		if err != nil {
			return err
		}
		for _, f := range families[v.child.id] {
			out.Readers = append(out.Readers, f.name)
		}
		if from := v.template.firstVisible(today); from.After(today) {
			out.VisibleFrom = dateProto(from)
		}
		return nil
	})
	if err != nil {
		return nil, s.done("previewing a report", err)
	}
	return out, nil
}

// FinishYearReport stores the report as a version of its own. The files go to the blob store before the row that names them: a file nobody
// names is harmless, a name without its file is not.
func (s *Reports) FinishYearReport(ctx context.Context, req *learningv1.FinishYearReportRequest) (*learningv1.FinishYearReportResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	reason := strings.TrimSpace(req.GetOverrideReason())
	if tooLong(reason, maxReason) {
		return nil, bad("override_reason")
	}
	out := &learningv1.FinishYearReportResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "FinishYearReport", out, func(db pgx.Tx, now time.Time) error {
		v, err := s.finishing(ctx, db, p, now, req.GetStudentId(), req.GetAcademicYearId())
		if err != nil {
			return err
		}
		reportID, err := lockReport(ctx, db, now, v.child.id, v.year.id, v.template.id)
		if isForeignKey(err) {
			return errStale
		}
		if err != nil {
			return err
		}
		// Once more under the locks: nobody saves a field of this report until it is finished, and the day *Sichtbar für Familien ab* does not move before
		// this version is there to follow it (followDay).
		if v, err = s.finishing(ctx, db, p, now, v.child.id, v.year.id); err != nil {
			return err
		}
		sc, err := loadSchool(ctx, db)
		if err != nil {
			return err
		}
		content := v.freeze(sc)
		raw, sum, err := checksum(content)
		if err != nil {
			return err
		}
		today := dayOf(now)
		visible := v.template.firstVisible(today)
		withdraws := v.child.report != nil && v.child.report.withdraws
		if sum != req.GetContentSha256() || withdraws != req.GetWithdrawsEarlier() || iso(visible) != iso(sawDay(req.GetVisibleFrom(), today)) {
			return errStale
		}
		gaps := v.gaps()
		switch {
		case len(gaps) == 0 && !v.notRead():
			reason = ""
		case reason == "":
			return status.Error(codes.FailedPrecondition, "gaps")
		}
		before := v.child.report.versions
		next := version{number: len(before) + 1, finished: now}
		file := pdf.ComposeAbout(drawPages(content, sc.logo, v.end.picture, false, footer(content, next, before)), about(content))
		if err := blob.LockWrite(ctx, db); err != nil {
			return err
		}
		if sc.logo != nil {
			if _, err := s.Blobs.Put(pdf.SmallLogo(sc.logo)); err != nil {
				return err
			}
		}
		pdfSHA, err := s.Blobs.Put(file)
		if err != nil {
			return err
		}
		signature, err := s.seal(v.end, reportID, next.number)
		if err != nil {
			return err
		}
		if _, err := db.Exec(ctx, `
			INSERT INTO year_report_versions (report_id, version, content, content_checksum, pdf_sha256, logo_sha256, finished_by, finished_at, override_reason, visible_from, signature_sealed)
			VALUES ($1::uuid, $2, $3, $4, $5, NULLIF($10, ''), $6::uuid, $7, NULLIF($8, ''), $9::date, $11)`,
			reportID, next.number, raw, sum, pdfSHA, p.UserID, now, reason, iso(visible), content.GetLogoSha256(), signature); err != nil {
			return err
		}
		if _, err := db.Exec(ctx, `UPDATE year_reports SET state = 'FINISHED', reader_user_id = NULL, withdraws_earlier = false WHERE report_id = $1::uuid`, reportID); err != nil {
			return err
		}
		if err := audit.Append(ctx, db, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.YearReportFinished, SubjectKind: audit.KindStudent,
			SubjectID: v.child.id, RelatedID: v.year.id, Field: "year_report", After: versionWords(v.year.name, next.number), Reason: reason, Override: reason != ""}); err != nil {
			return err
		}
		if withdraws {
			if err := withdraw(ctx, db, now, p, v, reportID, next.number); err != nil {
				return err
			}
		}
		out.Version = int32(next.number)
		if visible.After(today) {
			err = enqueueVisible(ctx, db, now, visible)
		} else {
			err = tellVisible(ctx, db, now, p.UserID, reportID)
		}
		if err != nil {
			return err
		}
		return s.touched(ctx, db, now, reportID, v)
	})
	if err != nil {
		return nil, s.done("finishing a report", err)
	}
	return out, nil
}

// versionWords is a version as the audit trail names it: "2026/27=2".
func versionWords(year string, number int) string { return year + "=" + itoa(number) }

// CorrectYearReport opens a draft with every text of the last version. A version the family could not read yet is taken back: it never
// becomes readable, also when its day comes while the correction is open.
func (s *Reports) CorrectYearReport(ctx context.Context, req *learningv1.CorrectYearReportRequest) (*learningv1.CorrectYearReportResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &learningv1.CorrectYearReportResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "CorrectYearReport", out, func(db pgx.Tx, now time.Time) error {
		open := func() (*view, error) {
			v, err := s.open(ctx, db, p, now, req.GetStudentId(), req.GetAcademicYearId())
			switch {
			case err != nil:
				return nil, err
			case !v.rights.coach:
				return nil, errDenied
			case !v.final:
				return nil, status.Error(codes.FailedPrecondition, "not_finished")
			}
			return v, nil
		}
		v, err := open()
		if err != nil {
			return err
		}
		reportID, err := lockReport(ctx, db, now, v.child.id, v.year.id, v.template.id)
		if err != nil {
			return err
		}
		if v, err = open(); err != nil {
			return err
		}
		last, _ := v.child.report.last()
		if last.visible != nil && last.visible.After(dayOf(now)) {
			if _, err := db.Exec(ctx, `UPDATE year_report_versions SET visible_from = NULL WHERE report_id = $1::uuid AND version = $2`, reportID, last.number); err != nil {
				return err
			}
		}
		// The versions of the fields go on: words that somebody typed into the last version while she had no connection never replace a newer text.
		rows, err := db.Query(ctx, `DELETE FROM year_report_fields WHERE report_id = $1::uuid RETURNING coalesce(block_id, extra_id)::text || coalesce(item_id::text, '') || part, row_version`, reportID)
		if err != nil {
			return err
		}
		var keys []string
		var versions []int64
		var id string
		var version int64
		if _, err := pgx.ForEachRow(rows, []any{&id, &version}, func() error { keys, versions = append(keys, id), append(versions, version); return nil }); err != nil {
			return err
		}
		// The page showed the version of the year summary together with that of the row (computeModules).
		summaries, err := s.summaryVersions(ctx, db, now, v)
		if err != nil {
			return err
		}
		for _, sec := range last.content.GetSections() {
			for _, f := range sec.GetFields() {
				if n := summaries[f.GetItemId()]; f.GetPart() == partPersonal && n > 0 {
					key := f.GetBlockId() + f.GetItemId() + f.GetPart()
					if i := slices.Index(keys, key); i >= 0 {
						versions[i] += n
					} else {
						keys, versions = append(keys, key), append(versions, n)
					}
				}
				if _, err := db.Exec(ctx, `
					INSERT INTO year_report_fields (report_id, block_id, extra_id, item_id, part, text, omitted, updated_at, row_version)
					VALUES ($1::uuid, CASE WHEN NOT $10 THEN $2::uuid END, CASE WHEN $10 THEN $2::uuid END, NULLIF($3, '')::uuid, $4, $5, $6, $7, coalesce((SELECT o.version FROM unnest($8::text[], $9::bigint[]) o (id, version) WHERE o.id = $2 || $3 || $4), 0) + 1)`,
					reportID, f.GetBlockId(), f.GetItemId(), f.GetPart(), f.GetText(), f.GetOmitted(), last.finished, keys, versions, f.GetExtra()); err != nil {
					return err
				}
			}
		}
		if _, err := db.Exec(ctx, `UPDATE year_reports SET state = 'DRAFT', facts_changed_at = CASE WHEN facts_changed_at > $2 THEN facts_changed_at END, facts_seen_at = NULL WHERE report_id = $1::uuid`, reportID, last.finished); err != nil {
			return err
		}
		if err := audit.Append(ctx, db, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.YearReportCorrection, SubjectKind: audit.KindStudent,
			SubjectID: v.child.id, RelatedID: v.year.id, Field: "year_report", After: versionWords(v.year.name, last.number)}); err != nil {
			return err
		}
		return s.touched(ctx, db, now, reportID, v)
	})
	if err != nil {
		return nil, s.done("correcting a report", err)
	}
	return out, nil
}

// summaryVersions are the versions of the year summaries that stand in a report that was finished once, by module. A corrected report has its own
// texts, whose versions stand in its rows.
func (s *Reports) summaryVersions(ctx context.Context, db Querier, now time.Time, v *view) (map[string]int64, error) {
	texts := s.People.OfferingTexts()
	if texts == nil || len(v.child.report.versions) > 1 {
		return nil, nil
	}
	all, err := texts.OfYear(ctx, db, now, v.year.id, []string{v.child.id})
	out := map[string]int64{}
	for _, m := range all[v.child.id] {
		if m.Summary {
			out[m.ID] = m.Personal.Version
		}
	}
	return out, err
}

// sawDay is the day a preview named: at once without one.
func sawDay(d *commonv1.LocalDate, today time.Time) time.Time {
	if at, ok := dayFrom(d); ok && at != nil {
		return *at
	}
	return today
}

// versionProto is a finished version of all; the family learns neither who finished it nor why, and counts only what it could read.
func versionProto(v version, all []version, staff bool) *learningv1.YearReportVersion {
	out := &learningv1.YearReportVersion{Version: int32(forFamily(all, v.number)), FinishedOn: dateProto(dayOf(v.finished))}
	if v.visible != nil {
		out.VisibleFrom = dateProto(*v.visible)
	}
	if staff {
		out.FamilyVersion, out.Version = out.Version, int32(v.number)
		out.FinishedByName, out.Exception, out.PdfSha256 = v.by, v.exception, v.pdf
	}
	return out
}
