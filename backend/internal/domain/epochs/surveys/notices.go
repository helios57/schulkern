package surveys

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The notices of a survey (PROFILES §3, "Changes and who is informed"), each about the reader's own account: Params.Before the number of the
// epoch, Params.After the last day (DD.MM.YYYY), Params.Subject the survey, Params.From its kind. None carries a count, a name or an answer.
const (
	KindOpen     = "epochs.survey_open"
	KindMoved    = "epochs.survey_moved"
	KindReminder = "epochs.survey_reminder"
	KindResults  = "epochs.survey_results"
)

// send writes one notice per account.
func send(ctx context.Context, tx pgx.Tx, now time.Time, actor, kind string, v survey, accounts []string) error {
	b := notify.NewBatch(actor, now)
	params := notify.Params{Before: fmt.Sprint(v.number), After: v.closes.Format("02.01.2006"), Subject: v.id, From: v.kind}
	for _, u := range accounts {
		if _, err := b.Add(ctx, tx, notify.Notice{Kind: kind, SubjectKind: notify.SubjectAccount, SubjectID: u, Params: params}, u); err != nil {
			return err
		}
	}
	return b.Close(ctx, tx)
}

// tell writes a notice to every account that still has to answer for a student, once per account.
func tell(ctx context.Context, tx pgx.Tx, now time.Time, actor, kind string, v survey, today time.Time) error {
	list, err := asked(ctx, tx, v, v.form, today)
	if err != nil {
		return err
	}
	var open []askedStudent
	for _, x := range list {
		if !x.answered {
			open = append(open, x)
		}
	}
	accounts, err := accountsOf(ctx, tx, v.form, today, open)
	if err != nil {
		return err
	}
	return send(ctx, tx, now, actor, kind, v, accounts)
}

// tellResults tells every teacher of an offering with an answer, and every coach with one, that the results are there.
func tellResults(ctx context.Context, tx pgx.Tx, now time.Time, v survey) error {
	rows, err := tx.Query(ctx, `
		SELECT t.user_id::text FROM survey_answers a JOIN module_offering_teachers t ON t.offering_id = a.offering_id WHERE a.survey_id = $1::uuid
		UNION SELECT coach_user_id::text FROM survey_answers WHERE survey_id = $1::uuid AND coach_user_id IS NOT NULL ORDER BY 1`, v.id)
	if err != nil {
		return err
	}
	readers, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	return send(ctx, tx, now, "", KindResults, v, readers)
}

// RegisterTopics names the topic of the neutral email of every notice of a survey.
func RegisterTopics() {
	for _, kind := range []string{KindOpen, KindMoved, KindReminder, KindResults} {
		notify.RegisterTopic(kind, i18n.NoticeTopicSurvey)
	}
}

// Renderers are the texts of the notices in the notification list.
func Renderers() map[string]notify.Renderer {
	text := func(key, coach i18n.Key, link func(notify.View) string) notify.Renderer {
		return notify.Renderer{Render: func(l i18n.Locale, v notify.View) notify.Text {
			key := key
			if v.Params.From == kindCoach {
				key = coach
			}
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicSurvey, nil), Link: link(v),
				What: i18n.T(l, key, map[string]string{"epoch": v.Params.Before, "date": v.Params.After})}
		}}
	}
	// The page of the surveys shows what the chosen view may do: answer, read results or keep them. A person with two roles finds both there.
	page := func(notify.View) string { return "/surveys" }
	return map[string]notify.Renderer{
		KindOpen:     text(i18n.NoticeSurveyOpen, i18n.NoticeCoachSurveyOpen, page),
		KindMoved:    text(i18n.NoticeSurveyMoved, i18n.NoticeCoachSurveyMoved, page),
		KindReminder: text(i18n.NoticeSurveyReminder, i18n.NoticeCoachSurveyReminder, page),
		KindResults:  text(i18n.NoticeSurveyResults, i18n.NoticeCoachSurveyResults, page),
	}
}
