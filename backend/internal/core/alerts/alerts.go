// Package alerts raises the alarms about sealed data and the access log (REQ-TECH-OPS-005, OPERATIONS-AND-DEPLOYMENT §5; slice 6A.1): one job
// in the transaction that found the problem; the watchdog (internal/app) mails the operator and the data protection officers. An alarm names what
// broke and where to look, never a person and never a content.
package alerts

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
)

const (
	// Job is the job of an alarm: it finds who has to know and queues one Mail for each.
	Job = "ops.security_alert"
	// Mail is the job that mails an alarm to one recipient: an address that is refused, or a job that is dead, never keeps it from the others.
	Mail = "ops.security_mail"
	// Operator is the recipient behind SCHULKERN_OPERATOR_EMAIL; every other one is the account of a data protection officer.
	Operator = "operator"
)

// Kind is what broke.
type Kind string

// The kinds.
const (
	// AADFailure: a stored value does not belong to the row or field it stands in, or was damaged (UJ-06.E1).
	AADFailure Kind = "CiphertextAADFailure"
	// KeyUnavailable: SCHULKERN_FIELD_KEYS does not hold the key of a stored value (UJ-06.E7).
	KeyUnavailable Kind = "CiphertextKeyUnavailable"
	// ChainBroken: the hash chain of the access log does not fit (UJ-06.E2).
	ChainBroken Kind = "AuditChainBroken"
	// ChainSettled: the operator closed an incident of the access log; the entry says which breaks, who and why.
	ChainSettled Kind = "AuditChainSettled"
	// LogRestored: the access log came back from a backup; the entry says who did it, which backup and which entries are lost.
	LogRestored Kind = "AuditLogRestored"
	// LogMissing: the schema of the access log is gone.
	LogMissing Kind = "AuditLogMissing"
)

// Alarm is one problem that somebody has to know.
type Alarm struct {
	Kind Kind
	// Entry is the number of the entry of the access log to look at.
	Entry int64
	// Episode tells two problems of the same kind apart that happen on one day at the same entry, "" for one alarm a day; it holds no space.
	Episode string
	// Detail is one more line for the mail: never a child, a health detail or a secret.
	Detail string
	// To is who gets the mail, "" for the alarm as it is raised.
	To string
}

func (a Alarm) payload() string {
	return strings.Join([]string{string(a.Kind), strconv.FormatInt(a.Entry, 10), a.Episode, a.To, a.Detail}, "\n")
}

// Raise queues the alarm in the transaction that found the problem. The same alarm is raised at most once a day: a problem that is met again the next day is
// raised again, and Job passes over whoever knows already.
func Raise(ctx context.Context, tx jobs.DB, now time.Time, a Alarm) error {
	key := Job + ":" + string(a.Kind) + ":" + now.In(clock.Zurich).Format(time.DateOnly)
	if a.Episode != "" {
		key += ":" + strconv.FormatInt(a.Entry, 10) + ":" + a.Episode
	}
	return jobs.Enqueue(ctx, tx, now, jobs.New{Feature: jobs.FeatureCore, Kind: Job, Payload: []byte(a.payload()), IdempotencyKey: key})
}

// Send queues the mail of an alarm for one recipient, once a day.
func Send(ctx context.Context, tx jobs.DB, now time.Time, a Alarm, recipient string) error {
	a.To = recipient
	return jobs.Enqueue(ctx, tx, now, jobs.New{Feature: jobs.FeatureCore, Kind: Mail, Payload: []byte(a.payload()),
		IdempotencyKey: strings.Join([]string{Mail, string(a.Kind), strconv.FormatInt(a.Entry, 10), a.Episode, a.To, now.In(clock.Zurich).Format(time.DateOnly)}, ":")})
}

// Parse reads the payload of an alarm.
func Parse(payload []byte) (Alarm, error) {
	parts := strings.SplitN(string(payload), "\n", 5)
	if len(parts) != 5 {
		return Alarm{}, errors.New("alerts: the job names no alarm")
	}
	entry, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		return Alarm{}, errors.New("alerts: the job names no alarm")
	}
	return Alarm{Kind: Kind(parts[0]), Entry: entry, Episode: parts[2], To: parts[3], Detail: parts[4]}, nil
}
