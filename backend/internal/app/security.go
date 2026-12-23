package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/accesslog"
	"github.com/helios57/schulkern/backend/internal/core/alerts"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

const (
	// JobMaintenance is the nightly maintenance (ADR-24, *Maintenance hooks always run*; REQ-TECH-DB-008): the retention of every feature of the catalog,
	// enabled or not.
	JobMaintenance = "ops.maintenance"
	// JobLogCheck is the nightly check of the access log and its retention (REQ-TECH-SEC-006), a job of its own: neither waits for the other or dies with it.
	JobLogCheck = "ops.access_log_check"

	// checkLimit is how long a run of the check may take (measured: OPERATIONS-AND-DEPLOYMENT §5.4).
	checkLimit = 5 * time.Minute
)

// maintenanceAt is when both run, after the demo's reset and before the school day.
const maintenanceAt = 3*time.Hour + 30*time.Minute

// security runs the nightly maintenance and mails the alarms about sealed data and the access log.
type security struct {
	pool  *pgxpool.Pool
	clock clock.Clock
	log   *slog.Logger
	// ops mails the operator, mailer everyone else (a demo sends nothing to other domains).
	ops, mailer notify.Mailer
	operator    string // empty: no alert mail (development)
	maintain    func(ctx context.Context, pool *pgxpool.Pool, now time.Time) error
	// logged says that a feature writes the access log, so a missing schema is an alarm.
	logged bool
	wake   func()
}

func (s *security) register(r *jobs.Runner) {
	r.Register(JobMaintenance, s.night)
	r.RegisterWithin(JobLogCheck, checkLimit, s.checkLog)
	r.Register(alerts.Job, s.alert)
	r.Register(alerts.Mail, s.mail)
}

// nightOf is the last maintenance hour at or before t.
func nightOf(t time.Time) time.Time {
	t = t.In(clock.Zurich)
	at := func(day int) time.Time {
		return time.Date(t.Year(), t.Month(), t.Day()+day, int(maintenanceAt/time.Hour), int(maintenanceAt/time.Minute)%60, 0, 0, clock.Zurich)
	}
	if n := at(0); !n.After(t) {
		return n
	}
	return at(-1)
}

func nightJob(kind string, at time.Time) jobs.New {
	return jobs.New{Feature: jobs.FeatureCore, Kind: kind, RunAt: at, IdempotencyKey: kind + ":" + at.Format(time.DateOnly)}
}

// start queues the run of the last night: one that was missed (the server was down) runs at once, one that ran is not repeated.
func (s *security) start(ctx context.Context) error {
	now := s.clock.Now()
	for _, kind := range []string{JobMaintenance, JobLogCheck} {
		if err := jobs.Enqueue(ctx, s.pool, now, nightJob(kind, nightOf(now))); err != nil {
			return err
		}
	}
	s.wake()
	return nil
}

// next queues the run of the coming night. A job does it first, so a failing part never ends the chain.
func (s *security) next(ctx context.Context, kind string, now time.Time) error {
	return jobs.Classify("database", jobs.Enqueue(ctx, s.pool, now, nightJob(kind, nightOf(nightOf(now).Add(25*time.Hour)))))
}

func (s *security) night(ctx context.Context, _ jobs.Job) error {
	now := s.clock.Now()
	if err := s.next(ctx, JobMaintenance, now); err != nil {
		return err
	}
	return jobs.Classify("maintenance", s.maintain(ctx, s.pool, now))
}

// checkLog checks the whole log, which raises the alarm for a break or a log that is gone, and removes what is too old right after a check without a break: nothing
// is removed from a broken chain, because the original of an entry is looked for between its neighbours.
func (s *security) checkLog(ctx context.Context, _ jobs.Job) error {
	now := s.clock.Now()
	if err := s.next(ctx, JobLogCheck, now); err != nil {
		return err
	}
	return jobs.Classify("access_log_check", pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if ok, err := accesslog.Installed(ctx, tx); err != nil {
			return err
		} else if !ok {
			_, checked, err := accesslog.LatestCheck(ctx, tx, now)
			if err == nil && (checked || s.logged) {
				_, err = accesslog.KeepMissing(ctx, tx, now)
			}
			return err
		}
		c, err := accesslog.RunCheck(ctx, tx, now)
		if err != nil || !c.Valid() {
			return err
		}
		_, err = accesslog.Prune(ctx, tx, now)
		return err
	}))
}

// recipients are who has to know about an alarm: the operator, when the installation has an address, and every active data protection officer.
func (s *security) recipients(ctx context.Context) ([]string, error) {
	rows, err := s.pool.Query(ctx, `SELECT user_id::text FROM users WHERE roles_at(user_id, roles, $2) & $1 <> 0 AND status = 'ACTIVE' ORDER BY user_id`, int32(authz.RoleDPOAuditor), s.clock.Now())
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if s.operator != "" {
		out = append(out, alerts.Operator)
	}
	return out, err
}

// kept reports whether the alarm is about the latest check, which remembers who knows already.
func kept(kind alerts.Kind) bool { return kind == alerts.ChainBroken || kind == alerts.LogMissing }

// alert queues the mail of an alarm for everybody who has to know and does not yet.
func (s *security) alert(ctx context.Context, job jobs.Job) error {
	a, err := alerts.Parse(job.Payload)
	if err != nil {
		s.log.Error("alerts: a job cannot be read", "class", "payload")
		return nil
	}
	if s.operator == "" {
		s.log.Warn("alerts: no SCHULKERN_OPERATOR_EMAIL, the operator mail is not sent", "alarm", string(a.Kind))
	}
	all, err := s.recipients(ctx)
	if err != nil {
		return jobs.Classify("database", err)
	}
	var latest accesslog.Stored
	if kept(a.Kind) {
		if latest, _, err = accesslog.LatestCheck(ctx, s.pool, s.clock.Now()); err != nil {
			return jobs.Classify("database", err)
		}
	}
	for _, r := range all {
		if slices.Contains(latest.AlertedTo, r) {
			continue
		}
		if err := alerts.Send(ctx, s.pool, s.clock.Now(), a, r); err != nil {
			return jobs.Classify("database", err)
		}
	}
	return nil
}

// alarms are the texts of an alarm: the operator's in English, the data protection officer's in her language. They name the problem and the entry of the access
// log, no child and nothing about her health.
var alarms = map[alerts.Kind]struct {
	operator string
	dpo      i18n.Key
}{
	alerts.AADFailure: {"A sealed value does not belong to the row or field it stands in, or it is damaged. Nothing was shown. Compare the row with the last " +
		"backups; if somebody wrote to the database, this is an incident (OPERATIONS-AND-DEPLOYMENT §5.6).", i18n.AlertValue},
	alerts.KeyUnavailable: {"A sealed value needs a key version that SCHULKERN_FIELD_KEYS does not hold. Nothing is lost: put the key back into the secret and " +
		"start the server with it (Compose: `up -d app`, which a restart is not; OPERATIONS-AND-DEPLOYMENT §5.5). Remove an old key only after `schulkern rotate-keys` reports that nothing uses it.", i18n.AlertKey},
	alerts.ChainBroken: {"The hash chain of the access log is broken: entries were changed or removed outside the app. This is an incident " +
		"(OPERATIONS-AND-DEPLOYMENT §5.6). The retention keeps the last backup from before; `schulkern settle-access-log` closes the incident when it is cleared up.", i18n.AlertChain},
	alerts.ChainSettled: {"An incident of the access log was closed with `schulkern settle-access-log`: entries that did not fit are taken as they are. The entry below " +
		"names them, who closed it and why. If nobody of the operator did it, this is an incident of its own (OPERATIONS-AND-DEPLOYMENT §5.6).", i18n.AlertSettled},
	alerts.LogRestored: {"The access log came back from a backup (`schulkern restore`): what was written after it is lost. The line below names who did it, the backup and the " +
		"numbers that are lost. If nobody of the operator did it, this is an incident of its own (OPERATIONS-AND-DEPLOYMENT §5.6).", i18n.AlertRestored},
	alerts.LogMissing: {"The schema `audit`, the access log of the health data, is gone from the database. This is an incident (OPERATIONS-AND-DEPLOYMENT §5.6). " +
		"The backups hold the log (audit.jsonl).", i18n.AlertLog},
}

// mail sends an alarm to one recipient and, for one about the access log, notes that she knows.
func (s *security) mail(ctx context.Context, job jobs.Job) error {
	a, err := alerts.Parse(job.Payload)
	text, ok := alarms[a.Kind]
	if err != nil || !ok || a.To == "" {
		s.log.Error("alerts: a job cannot be read", "class", "payload")
		return nil
	}
	number := strconv.FormatInt(a.Entry, 10)
	backup := ""
	if kept(a.Kind) {
		check, _, err := accesslog.LatestCheck(ctx, s.pool, s.clock.Now())
		if err != nil {
			return jobs.Classify("database", err)
		}
		backup = check.Backup
	}
	if a.To == alerts.Operator {
		about := ""
		if a.Entry > 0 {
			about = "Entry of the access log: " + number + ". "
		}
		if backup != "" {
			about += "The last backup from before is " + backup + ". "
		}
		if a.Detail != "" {
			about = a.Detail + "\n\n" + about
		}
		if err := s.ops.Send(ctx, notify.Message{To: []string{s.operator}, Subject: "Schulkern alert: " + string(a.Kind),
			Text: fmt.Sprintf("%s\n\n%sThe data protection officer gets the same alert.\n", text.operator, about)}); err != nil {
			return err
		}
	} else {
		var email, first, locale string
		err := s.pool.QueryRow(ctx, `SELECT email::text, first_name, preferred_locale FROM users WHERE user_id = $1::uuid AND status = 'ACTIVE'`, a.To).Scan(&email, &first, &locale)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // she left since
		}
		if err != nil {
			return jobs.Classify("database", err)
		}
		l := i18n.Parse(locale)
		problem := i18n.T(l, text.dpo, nil)
		if a.Detail != "" {
			problem += "\n\n" + a.Detail
		}
		where := ""
		if a.Entry > 0 {
			where = i18n.T(l, i18n.MailAlertEntry, map[string]string{"entry": number}) + " "
		}
		if err := s.mailer.Send(ctx, notify.Message{To: []string{email}, Subject: i18n.T(l, i18n.MailAlertSubject, nil),
			Text: i18n.T(l, i18n.MailAlertBody, map[string]string{"first_name": first, "problem": problem, "entry": where})}); err != nil {
			return err
		}
	}
	if !kept(a.Kind) {
		return nil
	}
	all, err := s.recipients(ctx)
	if err == nil {
		err = accesslog.MarkAlerted(ctx, s.pool, s.clock.Now(), a.To, all)
	}
	return jobs.Classify("database", err)
}
