package daysheet

// What a start of the server runs of this package, in one file: the program keeps its functions in the order of the files and comes into memory in
// pieces of 64 KB, so together they cost one piece and spread over the package one each (REQ-TECH-SYS-001).

import (
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/covers"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/printouts"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// RegisterTopic names the topic of the neutral email.
func RegisterTopic() {
	notify.RegisterTopic(KindModuleMissing, i18n.NoticeTopicModuleMissing)
	notify.RegisterTopic(covers.KindSubstitute, i18n.NoticeTopicTeamDay)
}

// NewTeamService returns the service of the view *Team* over the sheet of the children (#565).
func NewTeamService(sheet *Service, run command.Runner) *TeamService {
	run.Feature = "teamday"
	return &TeamService{sheet: sheet, run: run}
}

// TeamRenderer renders the notice of a substitution: the day, the time and the title, never a reason or a child.
func TeamRenderer() notify.Renderer {
	return notify.Renderer{Render: func(l i18n.Locale, v notify.View) notify.Text {
		p := v.Params
		t := notify.Text{Topic: i18n.T(l, i18n.NoticeTopicTeamDay, nil), Link: "/modules/daysheet/team"}
		day, clock, _ := strings.Cut(p.Before, "|")
		if d, err := time.Parse(time.DateOnly, day); err == nil {
			day = printouts.Day(d)
		}
		what, key := p.Subject, i18n.NoticeSubstituteIn
		if what == "" {
			what = i18n.T(l, i18n.TeamSheetCoaching, nil)
		}
		switch p.After {
		case covers.EnteredOut:
			key = i18n.NoticeSubstituteOut
		case covers.EnteredGone:
			key = i18n.NoticeSubstituteGone
		}
		t.What = i18n.T(l, key, map[string]string{"name": p.Message, "what": what, "when": day + ", " + clock})
		return t
	}}
}

// Renderer renders the notice.
func Renderer() notify.Renderer {
	return notify.Renderer{AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
		t := notify.Text{Topic: i18n.T(l, i18n.NoticeTopicModuleMissing, nil), Link: "/modules/daysheet?view=children"}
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
