package notify

import (
	"context"
	"errors"
	"time"

	"google.golang.org/protobuf/encoding/protowire"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Web Push (slice 8A.5; REQ-CUST-COMM-012): whoever is mailed about a notice at once also gets it on the devices she switched push on for. The
// batch queues one job per device; internal/core/push sends it.

// PushVisit is how long a device gets pushes without a visit of its person.
const PushVisit = 90 * 24 * time.Hour

// JobPush is the job that sends one notice to one device. Its payload: message PushJob { string subscription_id = 1; string notification_id = 2; }.
const JobPush = "notify.push"

const (
	pushSubscription protowire.Number = 1
	pushNotice       protowire.Number = 2
)

// pushTo is a device that hears of a batch, with the first notice of the person in it.
type pushTo struct{ subscription, notice string }

func (p pushTo) enqueue(ctx context.Context, db jobs.DB, now time.Time) error {
	payload := protowire.AppendString(protowire.AppendTag(nil, pushSubscription, protowire.BytesType), p.subscription)
	payload = protowire.AppendString(protowire.AppendTag(payload, pushNotice, protowire.BytesType), p.notice)
	return jobs.Enqueue(ctx, db, now, jobs.New{Feature: jobs.FeatureCore, Kind: JobPush, Payload: payload})
}

// DecodePush reads the payload of JobPush.
func DecodePush(b []byte) (subscription, notice string, err error) {
	for len(b) > 0 {
		number, kind, n := protowire.ConsumeTag(b)
		if n < 0 {
			return "", "", protowire.ParseError(n)
		}
		b = b[n:]
		if n = protowire.ConsumeFieldValue(number, kind, b); n < 0 {
			return "", "", protowire.ParseError(n)
		}
		if kind == protowire.BytesType {
			v, _ := protowire.ConsumeString(b)
			switch number {
			case pushSubscription:
				subscription = v
			case pushNotice:
				notice = v
			}
		}
		b = b[n:]
	}
	if !isUUID(subscription) || !isUUID(notice) {
		return "", "", errors.New("notify: the push job names no device or no notice")
	}
	return subscription, notice, nil
}

// One returns one entry of the reader's list; ok is false when she has no such entry or may not see it any more.
func (rd *Reader) One(ctx context.Context, db DB, reader authz.Subject, today time.Time, l i18n.Locale, id string) (e Entry, ok bool, err error) {
	rows, err := load(ctx, db, reader.UserID, today, []string{id})
	if err != nil || len(rows) == 0 {
		return Entry{}, false, err
	}
	e, ok = rd.render(l, reader, rows[0])
	return e, ok, nil
}
