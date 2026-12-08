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
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/core/events"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

const (
	// MaxImageBytes is the largest image an item takes; the browser scales a photo down to it.
	// The whole request must fit into one NgGoRPC frame (256 KiB).
	MaxImageBytes = 200 << 10
	// MaxNote is the longest note, in characters.
	MaxNote = 4000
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
	coalesce(image_sha256, ''), coalesce(image_type, ''), created_at, closed_at, coalesce(closed_ref, ''), row_version`

func scanItem(row pgx.CollectableRow) (Item, error) {
	var it Item
	err := row.Scan(&it.ID, &it.Number, &it.UserID, &it.Note, &it.Route, &it.Build, &it.Locale, &it.Viewport,
		&it.ImageSHA, &it.ImageType, &it.CreatedAt, &it.ClosedAt, &it.ClosedRef, &it.RowVersion)
	return it, err
}

// Draft is a new item before it is stored.
type Draft struct {
	UserID   string
	Note     string
	Route    string
	Build    string
	Locale   string
	Viewport string
	Image    []byte // nil without an image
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

// event is the live event of an item, for its sender only.
func event(it Item) (events.New, error) {
	payload, err := proto.Marshal(it.Proto())
	if err != nil {
		return events.New{}, err
	}
	return events.New{
		Scopes: []string{events.UserScope(it.UserID)}, Type: EventType, EntityID: it.ID,
		RowVersion: it.RowVersion, Payload: payload,
	}, nil
}

// Insert stores a checked draft whose image (if any) is already in the blob store.
func (s *Store) insert(ctx context.Context, now time.Time, d Draft, imageSHA, imageType string) (Item, error) {
	var sha, kind *string
	if imageSHA != "" {
		sha, kind = &imageSHA, &imageType
	}
	return s.write(ctx, now, `
		INSERT INTO feedback_items (user_id, note, route, build, locale, viewport, image_sha256, image_type, created_at)
		VALUES ($1::uuid, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING `+columns,
		d.UserID, d.Note, d.Route, d.Build, d.Locale, d.Viewport, sha, kind, now)
}

// write runs one statement that returns an item and appends its event, in one transaction.
func (s *Store) write(ctx context.Context, now time.Time, sql string, args ...any) (Item, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Item{}, fmt.Errorf("feedback: %w", err)
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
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
	if err := tx.Commit(ctx); err != nil {
		return Item{}, fmt.Errorf("feedback: %w", err)
	}
	return it, nil
}

// Mine lists a person's items, newest first.
func (s *Store) Mine(ctx context.Context, userID string) ([]Item, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+columns+` FROM feedback_items WHERE user_id = $1::uuid ORDER BY number DESC`, userID)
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
