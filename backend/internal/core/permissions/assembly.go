package permissions

// What a start of the server runs of this package, in one file: the program keeps its functions in the order of the files and comes into memory in
// pieces of 64 KB, so together they cost one piece and spread over the package one each (REQ-TECH-SYS-001).

import (
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Register names the topic of the notices and registers their texts.
func Register(notices *notify.Registry, topics *notify.Topics) {
	topics.Register(Category, i18n.NoticeTopicPermissions)
	for _, x := range []struct {
		kind string
		key  i18n.Key
		view authz.Role
		link string
	}{
		{KindAsked, i18n.NoticePermissionAsked, authz.Office, "/lists/allowed"},
		{KindWithdrawal, i18n.NoticePermissionWithdrawal, authz.Office, "/lists/allowed"},
		{KindOther, i18n.NoticePermissionOther, authz.RoleGuardian, "/permissions"},
		{KindTeam, i18n.NoticePermissionTeam, authz.Office | authz.RoleTeacher, "/lists/allowed"},
		{KindHolds, i18n.NoticePermissionHolds, authz.RoleGuardian, "/permissions"},
		{KindOwn, i18n.NoticePermissionOwn, authz.RoleStudentOS, "/permissions"},
		{KindAgain, i18n.NoticePermissionAgain, authz.RoleGuardian, "/permissions"},
		{KindChild, i18n.NoticePermissionChild, authz.RoleGuardian, "/permissions"},
		{KindMissing, i18n.NoticePermissionMissing, authz.RoleStudentOS, "/permissions"},
	} {
		notify.RegisterTopic(x.kind, i18n.NoticeTopicPermissions)
		notices.Register(x.kind, notify.Renderer{AboutStudent: true, AfterLeaving: x.kind == KindTeam, MessageInText: true, View: x.view, Render: func(l i18n.Locale, v notify.View) notify.Text {
			name := v.Params.Subject
			if v.Params.Before == photo {
				name = i18n.T(l, i18n.PermissionPhotos, map[string]string{"audience": name})
			}
			text := i18n.T(l, x.key, map[string]string{"student": v.Student.Name(), "topic": name, "answer": word(l, v.Params.After), "name": v.Params.Message})
			if x.kind == KindTeam && v.Params.Before == photo && v.Params.After != "given" {
				text += " " + i18n.T(l, i18n.NoticePermissionPhotosOut, nil)
			}
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicPermissions, nil), What: text, Link: x.link}
		}})
	}
}

// NewService returns the service; wake starts the job runner after a commit.
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger, hooks *people.Hooks, wake func()) *Service {
	return &Service{pool: pool, hooks: hooks, run: command.Runner{Feature: "permissions", Pool: pool, Clock: c, Log: log, Wake: wake}}
}
