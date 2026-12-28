// Package session serves schulkern.core.v1.SessionService: who is signed in on
// the socket a call arrives on (PROTO-CONTRACTS §3, REQ-TECH-RPC-001). The
// shell builds its navigation from the answer and takes "today" from it, never
// from the browser (REQ-TECH-SYS-007).
package session

import (
	"context"
	"errors"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// Principal is who a call belongs to: the session the socket's ticket was issued for, or a personal API key
// (slice 1D.20, ADR-29). The transport (internal/httpapi) puts it into the call's context.
type Principal struct {
	UserID    string
	SessionID string
	Roles     authz.Role
	// APIKeyID and APIKeyName name the personal API key of a call over /api/v1 (no SessionID then): Roles are
	// the person's roles of the moment that the key holds.
	APIKeyID   string
	APIKeyName string
	// Device is the view of a paired device (slice 3A.5), whose ID is the SessionID; UserID and Roles are empty then.
	Device string
}

// ViaAPIKey reports whether the call came with a personal API key instead of a browser session.
func (p Principal) ViaAPIKey() bool { return p.APIKeyID != "" }

// InView narrows a person with several roles to the one whose view she chose (UJ-11.S5): the lists, pages and forms show what belongs to
// that view. It takes rights away and gives none, and a role she does not have changes nothing. A command takes the view too where she
// could make it in two capacities, for her own child as the coach or as a guardian.
func (p Principal) InView(view corev1.Role) Principal {
	name, known := strings.CutPrefix(corev1.Role_name[int32(view)], "ROLE_")
	if role := authz.ParseRoles([]string{name}); known && role != 0 && p.Roles.Has(role) {
		p.Roles = role
	}
	return p
}

// WithView returns ctx with its principal in the view the request names (a field view of Role); any other request leaves her all her
// roles. The authorization of the call has been decided before, by every role she has. A view she does not hold (any more) is refused
// with PERMISSION_DENIED ErrView: the page then asks again who she is.
func WithView(ctx context.Context, req any) (context.Context, error) {
	r, asks := req.(interface{ GetView() corev1.Role })
	p, ok := ctx.Value(principalKey{}).(Principal)
	if !asks || !ok || r.GetView() == corev1.Role_ROLE_UNSPECIFIED {
		return ctx, nil
	}
	name, _ := strings.CutPrefix(corev1.Role_name[int32(r.GetView())], "ROLE_")
	if role := authz.ParseRoles([]string{name}); role == 0 || !p.Roles.Has(role) {
		return ctx, status.Error(codes.PermissionDenied, ErrView)
	}
	return WithPrincipal(context.WithValue(ctx, accountRolesKey{}, p.Roles), p.InView(r.GetView())), nil
}

type accountRolesKey struct{}

// AccountRoles are the roles of the caller whatever view her request names: what a member of the staff does not read about her own child, she does not
// read in her view as staff either.
func AccountRoles(ctx context.Context) authz.Role {
	if roles, ok := ctx.Value(accountRolesKey{}).(authz.Role); ok {
		return roles
	}
	p, _ := PrincipalFrom(ctx)
	return p.Roles
}

// ErrView is the reason of a call in a view the caller does not hold.
const ErrView = "view"

type principalKey struct{}

// WithPrincipal returns ctx carrying p.
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}

// PrincipalFrom returns the principal of a call; ok is false for a call without one.
func PrincipalFrom(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(principalKey{}).(Principal)
	return p, ok && (p.SessionID != "" || p.APIKeyID != "")
}

// Service implements SessionService.
type Service struct {
	corev1.UnimplementedSessionServiceServer
	auth     *auth.Service
	clock    clock.Clock
	features func() []string
	env      string
	build    string
	prefs    Preferences
	labels   GradeLabels
	names    RoleNames
	reports  func(ctx context.Context, userID string, roles authz.Role) (bool, error)
	// weekPlans is reports for the week plans.
	weekPlans func(ctx context.Context, userID string, roles authz.Role) (bool, error)
	chores    func(ctx context.Context, userID string, roles authz.Role) (bool, error)
	studyTime func(ctx context.Context) (string, error)
}

// Preferences reads a session's personal appearance, locale and their version (internal/core/account).
type Preferences func(ctx context.Context, userID, sessionID string) (*corev1.Appearance, string, int64, error)

// WithPreferences sets where WhoAmI reads the appearance and the locale from (slice 1C.2). Without it,
// WhoAmI reports the defaults and the account's locale.
func (s *Service) WithPreferences(p Preferences) *Service {
	s.prefs = p
	return s
}

// GradeLabels reads the school's own grade labels (slice 1D.16).
type GradeLabels func(ctx context.Context) ([]*corev1.GradeLabel, error)

// WithGradeLabels sets where WhoAmI reads the school's own grade labels from.
func (s *Service) WithGradeLabels(g GradeLabels) *Service {
	s.labels = g
	return s
}

// RoleNames reads the school's own names of the roles (slice 9B.9).
type RoleNames func(ctx context.Context) ([]*corev1.RoleName, error)

// WithRoleNames sets where WhoAmI reads the school's own names of the roles from.
func (s *Service) WithRoleNames(n RoleNames) *Service {
	s.names = n
	return s
}

// WithYearReports sets where WhoAmI asks whether a person writes in year reports (slice 6B.7).
func (s *Service) WithYearReports(w func(ctx context.Context, userID string, roles authz.Role) (bool, error)) *Service {
	s.reports = w
	return s
}

// WithWeekPlans sets where WhoAmI asks whether a person has the week plans in her menu (issue #518).
func (s *Service) WithWeekPlans(w func(ctx context.Context, userID string, roles authz.Role) (bool, error)) *Service {
	s.weekPlans = w
	return s
}

// WithChores sets where WhoAmI asks whether a person has the chores of a family in her menu (issue #520).
func (s *Service) WithChores(w func(ctx context.Context, userID string, roles authz.Role) (bool, error)) *Service {
	s.chores = w
	return s
}

// WithStudyTimeName sets where WhoAmI reads the school's own name of the Modulform Blockzeit from (issue #517).
func (s *Service) WithStudyTimeName(n func(ctx context.Context) (string, error)) *Service {
	s.studyTime = n
	return s
}

// Installation sets what WhoAmI reports about the installation: SCHULKERN_ENV and the build ID.
func (s *Service) Installation(env, build string) *Service {
	s.env, s.build = env, build
	return s
}

// New returns the service. features lists the enabled features (slice K7); nil means none.
func New(a *auth.Service, c clock.Clock, features func() []string) *Service {
	if features == nil {
		features = func() []string { return nil }
	}
	return &Service{auth: a, clock: c, features: features}
}

// WhoAmI answers from the session of the socket, read again on every call: a session that has
// ended since the socket opened is UNAUTHENTICATED.
func (s *Service) WhoAmI(ctx context.Context, _ *corev1.WhoAmIRequest) (*corev1.WhoAmIResponse, error) {
	p, ok := PrincipalFrom(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "no session")
	}
	var id auth.Identity
	var err error
	if p.ViaAPIKey() {
		// A key has no session: the person as she is now, with the roles the key acts with.
		id, err = s.auth.UserIdentity(ctx, p.UserID)
		id.Roles = p.Roles
	} else if p.Device != "" {
		var d auth.DeviceSession
		d, err = s.auth.DeviceByID(ctx, p.SessionID)
		id.FirstName, id.Locale = d.Name, d.Locale
	} else {
		id, err = s.auth.SessionIdentity(ctx, p.SessionID)
	}
	if errors.Is(err, auth.ErrNoSession) {
		return nil, status.Error(codes.Unauthenticated, "no session")
	}
	if err != nil {
		return nil, status.Error(codes.Internal, "internal")
	}
	today := s.clock.Now().In(clock.Zurich)
	appearance := &corev1.Appearance{Scheme: corev1.Scheme_SCHEME_DEVICE, Contrast: corev1.Contrast_CONTRAST_NORMAL, TextSize: 100}
	locale, version := id.Locale, int64(0)
	if s.prefs != nil {
		if appearance, locale, version, err = s.prefs(ctx, id.UserID, p.SessionID); err != nil {
			return nil, status.Error(codes.Internal, "internal")
		}
	}
	var labels []*corev1.GradeLabel
	if s.labels != nil {
		if labels, err = s.labels(ctx); err != nil {
			return nil, status.Error(codes.Internal, "internal")
		}
	}
	var names []*corev1.RoleName
	if s.names != nil {
		if names, err = s.names(ctx); err != nil {
			return nil, status.Error(codes.Internal, "internal")
		}
	}
	reports := false
	if s.reports != nil && id.UserID != "" {
		if reports, err = s.reports(ctx, id.UserID, id.Roles); err != nil {
			return nil, status.Error(codes.Internal, "internal")
		}
	}
	weekPlans := false
	if s.weekPlans != nil && id.UserID != "" {
		if weekPlans, err = s.weekPlans(ctx, id.UserID, id.Roles); err != nil {
			return nil, status.Error(codes.Internal, "internal")
		}
	}
	chores := false
	if s.chores != nil && id.UserID != "" {
		if chores, err = s.chores(ctx, id.UserID, id.Roles); err != nil {
			return nil, status.Error(codes.Internal, "internal")
		}
	}
	studyTime := ""
	if s.studyTime != nil {
		if studyTime, err = s.studyTime(ctx); err != nil {
			return nil, status.Error(codes.Internal, "internal")
		}
	}
	return &corev1.WhoAmIResponse{
		StudyTimeName:     studyTime,
		Chores:            chores,
		WeekPlans:         weekPlans,
		YearReports:       reports,
		RoleNames:         names,
		GradeLabels:       labels,
		UserId:            id.UserID,
		FirstName:         id.FirstName,
		LastName:          id.LastName,
		Email:             id.Email,
		Roles:             Roles(id.Roles),
		Features:          s.features(),
		Today:             &commonv1.LocalDate{Year: int32(today.Year()), Month: int32(today.Month()), Day: int32(today.Day())},
		Appearance:        appearance,
		Locale:            locale,
		AppearanceVersion: version,
		Env:               s.env,
		Build:             s.build,
		Device:            p.Device,
	}, nil
}

// Roles maps a role mask to the enum of the wire, in bit order (ROLE_<name> = bit index + 1).
func Roles(r authz.Role) []corev1.Role {
	var out []corev1.Role
	for _, single := range r.Each() {
		out = append(out, corev1.Role(corev1.Role_value["ROLE_"+single.String()]))
	}
	return out
}
