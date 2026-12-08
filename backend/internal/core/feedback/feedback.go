// Package feedback is feedback on a test build (REQ-TECH-QA-011, ADR-25): testers send notes with an
// optional image from every page (FeedbackService), see their own items live, and an AI session
// fetches the open items and closes each with the commit that settled it (GET /feedback/export,
// POST /feedback/{id}/close, and the same through `schulkern feedback`). Feedback exists only where
// SCHULKERN_ENV is not production; the switch is in internal/app.
package feedback

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/core/blob"
	"github.com/helios57/schulkern/backend/internal/core/events"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

const (
	// MaxImageBytes is the largest image an item takes; the browser scales a photo down to it.
	// The whole request must fit into one NgGoRPC frame (256 KiB).
	MaxImageBytes = 200 << 10
	// MaxNote is the longest note, in characters.
	MaxNote = 4000

	// DemoLimit, UserLimit and LimitWindow: at most this many items per DEMO session, and per
	// account otherwise, within the window (a flood would fill the blob volume).
	DemoLimit   = 5
	UserLimit   = 30
	LimitWindow = time.Hour
	// DemoInstanceLimit is the most items all demo visitors together send within the window: every
	// demo sign-in is a new session, so the per-session limit alone does not bound a script.
	DemoInstanceLimit = 50
	// DemoRetention is how long demo-reset keeps a demo visitor's item.
	DemoRetention = 7 * 24 * time.Hour
)

// EventType is the type of the live event of an item: its payload is a FeedbackItem.
var EventType = string((&corev1.FeedbackItem{}).ProtoReflect().Descriptor().FullName())

var (
	// ErrNotFound means there is no item with that number.
	ErrNotFound = errors.New("feedback: no such item")
	// ErrBadRef means the commit reference is not 7 to 40 hex digits.
	ErrBadRef = errors.New("feedback: the reference must be a commit SHA (7 to 40 hex digits)")
	// ErrInvalid means a field of a new item is not acceptable; the message names which.
	ErrInvalid = errors.New("feedback: invalid")
)

var refPattern = regexp.MustCompile(`^[0-9a-f]{7,40}$`)

// imageTypes are the images an item takes, by their sniffed content type.
var imageTypes = map[string]bool{"image/png": true, "image/jpeg": true, "image/webp": true}

var locales = map[string]bool{"de-CH": true, "fr-CH": true, "it-CH": true, "en": true}

// Item is one stored item.
type Item struct {
	ID         string
	Number     int64
	UserID     string
	Note       string
	Route      string
	Build      string
	Locale     string
	Viewport   string
	ImageSHA   string // "" without an image
	ImageType  string
	CreatedAt  time.Time
	ClosedAt   *time.Time
	ClosedRef  string
	RowVersion int64
	// FromDemo marks an item of an anonymous demo visitor (a DEMO session): untrusted input.
	FromDemo bool
	// DemoSession is the DEMO session that sent it ("" otherwise).
	DemoSession string
}

// Open reports whether the item is not closed yet.
func (it Item) Open() bool { return it.ClosedAt == nil }

// Proto is the item as its sender sees it, and the payload of its event.
func (it Item) Proto() *corev1.FeedbackItem {
	out := &corev1.FeedbackItem{
		Id: it.ID, Number: it.Number, Note: it.Note, Route: it.Route, Build: it.Build, Locale: it.Locale,
		Viewport: it.Viewport, HasImage: it.ImageSHA != "", CreatedAt: timestamppb.New(it.CreatedAt),
		Status: corev1.FeedbackStatus_FEEDBACK_STATUS_OPEN, RowVersion: it.RowVersion,
	}
	if it.ClosedAt != nil {
		out.Status = corev1.FeedbackStatus_FEEDBACK_STATUS_CLOSED
		out.ClosedRef = it.ClosedRef
		out.ClosedAt = timestamppb.New(*it.ClosedAt)
	}
	return out
}

const columns = `feedback_id::text, number, user_id::text, note, route, build, locale, viewport,
	coalesce(image_sha256, ''), coalesce(image_type, ''), created_at, closed_at, coalesce(closed_ref, ''), row_version,
	from_demo, coalesce(demo_session_id::text, '')`

func scanItem(row pgx.CollectableRow) (Item, error) {
	var it Item
	err := row.Scan(&it.ID, &it.Number, &it.UserID, &it.Note, &it.Route, &it.Build, &it.Locale, &it.Viewport,
		&it.ImageSHA, &it.ImageType, &it.CreatedAt, &it.ClosedAt, &it.ClosedRef, &it.RowVersion, &it.FromDemo, &it.DemoSession)
	return it, err
}

// Draft is a new item before it is stored.
type Draft struct {
	UserID string
	// DemoSession is the sender's DEMO session; "" for a tester's or a staff member's session.
	DemoSession string
	Note        string
	Route       string
	Build       string
	Locale      string
	Viewport    string
	Image       []byte // nil without an image
}

// check normalises the draft and returns the content type of its image ("" without one).
func (d *Draft) check() (string, error) {
	d.Note = strings.TrimSpace(d.Note)
	switch {
	case d.Note == "":
		return "", fmt.Errorf("%w: the note is empty", ErrInvalid)
	case utf8.RuneCountInString(d.Note) > MaxNote:
		return "", fmt.Errorf("%w: the note is longer than %d characters", ErrInvalid, MaxNote)
	case !strings.HasPrefix(d.Route, "/") || len(d.Route) > 500:
		return "", fmt.Errorf("%w: the route must be a path", ErrInvalid)
	case !locales[d.Locale]:
		return "", fmt.Errorf("%w: unknown locale", ErrInvalid)
	case len(d.Viewport) > 32:
		return "", fmt.Errorf("%w: the viewport is too long", ErrInvalid)
	}
	if len(d.Image) == 0 {
		d.Image = nil
		return "", nil
	}
	if len(d.Image) > MaxImageBytes {
		return "", fmt.Errorf("%w: the image is larger than %d KiB", ErrInvalid, MaxImageBytes>>10)
	}
	kind := http.DetectContentType(d.Image)
	if !imageTypes[kind] {
		return "", fmt.Errorf("%w: the image must be PNG, JPEG or WebP", ErrInvalid)
	}
	return kind, nil
}

// Store keeps items; its writes append the item's event in the same transaction.
type Store struct {
	pool *pgxpool.Pool
}

// NewStore returns the store.
func NewStore(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

// event is the live event of an item, for its sender only: a demo visitor's goes to her session,
// not to everyone on the shared persona.
func event(it Item) (events.New, error) {
	payload, err := proto.Marshal(it.Proto())
	if err != nil {
		return events.New{}, err
	}
	scope := events.UserScope(it.UserID)
	if it.DemoSession != "" {
		scope = events.SessionScope(it.DemoSession)
	}
	return events.New{
		Scopes: []string{scope}, Type: EventType, EntityID: it.ID,
		RowVersion: it.RowVersion, Payload: payload,
	}, nil
}

var (
	// errLimit means the sender, or all demo visitors together, reached the limit of the window.
	errLimit = errors.New("feedback: the limit of the window is reached")
	// errImage marks a failure of the blob store while an item is stored.
	errImage = errors.New("feedback: the image")
)

// The advisory locks of the limits and the blob store. A limit is counted and the item inserted
// under the sender's lock (her DEMO session, else her account), a demo visitor's also under the
// instance's demo lock, always in that order. A new image is written under the blob lock in shared
// mode; RemoveImages holds it exclusively while it checks and deletes.
const (
	lockKey      = `SELECT pg_advisory_xact_lock(hashtext('feedback:' || $1::text))`
	demoKey      = "demo-instance"
	blobLockRead = `SELECT pg_advisory_xact_lock_shared(hashtext('feedback:blobs'))`
	blobLock     = `SELECT pg_advisory_xact_lock(hashtext('feedback:blobs'))`
)

// insert stores a checked draft in one transaction: it takes the locks of the limits, counts the
// items of the window, writes the image (if any) into the blob store, inserts the item and appends
// its event. Over a limit it returns errLimit and writes nothing; a full volume is blob.ErrFull.
func (s *Store) insert(ctx context.Context, now time.Time, d Draft, imageType string, blobs *blob.Store) (Item, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Item{}, fmt.Errorf("feedback: %w", err)
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	if err := withinLimits(ctx, tx, d, now.Add(-LimitWindow)); err != nil {
		return Item{}, err
	}
	var sha, kind, demo *string
	if d.Image != nil {
		if _, err := tx.Exec(ctx, blobLockRead); err != nil {
			return Item{}, fmt.Errorf("feedback: %w", err)
		}
		key, err := blobs.Put(d.Image)
		if err != nil {
			return Item{}, fmt.Errorf("%w: %w", errImage, err)
		}
		sha, kind = &key, &imageType
	}
	if d.DemoSession != "" {
		demo = &d.DemoSession
	}
	it, err := writeIn(ctx, tx, now, `
		INSERT INTO feedback_items (user_id, note, route, build, locale, viewport, image_sha256, image_type, created_at,
		                            from_demo, demo_session_id)
		VALUES ($1::uuid, $2, $3, $4, $5, $6, $7, $8, $9, $10::uuid IS NOT NULL, $10::uuid)
		RETURNING `+columns,
		d.UserID, d.Note, d.Route, d.Build, d.Locale, d.Viewport, sha, kind, now, demo)
	if err != nil {
		return Item{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Item{}, fmt.Errorf("feedback: %w", err)
	}
	return it, nil
}

// withinLimits locks and counts the items sent since the instant: by the DEMO session and by all
// demo visitors when the draft is a demo visitor's, else by the account.
func withinLimits(ctx context.Context, tx pgx.Tx, d Draft, since time.Time) error {
	type check struct {
		key   string
		limit int
		count string
		args  []any
	}
	checks := []check{{d.UserID, UserLimit, `SELECT count(*) FROM feedback_items WHERE user_id = $1::uuid AND created_at > $2`, []any{d.UserID, since}}}
	if d.DemoSession != "" {
		checks = []check{
			{d.DemoSession, DemoLimit, `SELECT count(*) FROM feedback_items WHERE demo_session_id = $1::uuid AND created_at > $2`, []any{d.DemoSession, since}},
			{demoKey, DemoInstanceLimit, `SELECT count(*) FROM feedback_items WHERE from_demo AND created_at > $1`, []any{since}},
		}
	}
	for _, c := range checks {
		if _, err := tx.Exec(ctx, lockKey, c.key); err != nil {
			return fmt.Errorf("feedback: %w", err)
		}
		var n int
		if err := tx.QueryRow(ctx, c.count, c.args...).Scan(&n); err != nil {
			return fmt.Errorf("feedback: %w", err)
		}
		if n >= c.limit {
			return errLimit
		}
	}
	return nil
}

// demoSession returns the session's ID when it is a DEMO session (an anonymous demo visitor),
// else "". A session ID is a UUID; anything else is no DEMO session.
func (s *Store) demoSession(ctx context.Context, sessionID string) (string, error) {
	if !uuidPattern.MatchString(sessionID) {
		return "", nil
	}
	var demo bool
	err := s.pool.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM auth_sessions WHERE session_id = $1::uuid AND method = 'DEMO')`, sessionID).Scan(&demo)
	if err != nil || !demo {
		return "", err
	}
	return sessionID, nil
}

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// DeleteOldDemoItems deletes the demo visitors' items sent before the instant (demo-reset) and
// returns the SHA-256 of their images, each once. The files stay until RemoveImages, after the
// transaction has committed, deletes those that no item refers to any more.
func DeleteOldDemoItems(ctx context.Context, tx pgx.Tx, before time.Time) (int64, []string, error) {
	rows, err := tx.Query(ctx, `DELETE FROM feedback_items WHERE from_demo AND created_at < $1 RETURNING coalesce(image_sha256, '')`, before)
	if err != nil {
		return 0, nil, fmt.Errorf("feedback: %w", err)
	}
	shas, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return 0, nil, fmt.Errorf("feedback: %w", err)
	}
	var images []string
	for _, sha := range shas {
		if sha != "" && !slices.Contains(images, sha) {
			images = append(images, sha)
		}
	}
	return int64(len(shas)), images, nil
}

// Beginner starts a transaction: a *pgx.Conn or a *pgxpool.Pool.
type Beginner interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

// RemoveImages deletes the image files among shas that no feedback item refers to (feedback items
// are the blob store's only users). It holds the blob lock exclusively, so no Send writes one of
// them and refers to it meanwhile; it returns how many files it removed.
func RemoveImages(ctx context.Context, db Beginner, blobs *blob.Store, shas []string) (int, error) {
	if len(shas) == 0 {
		return 0, nil
	}
	removed := 0
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, blobLock); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `
			SELECT sha FROM unnest($1::text[]) AS sha
			WHERE NOT EXISTS (SELECT 1 FROM feedback_items WHERE image_sha256 = sha)`, shas)
		if err != nil {
			return err
		}
		unused, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		for _, sha := range unused {
			if err := blobs.Remove(sha); err != nil {
				return err
			}
			removed++
		}
		return nil
	})
	if err != nil {
		return removed, fmt.Errorf("feedback: removing images: %w", err)
	}
	return removed, nil
}

// write runs one statement that returns an item and appends its event, in one transaction.
func (s *Store) write(ctx context.Context, now time.Time, sql string, args ...any) (Item, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Item{}, fmt.Errorf("feedback: %w", err)
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	it, err := writeIn(ctx, tx, now, sql, args...)
	if err != nil {
		return Item{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Item{}, fmt.Errorf("feedback: %w", err)
	}
	return it, nil
}

// writeIn runs one statement that returns an item and appends its event, inside tx.
func writeIn(ctx context.Context, tx pgx.Tx, now time.Time, sql string, args ...any) (Item, error) {
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return Item{}, fmt.Errorf("feedback: %w", err)
	}
	it, err := pgx.CollectExactlyOneRow(rows, scanItem)
	if errors.Is(err, pgx.ErrNoRows) {
		return Item{}, ErrNotFound
	}
	if err != nil {
		return Item{}, fmt.Errorf("feedback: %w", err)
	}
	e, err := event(it)
	if err != nil {
		return Item{}, fmt.Errorf("feedback: %w", err)
	}
	if err := events.Append(ctx, tx, now, e); err != nil {
		return Item{}, err
	}
	return it, nil
}

// Mine lists a person's items, newest first. For a demo visitor (demoSession set) only the items of
// her own session: visitors share a persona's account and never see each other's notes.
func (s *Store) Mine(ctx context.Context, userID, demoSession string) ([]Item, error) {
	sql, arg := `SELECT `+columns+` FROM feedback_items WHERE user_id = $1::uuid AND NOT from_demo ORDER BY number DESC`, userID
	if demoSession != "" {
		sql, arg = `SELECT `+columns+` FROM feedback_items WHERE demo_session_id = $1::uuid ORDER BY number DESC`, demoSession
	}
	rows, err := s.pool.Query(ctx, sql, arg)
	if err != nil {
		return nil, fmt.Errorf("feedback: %w", err)
	}
	return pgx.CollectRows(rows, scanItem)
}

// OpenItems lists the items that are not closed, oldest first.
func (s *Store) OpenItems(ctx context.Context) ([]Item, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+columns+` FROM feedback_items WHERE closed_at IS NULL ORDER BY number`)
	if err != nil {
		return nil, fmt.Errorf("feedback: %w", err)
	}
	return pgx.CollectRows(rows, scanItem)
}

// Get returns one item by its number.
func (s *Store) Get(ctx context.Context, number int64) (Item, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+columns+` FROM feedback_items WHERE number = $1`, number)
	if err != nil {
		return Item{}, fmt.Errorf("feedback: %w", err)
	}
	it, err := pgx.CollectExactlyOneRow(rows, scanItem)
	if errors.Is(err, pgx.ErrNoRows) {
		return Item{}, ErrNotFound
	}
	return it, err
}

// Close settles an item with the commit that fixed it. Closing a closed item again changes
// nothing and returns it as it is.
func (s *Store) Close(ctx context.Context, now time.Time, number int64, ref string) (Item, error) {
	if !refPattern.MatchString(ref) {
		return Item{}, ErrBadRef
	}
	it, err := s.write(ctx, now, `
		UPDATE feedback_items SET closed_at = $2, closed_ref = $3, row_version = row_version + 1
		WHERE number = $1 AND closed_at IS NULL
		RETURNING `+columns, number, now, ref)
	if errors.Is(err, ErrNotFound) {
		// Unknown, or closed before.
		return s.Get(ctx, number)
	}
	return it, err
}
