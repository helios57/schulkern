package papers

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/lists"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// roles are the names of somebody's roles for the access log.
func roles(p session.Principal) string {
	var out []string
	for _, x := range p.Roles.Each() {
		out = append(out, x.String())
	}
	return strings.Join(out, "|")
}

// deskRole is what somebody of the office is to a kind, "" for everybody else.
func deskRole(p session.Principal) string {
	switch {
	case p.Roles.Has(authz.RoleSchoolAdmin):
		return asAdmin
	case p.Roles.Has(authz.RoleSecretary):
		return asSecretary
	}
	return ""
}

// line is a person of the list with her states, by the kind.
type line struct {
	person
	states map[string]state
	record record
}

// lines are the people who are at the school, and of the team also who comes, with the kinds the caller reads: never a child of her own, and in the list of the team the secretariat not
// itself. Who has a kind that is not for her any more is listed with
// what is there.
func (s *Service) lines(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, sd *side) (c school, kinds []kind, out []line, err error) {
	if c, err = s.read(ctx, tx, now, sd, nil); err != nil {
		return c, nil, nil, err
	}
	sights, err := s.sights(ctx, tx, p, c)
	if err != nil {
		return c, nil, nil, err
	}
	for _, k := range c.kinds {
		if (sight{role: deskRole(p)}).reads(k) {
			kinds = append(kinds, k)
		}
	}
	ids := c.listed(func(x person) bool { return (x.here || x.coming()) && sights[x.ID].desk() })
	records, err := s.records(ctx, tx, sd, ids)
	if err != nil {
		return c, nil, nil, err
	}
	for _, id := range ids {
		x := line{person: c.people[id], states: map[string]state{}, record: records[id]}
		for _, k := range kinds {
			st := c.stands(k, x.person, x.record)
			if k.fits(x.person) && !k.stopped || st.status != corev1.DocumentStatus_DOCUMENT_STATUS_NONE {
				x.states[k.id] = st
			}
		}
		out = append(out, x)
	}
	return c, kinds, out, nil
}

// earlier are the school years before today's of which there is a document of the kind.
func (c school) earlier(k kind, r record) []string {
	var out []string
	add := func(day time.Time) {
		if name := c.years.nameOf(day); name != "" && day.Before(c.years.start()) && !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	for _, d := range r.files {
		if d.KindID == k.id && d.RemovedAt.IsZero() && !d.Blocked {
			add(d.Day)
		}
	}
	for _, m := range r.marks {
		if m.kind == k.id && m.what == onPaper {
			add(m.day)
		}
	}
	slices.Sort(out)
	return out
}

const perPiece = 200

func sideOf(isTeam bool) *side {
	if isTeam {
		return team
	}
	return children
}

// headOfTeam is the filter of the list of the team: the sites somebody can work at. Its choice is not kept.
func headOfTeam(ctx context.Context, tx pgx.Tx) (*corev1.ListHead, error) {
	rows, err := tx.Query(ctx, `SELECT site_id::text, name FROM sites ORDER BY lower(name)`)
	if err != nil {
		return nil, err
	}
	head := &corev1.ListHead{}
	head.Sites, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (*corev1.ListPlace, error) {
		p := &corev1.ListPlace{}
		return p, r.Scan(&p.Id, &p.Name)
	})
	return head, err
}

// ListDocumentStates reads the list of the office. See the contract in documents.proto.
func (s *Service) ListDocumentStates(req *corev1.ListDocumentStatesRequest, stream grpc.ServerStreamingServer[corev1.ListDocumentStatesResponse]) error {
	ctx := stream.Context()
	p, err := command.Principal(ctx)
	if err != nil {
		return err
	}
	piece := &corev1.ListDocumentStatesResponse{}
	var all []*corev1.DocumentStatePerson
	if err := s.run.Read(ctx, "listing how the documents stand", func(tx pgx.Tx, now time.Time) error {
		c, kinds, list, err := s.lines(ctx, tx, now, p, sideOf(req.GetTeam()))
		if err != nil {
			return err
		}
		if req.GetTeam() {
			piece.Head, err = headOfTeam(ctx, tx)
		} else {
			seen := lists.Seen{}
			for _, x := range list {
				seen.List = append(seen.List, x.ListedStudent)
			}
			piece.Head, err = (lists.Reader{Now: now}).Head(ctx, tx, p.UserID, lists.ListDocuments, seen)
		}
		if err != nil {
			return err
		}
		for _, k := range kinds {
			x := &corev1.DocumentStateKind{KindId: k.id, Name: k.name}
			if k.letters(sight{role: deskRole(p)}) {
				x.SendOn, x.DueOn, x.SentAt = command.WireDay(k.letter.sendOn), command.WireDay(k.letter.dueOn), stampOf(k.letter.sentAt)
			}
			piece.Kinds = append(piece.Kinds, x)
		}
		for _, x := range list {
			row := &corev1.DocumentStatePerson{FirstName: x.FirstName, LastName: x.LastName, ClassName: x.ClassName, SiteId: x.SiteID, LevelId: x.LevelID, Roles: session.Roles(x.roles), SiteIds: x.sites,
				StartsOn: command.WireDay(x.from)}
			if req.GetTeam() {
				row.UserId = x.ID
			} else {
				row.StudentId = x.ID
			}
			for i, k := range kinds {
				if st, ok := x.states[k.id]; ok {
					row.Marks = append(row.Marks, &corev1.DocumentStateMark{Kind: int32(i), Status: st.status, DatedOn: command.WireDay(st.day), RunningOut: st.runningOut, EndsOn: command.WireDay(st.ends),
						EarlierYears: c.earlier(k, x.record)})
				}
			}
			all = append(all, row)
		}
		return nil
	}); err != nil {
		return err
	}
	for {
		n := min(perPiece, len(all))
		piece.People = all[:n]
		if err := stream.Send(piece); err != nil {
			return err
		}
		if all = all[n:]; len(all) == 0 {
			return nil
		}
		piece = &corev1.ListDocumentStatesResponse{}
	}
}

// statusTexts are the words of the list.
var statusTexts = map[corev1.DocumentStatus]i18n.Key{
	corev1.DocumentStatus_DOCUMENT_STATUS_NONE:       i18n.DocumentsNone,
	corev1.DocumentStatus_DOCUMENT_STATUS_MISSING:    i18n.DocumentsMissing,
	corev1.DocumentStatus_DOCUMENT_STATUS_WAITING:    i18n.DocumentsWaiting,
	corev1.DocumentStatus_DOCUMENT_STATUS_FILED:      i18n.DocumentsFiled,
	corev1.DocumentStatus_DOCUMENT_STATUS_NOT_NEEDED: i18n.DocumentsNotNeeded,
}

// ExportDocumentStates prints the list as the page shows it. See the contract in documents.proto.
func (s *Service) ExportDocumentStates(ctx context.Context, req *corev1.ExportDocumentStatesRequest) (*corev1.ExportDocumentStatesResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	search, err := lists.ReadSearch(req.GetSearch())
	if err != nil {
		return nil, err
	}
	if _, ok := statusTexts[req.GetStatus()]; !ok && req.GetStatus() != corev1.DocumentStatus_DOCUMENT_STATUS_UNSPECIFIED {
		return nil, command.Invalid("status")
	}
	only := req.GetKindId()
	if only != "" {
		if only, err = canonical(only, "kind"); err != nil {
			return nil, err
		}
	}
	shown := map[string]bool{}
	for _, id := range req.GetIds() {
		shown[strings.ToLower(id)] = true
	}
	out := &corev1.ExportDocumentStatesResponse{}
	return out, s.run.Read(ctx, "printing how the documents stand", func(tx pgx.Tx, now time.Time) error {
		_, kinds, list, err := s.lines(ctx, tx, now, p, sideOf(req.GetTeam()))
		if err != nil {
			return err
		}
		look, err := lists.ReadLook(ctx, tx, now, p.UserID)
		if err != nil {
			return err
		}
		t := func(k i18n.Key) string { return i18n.T(look.Locale, k, nil) }
		sheet := lists.TextSheet{Title: t(i18n.DocumentsTitle), File: t(i18n.DocumentsFile), Heads: [3]string{t(i18n.DocumentsHeadName), t(i18n.DocumentsHeadStatus), t(i18n.DocumentsHeadClass)},
			Of: len(list), Search: search, Foot: t(i18n.DocumentsFoot)}
		if req.GetTeam() {
			sheet.Heads[2] = t(i18n.DocumentsHeadRoles)
		}
		names, err := settings.ReadRoleNames(ctx, tx)
		if err != nil {
			return err
		}
		slices.SortStableFunc(list, func(a, b line) int { return people.Naturally(a.LastName+" "+a.FirstName, b.LastName+" "+b.FirstName) })
		for _, x := range list {
			if !shown[x.ID] {
				continue
			}
			var texts []string
			for _, k := range kinds {
				st, ok := x.states[k.id]
				if !ok || only != "" && k.id != only || req.GetStatus() != 0 && st.status != req.GetStatus() {
					continue
				}
				text := k.name + ": " + t(statusTexts[st.status])
				if st.runningOut {
					text += " (" + st.ends.Format("02.01.2006") + ")"
				}
				texts = append(texts, text)
			}
			remark := x.ClassName
			if req.GetTeam() {
				remark = notify.RolesText(look.Locale, names, strings.Join(x.roles.Names(), ","))
			}
			if len(texts) > 0 {
				sheet.Rows = append(sheet.Rows, lists.TextRow{Name: x.LastName + " " + x.FirstName, Text: strings.Join(texts, "\n"), Remark: remark})
			}
		}
		out.FileName, out.Pdf, err = lists.TextsPDF(ctx, tx, now, p.UserID, sheet)
		return err
	})
}

// missing are the people from whom the kind is missing, nobody left out.
func (s *Service) missing(ctx context.Context, tx pgx.Tx, c school, k kind) ([]string, error) {
	ids := c.everybody(k.fits)
	records, err := s.records(ctx, tx, c.side, ids)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(ids, func(id string) bool { return !c.stands(k, c.people[id], records[id]).missing() }), nil
}

// letters says whether somebody of the office sends the letter of the kind: she checks it, it has a day, and somebody is asked for it who may know of it.
func (k kind) letters(st sight) bool {
	return st.checks(k) && !k.letter.sendOn.IsZero() && !k.stopped && !k.internal
}

// SendDocumentLetter sends the letter of a kind to everybody it is missing from. See the contract in documents.proto.
func (s *Service) SendDocumentLetter(ctx context.Context, req *corev1.SendDocumentLetterRequest) (*corev1.SendDocumentLetterResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	id, err := canonical(req.GetKindId(), "kind_id")
	if err != nil {
		return nil, err
	}
	out := &corev1.SendDocumentLetterResponse{}
	return out, s.run.Change(ctx, p, req.GetIdempotencyKey(), "SendDocumentLetter", out, func(tx pgx.Tx, now time.Time) error {
		if err := fresh(ctx, tx, now, p, sight{role: deskRole(p)}); err != nil {
			return err
		}
		k, err := hold(ctx, tx, id)
		if err != nil {
			return err
		}
		switch {
		case !(sight{role: deskRole(p)}).checks(k):
			return command.Missing("kind")
		case !k.letters(sight{role: deskRole(p)}):
			return command.Refused("no_letter")
		case !k.letter.sentAt.IsZero():
			return command.Refused("sent")
		}
		c, err := s.read(ctx, tx, now, k.side, nil)
		if err != nil {
			return err
		}
		late, err := s.missing(ctx, tx, c, k)
		if err != nil {
			return err
		}
		for _, id := range late {
			if err := tellOwn(ctx, tx, now, p.UserID, who{c.side, id}, KindLetter); err != nil {
				return err
			}
		}
		out.People = int32(len(late))
		if _, err := tx.Exec(ctx, `UPDATE document_kinds SET sent_at = $2, hinted_on = coalesce(hinted_on, $3), row_version = row_version + 1 WHERE kind_id = $1::uuid`, k.id, now, c.today); err != nil {
			return err
		}
		return announce(ctx, tx, now)
	})
}
