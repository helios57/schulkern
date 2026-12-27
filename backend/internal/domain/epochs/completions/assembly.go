package completions

// What a start of the server runs of this package, in one file: the program keeps its functions in the order of the files and comes into memory in
// pieces of 64 KB, so together they cost one piece and spread over the package one each (REQ-TECH-SYS-001).

import (
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// RegisterTopics names the topic of the neutral email of the notices.
func RegisterTopics() {
	notify.RegisterTopic(KindRecorded, i18n.NoticeTopicCompletion)
	notify.RegisterTopic(KindChanged, i18n.NoticeTopicCompletion)
	notify.RegisterTopic(KindRemovalRequested, i18n.NoticeTopicCompletion)
	notify.RegisterTopic(KindGoalsSet, i18n.NoticeTopicGoals)
	notify.RegisterTopic(KindGoalsReset, i18n.NoticeTopicGoals)
}

// Renderers are the texts of the notices of this package in the notification list: about a student, listed only while the reader may see her.
// The student and her guardians read the first name.
func Renderers() map[string]notify.Renderer {
	// The stored notices of a completion: the student and her guardians read the first name.
	text := func(key i18n.Key) notify.Renderer {
		return notify.Renderer{AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			t := notify.Text{Topic: i18n.T(l, i18n.NoticeTopicCompletion, nil), Link: "/plan"}
			if v.Student == nil {
				return t
			}
			if !v.Student.Sight.Own && !v.Student.Sight.Guardian {
				t.Link = "/coachees?student=" + v.Student.ID
			}
			name := v.Student.Name()
			if v.Student.Sight.Own || v.Student.Sight.Guardian {
				name = v.Student.FirstName
			}
			t.What = i18n.T(l, key, map[string]string{"student": name, "module": v.Params.Before, "status": stateText(l, v.Params.After),
				"was": stateText(l, v.Params.Message)})
			return t
		}}
	}
	goals := func(own, other i18n.Key) notify.Renderer {
		return notify.Renderer{AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			t := notify.Text{Topic: i18n.T(l, i18n.NoticeTopicGoals, nil), Link: "/plan"}
			if v.Student == nil {
				return t
			}
			args := map[string]string{"by": v.Params.Subject, "module": v.Params.Before}
			switch {
			case v.Student.Sight.Own:
				t.What = i18n.T(l, own, args)
			case v.Student.Sight.Guardian:
				args["whose"] = possessive(l, v.Student.FirstName)
				t.What = i18n.T(l, other, args)
			default:
				t.Link = "/coachees?student=" + v.Student.ID
				args["whose"] = possessive(l, v.Student.FirstName)
				t.What = i18n.T(l, other, args)
			}
			return t
		}}
	}
	// Read by the coach (and her deputy): the link leads to the coachee's plan, where *Abmelden* is.
	removal := notify.Renderer{AboutStudent: true, View: authz.RoleTeacher, Render: func(l i18n.Locale, v notify.View) notify.Text {
		t := notify.Text{Topic: i18n.T(l, i18n.NoticeTopicCompletion, nil), Link: "/coachees"}
		if v.Student == nil {
			return t
		}
		t.Link = "/coachees?student=" + v.Student.ID
		if v.Params.After != "" {
			t.Link = "/coachees?epoch=" + v.Params.After + "&student=" + v.Student.ID
		}
		key := i18n.NoticeRemovalRequested
		if v.Params.Message != "" {
			key = i18n.NoticeRemovalRequestedWith
		}
		t.What = i18n.T(l, key, map[string]string{"teacher": v.Params.Subject, "student": v.Student.Name(), "module": v.Params.Before, "comment": v.Params.Message})
		return t
	}}
	return map[string]notify.Renderer{KindRecorded: text(i18n.NoticeCompletionRecorded), KindChanged: text(i18n.NoticeCompletionChanged),
		KindRemovalRequested: removal,
		KindGoalsSet:         goals(i18n.NoticeGoalsSetOwn, i18n.NoticeGoalsSetOther),
		KindGoalsReset:       goals(i18n.NoticeGoalsResetOwn, i18n.NoticeGoalsResetOther)}
}

// NewQuestionService returns the service.
func NewQuestionService(s *Service) *QuestionService { return &QuestionService{s: s} }

// NewService returns the service.
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger) *Service {
	return NewServiceOn(pool, c, log)
}

// NewServiceOn returns the service on a pool or inside the transaction of a caller (the demo seed, whose reset is one transaction).
func NewServiceOn(db catalog.Conn, c clock.Clock, log *slog.Logger) *Service {
	return &Service{pool: db, db: db, clock: c, log: log}
}
