package surveys

// What a start of the server runs of this package, in one file: the program keeps its functions in the order of the files and comes into memory in
// pieces of 64 KB, so together they cost one piece and spread over the package one each (REQ-TECH-SYS-001).

import (
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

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

// NewService returns the service.
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger) *Service {
	return &Service{pool: pool, clock: c, log: log}
}
