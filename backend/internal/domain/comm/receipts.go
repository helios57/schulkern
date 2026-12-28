package comm

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/core/childlists"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
)

// KindReminder: the author reminds the households that have not opened the announcement (slice 8A.2; Subject the title).
const KindReminder = "comm.reminder"

// MarkAnnouncementRead notes that the caller opened an announcement; the first time counts.
func (s AnnouncementService) MarkAnnouncementRead(ctx context.Context, req *commv1.MarkAnnouncementReadRequest) (*commv1.MarkAnnouncementReadResponse, error) {
	out := &commv1.MarkAnnouncementReadResponse{}
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	return out, s.done("marking an announcement read", pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		now := s.Clock.Now()
		r, err := s.readerOf(ctx, tx, p, now)
		if err != nil {
			return err
		}
		a, err := r.readableAny(ctx, tx, req.GetAnnouncementId(), "")
		if err != nil || a.state == draft {
			return err
		}
		tag, err := tx.Exec(ctx, `
			INSERT INTO read_receipts (announcement_id, user_id, first_read_at) VALUES ($1::uuid, $2::uuid, $3) ON CONFLICT DO NOTHING`, a.id, p.UserID, now)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return announce(ctx, tx, now, a.id, &commv1.AnnouncementChanged{AnnouncementId: a.id}, []string{p.UserID, a.manager}, scopeOffice)
	}))
}

// home is a household an announcement reached: its guardians who are told and their children concerned.
type home struct {
	guardians, absent, children []string
	// to are the guardians with access, each with the first of her own children concerned: whom a reminder to her is about.
	to   []recipient
	read *time.Time
	// seen: the caller of a command sees one of the children; a pickup restriction keeps none of them from her.
	seen bool
}

// counted is the counter of the households with someone who has access.
func counted(list []*home) (read, of int32) {
	for _, h := range list {
		if len(h.to) > 0 {
			of++
			if h.read != nil {
				read++
			}
		}
	}
	return read, of
}

// households reads the households the announcements reached, by announcement and in each by the first child's name, with the moment the
// first of their guardians opened it.
func households(ctx context.Context, tx pgx.Tx, today time.Time, ids []string) (map[string][]*home, error) {
	reached := map[string]map[string]bool{} // the students, by announcement
	names := map[string]string{}
	rows, err := tx.Query(ctx, `
		SELECT x.announcement_id::text, student_id::text, s.first_name FROM announcement_students x JOIN students s USING (student_id)
		WHERE x.announcement_id = ANY($1::uuid[]) AND x.left_on IS NULL`, ids)
	if err != nil {
		return nil, err
	}
	var id, student, name, user string
	if _, err := pgx.ForEachRow(rows, []any{&id, &student, &name}, func() error {
		if reached[id] == nil {
			reached[id] = map[string]bool{}
		}
		reached[id][student], names[student] = true, name
		return nil
	}); err != nil {
		return nil, err
	}
	guardians, err := told(ctx, tx, today, keys(names))
	if err != nil {
		return nil, err
	}
	read := map[[2]string]time.Time{}
	if rows, err = tx.Query(ctx, `SELECT announcement_id::text, user_id::text, first_read_at FROM read_receipts WHERE announcement_id = ANY($1::uuid[])`, ids); err != nil {
		return nil, err
	}
	var at time.Time
	if _, err := pgx.ForEachRow(rows, []any{&id, &user, &at}, func() error { read[[2]string{id, user}] = at; return nil }); err != nil {
		return nil, err
	}
	out := map[string][]*home{}
	for id, students := range reached {
		var here []guardian
		for _, g := range guardians {
			if students[g.student] {
				here = append(here, g)
			}
		}
		key, byKey := homes(here), map[string]*home{}
		for i, g := range here {
			h := byKey[key[i]]
			if h == nil {
				h = &home{}
				byKey[key[i]] = h
				out[id] = append(out[id], h)
			}
			switch {
			case !g.access:
				if !slices.Contains(h.absent, g.name) {
					h.absent = append(h.absent, g.name)
				}
			case !slices.ContainsFunc(h.to, func(r recipient) bool { return r.user == g.user }):
				h.to, h.guardians = append(h.to, recipient{user: g.user, student: g.student}), append(h.guardians, g.name)
				if t, ok := read[[2]string{id, g.user}]; ok && (h.read == nil || t.Before(*h.read)) {
					h.read = &t
				}
			}
			h.seen = h.seen || !slices.Contains(people.KeptBack(ctx), g.student)
			if n := names[g.student]; !slices.Contains(h.children, n) {
				h.children = append(h.children, n)
			}
		}
	}
	return out, nil
}

// receipts is the counter of whoever manages an announcement: which households have opened it, and the last reminder. Of the questions of a list she reads what the list
// shows her, and here no household.
func receipts(ctx context.Context, tx pgx.Tx, now time.Time, a record) (*commv1.ReadReceipts, []*home, error) {
	id := a.id
	var reached []string
	if a.kind != request {
		reached = []string{id}
	}
	all, err := households(ctx, tx, dayOf(now), reached)
	if err != nil {
		return nil, nil, err
	}
	out, list := &commv1.ReadReceipts{}, all[id]
	out.Read, out.Reachable = counted(list)
	for _, h := range list {
		x := &commv1.HouseholdReceipt{Guardians: h.guardians, Children: h.children, WithoutAccess: h.absent}
		if h.read != nil {
			x.ReadAt = timestamppb.New(*h.read)
		}
		out.Households = append(out.Households, x)
	}
	var last *time.Time
	if err := tx.QueryRow(ctx, `SELECT max(created_at) FROM comm_sendings WHERE related_id = $1::uuid AND kind = $2`, id, KindReminder).Scan(&last); err != nil {
		return nil, nil, err
	}
	if last != nil {
		out.RemindedAt = timestamppb.New(*last)
	}
	var form bool
	if err := tx.QueryRow(ctx, `SELECT kind = 'CONSENT' FROM announcements WHERE announcement_id = $1::uuid`, id).Scan(&form); err != nil || !form {
		return out, list, err
	}
	open, err := unanswered(ctx, tx, now, id)
	out.Unanswered = childrenOf(open)
	return out, list, err
}

// seen are the recipients who are told about a child whom the caller of a command sees (REQ-CUST-SAFE-012).
func seen(ctx context.Context, list []recipient) []recipient {
	kept := people.KeptBack(ctx)
	return slices.DeleteFunc(slices.Clone(list), func(r recipient) bool { return slices.Contains(kept, r.student) })
}

// childrenOf counts the children the people are told about.
func childrenOf(list []recipient) int32 {
	seen := map[string]bool{}
	for _, r := range list {
		seen[r.student] = true
	}
	return int32(len(seen))
}

// GetReadReceipts reads which households have opened an announcement.
func (s AnnouncementService) GetReadReceipts(ctx context.Context, req *commv1.GetReadReceiptsRequest) (*commv1.GetReadReceiptsResponse, error) {
	out := &commv1.GetReadReceiptsResponse{}
	return out, s.read(ctx, "reading the receipts", func(tx pgx.Tx, p session.Principal, now time.Time) error {
		a, err := load(ctx, tx, req.GetAnnouncementId(), "")
		if err != nil {
			return err
		}
		if !a.managedBy(p) {
			return denied("announcement")
		}
		out.Receipts, _, err = receipts(ctx, tx, now, a)
		return err
	})
}

// RemindUnread reminds the households that have not opened the announcement, every guardian who is told once.
func (s AnnouncementService) RemindUnread(ctx context.Context, req *commv1.RemindUnreadRequest) (*commv1.RemindUnreadResponse, error) {
	out := &commv1.RemindUnreadResponse{}
	// How many have not answered the questions of a list tells who was asked: the log keeps it also when the reminder is refused, once for the click.
	click := canonical(req.GetIdempotencyKey())
	if err := s.opened(ctx, "reading whom a reminder reaches", func(tx pgx.Tx, p session.Principal, now time.Time) error {
		a, err := loadAny(ctx, tx, req.GetAnnouncementId(), "")
		if err != nil || a.kind != request || !a.managedBy(p) || click == "" {
			return nil // the command says what is wrong
		}
		if p.ViaAPIKey() {
			return denied("browser_only") // like ListRequestService
		}
		_, err = s.tells(ctx, tx, p, now, a, click)
		return err
	}); err != nil {
		return nil, err
	}
	return out, s.command(ctx, req.GetIdempotencyKey(), "RemindUnread", out, func(tx pgx.Tx, p session.Principal, now time.Time) error {
		a, err := loadAny(ctx, tx, req.GetAnnouncementId(), " FOR UPDATE OF a")
		if err != nil {
			return err
		}
		switch {
		case !a.managedBy(p):
			return denied("announcement")
		case a.state != published:
			return refused("not_published")
		case a.overOn(dayOf(now)):
			return refused("over")
		}
		if err := s.follow(ctx, tx, now, a, false); err != nil {
			return err
		}
		var to []recipient
		if a.kind == consent {
			// A form asks for an answer, not for a look: whoever read it and did not answer is reminded too.
			if to, err = unanswered(ctx, tx, now, a.id); err != nil {
				return err
			}
			if out.Reminded = childrenOf(seen(ctx, to)); out.Reminded == 0 {
				to = nil // a reminder would tell that somebody whom she does not see has not answered
			}
		} else if a.kind == request {
			if a.answerUntil.Before(dayOf(now)) {
				return refused("over")
			}
			sight, err := s.tells(ctx, tx, p, now, a, click)
			if err != nil {
				return err
			}
			families, err := missingFamilies(ctx, tx, now, a.id, sight.Sees)
			if err != nil {
				return err
			}
			for _, u := range families {
				if len(reachable([]*childlists.Unit{u})) > 0 && !sight.Hers(u) && slices.ContainsFunc(u.Students, sight.ReadsAnswers) {
					out.Reminded++
				}
			}
			if out.Reminded > 0 { // else a click would tell that only her own family is missing
				to = reachable(families)
			}
		} else {
			_, list, err := receipts(ctx, tx, now, a)
			if err != nil {
				return err
			}
			for _, h := range list {
				if h.read == nil && len(h.to) > 0 {
					if h.seen {
						out.Reminded++
					}
					to = append(to, h.to...)
				}
			}
			if out.Reminded == 0 {
				to = nil
			}
		}
		if len(to) == 0 && (a.kind == consent || a.kind == request) {
			return refused("all_answered")
		}
		if len(to) == 0 {
			return refused("all_read")
		}
		if err := send(ctx, tx, now, p.UserID, KindReminder, a.id, notify.Params{Subject: a.title, Before: aboutRequest(a), From: dayText(a.answerUntil)}, oncePerPerson(to)); err != nil {
			return err
		}
		// A child who joined since gets the event itself, not a reminder of it.
		if err := s.follow(ctx, tx, now, a, true); err != nil {
			return err
		}
		if out.Receipts, _, err = receipts(ctx, tx, now, a); err != nil {
			return err
		}
		return announce(ctx, tx, now, a.id, &commv1.AnnouncementChanged{AnnouncementId: a.id}, []string{a.manager}, scopeOffice)
	}, func(tx pgx.Tx, p session.Principal, now time.Time) (err error) {
		a, err := loadAny(ctx, tx, req.GetAnnouncementId(), "")
		if err != nil {
			return err
		}
		if !a.managedBy(p) {
			return denied("announcement")
		}
		out.Receipts, _, err = receipts(ctx, tx, now, a)
		return err
	})
}
