package httpapi

import (
	"errors"
	"net/http"
	"time"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/auth/oidc"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The invitation page's endpoints (board Invite; UJ-01.S1, S5, E8). Opening the link reads the
// invitation (check); only the click "Einladung annehmen", a same-origin POST, redeems it (accept)
// and sets the session's cookies on the device that clicked. Both answer 410 alike for every link
// that does not work, and say nothing about the account then.

// invitationView is the answer of POST /auth/invite/check.
type invitationView struct {
	FirstName string   `json:"first_name"`
	LastName  string   `json:"last_name"`
	Email     string   `json:"email"`
	Roles     []string `json:"roles"`
	Locale    string   `json:"locale"`
	// Inviter is who sent the invitation; empty when that account is gone.
	InviterName  string   `json:"inviter_name"`
	InviterRoles []string `json:"inviter_roles"`
	// ExpiresAt is when the link stops working (RFC 3339, Europe/Zurich).
	ExpiresAt string         `json:"expires_at"`
	Children  []invitedChild `json:"children"`
	ClassName string         `json:"class_name"`
	CoachName string         `json:"coach_name"`
	// Methods are the sign-in methods step 2 offers, in the order it shows them: LINK always, GOOGLE
	// and MICROSOFT where the school switched them on (a student's school account first), PASSKEY and then
	// PASSWORD always, last.
	Methods []string `json:"methods"`
}

type invitedChild struct {
	Name  string `json:"name"`
	Grade int    `json:"grade"`
	// GradeLabel is the school's own label of the grade, "" for the built-in one.
	GradeLabel string `json:"grade_label"`
}

// viewOf is the answer for an invitation. providers are the providers whose routes exist (oauth.go):
// step 2 offers one only when it is configured, its routes are registered and the school has it on. passkeys is
// whether the installation can have them (auth.PasskeysOn).
func viewOf(inv auth.Invitation, providers map[string]bool, passkeys bool) invitationView {
	v := invitationView{
		FirstName: inv.FirstName, LastName: inv.LastName, Email: inv.Email, Roles: inv.Roles.Names(), Locale: inv.Locale,
		InviterName: inv.InviterName, InviterRoles: inv.InviterRoles.Names(),
		ExpiresAt: inv.ExpiresAt.In(clock.Zurich).Format(time.RFC3339), Children: []invitedChild{},
		ClassName: inv.ClassName, CoachName: inv.CoachName,
	}
	if v.InviterRoles == nil {
		v.InviterRoles = []string{}
	}
	for _, c := range inv.Children {
		v.Children = append(v.Children, invitedChild{Name: c.Name, Grade: c.Grade, GradeLabel: c.Label})
	}
	student := inv.Roles.Has(authz.RoleStudentOS)
	if student && inv.Microsoft && providers[oidc.Microsoft] {
		v.Methods = append(v.Methods, "MICROSOFT")
	}
	v.Methods = append(v.Methods, "LINK")
	if passkeys {
		v.Methods = append(v.Methods, "PASSKEY")
	}
	if !student && inv.Google && providers[oidc.Google] {
		v.Methods = append(v.Methods, "GOOGLE")
	}
	// The password comes last (board Invite), for everyone (slice 1C.1).
	v.Methods = append(v.Methods, "PASSWORD")
	return v
}

// checkInvitation is POST /auth/invite/check {"token": "…"}: what the invitation offers, without
// using it up; 410 when it does not work.
func (a *authAPI) checkInvitation(w http.ResponseWriter, r *http.Request) {
	var req tokenRequest
	if !readJSON(w, r, &req) {
		return
	}
	inv, err := a.auth.PeekInvitation(r.Context(), req.Token)
	switch {
	case errors.Is(err, auth.ErrInvitationInvalid):
		writeJSON(w, http.StatusGone, problem{Error: "invitation_invalid"})
	case err != nil:
		a.internalError(w, r, "invitation")
	default:
		writeJSON(w, http.StatusOK, viewOf(inv, a.oauthRoutes, a.auth.PasskeysOn()))
	}
}

// acceptInvitation is POST /auth/invite/accept {"token": "…", "locale": "fr-CH"}: activates the
// account with the chosen language and signs in the browser that clicked.
func (a *authAPI) acceptInvitation(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token  string `json:"token"`
		Locale string `json:"locale"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	locale := i18n.Locale(req.Locale)
	if i18n.Parse(req.Locale) != locale {
		writeJSON(w, http.StatusBadRequest, problem{Error: "bad_request"})
		return
	}
	id, tokens, err := a.auth.AcceptInvitation(r.Context(), req.Token, locale)
	switch {
	case errors.Is(err, auth.ErrInvitationInvalid):
		writeJSON(w, http.StatusGone, problem{Error: "invitation_invalid"})
	case err != nil:
		a.internalError(w, r, "invitation")
	default:
		if a.signInAs(w, r, &id, tokens) {
			writeJSON(w, http.StatusOK, personOf(id))
		}
	}
}
