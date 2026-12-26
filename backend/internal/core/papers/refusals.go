package papers

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/accesslog"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/dbfail"
	"github.com/helios57/schulkern/backend/internal/core/session"
)

const (
	// refusalWindow is how long the same refusal is not written again, so whoever hammers at a closed door does not fill the log.
	refusalWindow = time.Minute
	// maxRefusals is how many refusals are remembered; beyond it every one is written.
	maxRefusals = 10_000
	// refusalTimeout is how long writing one may take after the caller has gone.
	refusalTimeout = 10 * time.Second
)

// purposes say what somebody asked for, by the name of the call.
var purposes = map[string]string{
	"GetDocuments": purposeSeen, "OpenDocument": purposeOpened, "CheckDocument": purposeChecked, "ReturnDocument": purposeReturned, "DeleteDocument": purposeRemoved,
	"SettleDeletedDocument": purposeRestored, "CorrectDocument": purposeCorrected, "SetDocumentMark": purposeNoted,
}

type refusal struct{ user, person, purpose string }

// refusals are those of the last minute, in the memory of the process.
type refusals struct {
	mu   sync.Mutex
	last map[refusal]time.Time
}

// again says whether the refusal was written within the last minute, and remembers it otherwise.
func (r *refusals) again(x refusal, now time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	over := func(at time.Time) bool { return now.Sub(at) >= refusalWindow || now.Before(at) }
	if at, ok := r.last[x]; ok && !over(at) {
		return true
	}
	if len(r.last) >= maxRefusals {
		for k, at := range r.last {
			if over(at) {
				delete(r.last, k)
			}
		}
	}
	if len(r.last) < maxRefusals {
		if r.last == nil {
			r.last = map[refusal]time.Time{}
		}
		r.last[x] = now
	}
	return false
}

func (r *refusals) forget(x refusal) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.last, x)
}

// noted returns the answer of a call about a person, and writes a refused one down: for a child in the access log of the health tier, for a member of the team in the audit
// trail. An ID that names nobody is no access to anybody. unseen: the answer is NOT_FOUND for a document that is there (hidden).
func (s *Service) noted(ctx context.Context, p session.Principal, w who, purpose string, answer error, unseen bool) error {
	if code := status.Code(answer); code != codes.PermissionDenied && (code != codes.NotFound || !unseen) || w.id == "" {
		return answer
	}
	now := s.clock.Now()
	x := refusal{p.UserID, w.id, purpose}
	if s.refused.again(x, now) {
		return answer
	}
	// Hanging up at once leaves the refusal in the log all the same.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), refusalTimeout)
	defer cancel()
	known := false
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM `+w.side.people+` WHERE `+w.side.id()+` = $1::uuid)`, w.id).Scan(&known); err != nil || !known {
			return err
		}
		if w.side == team {
			return audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.StaffDocuments, SubjectKind: audit.KindStaff, SubjectID: w.id,
				Field: "document", After: purposeDenied})
		}
		_, err := accesslog.Append(ctx, tx, accesslog.Entry{At: now, Actor: p.UserID, Role: roles(p), Action: accesslog.Denied, Student: w.id, Fields: []string{field}, Purpose: purpose})
		return err
	})
	if err != nil {
		dbfail.Log(s.log, "papers", "logging a refusal", err)
	}
	if err != nil || !known {
		s.refused.forget(x)
	}
	return answer
}

// Denied writes down a call that was refused before the service saw it: by authz (feature.DeniedHandler) or by the pickup restriction (people.Keeper).
// Whoever asked only for the card on the page of a person asked for no document.
func (s *Service) Denied(ctx context.Context, p session.Principal, fullMethod string, req any) {
	name, ours := strings.CutPrefix(fullMethod, "/schulkern.core.v1.DocumentService/")
	about, ok := req.(owned)
	if !ours || !ok || p.UserID == "" {
		return
	}
	if card, ok := req.(interface{ GetCard() bool }); ok && card.GetCard() {
		return
	}
	if w, err := whose(about); err == nil {
		_ = s.noted(ctx, p, w, purposes[name], errDenied, false)
	}
}
