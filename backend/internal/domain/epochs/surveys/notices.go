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

// tellResults tells every teacher of an offering with an answer that the results are there.
func tellResults(ctx context.Context, tx pgx.Tx, now time.Time, v survey) error {
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT t.user_id::text FROM survey_answers a JOIN module_offering_teachers t ON t.offering_id = a.offering_id
		WHERE a.survey_id = $1::uuid ORDER BY 1`, v.id)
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
	text := func(key i18n.Key, link func(notify.View) string) notify.Renderer {
		return notify.Renderer{Render: func(l i18n.Locale, v notify.View) notify.Text {
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicSurvey, nil), Link: link(v),
				What: i18n.T(l, key, map[string]string{"epoch": v.Params.Before, "date": v.Params.After})}
		}}
	}
	mine := func(notify.View) string { return "/surveys" }
	return map[string]notify.Renderer{
		KindOpen:     text(i18n.NoticeSurveyOpen, mine),
		KindMoved:    text(i18n.NoticeSurveyMoved, mine),
		KindReminder: text(i18n.NoticeSurveyReminder, mine),
		KindResults:  text(i18n.NoticeSurveyResults, func(v notify.View) string { return "/surveys/results/" + v.Params.Subject }),
	}
}
