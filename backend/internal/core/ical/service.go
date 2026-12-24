package ical

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/dbfail"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	accountv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/account/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// CalendarName is the name of every calendar file (X-WR-CALNAME).
const CalendarName = "Schulkern"

// FileName is the suggested name of a downloaded calendar.
const FileName = "kalender.ics"

// ContentType is the media type of a calendar.
const ContentType = "text/calendar; charset=utf-8"

// tokenBytes is the size of the secret of a link: 256 bits, URL-safe base64 without padding (43 characters).
const tokenBytes = 32

// tokenLen is the length of the secret in a URL.
const tokenLen = 43

// Path is the path of a subscription before its file name.
const Path = "/ical/v1/"

// Service is the own calendar of a person (CalendarService) and the fetch of a subscription (internal/httpapi).
type Service struct {
	accountv1.UnimplementedCalendarServiceServer
	pool    *pgxpool.Pool
	clock   clock.Clock
	log     *slog.Logger
	sources *Sources
	// reading gives the context in which a person's calendar is read (WithReading).
	reading func(ctx context.Context, p session.Principal) (context.Context, error)
}

// WithReading sets the context in which the calendar link of a person is read: without the children a pickup restriction keeps from her
// (people.Keeper.Reading, REQ-CUST-SAFE-012), as the calendar file of the RPC is.
func (s *Service) WithReading(f func(ctx context.Context, p session.Principal) (context.Context, error)) *Service {
	s.reading = f
	return s
}

// NewService returns the service; the sources are those of the enabled features (nil: every calendar is empty).
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger, sources *Sources) *Service {
	return &Service{pool: pool, clock: c, log: log, sources: sources}
}

var errNoSession = status.Error(codes.Unauthenticated, "no session")

// day is the Zurich calendar day of an instant as UTC midnight.
func day(t time.Time) time.Time {
	z := t.In(clock.Zurich)
	return time.Date(z.Year(), z.Month(), z.Day(), 0, 0, 0, 0, time.UTC)
}

// child is a student a family calendar covers.
type child struct {
	id, first string
}

// kinds are the kinds in the order the list shows them.
var kinds = []accountv1.CalendarKind{
	accountv1.CalendarKind_CALENDAR_KIND_STUDENT, accountv1.CalendarKind_CALENDAR_KIND_FAMILY, accountv1.CalendarKind_CALENDAR_KIND_TEACHER,
}

func kindName(k accountv1.CalendarKind) string {
	switch k {
	case accountv1.CalendarKind_CALENDAR_KIND_STUDENT:
		return "STUDENT"
	case accountv1.CalendarKind_CALENDAR_KIND_FAMILY:
		return "FAMILY"
	case accountv1.CalendarKind_CALENDAR_KIND_TEACHER:
		return "TEACHER"
	}
	return ""
}

func kindOf(name string) accountv1.CalendarKind {
	for _, k := range kinds {
		if kindName(k) == name {
			return k
		}
	}
	return accountv1.CalendarKind_CALENDAR_KIND_UNSPECIFIED
}

// scope is what a person has of one kind: whether she has it, the student of a student calendar and the children of a family one.
type scope struct {
	ok       bool
	student  string
	left     bool // the student has left the school: no link shows anything (hasLeft)
	children []child
}

// scopeOf decides from the relationship facts of today which calendar of a kind the person has.
func (s *Service) scopeOf(ctx context.Context, today time.Time, userID string, roles authz.Role, kind accountv1.CalendarKind) (scope, error) {
	switch kind {
	case accountv1.CalendarKind_CALENDAR_KIND_STUDENT:
		var id string
		err := s.pool.QueryRow(ctx, `SELECT student_id::text FROM students WHERE user_id = $1::uuid`, userID).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return scope{}, nil
		}
		if err != nil {
			return scope{}, err
		}
		left, err := s.hasLeft(ctx, today, id)
		return scope{ok: err == nil, student: id, left: left}, err
	case accountv1.CalendarKind_CALENDAR_KIND_FAMILY:
		rel, err := people.Relations(ctx, s.pool, today, userID)
		if err != nil {
			return scope{}, err
		}
		// Whom a pickup restriction names gets nothing about the child from the school's pages, and no link either (REQ-CUST-SAFE-012).
		held, err := people.RestrictedFor(ctx, s.pool, people.Days{From: today}, userID)
		if err != nil {
			return scope{}, err
		}
		var ids []string
		for id := range rel.Guardian {
			if rel.SeesCalendarOf(id) && !held[id] {
				ids = append(ids, id)
			}
		}
		if len(ids) == 0 {
			return scope{}, nil
		}
		rows, err := s.pool.Query(ctx, `SELECT student_id::text, first_name FROM students WHERE student_id = ANY($1::uuid[]) ORDER BY first_name, student_id`, ids)
		if err != nil {
			return scope{}, err
		}
		kids, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (child, error) {
			var c child
			return c, r.Scan(&c.id, &c.first)
		})
		return scope{ok: len(kids) > 0, children: kids}, err
	case accountv1.CalendarKind_CALENDAR_KIND_TEACHER:
		return scope{ok: roles.Staff()}, nil // everyone who works at the school has its dates
	}
	return scope{}, nil
}

// render writes the calendar of a scope: the events of the sources as they stand now.
func (s *Service) render(ctx context.Context, now time.Time, userID string, kind accountv1.CalendarKind, sc scope) ([]byte, int, error) {
	today := day(now)
	l, err := s.localeOf(ctx, userID)
	if err != nil {
		return nil, 0, err
	}
	var events []Event
	switch kind {
	case accountv1.CalendarKind_CALENDAR_KIND_STUDENT:
		got, err := s.sources.Child(ctx, s.pool, Asked{From: today, Today: today}, sc.student, l)
		if err != nil {
			return nil, 0, err
		}
		events = got
	case accountv1.CalendarKind_CALENDAR_KIND_FAMILY:
		// An entry that is the same for several children stands there once: without a name when it is for all of them.
		shared := map[string][]string{}
		for _, c := range sc.children {
			got, err := s.sources.Child(ctx, s.pool, Asked{From: today, Today: today, Reader: userID}, c.id, l)
			if err != nil {
				return nil, 0, err
			}
			for _, e := range got {
				if e.Shared {
					if shared[e.UID] = append(shared[e.UID], c.first); len(shared[e.UID]) == 1 {
						events = append(events, e)
					}
					continue
				}
				e.Summary = c.first + ": " + e.Summary
				events = append(events, e)
			}
		}
		for i, e := range events {
			if e.Shared && len(shared[e.UID]) < len(sc.children) {
				events[i].Summary = strings.Join(shared[e.UID], ", ") + ": " + e.Summary
			}
		}
	case accountv1.CalendarKind_CALENDAR_KIND_TEACHER:
		got, err := s.sources.teacher(ctx, s.pool, today, userID)
		if err != nil {
			return nil, 0, err
		}
		events = got
	}
	sort.SliceStable(events, func(i, j int) bool {
		a, b := events[i], events[j]
		if !a.Start.Equal(b.Start) {
			return a.Start.Before(b.Start)
		}
		if a.Summary != b.Summary {
			return a.Summary < b.Summary
		}
		return a.UID < b.UID
	})
	return Write(CalendarName, events, now), len(events), nil
}

// localeOf is the language of the neutral titles: the reader's; a student without an account reads the first one.
func (s *Service) localeOf(ctx context.Context, userID string) (i18n.Locale, error) {
	var locale string
	err := s.pool.QueryRow(ctx, `SELECT coalesce((SELECT preferred_locale FROM users WHERE user_id = NULLIF($1, '')::uuid), '')`, userID).Scan(&locale)
	return i18n.Parse(locale), err
}

// internal logs a failure without detail and answers INTERNAL.
func (s *Service) internal(what string, err error) error {
	return dbfail.Internal(s.log, "ical", what, err)
}

// caller is the principal of a call that a key never makes.
func caller(ctx context.Context) (session.Principal, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return session.Principal{}, errNoSession
	}
	if p.ViaAPIKey() {
		return session.Principal{}, status.Error(codes.PermissionDenied, "browser_only")
	}
	return p, nil
}

// have is caller plus the scope of the kind in the request: INVALID_ARGUMENT "kind" for a kind that is not set, PERMISSION_DENIED
// "calendar" for one the caller does not have.
func (s *Service) have(ctx context.Context, kind accountv1.CalendarKind) (session.Principal, scope, error) {
	p, err := caller(ctx)
	if err != nil {
		return p, scope{}, err
	}
	if kindName(kind) == "" {
		return p, scope{}, status.Error(codes.InvalidArgument, "kind")
	}
	sc, err := s.scopeOf(ctx, day(s.clock.Now()), p.UserID, p.Roles, kind)
	if err != nil {
		return p, scope{}, s.internal("reading the relations", err)
	}
	if !sc.ok {
		return p, scope{}, status.Error(codes.PermissionDenied, "calendar")
	}
	return p, sc, nil
}

// feedProto is the wire form of a calendar of the caller.
func feedProto(kind accountv1.CalendarKind, sc scope, since *time.Time) *accountv1.CalendarFeed {
	out := &accountv1.CalendarFeed{Kind: kind, Active: since != nil, Left: sc.left}
	if since != nil {
		out.Since = timestamppb.New(*since)
	}
	for _, c := range sc.children {
		out.Children = append(out.Children, c.first)
	}
	return out
}

// ListCalendarFeeds lists the calendars the caller has.
func (s *Service) ListCalendarFeeds(ctx context.Context, _ *accountv1.ListCalendarFeedsRequest) (*accountv1.ListCalendarFeedsResponse, error) {
	p, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT kind, coalesce(renewed_at, created_at) FROM ical_feeds WHERE user_id = $1::uuid`, p.UserID)
	if err != nil {
		return nil, s.internal("listing the feeds", err)
	}
	since := map[string]time.Time{}
	var kind string
	var at time.Time
	if _, err := pgx.ForEachRow(rows, []any{&kind, &at}, func() error {
		since[kind] = at
		return nil
	}); err != nil {
		return nil, s.internal("listing the feeds", err)
	}
	demo, err := s.isDemo(ctx, p)
	if err != nil {
		return nil, err
	}
	out := &accountv1.ListCalendarFeedsResponse{Demo: demo}
	today := day(s.clock.Now())
	for _, k := range kinds {
		sc, err := s.scopeOf(ctx, today, p.UserID, p.Roles, k)
		if err != nil {
			return nil, s.internal("reading the relations", err)
		}
		if !sc.ok {
			continue
		}
		var when *time.Time
		if t, ok := since[kindName(k)]; ok {
			when = &t
		}
		out.Feeds = append(out.Feeds, feedProto(k, sc, when))
	}
	return out, nil
}

// ExportCalendar returns the calendar of the caller as a file.
func (s *Service) ExportCalendar(ctx context.Context, req *accountv1.ExportCalendarRequest) (*accountv1.ExportCalendarResponse, error) {
	p, sc, err := s.have(ctx, req.GetKind())
	if err != nil {
		return nil, err
	}
	data, n, err := s.render(ctx, s.clock.Now(), p.UserID, req.GetKind(), sc)
	if err != nil {
		return nil, s.internal("writing the calendar", err)
	}
	return &accountv1.ExportCalendarResponse{FileName: FileName, ContentType: ContentType, Data: data, Events: int32(n)}, nil
}

// newToken is a fresh secret of a link and its hash, the only part that is stored.
func newToken() (token string, hash []byte, err error) {
	raw := make([]byte, tokenBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", nil, err
	}
	token = base64.RawURLEncoding.EncodeToString(raw)
	return token, hashOf(token), nil
}

func hashOf(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

// isDemo tells whether the call comes from a demo visitor's session.
func (s *Service) isDemo(ctx context.Context, p session.Principal) (demo bool, err error) {
	if err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM auth_sessions WHERE session_id = NULLIF($1, '')::uuid AND method = 'DEMO')`,
		p.SessionID).Scan(&demo); err != nil {
		return false, s.internal("reading the session", err)
	}
	return demo, nil
}

// notDemo refuses a link to the session of a demo visitor (FAILED_PRECONDITION "demo"): the visitors share the persona's account, so
// one would renew the link another one uses.
func (s *Service) notDemo(ctx context.Context, p session.Principal) error {
	demo, err := s.isDemo(ctx, p)
	if err != nil {
		return err
	}
	if demo {
		return status.Error(codes.FailedPrecondition, "demo")
	}
	return nil
}

// CreateCalendarFeed creates the subscription of a kind.
func (s *Service) CreateCalendarFeed(ctx context.Context, req *accountv1.CreateCalendarFeedRequest) (*accountv1.CreateCalendarFeedResponse, error) {
	p, sc, err := s.have(ctx, req.GetKind())
	if err != nil {
		return nil, err
	}
	if err := s.notDemo(ctx, p); err != nil {
		return nil, err
	}
	token, hash, err := newToken()
	if err != nil {
		return nil, s.internal("making a secret", err)
	}
	if sc.left {
		return nil, status.Error(codes.FailedPrecondition, "left")
	}
	now := s.clock.Now()
	tag, err := s.pool.Exec(ctx, `
		INSERT INTO ical_feeds (user_id, kind, token_hash, created_at) VALUES ($1::uuid, $2, $3, $4)
		ON CONFLICT (user_id, kind) DO NOTHING`, p.UserID, kindName(req.GetKind()), hash, now)
	if err != nil {
		return nil, s.internal("creating a feed", err)
	}
	if tag.RowsAffected() == 0 {
		return nil, status.Error(codes.AlreadyExists, "feed")
	}
	return &accountv1.CreateCalendarFeedResponse{Feed: feedProto(req.GetKind(), sc, &now), Path: Path + token + ".ics"}, nil
}

// RenewCalendarFeed replaces the secret of a subscription; the old link is unknown from the commit on.
func (s *Service) RenewCalendarFeed(ctx context.Context, req *accountv1.RenewCalendarFeedRequest) (*accountv1.RenewCalendarFeedResponse, error) {
	p, sc, err := s.have(ctx, req.GetKind())
	if err != nil {
		return nil, err
	}
	if err := s.notDemo(ctx, p); err != nil {
		return nil, err
	}
	token, hash, err := newToken()
	if err != nil {
		return nil, s.internal("making a secret", err)
	}
	now := s.clock.Now()
	tag, err := s.pool.Exec(ctx, `
		UPDATE ical_feeds SET token_hash = $3, renewed_at = $4 WHERE user_id = $1::uuid AND kind = $2`,
		p.UserID, kindName(req.GetKind()), hash, now)
	if err != nil {
		return nil, s.internal("renewing a feed", err)
	}
	if tag.RowsAffected() == 0 {
		return nil, status.Error(codes.NotFound, "feed")
	}
	return &accountv1.RenewCalendarFeedResponse{Feed: feedProto(req.GetKind(), sc, &now), Path: Path + token + ".ics"}, nil
}

// Fetch answers a subscription: the file name of the URL (`<secret>.ics`) and the calendar as it stands now. found is false for a
// secret that is unknown, was renewed, or belongs to a person who no longer has the calendar, a student who left, or a locked account; the
// caller answers 404 for all of them alike.
func (s *Service) Fetch(ctx context.Context, file string) (body []byte, found bool, err error) {
	token, ok := strings.CutSuffix(file, ".ics")
	if !ok || len(token) != tokenLen || !validToken(token) {
		return nil, false, nil
	}
	var userID, studentID, kindText, state string
	var roles int32
	err = s.pool.QueryRow(ctx, `
		SELECT coalesce(f.user_id::text, ''), coalesce(f.student_id::text, ''), f.kind, coalesce(roles_at(u.user_id, u.roles, $2), 0), coalesce(u.status, '')
		FROM ical_feeds f LEFT JOIN users u USING (user_id) WHERE f.token_hash = $1`,
		hashOf(token), s.clock.Now()).Scan(&userID, &studentID, &kindText, &roles, &state)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	// A locked account's link is dead. One that is only not active yet has a link when the office made it (slice 5A.4).
	if state == "LOCKED" {
		return nil, false, nil
	}
	kind := kindOf(kindText)
	now := s.clock.Now()
	sc := scope{ok: true, student: studentID} // a student without an account
	if userID != "" {
		if s.reading != nil {
			if ctx, err = s.reading(ctx, session.Principal{UserID: userID, Roles: authz.Role(roles)}); err != nil {
				return nil, false, err
			}
		}
		sc, err = s.scopeOf(ctx, day(now), userID, authz.Role(roles), kind)
	} else {
		sc.left, err = s.hasLeft(ctx, day(now), studentID)
	}
	if err != nil || !sc.ok || sc.left {
		return nil, false, err
	}
	data, _, err := s.render(ctx, now, userID, kind, sc)
	if err != nil {
		return nil, false, err
	}
	return data, true, nil
}

// lastSchoolDay is today, or between two school years the last day of the one that is over. Whoever was enrolled then has not
// left: in the summer nobody is enrolled, and an empty calendar is the right answer to a phone that asks for hers.
func lastSchoolDay(ctx context.Context, db people.Querier, today time.Time) (d time.Time, err error) {
	err = db.QueryRow(ctx, `
		SELECT coalesce((SELECT max(upper(period)) - 1 FROM academic_years
		                 WHERE upper(period) <= $1::date AND NOT EXISTS (SELECT 1 FROM academic_years WHERE period @> $1::date)), $1::date)`,
		today.Format(time.DateOnly)).Scan(&d)
	return d, err
}

// hasLeft reports whether a student has left the school: no enrolment on the last school day and none to come.
func (s *Service) hasLeft(ctx context.Context, today time.Time, student string) (left bool, err error) {
	from, err := lastSchoolDay(ctx, s.pool, today)
	if err != nil {
		return false, err
	}
	err = s.pool.QueryRow(ctx, `
		SELECT NOT EXISTS (SELECT 1 FROM student_enrollments WHERE student_id = $1::uuid AND NOT active_period << daterange($2::date, NULL))`,
		student, from.Format(time.DateOnly)).Scan(&left)
	return left, err
}

// validToken reports whether the text has the alphabet of a secret, so a made-up path never reaches the database.
func validToken(t string) bool {
	for i := 0; i < len(t); i++ {
		c := t[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}
