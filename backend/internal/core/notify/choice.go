package notify

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/encoding/protowire"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The choice of a person how a topic reaches her by email (slice 2E.3; REQ-CUST-COMM-011; UJ-11.S10, E10). The entry in the
// portal always comes at once and live; only the email follows the choice. A topic is the category of a notice: core's
// CategoryPeople cannot be muted (notices about the own account, coach and guardian changes), and an enabled feature adds its
// own topics (Topics).

// Choice is how the email of a topic comes.
type Choice string

const (
	// ChoiceImmediate is the neutral email of a notice at once; it is the choice of a person who never chose.
	ChoiceImmediate Choice = "IMMEDIATE"
	// ChoiceDaily is one email at DigestHour with everything collected since the last one.
	ChoiceDaily Choice = "DAILY"
	// ChoicePortal is no email: the entry in the portal is all.
	ChoicePortal Choice = "PORTAL"
)

// Valid reports whether c is one of the three choices.
func (c Choice) Valid() bool { return c == ChoiceImmediate || c == ChoiceDaily || c == ChoicePortal }

// DigestHour is the hour of the day, in Zurich, at which the daily email goes out.
const DigestHour = 18

// JobDigestEmail is the job that mails one person the daily summary of her collected notices.
const JobDigestEmail = "notify.digest_email"

// categories are the kinds of a feature that belong to another topic than its own (RegisterCategory), guarded by topicsMu.
var categories = map[string]string{}

// RegisterCategory puts a feature's notice kind under a topic of its own, "<feature>.<topic>", so a person chooses its way apart from the rest
// of the feature; CategoryPeople makes it one that nobody mutes. An enabled feature calls it at start, before the server serves.
func RegisterCategory(kind, category string) {
	topicsMu.Lock()
	defer topicsMu.Unlock()
	categories[kind] = category
}

// urgent are the kinds whose push a phone shows at once, also when it saves power.
var urgent = map[string]bool{}

// RegisterUrgent makes the push of a kind of notice urgent: somebody has to act now. An enabled feature calls it at start, before the server serves.
func RegisterUrgent(kind string) {
	topicsMu.Lock()
	defer topicsMu.Unlock()
	urgent[kind] = true
}

// Urgent reports whether the push of a kind is urgent.
func Urgent(kind string) bool {
	topicsMu.RLock()
	defer topicsMu.RUnlock()
	return urgent[kind]
}

// CategoryOf is the topic of a notice kind: the one it was registered for, else the feature that owns it ("epochs.plan_confirmed" is
// "epochs"); core's kinds are CategoryPeople.
func CategoryOf(kind string) string {
	topicsMu.RLock()
	category, ok := categories[kind]
	topicsMu.RUnlock()
	if ok {
		return category
	}
	owner, _, found := strings.Cut(kind, ".")
	if !found || owner == "" || owner == "core" {
		return CategoryPeople
	}
	return owner
}

// Topic is one topic a person can choose a way for.
type Topic struct {
	Category string
	Label    i18n.Key
}

// Topics are the topics of the enabled features, in the order they were added. A feature adds its topics at start (ADR-24); a
// disabled feature adds none, so the account page lists only what is on.
type Topics struct {
	mu   sync.Mutex
	list []Topic
}

// NewTopics returns an empty list.
func NewTopics() *Topics { return &Topics{} }

// Register adds a topic once; a second call with the same category changes nothing.
func (t *Topics) Register(category string, label i18n.Key) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if category == "" || category == CategoryPeople || slices.ContainsFunc(t.list, func(x Topic) bool { return x.Category == category }) {
		return
	}
	t.list = append(t.list, Topic{Category: category, Label: label})
}

// All returns the topics.
func (t *Topics) All() []Topic {
	t.mu.Lock()
	defer t.mu.Unlock()
	return slices.Clone(t.list)
}

// Find returns the topic of a category.
func (t *Topics) Find(category string) (Topic, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	i := slices.IndexFunc(t.list, func(x Topic) bool { return x.Category == category })
	if i < 0 {
		return Topic{}, false
	}
	return t.list[i], true
}

// Querier is what reading the choices needs.
type Querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// Choices returns the choices a person made, by category; a topic she never chose is missing (ChoiceImmediate).
func Choices(ctx context.Context, db Querier, userID string) (map[string]Choice, error) {
	rows, err := db.Query(ctx, `SELECT category, choice FROM notification_preferences WHERE user_id = $1::uuid`, userID)
	if err != nil {
		return nil, fmt.Errorf("notify: reading the choices: %w", err)
	}
	type pair struct{ category, choice string }
	got, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (p pair, err error) { err = r.Scan(&p.category, &p.choice); return })
	if err != nil {
		return nil, fmt.Errorf("notify: reading the choices: %w", err)
	}
	out := make(map[string]Choice, len(got))
	for _, p := range got {
		out[p.category] = Choice(p.choice)
	}
	return out, nil
}

// SetChoice stores the person's own choice for a topic at now (the injected clock).
func SetChoice(ctx context.Context, db DB, now time.Time, userID, category string, c Choice) error {
	if !c.Valid() || category == "" {
		return errors.New("notify: not a choice")
	}
	if _, err := db.Exec(ctx, `
		INSERT INTO notification_preferences (user_id, category, choice, updated_at) VALUES ($1::uuid, $2, $3, $4)
		ON CONFLICT (user_id, category) DO UPDATE SET choice = EXCLUDED.choice, updated_at = EXCLUDED.updated_at`,
		userID, category, string(c), now); err != nil {
		return fmt.Errorf("notify: saving the choice: %w", err)
	}
	return nil
}

// NextDigest is the first instant after now that is DigestHour:00 in Zurich.
func NextDigest(now time.Time) time.Time {
	z := now.In(clock.Zurich)
	at := time.Date(z.Year(), z.Month(), z.Day(), DigestHour, 0, 0, 0, clock.Zurich)
	if !at.After(z) {
		at = time.Date(z.Year(), z.Month(), z.Day()+1, DigestHour, 0, 0, 0, clock.Zurich)
	}
	return at
}

// digestKey names the summary of a person that goes out at the instant at: the same notice batch queues it once.
func digestKey(userID string, at time.Time) string {
	return JobDigestEmail + ":" + userID + ":" + at.In(clock.Zurich).Format("2006-01-02")
}

// The payload of JobDigestEmail: message DigestEmailJob { string user_id = 1; int64 until = 2; } (until: Unix seconds; the
// summary carries the notices written up to then).
const (
	digestUser  protowire.Number = 1
	digestUntil protowire.Number = 2
)

func encodeDigest(userID string, until time.Time) []byte {
	b := protowire.AppendString(protowire.AppendTag(nil, digestUser, protowire.BytesType), userID)
	b = protowire.AppendTag(b, digestUntil, protowire.VarintType)
	return protowire.AppendVarint(b, uint64(until.Unix()))
}

func decodeDigest(b []byte) (userID string, until time.Time, err error) {
	for len(b) > 0 {
		number, kind, n := protowire.ConsumeTag(b)
		if n < 0 {
			return "", time.Time{}, protowire.ParseError(n)
		}
		b = b[n:]
		switch {
		case number == digestUser && kind == protowire.BytesType:
			v, n := protowire.ConsumeString(b)
			if n < 0 {
				return "", time.Time{}, protowire.ParseError(n)
			}
			userID, b = v, b[n:]
		case number == digestUntil && kind == protowire.VarintType:
			v, n := protowire.ConsumeVarint(b)
			if n < 0 {
				return "", time.Time{}, protowire.ParseError(n)
			}
			until, b = time.Unix(int64(v), 0), b[n:]
		default:
			n = protowire.ConsumeFieldValue(number, kind, b)
			if n < 0 {
				return "", time.Time{}, protowire.ParseError(n)
			}
			b = b[n:]
		}
	}
	if !isUUID(userID) || until.IsZero() {
		return "", time.Time{}, errors.New("notify: the digest job names no account or no end")
	}
	return userID, until, nil
}

// digest is the handler of JobDigestEmail: it takes every notice that waits for the person (not only those written before the
// job's instant, so a notice whose transaction committed after the run is not lost), marks them carried and queues the email
// as a background job (JobDigestSend) in the same transaction, so no mail server call holds row locks and a delivery fault is
// tried again by the job runner without touching the notices. A locked account keeps its waiting notices, and the next 18:00
// job is queued for them, so they go out once the account is active again.
func (s *Sender) digest(ctx context.Context, job jobs.Job) error {
	userID, until, err := decodeDigest(job.Payload)
	if err != nil {
		s.log.Error("notify: a digest job cannot be read", "class", "payload")
		return nil
	}
	var state string
	err = s.pool.QueryRow(ctx, `SELECT status FROM users WHERE user_id = $1::uuid`, userID).Scan(&state)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return jobs.Classify("database", err)
	}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		type waiting struct{ id, kind, choice string }
		rows, err := tx.Query(ctx, `
			SELECT n.notification_id::text, n.kind, coalesce(p.choice, 'IMMEDIATE')
			FROM notifications n LEFT JOIN notification_preferences p ON p.user_id = n.user_id AND p.category = n.category
			WHERE n.user_id = $1::uuid AND n.mail_state = 'DAILY'
			ORDER BY n.created_at, n.notification_id FOR UPDATE OF n`, userID)
		if err != nil {
			return err
		}
		got, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (w waiting, err error) {
			err = r.Scan(&w.id, &w.kind, &w.choice)
			return
		})
		if err != nil || len(got) == 0 {
			return err
		}
		if state != "ACTIVE" {
			return enqueueDigest(ctx, tx, until, userID, NextDigest(until))
		}
		// The person's choice of today counts, not the one at the time of writing: a notice collected for the summary whose
		// topic she since set to "only in the portal" stays in the portal and is not mailed; one she since set to "at once"
		// goes out in this summary (it was promised for 18:00).
		var kinds, due []string
		var portal []string
		for _, w := range got {
			if w.choice == string(ChoicePortal) {
				portal = append(portal, w.id)
				continue
			}
			due = append(due, w.id)
			kinds = append(kinds, w.kind)
		}
		if len(portal) > 0 {
			if _, err := tx.Exec(ctx, `UPDATE notifications SET mail_state = 'PORTAL' WHERE notification_id = ANY($1::uuid[])`, portal); err != nil {
				return err
			}
		}
		if len(due) == 0 {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE notifications SET mail_state = 'SENT' WHERE notification_id = ANY($1::uuid[])`, due); err != nil {
			return err
		}
		payload := protowire.AppendString(protowire.AppendTag(nil, digestUser, protowire.BytesType), userID)
		for _, kind := range kinds {
			payload = protowire.AppendString(protowire.AppendTag(payload, digestKind, protowire.BytesType), kind)
		}
		return jobs.Enqueue(ctx, tx, until, jobs.New{Feature: jobs.FeatureCore, Kind: JobDigestSend, Payload: payload})
	})
	if err != nil {
		return jobs.Classify("database", err)
	}
	return nil
}

// enqueueDigest queues the summary job of a person for the instant at (once per day, by its key).
func enqueueDigest(ctx context.Context, db jobs.DB, now time.Time, userID string, at time.Time) error {
	return jobs.Enqueue(ctx, db, now, jobs.New{Feature: jobs.FeatureCore, Kind: JobDigestEmail, Payload: encodeDigest(userID, at),
		RunAt: at, IdempotencyKey: digestKey(userID, at)})
}

// JobDigestSend is the job that sends the summary email of notices already marked carried.
const JobDigestSend = "notify.digest_send"

// The payload of JobDigestSend: message DigestSendJob { string user_id = 1; repeated string kind = 2; }.
const digestKind protowire.Number = 2

func decodeDigestSend(b []byte) (userID string, kinds []string, err error) {
	for len(b) > 0 {
		number, kind, n := protowire.ConsumeTag(b)
		if n < 0 {
			return "", nil, protowire.ParseError(n)
		}
		b = b[n:]
		if kind == protowire.BytesType && (number == digestUser || number == digestKind) {
			v, n := protowire.ConsumeString(b)
			if n < 0 {
				return "", nil, protowire.ParseError(n)
			}
			if number == digestUser {
				userID = v
			} else {
				kinds = append(kinds, v)
			}
			b = b[n:]
			continue
		}
		if n = protowire.ConsumeFieldValue(number, kind, b); n < 0 {
			return "", nil, protowire.ParseError(n)
		}
		b = b[n:]
	}
	if !isUUID(userID) || len(kinds) == 0 {
		return "", nil, errors.New("notify: the summary job names no account or no notice")
	}
	return userID, kinds, nil
}

// digestSend is the handler of JobDigestSend: one email with a line per notice, neutral like the immediate email (the topic of
// each notice, never a name or a module).
func (s *Sender) digestSend(ctx context.Context, job jobs.Job) error {
	userID, kinds, err := decodeDigestSend(job.Payload)
	if err != nil {
		s.log.Error("notify: a summary send job cannot be read", "class", "payload")
		return nil
	}
	var email, firstName, locale, state string
	err = s.pool.QueryRow(ctx, `SELECT email::text, first_name, preferred_locale, status FROM users WHERE user_id = $1::uuid`, userID).
		Scan(&email, &firstName, &locale, &state)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && state != "ACTIVE") {
		return nil
	}
	if err != nil {
		return jobs.Classify("database", err)
	}
	school, err := settings.ReadSchool(ctx, s.pool)
	if err != nil {
		return jobs.Classify("database", err)
	}
	l := i18n.Parse(locale)
	lines := make([]string, 0, len(kinds))
	for _, kind := range kinds {
		key, ok := topicOf(kind)
		if !ok {
			key = i18n.NoticeTopicOther
		}
		lines = append(lines, "- "+i18n.T(l, key, nil))
	}
	params := map[string]string{"first_name": firstName, "school": school.Name, "count": fmt.Sprint(len(kinds)),
		"lines": strings.Join(lines, "\n"), "link": s.baseURL + NotificationsPath}
	return s.mailer.Send(ctx, Message{To: []string{email}, Subject: i18n.T(l, i18n.MailDigestSubject, params),
		Text: i18n.T(l, i18n.MailDigestBody, params)})
}
