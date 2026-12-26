package safety

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// KindMissing is a notice about a child who is missing after an alarm (subject the child, related the case), which nobody mutes. Params.Subject says what
// happened, Before is "DRILL|14:21|Lernwil", After the state and the time of a sighting as "PRESENT|14:12" ("HERE|10:00" for one of the check-in, "|14:12" for one that was taken back) or how the case ended ("FOUND",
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
	caseAgain      = "again"
	caseUnreached  = "unreached"
	caseClosed     = "closed"
	// caseEscalated calls the office: nobody of the guardians has answered. caseHint is what a guardian says who is linked for information only.
	caseEscalated = "escalated"
	caseHint      = "hint"
)

// outcomeWasHere is a case of the check-in that ended because somebody had seen the child before she was missed: nobody has found her.
const outcomeWasHere = "WAS_HERE"

// seenHere is, in a notice, a sighting of the check-in, not one at the assembly point.
const seenHere = "HERE"

// Who hears of it (PROFILES §3, *Changes and who is informed*); $1 is the case, $2 now, $3 the bit of the school admins.
const (
	adminsOf = `SELECT user_id FROM users WHERE roles_at(user_id, roles, $2) & $3 <> 0`
	// A case of the check-in that a guardian answers in time, or that a late arrival closes, never called the office: then the school admins hear nothing of it.
	calledOf = ` AND EXISTS (SELECT 1 FROM missing_child_cases WHERE case_id = $1::uuid
		AND (source = 'EVACUATION' OR escalated_at IS NOT NULL OR parents_wait_since IS NOT NULL OR police_at IS NOT NULL))`
	staffOf     = adminsOf + calledOf + ` UNION SELECT user_id FROM missing_child_told WHERE case_id = $1::uuid AND NOT parent UNION SELECT opened_by FROM missing_child_cases WHERE case_id = $1::uuid`
	parentsOf   = `SELECT user_id FROM missing_child_told WHERE case_id = $1::uuid AND parent`
	everybodyOf = staffOf + ` UNION ` + parentsOf
	// owedTheEnd is everybody who knows of the case, but for those whose last word about the child is an end since it was opened: they have read it on another
	// case of hers. An end from before says nothing about this one.
	owedTheEnd = `SELECT k.user_id FROM (` + everybodyOf + `) k WHERE NOT EXISTS (SELECT 1 FROM missing_child_words w JOIN missing_child_cases m USING (student_id)
		WHERE m.case_id = $1::uuid AND w.user_id = k.user_id AND w.word = 'ENDED' AND w.told_at >= m.opened_at)`
)

// officeOf are the school admins and the secretary.
var officeOf = adminsOf + ` UNION SELECT user_id FROM users WHERE roles_at(user_id, roles, $2) & ` + strconv.Itoa(int(authz.RoleSecretary)) + ` <> 0`

// heardOtherwise are those who know of the case, and have heard last that somebody has seen the child, or how a case of hers ended.
func heardOtherwise(c *missingCase) string {
	return `SELECT k.user_id FROM (` + readersOf(c) + `) k JOIN missing_child_words w USING (user_id) JOIN missing_child_cases m USING (student_id) WHERE m.case_id = $1::uuid AND w.word <> 'MISSING'`
}

// unseenBy are those who know of the case, and have not heard since it was opened that somebody has seen the child, or how a case of hers ended.
func unseenBy(c *missingCase) string {
	return `SELECT k.user_id FROM (` + readersOf(c) + `) k WHERE NOT EXISTS (SELECT 1 FROM missing_child_words w JOIN missing_child_cases m USING (student_id)
		WHERE m.case_id = $1::uuid AND w.user_id = k.user_id AND w.word <> 'MISSING' AND w.told_at >= m.opened_at)`
}

// readersOf is everybody who knows of the case. Guardians who know of her case of a day before hear nothing of the one that took its place while somebody has yet
// to decide whether they are told.
func readersOf(c *missingCase) string {
	if c.undecided() {
		return staffOf
	}
	return everybodyOf
}

// tellCase writes one notice to each of them; whom a pickup restriction names for the child gets none (notify.Batch).
func tellCase(ctx context.Context, tx pgx.Tx, now time.Time, actor string, c *missingCase, what, who string) error {
	if who == everybodyOf {
		who = readersOf(c)
	}
	users, err := audience(ctx, tx, now, c.id, who)
	if err != nil {
		return err
	}
	_, err = tellThem(ctx, tx, now, actor, c, what, users)
	return err
}

// audience are the accounts that hear of a case.
func audience(ctx context.Context, tx pgx.Tx, now time.Time, id, who string) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT u.user_id::text FROM users u JOIN (`+who+`) w USING (user_id) WHERE u.status <> 'LOCKED' AND $1::uuid IS NOT NULL AND $2::timestamptz IS NOT NULL AND $3::int IS NOT NULL ORDER BY 1`,
		id, now, int32(authz.RoleSchoolAdmin))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// tellThem writes one notice to each of the accounts; the answer are those that got it.
func tellThem(ctx context.Context, tx pgx.Tx, now time.Time, actor string, c *missingCase, what string, users []string) ([]string, error) {
	kind := emergency
	switch {
	case c.source == sourceGone:
		kind = sourceGone
	case c.source == sourceRollCall:
		kind = sourceRollCall + strconv.Itoa(c.half)
	case c.drill:
		kind = drill
	}
	params := notify.Params{Subject: what, Before: strings.Join([]string{kind, clockOf(c.since), c.site}, "|")}
	switch what {
	case caseSeen:
		how := c.seenState
		if c.seenHere {
			how = seenHere
		}
		params.After, params.Message = how+"|"+clockAt(c.seenAt), c.seenBy
	case caseUnseen:
		params.After = "|" + c.unseen
	case caseClosed:
		params.After, params.Message = c.outcome, c.outcomeName
		if c.outcome == outcomeLate {
			params.Message = c.outcomeNote
		}
		if c.wasHere() {
			params.After, params.Message = outcomeWasHere, clockOf(*c.found)
		}
		if c.parentsTold == nil {
			var alarmed bool // also on another case of hers that was open beside this one; a guardian who is linked for information only is no parent
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM missing_child_cases WHERE student_id = $1::uuid AND parents_told_at IS NOT NULL AND coalesce(closed_at >= $2, true))`,
				c.student, c.opened).Scan(&alarmed); err != nil {
				return nil, err
			}
			if !alarmed {
				params.After += "|untold"
			}
		}
	case caseWithParent, caseHint:
		if err := tx.QueryRow(ctx, `SELECT first_name || ' ' || last_name FROM users WHERE user_id = $1::uuid`, actor).Scan(&params.Message); err != nil {
			return nil, err
		}
	}
	batch := notify.NewBatch(actor, now)
	told, err := batch.Add(ctx, tx, notify.Notice{Kind: KindMissing, SubjectKind: notify.SubjectStudent, SubjectID: c.student, RelatedID: c.id, Params: params}, users...)
	if err != nil {
		return nil, err
	}
	if err := batch.Close(ctx, tx); err != nil {
		return nil, err
	}
	return told, lastWord(ctx, tx, now, actor, c, what, told)
}

// lastWord stores what each of them has heard last of the child; whoever says it knows it without a notice. SEEN is that somebody has seen her, or that a parent
// has her, while the case stays open: the end is still to come, and an end that somebody has heard since the last open case began stays. That the police
// is informed, or that somebody has to call or to decide, takes neither back, and whoever decides that the parents are told knows no more than before. What a guardian says who is linked for information only changes nothing.
func lastWord(ctx context.Context, tx pgx.Tx, now time.Time, actor string, c *missingCase, what string, told []string) error {
	word, keep := "MISSING", []string{}
	switch what {
	case casePolice, casePoliceWait, caseEscalated, caseUndecided, caseUnreached:
		keep = append(append(keep, told...), actor)
	case caseParents:
		keep = append(keep, actor)
	case caseHint:
		return nil
	case caseSeen, caseWithParent:
		word = "SEEN"
	case caseClosed:
		word = "ENDED"
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO missing_child_words (student_id, user_id, word, told_at)
		SELECT $1::uuid, u.user_id, $4, $5 FROM users u WHERE u.user_id = ANY($2::uuid[]) OR u.user_id = NULLIF($3, '')::uuid
		ON CONFLICT (student_id, user_id) DO UPDATE SET word = EXCLUDED.word, told_at = EXCLUDED.told_at
		WHERE missing_child_words.user_id::text <> ALL($6::text[]) AND EXCLUDED.word <> 'SEEN' OR missing_child_words.word = 'MISSING'
		   OR missing_child_words.told_at < (SELECT max(opened_at) FROM missing_child_cases WHERE student_id = $1::uuid AND closed_at IS NULL)`, c.student, told, actor, word, now, keep)
	return err
}

// handOver puts everybody who still waits for the end of a case on the open cases of the child, because one of them took its place: there they read the end, and
// can open what they read. It lets nobody in whom a pickup restriction names.
func handOver(ctx context.Context, tx pgx.Tx, now time.Time, c *missingCase) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO missing_child_told (case_id, user_id, parent)
		SELECT m.case_id, k.user_id, EXISTS (SELECT 1 FROM missing_child_told t WHERE t.case_id = $1::uuid AND t.user_id = k.user_id AND t.parent)
		FROM missing_child_cases m CROSS JOIN (`+owedTheEnd+`) k
		WHERE m.student_id = $4::uuid AND m.closed_at IS NULL AND k.user_id IS NOT NULL AND NOT pickup_restricted(m.student_id, k.user_id, daterange($5::date, NULL))
		ON CONFLICT (case_id, user_id) DO UPDATE SET parent = missing_child_told.parent OR EXCLUDED.parent`, c.id, now, int32(authz.RoleSchoolAdmin), c.student, command.Today(now))
	return err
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
	roll := strings.HasPrefix(f[0], sourceRollCall)
	if roll {
		after = map[bool]i18n.Key{true: i18n.MissingAtMorning, false: i18n.MissingAtAfternoon}[strings.HasSuffix(f[0], "1")]
	} else if f[0] == sourceGone {
		after = i18n.MissingGone
	}
	args["after"] = i18n.T(l, after, args)
	how, rest, _ := strings.Cut(v.Params.After, "|")
	var key i18n.Key
	switch v.Params.Subject {
	case caseOpened:
		key = i18n.NoticeMissingOpened
	case caseParents:
		switch {
		case roll && strings.HasSuffix(f[0], "1"):
			key = i18n.NoticeMissingNotArrived
		case roll:
			key = i18n.NoticeMissingNotAfternoon
		case f[0] == sourceGone:
			key = i18n.NoticeMissingGone
		default:
			key = i18n.NoticeMissingParents
		}
	case caseEscalated:
		key = i18n.NoticeMissingEscalated
	case caseHint:
		key = i18n.NoticeMissingHint
	case caseUndecided:
		key = i18n.NoticeMissingUndecided
	case caseUnreached:
		key = i18n.NoticeMissingUnreached
	case caseUnseen:
		args["at"] = rest
		key = i18n.NoticeMissingUnseen
	case caseAgain:
		key = i18n.NoticeMissingAgain
	case casePolice:
		key = i18n.NoticeMissingPolice
	case casePoliceWait:
		key = i18n.NoticeMissingPoliceWait
	case caseWithParent:
		key = i18n.NoticeMissingWithParent
	case caseSeen:
		args["at"] = rest
		key = map[string]i18n.Key{storedState[statePresent]: i18n.NoticeMissingSeen, storedState[stateNotHere]: i18n.NoticeMissingLeft, seenHere: i18n.NoticeMissingHere}[how]
	default:
		switch {
		case how == outcomeWithParent:
			key = i18n.NoticeMissingClosedWith
		case how == outcomeLate:
			key = i18n.NoticeMissingClosedLate
		case how == outcomeWasHere:
			key = i18n.NoticeMissingClosedWasHere
		case how == outcomeExcused:
			key = i18n.NoticeMissingClosedExcused
		case how == outcomeReported:
			key = i18n.NoticeMissingClosedReported
		case rest != "":
			key = i18n.NoticeMissingClosedUntold
		default:
			key = i18n.NoticeMissingClosed
		}
	}
	t.What = i18n.T(l, key, args)
	return t
}
