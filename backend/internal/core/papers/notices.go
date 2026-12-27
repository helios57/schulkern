package papers

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
)

// Category is the topic of the notices, for which a person chooses how the email comes.
const Category = "documents"

// The kinds of notices (PROFILES §3, *Changes and who is informed*). None names the kind of a document or a file, in no channel: the page shows it.
const (
	// KindSent tells the office that a family sent a document.
	KindSent = Category + ".sent"
	// KindReturned tells the guardians that the office sent one back.
	KindReturned = Category + ".returned"
	// KindRemoved tells the guardian who sent a document that the office deleted it.
	KindRemoved = Category + ".removed"
	// KindLetter tells the guardians that the school needs a document.
	KindLetter = Category + ".letter"
	// KindReminder tells them that it is still missing.
	KindReminder = Category + ".reminder"
	// KindExpires tells them that one runs out.
	KindExpires = Category + ".expires"
	// KindDue tells the office that a letter is to go out today, KindOverdue that documents are missing after the deadline, KindEnding that some run out.
	KindDue     = Category + ".due"
	KindOverdue = Category + ".overdue"
	KindEnding  = Category + ".ending"
)

// ofTeam is the kind of notice in the place of one of the above when it is about a member of the team: she reads it herself, and it names nobody.
func ofTeam(kind string) string { return Category + ".team_" + strings.TrimPrefix(kind, Category+".") }

// The pages the notices lead to.
const (
	ownPage  = "/papers"
	listPage = "/papers/list"
	teamPage = "/papers/team"
)

// tell sends a notice about a child; without one, or about a member of the team, one that names nobody.
func tell(ctx context.Context, tx pgx.Tx, now time.Time, actor string, w who, kind string, to ...string) error {
	n := notify.Notice{Kind: kind, SubjectKind: notify.SubjectAccount}
	if w.side == team {
		n.Kind = ofTeam(kind)
	} else if w.id != "" {
		n.SubjectKind, n.SubjectID = notify.SubjectStudent, w.id
	}
	batch := notify.NewBatch(actor, now)
	if _, err := batch.Add(ctx, tx, n, to...); err != nil {
		return err
	}
	return batch.Close(ctx, tx)
}

// tellOwn tells the guardians with custody, or the member of the team; with names only those of them.
func tellOwn(ctx context.Context, tx pgx.Tx, now time.Time, actor string, w who, kind string, only ...string) error {
	to, err := w.circle(ctx, tx, now)
	if err != nil {
		return err
	}
	if len(only) > 0 {
		to = slices.DeleteFunc(to, func(id string) bool { return !slices.Contains(only, id) })
	}
	return tell(ctx, tx, now, actor, w, kind, to...)
}

// tellDesk tells whoever checks the documents of a kind; about a child never who reads about her only as a guardian, about a member of the team never herself.
func tellDesk(ctx context.Context, tx pgx.Tx, now time.Time, actor string, w who, k kind, what string) error {
	to, err := desk(ctx, tx, now, w, k)
	if err != nil {
		return err
	}
	return tell(ctx, tx, now, actor, w, what, to...)
}

// desk are of the children the secretaries where the kind is theirs to check, and the school admins where it is not or there is no secretary for it; of the team the school
// admins always, and the secretaries besides where the kind is theirs to check.
func desk(ctx context.Context, tx pgx.Tx, now time.Time, w who, k kind) ([]string, error) {
	of := func(role authz.Role) ([]string, error) { return officers(ctx, tx, now, w, role) }
	switch {
	case w.side == team && k.office == officeChecks:
		return of(authz.Office)
	case w.side == children && k.office == officeChecks:
		if to, err := of(authz.RoleSecretary); err != nil || len(to) > 0 {
			return to, err
		}
	}
	return of(authz.RoleSchoolAdmin)
}

// officers are the active accounts with one of the roles; about a child without who reads about her only as a guardian, about a member of the team without herself.
func officers(ctx context.Context, tx pgx.Tx, now time.Time, w who, role authz.Role) ([]string, error) {
	kept := map[string]bool{w.id: true}
	if w.side == children && w.id != "" {
		all, err := people.KeptFrom(ctx, tx, command.Today(now), []string{w.id})
		if err != nil {
			return nil, err
		}
		for id, is := range all[w.id] {
			kept[id] = is
		}
	}
	rows, err := tx.Query(ctx, `SELECT user_id::text FROM users WHERE roles_at(user_id, roles, $2) & $1 <> 0 AND status = 'ACTIVE' ORDER BY user_id`, int32(role), now)
	if err != nil {
		return nil, err
	}
	to, err := pgx.CollectRows(rows, pgx.RowTo[string])
	return slices.DeleteFunc(to, func(id string) bool { return kept[id] }), err
}
