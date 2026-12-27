package yearreport

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	learningv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/learning/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The second reading (YEAR-REPORT §5; slice 6B.8; REQ-CUST-ACAD-074; UJ-02.S91, E85): the coach hands a report to the reader of her reports, who corrects
// small mistakes in the text and writes larger points as notes; the coach decides about them. A note never stands in the report.

// The states of a report between its first saved field and its first version.
const (
	stateDraft   = "DRAFT"
	stateReading = "READING"
	stateRead    = "READ"
)

// maxNote is the most characters of a note.
const maxNote = 1000

type note struct {
	id, section, text, byID, by string
	done                        bool
}

// loadReaders reads who reads the reports of each coach, with the roles of the day.
func loadReaders(ctx context.Context, db Querier, now time.Time, templates map[string]*template, ids []string) error {
	rows, err := db.Query(ctx, `
		SELECT r.template_id::text, r.coach_user_id::text, u.user_id::text, u.first_name || ' ' || u.last_name, u.status = 'ACTIVE' AND roles_at(u.user_id, u.roles, $2::timestamptz) & $3 <> 0
		FROM year_report_readers r JOIN users u ON u.user_id = r.reader_user_id WHERE r.template_id = ANY($1::uuid[])`, ids, now, int32(authz.RoleTeacher))
	if err != nil {
		return err
	}
	var in, coach string
	var p person
	_, err = pgx.ForEachRow(rows, []any{&in, &coach, &p.id, &p.name, &p.active}, func() error {
		if templates[in].readers == nil {
			templates[in].readers = map[string]person{}
		}
		templates[in].readers[coach] = p
		return nil
	})
	return err
}

// secondReading reports whether the school works with a second reading: the stage is used, and there is a day for it or somebody who reads.
func (t *template) secondReading() bool {
	return t.stages[stageReading].used && (t.stages[stageReading].due != nil || len(t.readers) > 0)
}

// readerFor is who reads the report of a child next: the reader of her coach, unless it is her own child.
func (t *template) readerFor(c *child) (person, bool) {
	p, ok := t.readers[c.coach.id]
	return p, ok && p.active && !c.kept[p.id]
}

// with reports whether a person reads the report as the second now.
func (r *report) with(userID string) bool {
	return r != nil && r.state == stateReading && r.reader.id == userID
}

// readBy reports whether a person read the report as the second and is done.
func (r *report) readBy(userID string) bool {
	return r != nil && r.state == stateRead && r.reader.id == userID
}

// notRead reports whether a report would be finished without the second reading; a correction needs none.
func (v *view) notRead() bool {
	r := v.child.report
	return v.template.secondReading() && len(r.versionsOf()) == 0 && (r == nil || r.state != stateRead)
}

// stageOf is the stage a report is in, and the last day of it: the first two follow from its fields.
func (t *template) stageOf(c *child, parts []part) (int, *time.Time) {
	switch {
	case c.report.finished():
		return stageFinish, nil
	case c.report.correcting():
		return stageWriting, nil
	case c.report != nil && c.report.state == stateReading:
		return stageReading, t.stages[stageReading].due
	case slices.ContainsFunc(parts, func(x part) bool { return x.stage == stageFeedback }):
		return stageFeedback, t.stages[stageFeedback].due
	case c.report != nil && c.report.state == stateRead:
		return stageWriting, t.stages[stageFinish].due // what is left is to finish it
	}
	return stageWriting, t.stages[stageWriting].due
}

func loadNotes(ctx context.Context, db Querier, reportID string) ([]note, error) {
	rows, err := db.Query(ctx, `
		SELECT n.note_id::text, n.section_id::text, n.text, coalesce(n.written_by::text, ''), coalesce(u.first_name || ' ' || u.last_name, ''), n.done_at IS NOT NULL
		FROM year_report_notes n LEFT JOIN users u ON u.user_id = n.written_by WHERE n.report_id = $1::uuid ORDER BY n.written_at, n.note_id`, reportID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (n note, err error) {
		return n, r.Scan(&n.id, &n.section, &n.text, &n.byID, &n.by, &n.done)
	})
}

// readingProto is what whoever writes the whole report sees of its second reading, and the reader who is done: she sees her own notes. Of a report that was
// finished once there are only the notes, for whoever answers for it.
func (v *view) readingProto(ctx context.Context, db Querier) (*learningv1.YearReportReading, error) {
	r, userID := v.child.report, v.caller
	if last, ok := r.last(); ok {
		if !v.rights.coach {
			return nil, nil
		}
		out, titles := &learningv1.YearReportReading{}, map[string]string{}
		for _, sec := range last.content.GetSections() {
			titles[sec.GetSectionId()] = sec.GetTitle()
		}
		notes, err := loadNotes(ctx, db, r.id)
		if len(notes) == 0 {
			return nil, err
		}
		for _, n := range notes {
			out.Notes = append(out.Notes, n.proto(titles[n.section]))
		}
		return out, err
	}
	// A report that is with somebody, or was, keeps its reading also when the school takes the pair out.
	begun := r != nil && r.state != stateDraft
	if (!v.rights.whole && !v.rights.reader) || (!v.template.secondReading() && !begun) {
		return nil, nil
	}
	out := &learningv1.YearReportReading{Due: dateProtoOrNil(v.template.stages[stageReading].due)}
	if p, ok := v.template.readerFor(v.child); ok {
		out.ReaderName = p.name
	}
	if r == nil {
		return out, nil
	}
	if out.WithReader, out.Mine = r.state == stateReading, r.with(userID); r.state != stateDraft {
		out.ReaderName = r.reader.name
	}
	if r.state == stateRead && r.readAt != nil {
		out.ReadOn = dateProto(dayOf(*r.readAt))
	}
	if out.ReadByMe = r.readBy(userID); out.ReadByMe {
		out.CanReopen = v.reopens() == nil
	}
	if out.Mine || out.ReadByMe {
		for _, x := range v.child.answersFor(v.admins) {
			out.Tells = append(out.Tells, x.name)
		}
	}
	notes, err := loadNotes(ctx, db, r.id)
	for _, n := range notes {
		if !v.rights.whole && n.byID != userID {
			continue
		}
		title := ""
		if i := slices.IndexFunc(v.chapters, func(ch *chapter) bool { return ch.id == n.section }); i >= 0 {
			title = v.chapters[i].title
		}
		x := n.proto(title)
		x.Mine = out.Mine && n.byID == userID
		out.Notes = append(out.Notes, x)
	}
	return out, err
}

func (n note) proto(section string) *learningv1.YearReportNote {
	return &learningv1.YearReportNote{NoteId: n.id, SectionId: n.section, SectionTitle: section, Text: n.text, ByName: n.by, Done: n.done}
}

// errChangedSince: the coach works on the report, so its reader does not take it up by herself.
var errChangedSince = status.Error(codes.FailedPrecondition, "changed_since")

// reopens says why the reader of a report that is read does not take it up again; nil when she may.
func (v *view) reopens() error {
	switch r := v.child.report; {
	case !v.template.stages[stageReading].used:
		return status.Error(codes.FailedPrecondition, "no_reader")
	case r.changedSince:
		return errChangedSince
	}
	return nil
}

// inReport opens the draft of a report under its lock and runs a change of its reading. may decides who.
func (s *Reports) inReport(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, studentID, yearID string, may func(v *view) error, do func(v *view, reportID string) error) error {
	look := func() (*view, error) {
		v, err := s.open(ctx, tx, p, now, studentID, yearID)
		switch {
		case err != nil:
			return nil, err
		case v.rights.none() && !v.rights.reader:
			return nil, errDenied
		case v.final:
			return nil, errFinished
		}
		return v, may(v)
	}
	v, err := look()
	if err != nil {
		return err
	}
	reportID, err := lockReport(ctx, tx, now, v.child.id, v.year.id, v.template.id)
	if isForeignKey(err) {
		return errStale
	}
	if err != nil {
		return err
	}
	if v, err = look(); err != nil {
		return err
	}
	if err := do(v, reportID); err != nil {
		return err
	}
	return s.touched(ctx, tx, now, reportID, v)
}

// The notices of the reading. Params: Subject whose report, or who read it, Before how many reports or notes, After the day; the related record is the
// child, for the link alone.
const (
	KindHandedOn = "learning.year_report_handed_on"
	KindRead     = "learning.year_report_read"
	KindReopened = "learning.year_report_reopened"
)

// tellReader tells who reads that reports of a coach wait for her; one report is linked.
func tellReader(ctx context.Context, tx pgx.Tx, now time.Time, actor, coachName, reader string, t *template, students ...string) error {
	n := notify.Notice{Kind: KindHandedOn, SubjectKind: notify.SubjectAccount, SubjectID: reader,
		Params: notify.Params{Subject: coachName, Before: strconv.Itoa(len(students)), After: dayWords(t.stages[stageReading].due)}}
	if len(students) == 1 {
		n.RelatedID = students[0]
	}
	batch := notify.NewBatch(actor, now)
	if _, err := batch.Add(ctx, tx, n, reader); err != nil {
		return err
	}
	return batch.Close(ctx, tx)
}

// aboutReport renders a notice that leads to the report of the child it is about, without naming her.
func aboutReport(none, one, many i18n.Key) notify.Renderer {
	return notify.Renderer{Render: func(l i18n.Locale, v notify.View) notify.Text {
		link := "/year-reports"
		if v.RelatedID != "" {
			link += "/" + v.RelatedID
		}
		key := many
		switch v.Params.Before {
		case "0":
			key = none
		case "1":
			key = one
		}
		return ownWork(link, key, key).Render(l, v)
	}}
}

// HandOnYearReport gives a report to the reader of its coach.
func (s *Reports) HandOnYearReport(ctx context.Context, req *learningv1.HandOnYearReportRequest) (*learningv1.HandOnYearReportResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &learningv1.HandOnYearReportResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "HandOnYearReport", out, func(tx pgx.Tx, now time.Time) error {
		return s.inReport(ctx, tx, p, now, req.GetStudentId(), req.GetAcademicYearId(), func(v *view) error {
			r := v.child.report
			_, ok := v.template.readerFor(v.child)
			switch {
			case !v.rights.coach:
				return errDenied
			case r.correcting():
				return status.Error(codes.FailedPrecondition, "correcting")
			case r != nil && r.state == stateReading:
				return status.Error(codes.FailedPrecondition, "reading")
			case !ok || !v.template.stages[stageReading].used:
				return status.Error(codes.FailedPrecondition, "no_reader")
			}
			return nil
		}, func(v *view, reportID string) error {
			reader, _ := v.template.readerFor(v.child)
			if _, err := tx.Exec(ctx, `UPDATE year_reports SET state = 'READING', reader_user_id = $2::uuid, read_at = NULL, changed_since_read = false WHERE report_id = $1::uuid`, reportID, reader.id); err != nil {
				return err
			}
			return tellReader(ctx, tx, now, p.UserID, v.child.coach.name, reader.id, v.template, v.child.id)
		})
	})
	if err != nil {
		return nil, s.done("handing a report on", err)
	}
	return out, nil
}

// onlyReader lets the reader through while the report is with her.
func onlyReader(userID string) func(v *view) error {
	return func(v *view) error {
		if !v.child.report.with(userID) {
			return errDenied
		}
		return nil
	}
}

// CloseYearReportReading ends the reading and tells the coach.
func (s *Reports) CloseYearReportReading(ctx context.Context, req *learningv1.CloseYearReportReadingRequest) (*learningv1.CloseYearReportReadingResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &learningv1.CloseYearReportReadingResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "CloseYearReportReading", out, func(tx pgx.Tx, now time.Time) error {
		return s.inReport(ctx, tx, p, now, req.GetStudentId(), req.GetAcademicYearId(), onlyReader(p.UserID), func(v *view, reportID string) error {
			if _, err := tx.Exec(ctx, `UPDATE year_reports SET state = 'READ', read_at = $2, changed_since_read = false WHERE report_id = $1::uuid`, reportID, now); err != nil {
				return err
			}
			notes, err := loadNotes(ctx, tx, reportID)
			if err != nil {
				return err
			}
			open := slices.DeleteFunc(notes, func(n note) bool { return n.done })
			return v.tellCoach(ctx, tx, now, KindRead, len(open))
		})
	})
	if err != nil {
		return nil, s.done("closing a reading", err)
	}
	return out, nil
}

// tellCoach tells whoever answers for a report what its reader did.
func (v *view) tellCoach(ctx context.Context, tx pgx.Tx, now time.Time, kind string, notes int) error {
	batch := notify.NewBatch(v.caller, now)
	for _, x := range v.child.answersFor(v.admins) {
		if _, err := batch.Add(ctx, tx, notify.Notice{Kind: kind, SubjectKind: notify.SubjectAccount, SubjectID: x.id, RelatedID: v.child.id,
			Params: notify.Params{Subject: v.child.report.reader.name, Before: strconv.Itoa(notes)}}, x.id); err != nil {
			return err
		}
	}
	return batch.Close(ctx, tx)
}

// ReopenYearReportReading gives the reader the report back that she had closed, and tells the coach.
func (s *Reports) ReopenYearReportReading(ctx context.Context, req *learningv1.ReopenYearReportReadingRequest) (*learningv1.ReopenYearReportReadingResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &learningv1.ReopenYearReportReadingResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "ReopenYearReportReading", out, func(tx pgx.Tx, now time.Time) error {
		return s.inReport(ctx, tx, p, now, req.GetStudentId(), req.GetAcademicYearId(), func(v *view) error {
			if !v.child.report.readBy(p.UserID) {
				return errDenied
			}
			return v.reopens()
		}, func(v *view, reportID string) error {
			tag, err := tx.Exec(ctx, `UPDATE year_reports SET state = 'READING', read_at = NULL WHERE report_id = $1::uuid AND state = 'READ' AND reader_user_id = $2::uuid AND NOT changed_since_read`,
				reportID, p.UserID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return errChangedSince
			}
			return v.tellCoach(ctx, tx, now, KindReopened, 0)
		})
	})
	if err != nil {
		return nil, s.done("taking a reading up again", err)
	}
	return out, nil
}

// SaveYearReportNote writes, changes or takes out a note of the reader.
func (s *Reports) SaveYearReportNote(ctx context.Context, req *learningv1.SaveYearReportNoteRequest) (*learningv1.SaveYearReportNoteResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	text := strings.TrimSpace(req.GetText())
	if tooLong(text, maxNote) || (text == "" && req.GetNoteId() == "") {
		return nil, bad("text")
	}
	if req.GetNoteId() != "" && !isUUID(req.GetNoteId()) {
		return nil, bad("note_id")
	}
	out := &learningv1.SaveYearReportNoteResponse{NoteId: req.GetNoteId()}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SaveYearReportNote", out, func(tx pgx.Tx, now time.Time) error {
		return s.inReport(ctx, tx, p, now, req.GetStudentId(), req.GetAcademicYearId(), onlyReader(p.UserID), func(v *view, reportID string) error {
			if req.GetNoteId() == "" {
				if !slices.ContainsFunc(v.chapters, func(ch *chapter) bool { return ch.id == req.GetSectionId() }) {
					return bad("section_id")
				}
				return tx.QueryRow(ctx, `INSERT INTO year_report_notes (report_id, section_id, text, written_by, written_at) VALUES ($1::uuid, $2::uuid, $3, $4::uuid, $5) RETURNING note_id::text`,
					reportID, req.GetSectionId(), text, p.UserID, now).Scan(&out.NoteId)
			}
			sql, args := `UPDATE year_report_notes SET text = $4, done_at = NULL WHERE note_id = $1::uuid AND report_id = $2::uuid AND written_by = $3::uuid`, []any{req.GetNoteId(), reportID, p.UserID, text}
			if text == "" {
				sql, args = `DELETE FROM year_report_notes WHERE note_id = $1::uuid AND report_id = $2::uuid AND written_by = $3::uuid`, args[:3]
			}
			tag, err := tx.Exec(ctx, sql, args...)
			if err == nil && tag.RowsAffected() == 0 {
				return status.Error(codes.NotFound, "note")
			}
			return err
		})
	})
	if err != nil {
		return nil, s.done("saving a note", err)
	}
	return out, nil
}

// TickYearReportNote says that the coach is done with a note, or not yet.
func (s *Reports) TickYearReportNote(ctx context.Context, req *learningv1.TickYearReportNoteRequest) (*learningv1.TickYearReportNoteResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !isUUID(req.GetNoteId()) {
		return nil, bad("note_id")
	}
	out := &learningv1.TickYearReportNoteResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "TickYearReportNote", out, func(tx pgx.Tx, now time.Time) error {
		return s.inReport(ctx, tx, p, now, req.GetStudentId(), req.GetAcademicYearId(), func(v *view) error {
			switch {
			case !v.rights.coach:
				return errDenied
			case v.child.report.correcting():
				return status.Error(codes.FailedPrecondition, "correcting") // the notes of a finished report are only read
			}
			return nil
		}, func(_ *view, reportID string) error {
			tag, err := tx.Exec(ctx, `UPDATE year_report_notes SET done_at = CASE WHEN $3 THEN $4::timestamptz END WHERE note_id = $1::uuid AND report_id = $2::uuid`, req.GetNoteId(), reportID, req.GetDone(), now)
			if err == nil && tag.RowsAffected() == 0 {
				return status.Error(codes.NotFound, "note")
			}
			return err
		})
	})
	if err != nil {
		return nil, s.done("ticking a note", err)
	}
	return out, nil
}

// pairs are the coaches of the template's children, by name, with who reads their reports.
func (t *template) pairs(children []*child) []*learningv1.YearReportPair {
	var out []*learningv1.YearReportPair
	for _, c := range children {
		if c.templateID != t.id || c.leftOn != nil || !c.coachActive || slices.ContainsFunc(out, func(x *learningv1.YearReportPair) bool { return x.CoachUserId == c.coach.id }) {
			continue
		}
		r := t.readers[c.coach.id]
		out = append(out, &learningv1.YearReportPair{CoachUserId: c.coach.id, CoachName: c.coach.name, ReaderUserId: r.id, ReaderName: r.name, Active: r.active})
	}
	slices.SortFunc(out, func(a, b *learningv1.YearReportPair) int {
		return strings.Compare(a.CoachName+a.CoachUserId, b.CoachName+b.CoachUserId)
	})
	return out
}

// SaveYearReportReader chooses who reads the reports of a coach.
func (s *Templates) SaveYearReportReader(ctx context.Context, req *learningv1.SaveYearReportReaderRequest) (*learningv1.SaveYearReportReaderResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	coach, reader := req.GetCoachUserId(), req.GetReaderUserId()
	switch {
	case !isUUID(coach):
		return nil, bad("coach_user_id")
	case reader != "" && (!isUUID(reader) || reader == coach):
		return nil, bad("reader_user_id")
	}
	out := &learningv1.SaveYearReportReaderResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SaveYearReportReader", out, func(tx pgx.Tx, now time.Time) error {
		t, err := s.edit(ctx, tx, now, byTemplate, req.GetTemplateId(), "template")
		if err != nil {
			return err
		}
		was := t.readers[coach]
		switch {
		case was.id != req.GetSeenUserId():
			return errStale
		case was.id == reader:
			return nil
		}
		y := year{id: t.year, name: t.yearName, first: t.yearFirst, last: t.yearLast}
		children, err := loadChildren(ctx, tx, dayOf(now), y, nil)
		if err != nil {
			return err
		}
		pairs := t.pairs(children)
		of := func(id string) *learningv1.YearReportPair {
			if i := slices.IndexFunc(pairs, func(x *learningv1.YearReportPair) bool { return x.CoachUserId == id }); i >= 0 {
				return pairs[i]
			}
			return nil
		}
		if of(coach) == nil {
			return bad("coach_user_id")
		}
		if reader == "" {
			if _, err := tx.Exec(ctx, `DELETE FROM year_report_readers WHERE template_id = $1::uuid AND coach_user_id = $2::uuid`, t.id, coach); err != nil {
				return err
			}
			return s.changed(ctx, tx, now, p, t.id, "reader", of(coach).CoachName+": "+was.name, "")
		}
		teachers, err := loadTeachers(ctx, tx, now)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(teachers, func(x *learningv1.YearReportPerson) bool { return x.UserId == reader })
		if i < 0 {
			return bad("reader_user_id")
		}
		set := func(coach, reader string) error {
			_, err := tx.Exec(ctx, `INSERT INTO year_report_readers (template_id, coach_user_id, reader_user_id) VALUES ($1::uuid, $2::uuid, $3::uuid)
				ON CONFLICT (template_id, coach_user_id) DO UPDATE SET reader_user_id = EXCLUDED.reader_user_id`, t.id, coach, reader)
			return err
		}
		if err := set(coach, reader); err != nil {
			return err
		}
		before := ""
		if was.id != "" {
			before = of(coach).CoachName + ": " + was.name
		}
		if err := s.changed(ctx, tx, now, p, t.id, "reader", before, of(coach).CoachName+": "+teachers[i].Name); err != nil {
			return err
		}
		if back := of(reader); back != nil && back.ReaderUserId == "" {
			if err := set(reader, coach); err != nil {
				return err
			}
			if err := s.changed(ctx, tx, now, p, t.id, "reader", "", back.CoachName+": "+of(coach).CoachName); err != nil {
				return err
			}
		}
		// What somebody reads now moves to the new reader, with its corrections and notes.
		var moved []string
		for _, c := range children {
			if c.templateID != t.id || c.coach.id != coach || c.kept[reader] || c.report == nil || c.report.state != stateReading {
				continue
			}
			tag, err := tx.Exec(ctx, `UPDATE year_reports SET reader_user_id = $2::uuid, row_version = row_version + 1 WHERE report_id = $1::uuid AND state = 'READING'`, c.report.id, reader)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				continue // read or finished a moment ago
			}
			moved = append(moved, c.id)
			if err := reportChanged(ctx, tx, now, t.id, c.id, t.year, c.report.version+1); err != nil {
				return err
			}
		}
		if len(moved) == 0 {
			return nil
		}
		return tellReader(ctx, tx, now, p.UserID, of(coach).CoachName, reader, t, moved...)
	})
	if err != nil {
		return nil, s.done("choosing a reader", err)
	}
	return out, nil
}
