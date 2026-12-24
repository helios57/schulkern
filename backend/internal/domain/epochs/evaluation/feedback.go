package evaluation

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/modules"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The feedback of an offering for its participants on a feedback level (slice 2F.12; REQ-CUST-ACAD-051; UJ-16.S53, E42, E43; boards
// TeacherModule and CoachPlans): a general part once per offering and epoch and one or two sentences per child, written by the
// offering's teachers and the school admin, read by every teacher and the school admin and never by the student or her guardians.

// FeedbackEventType is the live event of a feedback saved: the office and every teacher, the offering's ID only.
const FeedbackEventType = "schulkern.epochs.v1.OfferingFeedbackChanged"

// The limits of the two parts, in characters.
const (
	MaxGeneral  = 1000
	MaxPersonal = 400
)

// offeringFacts are what a feedback depends on.
type offeringFacts struct {
	id, module, title, epochID string
	teaches                    bool
	epoch                      catalog.Epoch
}

// offeringOf reads a released offering and whether the caller teaches it; NOT_FOUND "offering" for any other.
func offeringOf(ctx context.Context, db catalog.DB, p session.Principal, id string) (offeringFacts, error) {
	f := offeringFacts{id: id}
	err := db.QueryRow(ctx, `
		SELECT o.module_id::text, m.title || coalesce(' · ' || o.group_label, ''), o.epoch_id::text,
		       EXISTS (SELECT 1 FROM module_offering_teachers t WHERE t.offering_id = o.offering_id AND t.user_id = $2::uuid)
		FROM module_offerings o JOIN modules m ON m.module_id = o.module_id WHERE o.offering_id = $1::uuid AND o.status = 'RELEASED'`,
		id, p.UserID).Scan(&f.module, &f.title, &f.epochID, &f.teaches)
	if errors.Is(err, pgx.ErrNoRows) {
		return f, status.Error(codes.NotFound, "offering")
	}
	if err != nil {
		return f, err
	}
	f.epoch, err = catalog.Find(ctx, db, f.epochID)
	return f, err
}

// child is one participant of an offering who takes an evaluation, with her feedback.
type child struct {
	enrolment, student, first, last, class, text, by string
	version                                          int64
}

// childrenOf reads the confirmed, non-trial participants of an offering by class and name; study time has none.
func childrenOf(ctx context.Context, db catalog.DB, now time.Time, f offeringFacts) ([]child, error) {
	rows, err := db.Query(ctx, `
		SELECT en.enrolment_id::text, st.student_id::text, st.first_name, st.last_name, coalesce(c.name, ''), coalesce(fe.text, ''),
		       coalesce(u.first_name || ' ' || u.last_name, ''), coalesce(fe.row_version, 0)
		FROM enrolments en
		JOIN module_offerings o ON o.offering_id = en.offering_id
		JOIN modules m ON m.module_id = o.module_id AND `+modules.LivedKind+` <> 'STUDY_TIME'
		JOIN epoch_plans pl ON pl.plan_id = en.plan_id
		JOIN students st ON st.student_id = pl.student_id
		LEFT JOIN student_enrollments se ON se.student_id = st.student_id AND se.active_period @> $2::date
		LEFT JOIN classes c ON c.class_id = se.class_id
		LEFT JOIN offering_feedback_entries fe ON fe.enrolment_id = en.enrolment_id
		LEFT JOIN users u ON u.user_id = fe.updated_by
		WHERE en.offering_id = $1::uuid AND en.status = 'CONFIRMED' AND NOT en.trial
		ORDER BY c.name COLLATE "und-x-icu", st.last_name COLLATE "und-x-icu", st.first_name COLLATE "und-x-icu", st.student_id`,
		f.id, dayText(DayIn(f.epoch, now)))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (c child, err error) {
		err = r.Scan(&c.enrolment, &c.student, &c.first, &c.last, &c.class, &c.text, &c.by, &c.version)
		return
	})
}

// feedbackOf is the answer of GetOfferingFeedback and SaveOfferingFeedback.
func (s *Service) feedbackOf(ctx context.Context, db catalog.DB, now time.Time, p session.Principal, f offeringFacts) (*epochsv1.OfferingFeedback, error) {
	out := &epochsv1.OfferingFeedback{OfferingId: f.id, Title: f.title, Epoch: catalog.EpochProto(f.epoch, now),
		CanWrite: f.teaches || p.Roles.Has(authz.RoleSchoolAdmin)}
	err := db.QueryRow(ctx, `SELECT f.general_text, coalesce(u.first_name || ' ' || u.last_name, ''), f.row_version
		FROM offering_feedback f LEFT JOIN users u ON u.user_id = f.updated_by WHERE f.offering_id = $1::uuid`, f.id).Scan(&out.GeneralText, &out.GeneralByName, &out.GeneralVersion)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	list, modes, err := evaluated(ctx, db, now, f)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(list))
	for i, c := range list {
		ids[i] = c.student
	}
	taken, err := s.people.TakesOver(ctx, db, now, f.epoch.YearID, ids)
	if err != nil {
		return nil, err
	}
	for _, c := range list {
		if !modes.Feedback(c.student) {
			out.WithSheet++
			continue
		}
		if c.text != "" {
			out.Written++
		}
		out.Rows = append(out.Rows, &epochsv1.FeedbackRow{StudentId: c.student, Name: c.first + " " + c.last, FirstName: c.first, ClassName: c.class,
			Text: c.text, WrittenByName: c.by, Mode: modeProto(modes.Of(c.student)), RowVersion: c.version, InYearReport: taken[c.student][f.module]})
	}
	return out, nil
}

// evaluated are the participants of an offering with their evaluation.
func evaluated(ctx context.Context, db catalog.DB, now time.Time, f offeringFacts) ([]child, Modes, error) {
	list, err := childrenOf(ctx, db, now, f)
	if err != nil {
		return nil, nil, err
	}
	ids := make([]string, len(list))
	for i, c := range list {
		ids[i] = c.student
	}
	modes, err := ModesIn(ctx, db, now, f.epoch, ids...)
	return list, modes, err
}

// GetOfferingFeedback reads the feedback of an offering. See the contract in evaluation.proto.
func (s *Service) GetOfferingFeedback(ctx context.Context, req *epochsv1.GetOfferingFeedbackRequest) (*epochsv1.GetOfferingFeedbackResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if err := allowed(p, authz.ActionStudentPlansRead); err != nil {
		return nil, err
	}
	if !isUUID(req.GetOfferingId()) {
		return nil, status.Error(codes.InvalidArgument, "offering_id")
	}
	f, err := offeringOf(ctx, s.pool, p, req.GetOfferingId())
	if err != nil {
		return nil, s.done("reading the offering", err)
	}
	out, err := s.feedbackOf(ctx, s.pool, s.clock.Now(), p, f)
	if err != nil {
		return nil, s.done("reading the feedback", err)
	}
	return &epochsv1.GetOfferingFeedbackResponse{Feedback: out}, nil
}

// SaveOfferingFeedback saves the parts of a feedback a request carries. See the contract in evaluation.proto.
func (s *Service) SaveOfferingFeedback(ctx context.Context, req *epochsv1.SaveOfferingFeedbackRequest) (*epochsv1.SaveOfferingFeedbackResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if err := allowed(p, authz.ActionCompletionRecord); err != nil {
		return nil, err
	}
	if !isUUID(req.GetOfferingId()) {
		return nil, status.Error(codes.InvalidArgument, "offering_id")
	}
	general := strings.TrimSpace(req.GetGeneralText())
	if utf8.RuneCountInString(general) > MaxGeneral {
		return nil, status.Error(codes.InvalidArgument, "general_text")
	}
	texts, versions := map[string]string{}, map[string]int64{}
	for _, e := range req.GetEntries() {
		if _, twice := texts[e.GetStudentId()]; twice || !isUUID(e.GetStudentId()) {
			return nil, status.Error(codes.InvalidArgument, "student")
		}
		text := strings.TrimSpace(e.GetText())
		if utf8.RuneCountInString(text) > MaxPersonal {
			return nil, status.Error(codes.InvalidArgument, "text")
		}
		texts[e.GetStudentId()], versions[e.GetStudentId()] = text, e.GetRowVersion()
	}
	if req.GeneralText == nil && len(texts) == 0 {
		return nil, status.Error(codes.InvalidArgument, "entries")
	}
	out := &epochsv1.SaveOfferingFeedbackResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SaveOfferingFeedback", out, func(tx pgx.Tx, now time.Time) error {
		f, err := offeringOf(ctx, tx, p, req.GetOfferingId())
		if err != nil {
			return err
		}
		if !f.teaches && !p.Roles.Has(authz.RoleSchoolAdmin) {
			return status.Error(codes.PermissionDenied, "offering")
		}
		// Two teachers of one offering write one after the other.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('feedback:' || $1))`, f.id); err != nil {
			return err
		}
		list, modes, err := evaluated(ctx, tx, now, f)
		if err != nil {
			return err
		}
		changed, found, onSheets := false, 0, 0
		for _, c := range list {
			if !modes.Feedback(c.student) {
				onSheets++
			}
			text, ok := texts[c.student]
			if !ok {
				continue
			}
			found++
			if !modes.Feedback(c.student) {
				return status.Error(codes.FailedPrecondition, "sheet_level")
			}
			if text == c.text {
				continue
			}
			if versions[c.student] != c.version {
				return status.Error(codes.Aborted, "stale")
			}
			changed = true
			if _, err := tx.Exec(ctx, `
				INSERT INTO offering_feedback_entries (enrolment_id, text, updated_by, updated_at) VALUES ($1::uuid, $2, $3::uuid, $4)
				ON CONFLICT (enrolment_id) DO UPDATE SET text = EXCLUDED.text, updated_by = EXCLUDED.updated_by, updated_at = EXCLUDED.updated_at,
				       row_version = offering_feedback_entries.row_version + 1`, c.enrolment, text, p.UserID, now); err != nil {
				return err
			}
		}
		if found != len(texts) {
			return status.Error(codes.InvalidArgument, "student")
		}
		if req.GeneralText != nil {
			if onSheets == len(list) {
				return status.Error(codes.FailedPrecondition, "sheet_level")
			}
			var was string
			var version int64
			err := tx.QueryRow(ctx, `SELECT general_text, row_version FROM offering_feedback WHERE offering_id = $1::uuid`, f.id).Scan(&was, &version)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if was != general {
				if version != req.GetGeneralVersion() {
					return status.Error(codes.Aborted, "stale")
				}
				changed = true
				if _, err := tx.Exec(ctx, `
					INSERT INTO offering_feedback (offering_id, general_text, updated_by, updated_at) VALUES ($1::uuid, $2, $3::uuid, $4)
					ON CONFLICT (offering_id) DO UPDATE SET general_text = EXCLUDED.general_text, updated_by = EXCLUDED.updated_by, updated_at = EXCLUDED.updated_at,
					       row_version = offering_feedback.row_version + 1`, f.id, general, p.UserID, now); err != nil {
					return err
				}
			}
		}
		if changed {
			if err := feedbackChanged(ctx, tx, now, f.id); err != nil {
				return err
			}
		}
		out.Feedback, err = s.feedbackOf(ctx, tx, now, p, f)
		return err
	})
	if err != nil {
		return nil, s.done("saving the feedback", err)
	}
	if kept, named := people.Again(ctx); named && out.Feedback != nil {
		if out.Feedback, err = s.savedFeedback(kept, p, req.GetOfferingId()); err != nil {
			return nil, s.done("saving the feedback", err)
		}
	}
	return out, nil
}

// savedFeedback reads the feedback of an offering once more, for an answer without the children who are kept from the caller (people.Again).
func (s *Service) savedFeedback(ctx context.Context, p session.Principal, offering string) (*epochsv1.OfferingFeedback, error) {
	f, err := offeringOf(ctx, s.pool, p, offering)
	if err != nil {
		return nil, err
	}
	return s.feedbackOf(ctx, s.pool, s.clock.Now(), p, f)
}

// feedbackChanged sends the live event to the readers of a feedback; never to the student's family.
func feedbackChanged(ctx context.Context, tx pgx.Tx, now time.Time, offering string) error {
	payload, err := proto.Marshal(&epochsv1.OfferingFeedbackChanged{OfferingId: offering})
	if err != nil {
		return err
	}
	return events.Append(ctx, tx, now, events.New{Scopes: []string{events.ScopeOffice, events.ScopeTeachers}, Type: FeedbackEventType,
		EntityID: offering, RowVersion: now.UnixMicro(), Payload: payload})
}

// GetStudentFeedback reads the feedback of a student's offerings in an epoch. See the contract in evaluation.proto.
func (s *Service) GetStudentFeedback(ctx context.Context, req *epochsv1.GetStudentFeedbackRequest) (*epochsv1.GetStudentFeedbackResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if err := allowed(p, authz.ActionStudentPlansRead); err != nil {
		return nil, err
	}
	if err := idsOf(req.GetStudentId(), req.GetEpochId()); err != nil {
		return nil, err
	}
	now := s.clock.Now()
	e, err := findEpoch(ctx, s.pool, req.GetEpochId())
	if err != nil {
		return nil, s.done("finding the epoch", err)
	}
	modes, err := ModesIn(ctx, s.pool, now, e, req.GetStudentId())
	if err != nil {
		return nil, s.done("reading the evaluation of a student", err)
	}
	out := &epochsv1.GetStudentFeedbackResponse{Mode: modeProto(modes.Of(req.GetStudentId()))}
	if !modes.Feedback(req.GetStudentId()) {
		return out, nil
	}
	if out.Offerings, err = studentFeedback(ctx, s.pool, req.GetStudentId(), e.ID); err != nil {
		return nil, s.done("reading the feedback of a student", err)
	}
	if out.Summaries, err = s.summariesOf(ctx, s.pool, p, now, req.GetStudentId(), e.YearID); err != nil {
		return nil, s.done("reading the year summaries of a student", err)
	}
	return out, nil
}

// studentFeedback reads the feedback of the offerings a student attends in an epoch, in the order of the week.
func studentFeedback(ctx context.Context, db catalog.DB, student, epoch string) ([]*epochsv1.StudentFeedback, error) {
	rows, err := db.Query(ctx, `
		SELECT o.offering_id::text, m.title || coalesce(' · ' || o.group_label, ''),
		       coalesce((SELECT string_agg(u.first_name || ' ' || u.last_name, ', ' ORDER BY u.last_name, u.first_name)
		                 FROM module_offering_teachers t JOIN users u ON u.user_id = t.user_id WHERE t.offering_id = o.offering_id), ''),
		       coalesce(f.general_text, ''), coalesce(fe.text, '')
		FROM epoch_plans pl JOIN enrolments en ON en.plan_id = pl.plan_id AND en.status = 'CONFIRMED' AND NOT en.trial
		JOIN module_offerings o ON o.offering_id = en.offering_id
		JOIN modules m ON m.module_id = o.module_id AND `+modules.LivedKind+` <> 'STUDY_TIME'
		LEFT JOIN offering_feedback f ON f.offering_id = o.offering_id
		LEFT JOIN offering_feedback_entries fe ON fe.enrolment_id = en.enrolment_id
		WHERE pl.student_id = $1::uuid AND pl.epoch_id = $2::uuid
		ORDER BY o.weekday NULLS LAST, o.first_window, m.title COLLATE "und-x-icu", o.offering_id`, student, epoch)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (*epochsv1.StudentFeedback, error) {
		var f epochsv1.StudentFeedback
		return &f, r.Scan(&f.OfferingId, &f.Title, &f.Teachers, &f.GeneralText, &f.Text)
	})
}
