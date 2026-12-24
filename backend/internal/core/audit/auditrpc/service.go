// Package auditrpc serves schulkern.core.v1.GovernanceService (slice 1B.3; REQ-CUST-GOV-015,
// REQ-TECH-DB-010; UJ-17.S25, E12): the school admin and the DPO read the administrative audit
// trail with filters, a page at a time; the CSV export reads every page of the same filters. The
// service only reads: no RPC changes or deletes an entry.
package auditrpc

import (
	"context"
	"encoding/base64"
	"log/slog"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/dbfail"
	"github.com/helios57/schulkern/backend/internal/core/session"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

const (
	// MaxPage is the most entries of one page.
	MaxPage = 50
	// MaxPageBytes bounds the entries of one page, well below the frame limit of 256 KiB: an entry
	// of the weekly grid carries the grid before and after.
	MaxPageBytes = 192 << 10
	// maxActions bounds the action filter (the UI sends one group of a few).
	maxActions = 32
)

// Service implements GovernanceService.
type Service struct {
	corev1.UnimplementedGovernanceServiceServer
	pool *pgxpool.Pool
	log  *slog.Logger
	// keys and clock serve the keys of the school (slice 1D.20, WithKeys).
	keys  *auth.Service
	clock clock.Clock
}

// NewService returns the service.
func NewService(pool *pgxpool.Pool, log *slog.Logger) *Service {
	return &Service{pool: pool, log: log}
}

// ListAuditEntries returns a page of the trail and the number of entries the filters match.
func (s *Service) ListAuditEntries(ctx context.Context, req *corev1.ListAuditEntriesRequest) (*corev1.ListAuditEntriesResponse, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "no session")
	}
	f, err := filterOf(req)
	if err != nil {
		return nil, err
	}
	f.Reader = p.UserID
	limit := int(req.GetLimit())
	if limit <= 0 || limit > MaxPage {
		limit = MaxPage
	}
	var rows []audit.Row
	var total int
	var actors []audit.Actor
	// One read-only snapshot: the count matches the page.
	err = pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		var err error
		// One more than the page: whether another page follows.
		if rows, total, err = audit.List(ctx, tx, f, limit+1); err != nil {
			return err
		}
		if f.After == nil {
			actors, err = audit.Actors(ctx, tx)
		}
		return err
	})
	if err != nil {
		return nil, dbfail.Internal(s.log, "audit", "listing the trail", err)
	}
	out := &corev1.ListAuditEntriesResponse{Total: int32(total)}
	size := 0
	for i, r := range rows {
		e := Entry(r)
		size += proto.Size(e)
		if i == limit || (i > 0 && size > MaxPageBytes) {
			out.NextPageToken = token(rows[i-1])
			break
		}
		out.Entries = append(out.Entries, e)
	}
	for _, a := range actors {
		out.Actors = append(out.Actors, &corev1.AuditActor{UserId: a.UserID, Name: a.Name})
	}
	return out, nil
}

// Entry is a row as the wire carries it (also the dashboard's newest entries).
func Entry(r audit.Row) *corev1.AuditEntry {
	return &corev1.AuditEntry{
		Id: r.ID, At: timestamppb.New(r.At), ActorName: r.ActorName, ActorRoles: session.Roles(r.ActorRoles),
		Action: string(r.Action), SubjectKind: kindProto(r.SubjectKind), SubjectName: r.SubjectName, RelatedName: r.RelatedName,
		Field: r.Field, Before: r.Before, After: r.After, Reason: r.Reason, Override: r.Override, ViaApiKey: r.ViaAPIKey,
	}
}

// kindProto maps a subject's kind; the school's settings have none on the wire.
func kindProto(k audit.Kind) corev1.PersonKind {
	return corev1.PersonKind(corev1.PersonKind_value["PERSON_KIND_"+string(k)])
}

// filterOf checks a request and returns its filter.
func filterOf(req *corev1.ListAuditEntriesRequest) (audit.Filter, error) {
	var f audit.Filter
	if d := req.GetFrom(); d != nil {
		from, ok := day(d)
		if !ok {
			return f, status.Error(codes.InvalidArgument, "from")
		}
		f.From = from
	}
	if d := req.GetTo(); d != nil {
		to, ok := day(d)
		if !ok {
			return f, status.Error(codes.InvalidArgument, "to")
		}
		// The whole last day: up to midnight of the next one, in Zurich.
		f.To = to.AddDate(0, 0, 1)
	}
	if id := req.GetActorUserId(); id != "" {
		if _, err := uuid.Parse(id); err != nil {
			return f, status.Error(codes.InvalidArgument, "actor_user_id")
		}
		f.ActorUserID = id
	}
	if len(req.GetActions()) > maxActions {
		return f, status.Error(codes.InvalidArgument, "actions")
	}
	for _, a := range req.GetActions() {
		if a == "" || len(a) > 64 {
			return f, status.Error(codes.InvalidArgument, "actions")
		}
		f.Actions = append(f.Actions, audit.Action(a))
	}
	f.OverridesOnly = req.GetOverridesOnly()
	if t := req.GetPageToken(); t != "" {
		c, ok := cursor(t)
		if !ok {
			return f, status.Error(codes.InvalidArgument, "page_token")
		}
		f.After = &c
	}
	return f, nil
}

// day is the start of a calendar day in Zurich; ok is false for a date that does not exist.
func day(d *commonv1.LocalDate) (time.Time, bool) {
	t := time.Date(int(d.GetYear()), time.Month(d.GetMonth()), int(d.GetDay()), 0, 0, 0, 0, clock.Zurich)
	if d.GetYear() < 1 || d.GetYear() > 9999 || t.Year() != int(d.GetYear()) || t.Month() != time.Month(d.GetMonth()) || t.Day() != int(d.GetDay()) {
		return time.Time{}, false
	}
	return t, true
}

// token is the opaque position after a row: its instant and its ID.
func token(r audit.Row) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strconv.FormatInt(r.At.UnixMicro(), 10) + "." + r.ID))
}

func cursor(t string) (audit.Cursor, bool) {
	raw, err := base64.RawURLEncoding.DecodeString(t)
	if err != nil {
		return audit.Cursor{}, false
	}
	at, id, ok := strings.Cut(string(raw), ".")
	micros, err := strconv.ParseInt(at, 10, 64)
	if !ok || err != nil {
		return audit.Cursor{}, false
	}
	if _, err := uuid.Parse(id); err != nil {
		return audit.Cursor{}, false
	}
	return audit.Cursor{At: time.UnixMicro(micros), ID: id}, true
}
