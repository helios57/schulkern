package health

// What a start of the server runs of this package, in one file: the program keeps its functions in the order of the files and comes into memory in
// pieces of 64 KB, so together they cost one piece and spread over the package one each (REQ-TECH-SYS-001).

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/accesslog"
	"github.com/helios57/schulkern/backend/internal/core/attending"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/blob"
	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/consent"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/importantinfo"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/crypto"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	healthv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/health/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// ChildData is the important information of a child in the directory of core (REQ-CUST-GOV-074), with the rights of standingOf.
func (s *EmergencyList) ChildData() childdata.Field {
	f := healthField("health.important", "IMPORTANT")
	f.Seen, f.Check = seenOf(s.log, importantinfo.Field), upTo(importantinfo.MaxText)
	f.ReadBy = func(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, student string) (bool, error) {
		st, err := s.standingOf(ctx, tx, now, p, student)
		return st.role != "", err
	}
	f.ReadByEach = func(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, students []string) (map[string]bool, error) {
		all, err := importantinfo.StaffReadsEach(ctx, tx, now, p.UserID, p.Roles, students...)
		out := map[string]bool{}
		for id, as := range all {
			out[id] = as != 0
		}
		return out, err
	}
	f.Read = func(ctx context.Context, tx pgx.Tx, _ time.Time, _, student string) (*corev1.ChildValue, error) {
		x, err := importantinfo.Of(ctx, tx, s.keys, student)
		if err != nil {
			return nil, err
		}
		return textOf(x.Text)
	}
	// A list may hang on a wall, so the same agreement counts as for the emergency list.
	f.OnPaper = func(ctx context.Context, tx pgx.Tx, _ session.Principal, students []string) (map[string]bool, error) {
		all, err := importantinfo.OfEach(ctx, tx, s.keys, students)
		out := map[string]bool{}
		for id, x := range all {
			out[id] = x.OnList
		}
		return out, err
	}
	f.Take = func(ctx context.Context, tx pgx.Tx, t childdata.Taking) error {
		st, err := s.standingOf(ctx, tx, t.Now, t.Actor, t.Student)
		if err != nil {
			return err
		}
		if !st.decide {
			return errDenied
		}
		x, err := importantinfo.Of(ctx, tx, s.keys, t.Student)
		if err != nil {
			return err
		}
		_, err = s.write(ctx, tx, t.Now, t.Actor, st, t.Student, x.Version, t.After.GetText())
		if errors.Is(err, importantinfo.ErrUnreadable) {
			err = command.Refused("unreadable")
		}
		return err
	}
	return f
}

// ChildData is the text about the diagnoses of a child in the directory of core, with the rights of sightsOf. The documents stay on their own page.
func (s *Diagnoses) ChildData() childdata.Field {
	f := healthField("health.diagnoses", "DIAGNOSES")
	f.Seen, f.Check = seenOf(s.log, FieldDiagnosis), upTo(MaxDiagnosis)
	f.ReadByEach = func(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, students []string) (map[string]bool, error) {
		var c school
		var err error
		if p.Roles&(authz.RoleTeacher|authz.RoleCareStaff) != 0 {
			c, err = schoolOf(ctx, tx, now, students)
		} else {
			// Nobody whose team would count: whether a child has left is all that sightsOf needs.
			var left map[string]attending.Left
			_, left, err = attending.At(ctx, tx, command.Today(now), students...)
			c.pupils = map[string]pupil{}
			for _, id := range students {
				c.pupils[id] = pupil{ListedStudent: people.ListedStudent{ID: id}, left: left[id].Last}
			}
		}
		if err != nil {
			return nil, err
		}
		all, err := s.sightsOf(ctx, tx, now, p, c)
		out := map[string]bool{}
		for id, x := range all {
			out[id] = x.role != ""
		}
		return out, err
	}
	f.ReadBy = func(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, student string) (bool, error) {
		may, err := f.ReadByEach(ctx, tx, now, p, []string{student})
		return may[student], err
	}
	f.Read = func(ctx context.Context, tx pgx.Tx, _ time.Time, _, student string) (*corev1.ChildValue, error) {
		all, err := s.readDiagnoses(ctx, tx, []string{student})
		if err != nil {
			return nil, err
		}
		return textOf(all[student].text)
	}
	// Whoever may not print the list of the diagnoses prints them in no other list.
	f.OnPaper = func(_ context.Context, _ pgx.Tx, p session.Principal, students []string) (map[string]bool, error) {
		out := map[string]bool{}
		for _, id := range students {
			out[id] = authz.Allow(authz.Subject{UserID: p.UserID, Roles: p.Roles}, authz.ActionDiagnosesPrint)
		}
		return out, nil
	}
	f.Take = func(ctx context.Context, tx pgx.Tx, t childdata.Taking) error {
		st, child, err := s.sightOf(ctx, tx, t.Now, t.Actor, t.Student)
		if err != nil {
			return err
		}
		if !st.change {
			return errDenied
		}
		all, err := s.readDiagnoses(ctx, tx, []string{t.Student})
		if err != nil {
			return err
		}
		was := all[t.Student]
		return s.saveDiagnosis(ctx, tx, t.Now, t.Actor, st, child, was.version, t.After.GetText(), was.handedIn, &healthv1.SaveDiagnosisResponse{})
	}
	return f
}

// Diagnoses returns the service of the diagnoses; the refusals of all services are counted together.
func (s *Service) Diagnoses(hooks *people.Hooks, blobs *blob.Store, person func(r *http.Request) (session.Principal, bool)) *Diagnoses {
	return &Diagnoses{Service: s, people: hooks, blobs: blobs, person: person}
}

// DiagnosisRetention deletes the text, the documents and the consent of the children who left longer ago than the school keeps them; without a time
// set nothing is deleted. It runs every night with Retention, whether the feature is on or off. One child is one transaction, so a run that is
// interrupted goes on the next night.
func DiagnosisRetention(ctx context.Context, pool *pgxpool.Pool, now time.Time) error {
	fail := func(err error) error { return fmt.Errorf("health: retention of the diagnoses: %w", err) }
	var years int
	if err := pool.QueryRow(ctx, `SELECT coalesce(retention_years, 0) FROM diagnosis_settings`).Scan(&years); err != nil {
		return fail(err)
	}
	if years == 0 {
		return nil
	}
	// Only who has left for certain (attending.At): between two school years nothing runs out.
	_, left, err := attending.At(ctx, pool, duty.DayOf(now))
	if err != nil {
		return fail(err)
	}
	var due []string
	for id, last := range left {
		if !last.Last.AddDate(years, 0, 1).After(duty.DayOf(now)) {
			due = append(due, id)
		}
	}
	rows, err := pool.Query(ctx, `
		SELECT s.student_id::text FROM students s WHERE s.student_id = ANY($1::uuid[])
		  AND (EXISTS (SELECT 1 FROM student_diagnoses d WHERE d.student_id = s.student_id) OR EXISTS (SELECT 1 FROM student_documents f WHERE f.student_id = s.student_id AND f.shelf = $2)
		       OR EXISTS (SELECT 1 FROM consents k WHERE k.student_id = s.student_id AND k.purpose = $3))
		ORDER BY s.student_id`, due, string(ShelfDiagnoses), string(consent.DiagnosisTeam))
	if err != nil {
		return fail(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fail(err)
	}
	for _, id := range ids {
		if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			if err := people.LockStudents(ctx, tx, []string{id}); err != nil {
				return err
			}
			if err := forgetDiagnoses(ctx, tx, now, id); err != nil {
				return err
			}
			_, err := accesslog.Append(ctx, tx, accesslog.Entry{At: now, Role: "SYSTEM", Action: accesslog.Delete, Student: id, Fields: []string{FieldDiagnosis, fieldDocuments}, Purpose: purposeRetention})
			return err
		}); err != nil {
			return fail(err)
		}
	}
	return nil
}

// EmergencyList returns the service of the emergency list; the refusals of both services are counted together.
func (s *Service) EmergencyList() *EmergencyList { return &EmergencyList{Service: s} }

// Log returns the access log that this service writes.
func (s *Service) Log() *Log {
	return &Log{pool: s.pool, clock: s.clock, log: s.log, denials: s.denials}
}

// Retention deletes the health data of the students whose last enrolment ended more than a year ago: the sealed fields, the allergies, the safety
// flags, the important information and the consents. An enrolment without an end counts as going on. It is the feature's maintenance hook and runs every night, whether the feature is on or off. One student is one transaction, so
// a run that is interrupted goes on the next night.
func Retention(ctx context.Context, pool *pgxpool.Pool, now time.Time) error {
	rows, err := pool.Query(ctx, `
		SELECT s.student_id::text FROM students s
		WHERE (SELECT max(coalesce(upper(e.active_period), 'infinity')) FROM student_enrollments e WHERE e.student_id = s.student_id) <= $1::date
		  AND (EXISTS (SELECT 1 FROM student_health_profiles h WHERE h.student_id = s.student_id) OR EXISTS (SELECT 1 FROM student_diet_tags d WHERE d.student_id = s.student_id)
		       OR EXISTS (SELECT 1 FROM vital_interest_flags f WHERE f.student_id = s.student_id) OR EXISTS (SELECT 1 FROM consents k WHERE k.student_id = s.student_id AND k.purpose IN ('HEALTH', 'EMERGENCY_LIST'))
		       OR EXISTS (SELECT 1 FROM student_important_infos i WHERE i.student_id = s.student_id) OR EXISTS (SELECT 1 FROM student_important_info_reports r WHERE r.student_id = s.student_id))
		ORDER BY s.student_id`, duty.DayOf(now).AddDate(-RetentionYears, 0, 0).Format(time.DateOnly))
	if err != nil {
		return fmt.Errorf("health: retention: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("health: retention: %w", err)
	}
	for _, id := range ids {
		if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			if err := people.LockStudents(ctx, tx, []string{id}); err != nil {
				return err
			}
			if err := erase(ctx, tx, id); err != nil {
				return err
			}
			for _, sql := range []string{`DELETE FROM vital_interest_flags WHERE student_id = $1::uuid`, `DELETE FROM student_important_infos WHERE student_id = $1::uuid`,
				`DELETE FROM student_important_info_reports WHERE student_id = $1::uuid`,
				`DELETE FROM consents WHERE student_id = $1::uuid AND purpose IN ('HEALTH', 'EMERGENCY_LIST')`} {
				if _, err := tx.Exec(ctx, sql, id); err != nil {
					return err
				}
			}
			_, err := accesslog.Append(ctx, tx, accesslog.Entry{At: now, Role: "SYSTEM", Action: accesslog.Delete, Student: id, Fields: []string{fieldProfile}, Purpose: purposeRetention})
			return err
		}); err != nil {
			return fmt.Errorf("health: retention: %w", err)
		}
	}
	return nil
}

// Renderers are the texts in the notification list.
func Renderers() map[string]notify.Renderer {
	about := func(topic, what i18n.Key, link func(id string) string) notify.Renderer {
		return notify.Renderer{AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			t := notify.Text{Topic: i18n.T(l, topic, nil), Link: "/"}
			if v.Student != nil {
				t.Link = link(v.Student.ID)
				t.What = i18n.T(l, what, map[string]string{"student": v.Student.Name(), "first_name": v.Student.FirstName, "time": v.Params.Subject})
			}
			return t
		}}
	}
	own := func(id string) string { return "/health?student=" + id }
	mine := func(string) string { return "/health" }
	// keeper is the page where the reader keeps the information: that of her own child, the child's page in the office, or the one a coach reads.
	keeper := func(what i18n.Key, office authz.Role) notify.Renderer {
		return notify.Renderer{AboutStudent: true, View: office, Render: func(l i18n.Locale, v notify.View) notify.Text {
			t := notify.Text{Topic: i18n.T(l, i18n.NoticeTopicHealth, nil), Link: "/"}
			if v.Student == nil {
				return t
			}
			t.What = i18n.T(l, what, map[string]string{"student": v.Student.Name(), "first_name": v.Student.FirstName})
			switch {
			case v.Student.Keeps && office == 0:
				t.Link = own(v.Student.ID)
			case v.Reader.Roles&authz.Office != 0:
				t.Link = "/people/" + v.Student.ID
			default:
				t.Link = "/student/" + v.Student.ID
			}
			return t
		}}
	}
	// officeAbout is a task of the office about a child.
	officeAbout := func(what i18n.Key, link func(id string) string) notify.Renderer {
		r := about(i18n.NoticeTopicHealth, what, link)
		r.View = authz.Office
		return r
	}
	return map[string]notify.Renderer{
		KindFlagOpened:        about(i18n.NoticeTopicImportant, i18n.NoticeFlagOpened, func(string) string { return "/health/flags" }),
		KindFlagClosed:        about(i18n.NoticeTopicHealth, i18n.NoticeFlagClosed, own),
		KindEmergencyFamily:   about(i18n.NoticeTopicImportant, i18n.NoticeEmergencyFamily, own),
		KindConsentGiven:      about(i18n.NoticeTopicHealth, i18n.NoticeConsentGiven, mine),
		KindConsentRevoked:    about(i18n.NoticeTopicHealth, i18n.NoticeConsentRevoked, mine),
		KindConsentAsked:      about(i18n.NoticeTopicHealth, i18n.NoticeConsentAsked, mine),
		KindStudentDecides:    about(i18n.NoticeTopicHealth, i18n.NoticeStudentDecides, own),
		KindParentsDecide:     about(i18n.NoticeTopicHealth, i18n.NoticeParentsDecide, own),
		KindImportantChanged:  keeper(i18n.NoticeImportantChanged, 0),
		KindImportantReported: keeper(i18n.NoticeImportantReported, authz.Office),
		KindImportantDeclined: about(i18n.NoticeTopicHealth, i18n.NoticeImportantDeclined, own),
		KindDiagnosisChanged:  about(i18n.NoticeTopicHealth, i18n.NoticeDiagnosisChanged, own),
		KindDocumentRemoved:   about(i18n.NoticeTopicHealth, i18n.NoticeDocumentRemoved, own),
		KindDocumentSent:      officeAbout(i18n.NoticeDocumentSent, func(id string) string { return "/lists/diagnoses/" + id }),
		KindEmergency: {Render: func(l i18n.Locale, v notify.View) notify.Text {
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicImportant, nil), Link: "/overview",
				What: i18n.T(l, i18n.NoticeEmergency, map[string]string{"time": v.Params.Subject})}
		}},
	}
}

// RegisterTopics names the topic of the neutral emails: that the school has something important to say, nothing more.
func RegisterTopics() {
	for _, kind := range []string{KindFlagOpened, KindFlagClosed, KindEmergency, KindEmergencyFamily, KindConsentGiven, KindConsentRevoked, KindConsentAsked, KindStudentDecides, KindParentsDecide,
		KindImportantChanged, KindImportantReported, KindImportantDeclined, KindDiagnosisChanged, KindDocumentSent, KindDocumentRemoved} {
		notify.RegisterTopic(kind, i18n.NoticeTopicImportant)
	}
}

func newRefusals() *refusals { return &refusals{open: map[refusal]*repeats{}} }

// NewService returns the service. hooks may be nil: nobody is absent, nobody stands in for anyone.
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger, keys *crypto.Keys, hooks *duty.Hooks) *Service {
	if keys == nil {
		keys = &crypto.Keys{}
	}
	return &Service{pool: pool, clock: c, log: log, keys: keys, duty: hooks, denials: newRefusals()}
}
