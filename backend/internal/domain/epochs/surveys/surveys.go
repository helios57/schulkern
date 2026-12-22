package surveys

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The live events: a survey changed (IDs only) and one more answer (the count, for the school admins).
const (
	EventChanged  = "schulkern.epochs.v1.SurveyChanged"
	EventAnswered = "schulkern.epochs.v1.SurveyAnswered"
)

// The stored kind of the survey about the offerings.
const kindOffering = "OFFERING" // and kindCoach (coach.go)

// epochsShown is how long after its last day an epoch is still offered for a new survey.
const epochsShown = 8 * 7

// survey is a row of surveys with its epoch.
type survey struct {
	id, kind, epochID, year string
	number                  int
	epochLast               time.Time
	opens, closes           time.Time
	form                    *epochsv1.SurveySettings
	opened, closed          bool
	reminded                *time.Time
	version                 int64
}

const selectSurvey = `
	SELECT s.survey_id::text, s.kind, s.epoch_id::text, y.name, e.number, upper(e.active_period) - 1, s.opens_on, s.closes_on, s.form,
	       s.opened_at IS NOT NULL, s.closed_at IS NOT NULL, s.reminded_on, s.row_version
	FROM surveys s JOIN epochs e ON e.epoch_id = s.epoch_id JOIN academic_years y ON y.academic_year_id = e.academic_year_id`

func scanSurvey(r pgx.CollectableRow) (survey, error) {
	var v survey
	var form []byte
	if err := r.Scan(&v.id, &v.kind, &v.epochID, &v.year, &v.number, &v.epochLast, &v.opens, &v.closes, &form, &v.opened, &v.closed, &v.reminded, &v.version); err != nil {
		return v, err
	}
	if form == nil {
		return v, nil
	}
	v.form = &epochsv1.SurveySettings{}
	return v, proto.Unmarshal(form, v.form)
}

func querySurveys(ctx context.Context, db catalog.DB, where string, args ...any) ([]survey, error) {
	rows, err := db.Query(ctx, selectSurvey+" "+where, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanSurvey)
}

// find reads a survey; NOT_FOUND "survey". With lock the row is held to the end of the transaction: opening, answering, moving, reminding
// and closing run one after the other.
func find(ctx context.Context, db catalog.DB, id string, lock bool) (survey, error) {
	if !isUUID(id) {
		return survey{}, invalid("survey_id")
	}
	where := `WHERE s.survey_id = $1::uuid`
	if lock {
		where += ` FOR UPDATE OF s`
	}
	found, err := querySurveys(ctx, db, where, id)
	if err != nil {
		return survey{}, err
	}
	if len(found) == 0 {
		return survey{}, status.Error(codes.NotFound, "survey")
	}
	return found[0], nil
}

// open reports whether the survey takes answers on the day.
func (v survey) open(today time.Time) bool { return v.opened && !v.closed && !today.After(v.closes) }

func (v survey) state() epochsv1.SurveyState {
	switch {
	case v.closed:
		return epochsv1.SurveyState_SURVEY_STATE_CLOSED
	case v.opened:
		return epochsv1.SurveyState_SURVEY_STATE_OPEN
	}
	return epochsv1.SurveyState_SURVEY_STATE_PLANNED
}

func (v survey) kindProto() epochsv1.SurveyKind {
	if v.kind == kindCoach {
		return epochsv1.SurveyKind_SURVEY_KIND_COACH
	}
	return epochsv1.SurveyKind_SURVEY_KIND_OFFERING
}

// kindOf is the stored kind; "" for one that does not exist.
func kindOf(k epochsv1.SurveyKind) string {
	switch k {
	case epochsv1.SurveyKind_SURVEY_KIND_OFFERING:
		return kindOffering
	case epochsv1.SurveyKind_SURVEY_KIND_COACH:
		return kindCoach
	}
	return ""
}

// settingsOf are the settings the survey opened with, before that those that hold.
func settingsOf(ctx context.Context, db catalog.DB, v survey) (*epochsv1.SurveySettings, error) {
	if v.form != nil {
		return v.form, nil
	}
	set, _, err := readSettings(ctx, db)
	return set, err
}

// surveyProto is a survey as the school admin reads it.
func surveyProto(ctx context.Context, db catalog.DB, v survey, today time.Time) (*epochsv1.Survey, error) {
	set, err := settingsOf(ctx, db, v)
	if err != nil {
		return nil, err
	}
	n, err := countsOf(ctx, db, v, set, today)
	if err != nil {
		return nil, err
	}
	out := &epochsv1.Survey{Id: v.id, Kind: v.kindProto(), EpochId: v.epochID, EpochNumber: int32(v.number), YearName: v.year, State: v.state(),
		OpensOn: localDate(v.opens), ClosesOn: localDate(v.closes), Asked: n.asked, Answered: n.answered, RowVersion: v.version,
		ShowsMissing: v.form.GetShowMissing(), Missed: !v.opened && today.After(v.closes)}
	if v.opened && !v.closed && !out.ShowsMissing {
		// Beside the number of answers, a total that sinks when a student leaves would say that she had not answered.
		out.Asked = 0
	}
	if v.reminded != nil {
		out.RemindedOn = localDate(*v.reminded)
	}
	return out, nil
}

// proposal is the period proposed for a new survey of an epoch: the last weeks up to the end of its closing week, never before today;
// once that is over, from today on for as long.
func proposal(e catalog.Epoch, weeks int32, today time.Time) (opens, closes time.Time) {
	opens, closes = e.ClosingFirst.AddDate(0, 0, -7*(int(weeks)-1)), e.ClosingLast
	if opens.Before(e.First) {
		opens = e.First
	}
	if today.After(closes) {
		return today, today.Add(closes.Sub(opens))
	}
	if opens.Before(today) {
		opens = today
	}
	return opens, closes
}

// ListSurveys lists the surveys. See the contract in surveys.proto.
func (s *Service) ListSurveys(ctx context.Context, _ *epochsv1.ListSurveysRequest) (*epochsv1.ListSurveysResponse, error) {
	if _, err := caller(ctx, authz.ActionSurveys); err != nil {
		return nil, err
	}
	out, err := s.list(ctx)
	if err != nil {
		return nil, s.done("listing the surveys", err)
	}
	return out, nil
}

func (s *Service) list(ctx context.Context) (*epochsv1.ListSurveysResponse, error) {
	now := s.clock.Now()
	today := catalog.Day(now)
	found, err := querySurveys(ctx, s.pool, `ORDER BY s.closes_on DESC, s.kind DESC, s.survey_id`)
	if err != nil {
		return nil, err
	}
	out := &epochsv1.ListSurveysResponse{}
	for _, v := range found {
		x, err := surveyProto(ctx, s.pool, v, today)
		if err != nil {
			return nil, err
		}
		out.Surveys = append(out.Surveys, x)
	}
	set, _, err := readSettings(ctx, s.pool)
	if err != nil {
		return nil, err
	}
	years, err := catalog.Years(ctx, s.pool)
	if err != nil {
		return nil, err
	}
	for _, y := range years {
		if y.Last.AddDate(0, 0, epochsShown).Before(today) {
			continue
		}
		epochs, err := catalog.List(ctx, s.pool, y.ID)
		if err != nil {
			return nil, err
		}
		for _, e := range epochs {
			if e.Last.AddDate(0, 0, epochsShown).Before(today) {
				continue
			}
			opens, closes := proposal(e, set.Weeks, today)
			out.Epochs = append(out.Epochs, &epochsv1.SurveyEpoch{Epoch: catalog.EpochProto(e, now), OpensOn: localDate(opens), ClosesOn: localDate(closes)})
		}
	}
	return out, nil
}

// SaveSurvey creates a survey or moves its days. See the contract in surveys.proto.
func (s *Service) SaveSurvey(ctx context.Context, req *epochsv1.SaveSurveyRequest) (*epochsv1.SaveSurveyResponse, error) {
	p, err := caller(ctx, authz.ActionSurveys)
	if err != nil {
		return nil, err
	}
	opens, okOpens := dayOf(req.GetOpensOn())
	closes, okCloses := dayOf(req.GetClosesOn())
	created := req.GetSurveyId() == ""
	switch {
	case !created && !isUUID(req.GetSurveyId()):
		return nil, invalid("survey_id")
	case created && kindOf(req.GetKind()) == "":
		return nil, invalid("kind")
	case created && !isUUID(req.GetEpochId()):
		return nil, invalid("epoch_id")
	case !okOpens:
		return nil, invalid("opens_on")
	case !okCloses || closes.Before(opens):
		return nil, invalid("closes_on")
	}
	out := &epochsv1.SaveSurveyResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SaveSurvey", out, func(tx pgx.Tx) error {
		id := req.GetSurveyId()
		if created {
			if _, err := catalog.Find(ctx, tx, req.GetEpochId()); errors.Is(err, catalog.ErrNotFound) {
				return status.Error(codes.NotFound, "epoch")
			} else if err != nil {
				return err
			}
			err := tx.QueryRow(ctx, `
				INSERT INTO surveys (kind, epoch_id, opens_on, closes_on, created_by, created_at, row_version) VALUES ($1, $2::uuid, $3, $4, $5::uuid, $6, 0)
				ON CONFLICT (kind, epoch_id) DO NOTHING RETURNING survey_id::text`,
				kindOf(req.GetKind()), req.GetEpochId(), dateText(opens), dateText(closes), p.UserID, s.clock.Now()).Scan(&id)
			if errors.Is(err, pgx.ErrNoRows) {
				return status.Error(codes.AlreadyExists, "survey")
			}
			if err != nil {
				return err
			}
		}
		v, err := find(ctx, tx, id, true)
		if err != nil {
			return err
		}
		now := s.clock.Now()
		today := catalog.Day(now)
		switch {
		case v.closed || v.opened && !v.open(today):
			return failed("closed")
		case !created && v.version != req.GetRowVersion():
			return status.Error(codes.Aborted, "stale")
		case v.opened && !opens.Equal(v.opens):
			return failed("opened")
		case !v.opened && opens.Before(today):
			return invalid("opens_on")
		case closes.Before(today):
			return invalid("closes_on")
		}
		if created || !opens.Equal(v.opens) || !closes.Equal(v.closes) {
			moved := !closes.Equal(v.closes)
			v.opens, v.closes, v.version = opens, closes, v.version+1
			if _, err := tx.Exec(ctx, `UPDATE surveys SET opens_on = $2, closes_on = $3, row_version = $4 WHERE survey_id = $1::uuid`,
				v.id, dateText(opens), dateText(closes), v.version); err != nil {
				return err
			}
			switch {
			case v.opened && moved:
				if err := s.schedule(ctx, tx, now, v); err != nil {
					return err
				}
				if err := tell(ctx, tx, now, p.UserID, KindMoved, v, today); err != nil {
					return err
				}
			case !v.opened && !opens.After(today):
				if v, err = s.openSurvey(ctx, tx, now, p.UserID, v); err != nil {
					return err
				}
			case !v.opened:
				if err := enqueue(ctx, tx, now, JobOpen, v.id, startOf(opens)); err != nil {
					return err
				}
			}
			if err := changed(ctx, tx, now, v.id, events.ScopeSchool); err != nil {
				return err
			}
		}
		out.Survey, err = surveyProto(ctx, tx, v, today)
		return err
	})
	if err != nil {
		return nil, s.done("saving a survey", err)
	}
	return out, nil
}

// SendSurveyReminder reminds those who have not answered. See the contract in surveys.proto.
func (s *Service) SendSurveyReminder(ctx context.Context, req *epochsv1.SendSurveyReminderRequest) (*epochsv1.SendSurveyReminderResponse, error) {
	p, err := caller(ctx, authz.ActionSurveys)
	if err != nil {
		return nil, err
	}
	out := &epochsv1.SendSurveyReminderResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SendSurveyReminder", out, func(tx pgx.Tx) error {
		v, err := find(ctx, tx, req.GetSurveyId(), true)
		if err != nil {
			return err
		}
		now := s.clock.Now()
		today := catalog.Day(now)
		switch {
		case !v.open(today):
			return failed("not_open")
		case v.reminded != nil && v.reminded.Equal(today):
			return failed("reminded_today")
		}
		n, err := countsOf(ctx, tx, v, v.form, today)
		if err != nil {
			return err
		}
		if n.answered >= n.asked {
			return failed("nobody")
		}
		if v, err = remind(ctx, tx, now, p.UserID, v); err != nil {
			return err
		}
		out.Survey, err = surveyProto(ctx, tx, v, today)
		return err
	})
	if err != nil {
		return nil, s.done("sending the reminder", err)
	}
	return out, nil
}

// WithdrawSurvey removes a survey that has not opened. See the contract in surveys.proto.
func (s *Service) WithdrawSurvey(ctx context.Context, req *epochsv1.WithdrawSurveyRequest) (*epochsv1.WithdrawSurveyResponse, error) {
	p, err := caller(ctx, authz.ActionSurveys)
	if err != nil {
		return nil, err
	}
	out := &epochsv1.WithdrawSurveyResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "WithdrawSurvey", out, func(tx pgx.Tx) error {
		v, err := find(ctx, tx, req.GetSurveyId(), true)
		switch {
		case err != nil:
			return err
		case v.opened:
			return failed("opened")
		case v.version != req.GetRowVersion():
			return status.Error(codes.Aborted, "stale")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM surveys WHERE survey_id = $1::uuid`, v.id); err != nil {
			return err
		}
		return changed(ctx, tx, s.clock.Now(), v.id, events.ScopeSchool)
	})
	if err != nil {
		return nil, s.done("withdrawing a survey", err)
	}
	return out, nil
}

// ListSurveyMissing names who has not answered an open survey. See the contract in surveys.proto. The names travel in this answer alone: it is a
// read, so no stored command, event or file holds them.
func (s *Service) ListSurveyMissing(ctx context.Context, req *epochsv1.ListSurveyMissingRequest) (*epochsv1.ListSurveyMissingResponse, error) {
	if _, err := caller(ctx, authz.ActionSurveys); err != nil {
		return nil, err
	}
	out, err := s.missing(ctx, req.GetSurveyId())
	if err != nil {
		return nil, s.done("listing who has not answered", err)
	}
	return out, nil
}

func (s *Service) missing(ctx context.Context, id string) (*epochsv1.ListSurveyMissingResponse, error) {
	v, err := find(ctx, s.pool, id, false)
	if err != nil {
		return nil, err
	}
	today := catalog.Day(s.clock.Now())
	switch {
	case !v.open(today):
		return nil, failed("not_open")
	case !v.form.GetShowMissing():
		return nil, failed("count_only")
	}
	list, err := asked(ctx, s.pool, v, v.form, today)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, x := range list {
		if !x.answered {
			ids = append(ids, x.id)
		}
	}
	rows, err := s.pool.Query(ctx, `
		SELECT st.student_id::text, st.first_name || ' ' || st.last_name, coalesce(c.name, '') FROM students st
		LEFT JOIN student_enrollments se ON se.student_id = st.student_id AND se.active_period @> $2::date LEFT JOIN classes c ON c.class_id = se.class_id
		WHERE st.student_id = ANY($1::uuid[])
		ORDER BY c.name COLLATE "und-x-icu", st.last_name COLLATE "und-x-icu", st.first_name COLLATE "und-x-icu", st.student_id`, ids, dateText(v.day(today)))
	if err != nil {
		return nil, err
	}
	out := &epochsv1.ListSurveyMissingResponse{}
	out.Students, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (*epochsv1.SurveyMissing, error) {
		x := &epochsv1.SurveyMissing{}
		return x, r.Scan(&x.StudentId, &x.Name, &x.ClassName)
	})
	return out, err
}

// changed appends the live event of a survey: the ID only.
func changed(ctx context.Context, tx pgx.Tx, now time.Time, id string, scopes ...string) error {
	// A message of one string always marshals.
	payload, _ := proto.Marshal(&epochsv1.SurveyChanged{SurveyId: id})
	return events.Append(ctx, tx, now, events.New{Scopes: scopes, Type: EventChanged, EntityID: id, RowVersion: now.UnixMicro(), Payload: payload})
}
