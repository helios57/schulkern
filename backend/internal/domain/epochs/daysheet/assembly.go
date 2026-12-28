package daysheet

// What a start of the server runs of this package, in one file: the program keeps its functions in the order of the files and comes into memory in
// pieces of 64 KB, so together they cost one piece and spread over the package one each (REQ-TECH-SYS-001).

import (
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// RegisterTopic names the topic of the neutral email.
func RegisterTopic() { notify.RegisterTopic(KindModuleMissing, i18n.NoticeTopicModuleMissing) }

// Renderer renders the notice.
func Renderer() notify.Renderer {
	return notify.Renderer{AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
		t := notify.Text{Topic: i18n.T(l, i18n.NoticeTopicModuleMissing, nil), Link: "/modules/daysheet"}
		if v.Student == nil {
			return t
		}
		key := i18n.NoticeModuleMissing
		if v.Params.After == "here" {
			key = i18n.NoticeModuleArrived
		}
		t.What = i18n.T(l, key, map[string]string{"name": v.Student.Name(), "module": v.Params.Subject, "time": v.Params.Before})
		return t
	}}
}

// NewService returns the service.
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger) *Service {
	return &Service{pool: pool, db: pool, clock: c, log: log, presence: &presence.Hooks{}}
}

// WithPresence sets who knows the absences.
func (s *Service) WithPresence(h *presence.Hooks) *Service {
	if h != nil {
		s.presence = h
	}
	return s
}

// WithDuty sets who knows the substitutions.
func (s *Service) WithDuty(h *duty.Hooks) *Service {
	s.duty = h
	return s
}

// WithWake sets what starts the job runner.
func (s *Service) WithWake(wake func()) *Service {
	s.wake = wake
	return s
}
