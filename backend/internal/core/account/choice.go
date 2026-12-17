package account

import (
	"context"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	accountv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/account/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The choice how a topic is mailed (slice 2E.3; REQ-CUST-COMM-011; UJ-11.S10, E10): the caller's own choice per topic of an
// enabled feature. The entry in the portal always comes; only the email follows the choice (notify.Batch).

// WithTopics gives the service the topics the enabled features added; without them the list is empty.
func (s *Service) WithTopics(t *notify.Topics) *Service {
	s.topics = t
	return s
}

var choiceNames = map[accountv1.NotificationChoice]notify.Choice{
	accountv1.NotificationChoice_NOTIFICATION_CHOICE_IMMEDIATE: notify.ChoiceImmediate,
	accountv1.NotificationChoice_NOTIFICATION_CHOICE_DAILY:     notify.ChoiceDaily,
	accountv1.NotificationChoice_NOTIFICATION_CHOICE_PORTAL:    notify.ChoicePortal,
}

func wireChoice(c notify.Choice) accountv1.NotificationChoice {
	for wire, name := range choiceNames {
		if name == c {
			return wire
		}
	}
	return accountv1.NotificationChoice_NOTIFICATION_CHOICE_IMMEDIATE
}

// GetNotificationPreferences lists the topics of the enabled features with the caller's choice.
func (s *Service) GetNotificationPreferences(ctx context.Context, req *accountv1.GetNotificationPreferencesRequest) (*accountv1.GetNotificationPreferencesResponse, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return nil, errNoSession
	}
	l, err := s.locale(ctx, p, req.GetLocale())
	if err != nil {
		return nil, err
	}
	chosen, err := notify.Choices(ctx, s.pool, p.UserID)
	if err != nil {
		s.log.Error("account: reading the choices failed", "class", "database")
		return nil, status.Error(codes.Internal, "internal")
	}
	out := &accountv1.GetNotificationPreferencesResponse{Topics: []*accountv1.NotificationTopic{}}
	if s.topics == nil {
		return out, nil
	}
	for _, t := range s.topics.All() {
		c, ok := chosen[t.Category]
		if !ok {
			c = notify.ChoiceImmediate
		}
		out.Topics = append(out.Topics, &accountv1.NotificationTopic{Topic: t.Category, Label: i18n.T(l, t.Label, nil), Choice: wireChoice(c)})
	}
	return out, nil
}

// SetNotificationPreference saves the caller's own choice for one topic of an enabled feature.
func (s *Service) SetNotificationPreference(ctx context.Context, req *accountv1.SetNotificationPreferenceRequest) (*accountv1.SetNotificationPreferenceResponse, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return nil, errNoSession
	}
	l, err := s.locale(ctx, p, req.GetLocale())
	if err != nil {
		return nil, err
	}
	choice, valid := choiceNames[req.GetChoice()]
	if !valid {
		return nil, status.Error(codes.InvalidArgument, "choice")
	}
	if s.topics == nil {
		return nil, status.Error(codes.InvalidArgument, "topic")
	}
	topic, found := s.topics.Find(req.GetTopic())
	if !found {
		return nil, status.Error(codes.InvalidArgument, "topic")
	}
	// The visitors of a demo instance share the persona's account: a choice would reach all of them.
	var demo bool
	if err := s.pool.QueryRow(ctx, `SELECT coalesce((SELECT method = 'DEMO' FROM auth_sessions WHERE session_id = $1::uuid AND user_id = $2::uuid), false)`,
		p.SessionID, p.UserID).Scan(&demo); err != nil {
		s.log.Error("account: saving the choice failed", "class", "database")
		return nil, status.Error(codes.Internal, "internal")
	}
	if demo {
		return nil, status.Error(codes.FailedPrecondition, "demo")
	}
	if err := notify.SetChoice(ctx, s.pool, s.clock.Now(), p.UserID, topic.Category, choice); err != nil {
		s.log.Error("account: saving the choice failed", "class", "database")
		return nil, status.Error(codes.Internal, "internal")
	}
	return &accountv1.SetNotificationPreferenceResponse{Saved: &accountv1.NotificationTopic{
		Topic: topic.Category, Label: i18n.T(l, topic.Label, nil), Choice: wireChoice(choice)}}, nil
}
