package health

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/accesslog"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/documents"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/importantinfo"
	"github.com/helios57/schulkern/backend/internal/core/lists"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	healthv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/health/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// diagnosesPerPiece is how many children a piece of the list holds: a text has up to 2000 characters, and a message of wsgrpc holds 256 KiB.
const diagnosesPerPiece = 20

// lastDay is the last day of a child who has left, nil before.
func lastDay(x pupil) *commonv1.LocalDate {
	if x.left.IsZero() {
		return nil
	}
	return dateProto(&x.left)
}

// diagnosisRow is a child of the list.
type diagnosisRow struct {
	pupil
	diagnosis
	own bool
	// files is how many documents there are, waiting how many of them the office has not checked, 0 for everybody else.
	files, waiting int
}

// diagnosisRows are the children somebody finds on the list, by last name, and the names of her own children about whom she reads nothing, whether
// there is a diagnosis or not: a list without them must not pass for the whole one.
func (s *Diagnoses) diagnosisRows(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal) (list []diagnosisRow, without []string, err error) {
	rows, err := tx.Query(ctx, `
		SELECT x.student_id::text FROM (SELECT student_id FROM student_diagnoses WHERE text_sealed IS NOT NULL UNION SELECT student_id FROM student_documents WHERE shelf = $1) x`, string(ShelfDiagnoses))
	if err != nil {
		return nil, nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, nil, err
	}
	c, err := schoolOf(ctx, tx, now, ids)
	if err != nil {
		return nil, nil, err
	}
	sights, err := s.sightsOf(ctx, tx, now, p, c)
	if err != nil {
		return nil, nil, err
	}
	ids = ids[:0]
	for id := range sights {
		ids = append(ids, id)
	}
	texts, err := s.readDiagnoses(ctx, tx, ids)
	if err != nil {
		return nil, nil, err
	}
	files, err := documents.Children.OfEach(ctx, tx, s.keys, ShelfDiagnoses, ids)
	if err != nil {
		return nil, nil, err
	}
	for id, st := range sights {
		r := diagnosisRow{pupil: c.pupils[id], diagnosis: texts[id], own: st.family, files: len(files[id])}
		for _, f := range files[id] {
			if st.change && f.Waiting() {
				r.waiting++
			}
		}
		// Without a text a child is here only for a document that waits, or for what is left of one who has gone.
		if r.text.Stored || r.waiting > 0 || !r.left.IsZero() {
			list = append(list, r)
		}
	}
	slices.SortFunc(list, func(a, b diagnosisRow) int {
		if x := people.Naturally(a.LastName+" "+a.FirstName, b.LastName+" "+b.FirstName); x != 0 {
			return x
		}
		return strings.Compare(a.ID, b.ID)
	})
	own, err := people.OwnChildren(ctx, tx, duty.DayOf(now), p.UserID)
	if err != nil {
		return nil, nil, err
	}
	for _, x := range c.here {
		if !own[x.ID] {
			continue
		}
		role, err := familyOf(ctx, tx, now, p, x.ID)
		if err != nil {
			return nil, nil, err
		}
		if role != asGuardian {
			without = append(without, x.FirstName+" "+x.LastName)
		}
	}
	return list, without, nil
}

// textsOf are what the access log hears of the rows.
func textsOf(rows []diagnosisRow) map[string]importantinfo.Text {
	out := map[string]importantinfo.Text{}
	for _, r := range rows {
		out[r.ID] = r.text
	}
	return out
}

// ListDiagnoses reads the list. See the contract in diagnoses.proto.
func (s *Diagnoses) ListDiagnoses(_ *healthv1.ListDiagnosesRequest, stream grpc.ServerStreamingServer[healthv1.ListDiagnosesResponse]) error {
	ctx := stream.Context()
	p, err := principal(ctx)
	if err != nil {
		return err
	}
	now := s.clock.Now()
	var rows []diagnosisRow
	piece := &healthv1.ListDiagnosesResponse{}
	if err := s.access(ctx, func(tx pgx.Tx) error {
		if err := auth.StepUp(ctx, tx, p.SessionID, now); err != nil {
			return err
		}
		var err error
		if rows, piece.Without, err = s.diagnosisRows(ctx, tx, now, p); err != nil {
			return err
		}
		var there []people.ListedStudent
		for _, r := range rows {
			if r.left.IsZero() {
				there = append(there, r.ListedStudent)
			}
		}
		if piece.Head, err = (lists.Reader{Now: now, Duty: s.duty}).Head(ctx, tx, p.UserID, lists.ListDiagnoses, lists.Seen{List: there}); err != nil {
			return err
		}
		e := accesslog.Entry{At: now, Actor: p.UserID, Role: listed(p), Action: accesslog.Read, Purpose: purposeDiagnoses}
		return importantinfo.Record(ctx, tx, s.log, e, FieldDiagnosis, textsOf(rows))
	}); err != nil {
		return s.done("reading the list of the diagnoses", err)
	}
	for {
		n := min(diagnosesPerPiece, len(rows))
		for _, r := range rows[:n] {
			piece.Children = append(piece.Children, &healthv1.DiagnosisRow{Student: r.pupil.proto(), ClassId: r.ClassID, SiteId: r.SiteID, LevelId: r.LevelID, HasText: r.text.Stored,
				Text: sealedText(r.text), DocumentsHandedIn: r.handedIn, DocumentCount: int32(r.files), Waiting: int32(r.waiting), LeftOn: lastDay(r.pupil), Own: r.own})
		}
		if err := stream.Send(piece); err != nil {
			return err
		}
		if rows = rows[n:]; len(rows) == 0 {
			return nil
		}
		piece = &healthv1.ListDiagnosesResponse{}
	}
}

// PrintDiagnoses renders the list for the school admin. See the contract in diagnoses.proto.
func (s *Diagnoses) PrintDiagnoses(req *healthv1.PrintDiagnosesRequest, stream grpc.ServerStreamingServer[healthv1.PrintDiagnosesResponse]) error {
	ctx := stream.Context()
	p, err := principal(ctx)
	if err != nil {
		return err
	}
	chosen := map[string]bool{}
	for _, x := range req.GetStudentIds() {
		id, ok := canonical(x)
		if !ok {
			return invalid("student_ids")
		}
		chosen[id] = true
	}
	search, err := lists.ReadSearch(req.GetSearch())
	if err != nil {
		return err
	}
	now := s.clock.Now()
	var name string
	var data []byte
	if err := s.access(ctx, func(tx pgx.Tx) error {
		if err := auth.StepUp(ctx, tx, p.SessionID, now); err != nil {
			return err
		}
		var err error
		name, data, err = s.printDiagnoses(ctx, tx, now, p, req.GetSiteId(), req.GetLevelId(), chosen, search)
		return err
	}); err != nil {
		return s.done("printing the list of the diagnoses", err)
	}
	for piece := range slices.Chunk(data, bytesPerPiece) {
		if err := stream.Send(&healthv1.PrintDiagnosesResponse{File: &corev1.ListFile{FileName: name, Data: piece}}); err != nil {
			return err
		}
		name = ""
	}
	return nil
}

// printDiagnoses renders the chosen children of a site and a level ("" for all) who have a text and are at the school.
func (s *Diagnoses) printDiagnoses(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, site, level string, chosen map[string]bool, search lists.Search) (string, []byte, error) {
	what := printed{}
	for _, x := range []struct {
		site, level string
		to          *string
	}{{site: site, to: &what.Site}, {level: level, to: &what.Level}} {
		names, err := placeNames(ctx, tx, x.site, x.level, "")
		if err != nil {
			return "", nil, err
		}
		*x.to = strings.Join(names, "")
	}
	rows, without, err := s.diagnosisRows(ctx, tx, now, p)
	if err != nil {
		return "", nil, err
	}
	rows = slices.DeleteFunc(rows, func(r diagnosisRow) bool {
		return !r.text.Stored || !r.left.IsZero() || site != "" && r.SiteID != site || level != "" && r.LevelID != level
	})
	all := len(rows)
	if rows = slices.DeleteFunc(rows, func(r diagnosisRow) bool { return !chosen[r.ID] }); len(rows) == 0 {
		return "", nil, status.Error(codes.FailedPrecondition, "empty")
	}
	what.Children, what.Searched = len(rows), search.On()
	locale, err := localeOf(ctx, tx, p.UserID)
	if err != nil {
		return "", nil, err
	}
	t := func(k i18n.Key, params map[string]string) string { return i18n.T(locale, k, params) }
	sheet := lists.TextSheet{Title: t(i18n.DiagnosesTitle, nil), File: t(i18n.DiagnosesFile, nil), Of: all, Search: search,
		Heads: [3]string{t(i18n.DiagnosesName, nil), t(i18n.DiagnosesText, nil), t(i18n.DiagnosesHandedIn, nil)},
		Foot:  t(i18n.DiagnosesFoot, map[string]string{"date": now.In(clock.Zurich).Format("02.01.2006")})}
	if where := strings.TrimSpace(what.Level + " " + what.Site); where != "" {
		sheet.Title = t(i18n.DiagnosesTitleAt, map[string]string{"places": where})
	}
	if len(without) > 0 {
		sheet.Note = t(i18n.DiagnosesWithout, map[string]string{"names": strings.Join(without, ", ")})
	}
	for _, r := range rows {
		x := lists.TextRow{Name: r.LastName + " " + r.FirstName, Text: r.text.Value, Remark: t(i18n.DiagnosesNo, nil)}
		if r.text.Failure != nil {
			x.Text = t(i18n.DiagnosesUnreadable, nil)
		}
		if r.handedIn {
			x.Remark = t(i18n.DiagnosesYes, nil)
		}
		sheet.Rows = append(sheet.Rows, x)
	}
	name, data, err := lists.TextsPDF(ctx, tx, now, p.UserID, sheet)
	if err != nil {
		return "", nil, err
	}
	after, err := json.Marshal(what)
	if err != nil {
		return "", nil, err
	}
	if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.DiagnosesPrinted, SubjectKind: audit.KindSchool,
		SubjectID: audit.SchoolID, Field: "diagnoses_pdf", After: string(after)}); err != nil {
		return "", nil, err
	}
	e := accesslog.Entry{At: now, Actor: p.UserID, Role: listed(p), Action: accesslog.Export, Purpose: purposeDiagnoses}
	return name, data, importantinfo.Record(ctx, tx, s.log, e, FieldDiagnosis, textsOf(rows))
}
