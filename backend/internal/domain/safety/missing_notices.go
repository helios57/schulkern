package safety

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// KindMissing is a notice about a child who is missing after an alarm (subject the child, related the case), which nobody mutes. Params.Subject says what
// happened, Before is "DRILL|14:21|Lernwil", After the state and the time of a late tick as "PRESENT|14:12" ("|14:12" for one that was taken back) or how the case ended ("FOUND",
// "WITH_PARENT", with "|untold" when the parents never heard of it), Message a name: who saw her, or with whom she is.
const KindMissing = Name + ".missing"

// What happened to a case.
const (
	caseOpened     = "opened"
	caseParents    = "parents"
	caseUndecided  = "undecided"
	casePolice     = "police"
	casePoliceWait = "police_wait"
	caseWithParent = "with_parent"
	caseSeen       = "seen"
	caseUnseen     = "unseen"
	caseUnreached  = "unreached"
	caseClosed     = "closed"
)

// Who hears of it (PROFILES §3, *Changes and who is informed*); $1 is the case, $2 now, $3 the bit of the school admins.
const (
	adminsOf    = `SELECT user_id FROM users WHERE roles_at(user_id, roles, $2) & $3 <> 0`
	staffOf     = adminsOf + ` UNION SELECT user_id FROM missing_child_told WHERE case_id = $1::uuid AND NOT parent UNION SELECT opened_by FROM missing_child_cases WHERE case_id = $1::uuid`
	parentsOf   = `SELECT user_id FROM missing_child_told WHERE case_id = $1::uuid AND parent`
	everybodyOf = staffOf + ` UNION ` + parentsOf
)

// tellCase writes one notice to each of them; whom a pickup restriction names for the child gets none (notify.Batch).
func tellCase(ctx context.Context, tx pgx.Tx, now time.Time, actor string, c *missingCase, what, who string) error {
	rows, err := tx.Query(ctx, `SELECT u.user_id::text FROM users u JOIN (`+who+`) w USING (user_id) WHERE u.status <> 'LOCKED' AND $1::uuid IS NOT NULL AND $2::timestamptz IS NOT NULL AND $3::int IS NOT NULL ORDER BY 1`,
		c.id, now, int32(authz.RoleSchoolAdmin))
	if err != nil {
		return err
	}
	users, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	_, err = tellThem(ctx, tx, now, actor, c, what, users)
	return err
}

// tellThem writes one notice to each of the accounts; the answer are those that got it.
func tellThem(ctx context.Context, tx pgx.Tx, now time.Time, actor string, c *missingCase, what string, users []string) ([]string, error) {
	kind := emergency
	if c.drill {
		kind = drill
	}
	params := notify.Params{Subject: what, Before: strings.Join([]string{kind, clockOf(c.opened), c.site}, "|")}
	switch what {
	case caseSeen:
		params.After, params.Message = c.seenState+"|"+clockAt(c.seenAt), c.seenBy
	case caseUnseen:
		params.After = "|" + c.unseen
	case caseClosed:
		params.After, params.Message = c.outcome, c.outcomeName
		if c.parentsTold == nil {
			params.After += "|untold"
		}
	case caseWithParent:
		if err := tx.QueryRow(ctx, `SELECT first_name || ' ' || last_name FROM users WHERE user_id = $1::uuid`, actor).Scan(&params.Message); err != nil {
			return nil, err
		}
	}
	batch := notify.NewBatch(actor, now)
	told, err := batch.Add(ctx, tx, notify.Notice{Kind: KindMissing, SubjectKind: notify.SubjectStudent, SubjectID: c.student, RelatedID: c.id, Params: params}, users...)
	if err != nil {
		return nil, err
	}
	return told, batch.Close(ctx, tx)
}

// casePath is the page of a case, for the staff and for the parents.
func casePath(id string) string { return "/missing/" + id }

// renderMissing: "Julia Widmer fehlt nach der Übung in Lernwil, seit 14:21.", to the parents "Julia fehlt seit 14:21 … Ist sie bei dir?".
func renderMissing(l i18n.Locale, v notify.View) notify.Text {
	t := notify.Text{Topic: i18n.T(l, i18n.NoticeTopicMissing, nil), Link: casePath(v.RelatedID)}
	f := strings.SplitN(v.Params.Before, "|", 3)
	if v.Student == nil || len(f) != 3 {
		return t
	}
	args := map[string]string{"name": v.Student.Name(), "first": v.Student.FirstName, "time": f[1], "site": f[2], "by": v.Params.Message}
	after := map[bool]i18n.Key{true: i18n.MissingAfterDrill, false: i18n.MissingAfterEmergency}[f[0] == drill]
	if f[2] != "" {
		after = map[bool]i18n.Key{true: i18n.MissingAfterDrillAt, false: i18n.MissingAfterEmergencyAt}[f[0] == drill]
	}
	args["after"] = i18n.T(l, after, args)
	how, rest, _ := strings.Cut(v.Params.After, "|")
	var key i18n.Key
	switch v.Params.Subject {
	case caseOpened:
		key = i18n.NoticeMissingOpened
	case caseParents:
		key = i18n.NoticeMissingParents
	case caseUndecided:
		key = i18n.NoticeMissingUndecided
	case caseUnreached:
		key = i18n.NoticeMissingUnreached
	case caseUnseen:
		args["at"] = rest
		key = i18n.NoticeMissingUnseen
	case casePolice:
		key = i18n.NoticeMissingPolice
	case casePoliceWait:
		key = i18n.NoticeMissingPoliceWait
	case caseWithParent:
		key = i18n.NoticeMissingWithParent
	case caseSeen:
		args["at"] = rest
		if key = i18n.NoticeMissingSeen; how != "PRESENT" {
			key = i18n.NoticeMissingLeft
		}
	default:
		switch {
		case how == outcomeWithParent:
			key = i18n.NoticeMissingClosedWith
		case rest != "":
			key = i18n.NoticeMissingClosedUntold
		default:
			key = i18n.NoticeMissingClosed
		}
	}
	t.What = i18n.T(l, key, args)
	return t
}
