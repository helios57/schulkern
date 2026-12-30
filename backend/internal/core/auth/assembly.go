package auth

// What a start of the server runs of this package, in one file: the program keeps its functions in the order of the files and comes into memory in
// pieces of 64 KB, so together they cost one piece and spread over the package one each (REQ-TECH-SYS-001).

import (
	"strings"

	"github.com/helios57/schulkern/backend/internal/core/auth/oidc"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
)

// New returns the session engine. Call Register with the job runner before the first request.
func New(o Options) *Service {
	wake := o.Wake
	if wake == nil {
		wake = func() {}
	}
	s := &Service{pool: o.Pool, clock: o.Clock, log: o.Log, mailer: o.Mailer, baseURL: strings.TrimSuffix(o.BaseURL, "/"), wake: wake, keys: o.FieldKeys, demo: o.Demo,
		oauth: map[string]*oidc.Client{}, webauthn: newWebAuthn(o.BaseURL)}
	for _, p := range o.OAuth {
		s.oauth[p.Name] = oidc.NewClient(p, nil, o.Clock)
	}
	return s
}

// OnSessionEnd sets what runs after a session ended (sign-out): internal/httpapi closes the
// session's sockets with 1008. Set before the first request; nil does nothing.
func (s *Service) OnSessionEnd(fn func(sessionID string)) {
	s.endMu.Lock()
	defer s.endMu.Unlock()
	s.onEnd = fn
}

// Register adds the package's job handlers to the runner.
func (s *Service) Register(r *jobs.Runner) {
	r.Register(JobMagicLink, s.sendLink)
	r.Register(JobInvitation, s.sendInvitation)
	r.Register(JobPasswordNotice, s.sendPasswordNotice)
	r.Register(JobProviderNotice, s.sendProviderNotice)
	r.Register(JobProviderOff, s.sendProviderOff)
	r.Register(JobFactorNotice, s.sendFactorNotice)
	r.Register(JobPasskeyAdded, s.sendPasskeyAdded)
	r.Register(JobPasskeyRemoved, s.sendPasskeyRemoved)
	r.Register(JobSessionEnded, s.sendSessionEnded)
	r.Register(JobRecoveryLink, s.sendRecoveryLink)
	r.Register(JobAdminRecovered, s.sendAdminRecovered)
	r.Register(JobAPIKeyCreated, s.sendAPIKeyCreated)
	r.Register(JobAPIKeyRevoked, s.sendAPIKeyRevoked)
}

// OnInvitationAccepted sets what runs in the transaction of an accepted invitation. Set it before
// the first request; nil does nothing.
func (s *Service) OnInvitationAccepted(fn Accepted) {
	s.endMu.Lock()
	defer s.endMu.Unlock()
	s.onAccepted = fn
}

// OnInvitationDelivery sets what runs in the transaction that records whether an invitation was sent or refused for good (UJ-17.S15, S16):
// internal/core/people announces it to the office's open pages. Set it before the first request; nil does nothing.
func (s *Service) OnInvitationDelivery(fn Accepted) {
	s.endMu.Lock()
	defer s.endMu.Unlock()
	s.onDelivery = fn
}
