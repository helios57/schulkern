package logins

// What a start of the server runs of this package, in one file: the program keeps its functions in the order of the files and comes into memory in
// pieces of 64 KB, so together they cost one piece and spread over the package one each (REQ-TECH-SYS-001).

import (
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Renderers are the texts in the notification list.
func Renderers() map[string]notify.Renderer {
	return map[string]notify.Renderer{KindChanged: {AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
		t := notify.Text{Topic: i18n.T(l, i18n.NoticeTopicLogins, nil), Link: "/logins/children"}
		if v.Student != nil {
			t.What = i18n.T(l, i18n.NoticeLoginChanged, map[string]string{"first_name": v.Student.FirstName, "service": v.Params.Subject})
		}
		return t
	}}}
}

// RegisterTopics names the topic of the neutral email.
func RegisterTopics() { notify.RegisterTopic(KindChanged, i18n.NoticeTopicLogins) }

// NewService returns the service. hooks may be nil: nobody teaches anybody. wake may be nil.
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger, keys *crypto.Keys, hooks *duty.Hooks, wake func()) *Service {
	return &Service{run: command.Runner{Feature: Name, Pool: pool, Clock: c, Log: log, Wake: wake}, keys: keys, duty: hooks}
}

// Services returns the service for the school admin.
func (s *Service) Services() *Services { return &Services{run: s.run} }
