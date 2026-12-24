package events

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/session"
	eventsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/events/v1"
)

const (
	// Heartbeat is the pause between two empty batches on a quiet stream: wsgrpc ends a stream
	// that is silent for its IdleTimeout (5 min), and the client re-issues a stream only on
	// UNAVAILABLE (REALTIME-AND-TRANSPORT §2.6).
	Heartbeat = 60 * time.Second
	// MaxReplay is how many missed events a resuming client gets; beyond that it reloads
	// (REQ-TECH-RPC-005).
	MaxReplay = 500
	// maxBatch is the most events one batch carries.
	maxBatch = 64
)

// Service implements EventService.
type Service struct {
	eventsv1.UnimplementedEventServiceServer
	pool *pgxpool.Pool
	hub  *Hub
	// clock gives the day of the grid scopes (WithClock); without one a stream has none.
	clock clock.Clock
	// Heartbeat is the pause between two empty batches; Heartbeat by default.
	Heartbeat time.Duration
	// sources add the grids a feature shows to a family besides her own (AddGridSource); set at start, read only after.
	sources []GridSource
	// alive is told on every heartbeat who still has a stream (WithAlive).
	alive func(ctx context.Context, p session.Principal)
	// keptFrom tells who is kept from an account, keeping the events after which it is asked again (WithKept).
	keptFrom func(ctx context.Context, userID string) ([]string, error)
	keeping  []string
}

// GridYear is a time grid in a school year: the scope grid:<grid>:<year> of a stream.
type GridYear struct{ GridID, YearID string }

// GridSource lists the further grids that the students of a user see, besides the grid of their class and level: the
// grids a feature unlocks for a student (slice 2D.13; REALTIME-AND-TRANSPORT §2). today is the Europe/Zurich day
// (YYYY-MM-DD); the user is a student or a guardian, and a guardian counts only through links with custody or academic
// view that are not information only. A source that cannot tell returns an error, and the stream then misses those grids.
type GridSource func(ctx context.Context, pool *pgxpool.Pool, userID, today string) ([]GridYear, error)

// AddGridSource registers a feature's grids; it is called at start, before the first stream.
func (s *Service) AddGridSource(f GridSource) { s.sources = append(s.sources, f) }

// WithClock sets the clock whose day picks the time grids of the families' streams (slice 2D.10).
func (s *Service) WithClock(c clock.Clock) *Service {
	s.clock = c
	return s
}

// WithAlive sets what runs on every heartbeat of a stream: a paired device is in use, and a session on a shared tablet that nobody uses ends.
func (s *Service) WithAlive(f func(ctx context.Context, p session.Principal)) *Service {
	s.alive = f
	return s
}

// WithKept sets who is kept from an account by a pickup restriction (REQ-CUST-SAFE-012): the IDs of the children, of their other guardians and of
// the accounts of both. An event that holds one of them does not reach her stream. again are the types of the events that go to an account of its
// own when that may have changed; they come before every other event of the change.
func (s *Service) WithKept(f func(ctx context.Context, userID string) ([]string, error), again ...string) *Service {
	s.keptFrom, s.keeping = f, again
	return s
}

// keptOf reads who is kept from the person of a stream.
func (s *Service) keptOf(ctx context.Context, p session.Principal) ([]string, error) {
	if s.keptFrom == nil || p.UserID == "" { // a shared tablet is no person
		return nil, nil
	}
	ids, err := s.keptFrom(ctx, p.UserID)
	if err != nil {
		// Better no stream than one that tells: the client subscribes again.
		return nil, status.Error(codes.Unavailable, "subscribe again")
	}
	slices.Sort(ids)
	return ids, nil
}

// asksAgain reports whether who is kept from her is read again before these events go out: always while a restriction names her (another guardian of
// the child may be new), and after an event that says it changed. The stream carries the events in the order of their commits, so whatever is
// written after a restriction comes after that event, and the read finds the restriction.
func (s *Service) asksAgain(p session.Principal, kept []string, got []Event) bool {
	return len(kept) > 0 || slices.ContainsFunc(got, func(e Event) bool { return s.mayKeep(p, e.Type, e.Scopes) })
}

// mayKeep reports whether an event says that who is kept from the person of the stream may have changed. All her open pages load again then, whatever
// the stream knows: it may have opened after the restriction and before its event, and her pages are older than both.
func (s *Service) mayKeep(p session.Principal, eventType string, scopes []string) bool {
	return slices.Contains(s.keeping, eventType) && slices.Contains(scopes, UserScope(p.UserID))
}

// withheld reports whether an event stays away from a person's stream: it holds the ID of somebody kept from her. What is written to her own
// scope is meant for her (her rights changed).
func withheld(p session.Principal, kept, scopes []string, entityID string, payload []byte) bool {
	if slices.Contains(scopes, UserScope(p.UserID)) || slices.Contains(scopes, SessionScope(p.SessionID)) {
		return false
	}
	return slices.ContainsFunc(kept, func(id string) bool { return id == entityID || bytes.Contains(payload, []byte(id)) })
}

// NewService returns the service.
func NewService(pool *pgxpool.Pool, hub *Hub) *Service {
	return &Service{pool: pool, hub: hub, Heartbeat: Heartbeat}
}

// Scopes are the scopes a principal's stream receives, decided by the server: the person's own
// data, its session's own data, what goes to the whole school, and for the office (secretary and
// school admin) the changes to the people of the school (slice 1A.1), and for a teacher the plans of
// every student (scope teachers, slice 2D.9: every teacher and the school admin read them, ADR-27), for the kitchen and
// the school admin the meal count, for the care staff the lists of the children (slice 9B.7), for finance what it keeps (slice 3A.1). Relationship scopes arrive
// with their slices.
func Scopes(p session.Principal) []string {
	if p.Device != "" {
		// A paired device: its own appearance, what goes to the whole school, and what fills its view.
		scopes := []string{SessionScope(p.SessionID), ScopeSchool}
		if p.Device == "kitchen" {
			scopes = append(scopes, ScopeKitchen)
		}
		return scopes
	}
	scopes := []string{UserScope(p.UserID), SessionScope(p.SessionID), ScopeSchool}
	if p.Roles&authz.Office != 0 {
		scopes = append(scopes, ScopeOffice)
	}
	if p.Roles.Has(authz.RoleTeacher) || p.Roles.Has(authz.RoleSchoolAdmin) {
		scopes = append(scopes, ScopeTeachers)
	}
	if p.Roles.Has(authz.RoleKitchenStaff) || p.Roles.Has(authz.RoleSchoolAdmin) {
		scopes = append(scopes, ScopeKitchen)
	}
	if p.Roles.Has(authz.RoleCareStaff) {
		scopes = append(scopes, ScopeCare)
	}
	if p.Roles.Has(authz.RoleFinanceAdmin) {
		scopes = append(scopes, ScopeFinance)
	}
	return scopes
}

// ScopesOf is Scopes and, for a student and for every guardian with custody or academic view (not info-only, REALTIME §2), the scope of the time grid of
// each school year in which a student of hers has a running or coming enrolment (slice 2D.10: the live events
// of an offering reach the families of the students that see its grid). A database that cannot tell leaves
// them out: the stream then misses those events, and its client reloads at the next subscribe.
func (s *Service) ScopesOf(ctx context.Context, p session.Principal) []string {
	scopes := Scopes(p)
	if s.clock == nil || p.Device != "" {
		return scopes
	}
	today := s.clock.Now().In(clock.Zurich).Format(time.DateOnly)
	rows, err := s.pool.Query(ctx, `
		WITH kids AS (
		    SELECT student_id FROM students WHERE user_id = $1::uuid
		    UNION SELECT sg.student_id FROM guardians g JOIN student_guardians sg ON sg.guardian_id = g.guardian_id
		          WHERE g.user_id = $1::uuid AND sg.valid_period @> $2::date AND (sg.custody OR sg.academic_view) AND NOT sg.info_only)
		SELECT DISTINCT student_grid_id(k.student_id, greatest($2::date, lower(se.active_period)))::text, c.academic_year_id::text
		FROM kids k JOIN student_enrollments se ON se.student_id = k.student_id AND (upper_inf(se.active_period) OR upper(se.active_period) > $2::date)
		JOIN classes c ON c.class_id = se.class_id`, p.UserID, today)
	if err != nil {
		return scopes
	}
	type pair struct{ grid, year string }
	pairs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (pair, error) {
		var x pair
		return x, r.Scan(&x.grid, &x.year)
	})
	if err != nil {
		return scopes
	}
	for _, x := range pairs {
		scopes = append(scopes, GridScope(x.grid, x.year))
	}
	for _, source := range s.sources {
		more, err := source(ctx, s.pool, p.UserID, today)
		if err != nil {
			continue
		}
		for _, g := range more {
			if scope := GridScope(g.GridID, g.YearID); !slices.Contains(scopes, scope) {
				scopes = append(scopes, scope)
			}
		}
	}
	return scopes
}

// FactsChanged is AuthzFactsChanged{user_ids} (REALTIME-AND-TRANSPORT §3), called after a change of
// roles or of a guardian's link or rights committed: the streams of these accounts get the scopes
// their sessions have now (read from the database); a stream whose session ended or lost a scope
// ends. It returns how many streams ended.
func (s *Service) FactsChanged(ctx context.Context, userIDs []string) int {
	return s.hub.Revise(userIDs, func(o Owner) ([]string, bool) {
		var roles int32
		var now *time.Time // without a clock no day is over
		if s.clock != nil {
			at := s.clock.Now()
			now = &at
		}
		err := s.pool.QueryRow(ctx, `
			SELECT roles_at(u.user_id, u.roles, $3::timestamptz) FROM auth_sessions a JOIN users u USING (user_id)
			WHERE a.session_id = $1::uuid AND a.user_id = $2::uuid AND u.status = 'ACTIVE'`, o.SessionID, o.UserID, now).Scan(&roles)
		if err != nil {
			// No session any more, or the database cannot tell: the stream ends, and its client
			// subscribes again if it still may.
			return nil, false
		}
		return s.ScopesOf(ctx, session.Principal{UserID: o.UserID, SessionID: o.SessionID, Roles: authz.Role(roles)}), true
	})
}

// Subscribe registers with the hub first, then replays what the client missed up to the head of
// that moment, then forwards live events; so no event falls between the replay and the live part.
func (s *Service) Subscribe(req *eventsv1.SubscribeRequest, stream grpc.ServerStreamingServer[eventsv1.SubscribeResponse]) error {
	ctx := stream.Context()
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return status.Error(codes.Unauthenticated, "no session")
	}
	scopes := s.ScopesOf(ctx, p)
	sub, head := s.hub.SubscribeAs(Owner{UserID: p.UserID, SessionID: p.SessionID}, scopes)
	defer s.hub.Unsubscribe(sub)
	kept, err := s.keptOf(ctx, p)
	if err != nil {
		return err
	}

	first := &eventsv1.SubscribeResponse{Head: head}
	last := req.GetLastSeenPubSeq()
	switch {
	case last > head || last < 0:
		// The client knows more than the server (a restored database, the nightly reset): reload.
		first.SnapshotRequired = &eventsv1.SnapshotRequired{}
	case last > 0 && last < head:
		missed, reload, err := s.replay(ctx, p, kept, last, head, scopes)
		if err != nil {
			return status.Error(codes.Unavailable, "replay failed")
		}
		if reload {
			first.SnapshotRequired = &eventsv1.SnapshotRequired{}
		} else {
			first.Events = missed
		}
	}
	if err := stream.Send(first); err != nil {
		return err
	}
	sent := head

	ctx, cancel := context.WithCancel(ctx)
	beats := make(chan struct{})
	beating := make(chan struct{})
	go func() {
		defer close(beating)
		for clock.Wait(ctx, s.Heartbeat) == nil {
			select {
			case beats <- struct{}{}:
			case <-ctx.Done():
				return
			}
		}
	}()
	defer func() {
		cancel()
		<-beating
	}()

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-beats:
			if s.alive != nil {
				s.alive(ctx, p)
			}
			if err := stream.Send(&eventsv1.SubscribeResponse{Head: sent}); err != nil {
				return err
			}
		case got, open := <-sub.Events():
			if !open {
				if s.hub.Revoked(sub) {
					// The rights changed (Revise): the client subscribes again with the scopes it has now.
					return status.Error(codes.Unavailable, "the rights changed; subscribe again")
				}
				return status.Error(codes.ResourceExhausted, "the stream fell behind; resume")
			}
			// One slot holds what one stamping published for this stream; it goes out in messages of
			// at most maxBatch events.
			if s.asksAgain(p, kept, got) {
				now, err := s.keptOf(ctx, p)
				if err != nil {
					return err
				}
				if !slices.Equal(now, kept) || slices.ContainsFunc(got, func(e Event) bool { return e.Seq > sent && s.mayKeep(p, e.Type, e.Scopes) }) {
					// Her open pages may show a child who is kept from her now, or miss one who is not any more: all of them load again.
					kept, sent = now, max(sent, got[len(got)-1].Seq)
					if err := stream.Send(&eventsv1.SubscribeResponse{Head: sent, SnapshotRequired: &eventsv1.SnapshotRequired{}}); err != nil {
						return err
					}
					continue
				}
			}
			batch := &eventsv1.SubscribeResponse{}
			for _, e := range got {
				if e.Seq <= sent {
					continue
				}
				sent = e.Seq
				if withheld(p, kept, e.Scopes, e.EntityID, e.Payload) {
					continue
				}
				batch.Events = append(batch.Events, wire(e))
				if len(batch.Events) == maxBatch {
					batch.Head = sent
					if err := stream.Send(batch); err != nil {
						return err
					}
					batch = &eventsv1.SubscribeResponse{}
				}
			}
			if len(batch.Events) == 0 {
				continue
			}
			batch.Head = sent
			if err := stream.Send(batch); err != nil {
				return err
			}
		}
	}
}

// replay reads the events after last up to head that the scopes may see; reload tells that her pages load again instead:
// there are over MaxReplay, or one of them says that who is kept from her may have changed.
func (s *Service) replay(ctx context.Context, p session.Principal, kept []string, last, head int64, scopes []string) (missed []*eventsv1.Event, reload bool, err error) {
	rows, err := s.pool.Query(ctx, `
		SELECT published_seq, type, entity_id::text, row_version, payload, scopes
		FROM domain_events
		WHERE published_seq > $1 AND published_seq <= $2 AND scopes && $3::text[]
		ORDER BY published_seq
		LIMIT $4`, last, head, scopes, MaxReplay+1)
	if err != nil {
		return nil, false, fmt.Errorf("events: replay: %w", err)
	}
	var x Event
	read := 0
	_, err = pgx.ForEachRow(rows, []any{&x.Seq, &x.Type, &x.EntityID, &x.RowVersion, &x.Payload, &x.Scopes}, func() error {
		reload = reload || s.mayKeep(p, x.Type, x.Scopes)
		if read++; !withheld(p, kept, x.Scopes, x.EntityID, x.Payload) {
			missed = append(missed, wire(x))
		}
		return nil
	})
	return missed, reload || read > MaxReplay, err
}

func wire(e Event) *eventsv1.Event {
	return &eventsv1.Event{PublishedSeq: e.Seq, Type: e.Type, EntityId: e.EntityID, RowVersion: e.RowVersion, Payload: e.Payload}
}
