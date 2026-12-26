package comm

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/helios57/schulkern/backend/internal/core/lists"
	"github.com/helios57/schulkern/backend/internal/core/session"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

// The list of a round as the school reads it (REQ-CUST-COMM-027; UJ-04.S91, S94, E92; board ConferenceRounds).

// ListConferenceRounds lists the rounds of the caller: every one for the office, else those with a group whose list she reads.
func (s RoundService) ListConferenceRounds(ctx context.Context, req *commv1.ListConferenceRoundsRequest) (*commv1.ListConferenceRoundsResponse, error) {
	out := &commv1.ListConferenceRoundsResponse{}
	return out, s.read(ctx, "listing the rounds", func(tx pgx.Tx, p session.Principal, now time.Time) error {
		x, err := s.insightOf(ctx, tx, p.InView(req.GetView()), now)
		if err != nil {
			return err
		}
		all, err := readRounds(ctx, tx)
		if err != nil {
			return err
		}
		var mine []round
		for _, r := range all {
			if !x.office {
				children, err := roundChildren(ctx, tx, r.id)
				if err != nil {
					return err
				}
				if len(x.places(children)) == 0 {
					continue
				}
			}
			mine = append(mine, r)
		}
		// Those to come first, the next one at the top; then the past ones, the last one first.
		today := dayOf(now)
		slices.SortStableFunc(mine, func(a, b round) int {
			pastA, pastB := a.last().Before(today), b.last().Before(today)
			switch {
			case pastA != pastB && pastA:
				return 1
			case pastA != pastB:
				return -1
			case pastA:
				return b.first().Compare(a.first())
			}
			return a.first().Compare(b.first())
		})
		for _, r := range mine {
			out.Rounds = append(out.Rounds, r.wire())
		}
		v := &commv1.ConferenceView{}
		var status int32
		err = tx.QueryRow(ctx, `
			SELECT coalesce(round_id::text, ''), by_person, coalesce(site_id::text, ''), coalesce(level_id::text, ''), coalesce(person_id::text, ''), status FROM conference_list_views WHERE user_id = $1::uuid`,
			p.UserID).Scan(&v.RoundId, &v.ByPerson, &v.SiteId, &v.LevelId, &v.UserId, &status)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		v.Status = commv1.ConferenceStatus(status)
		out.Kept = v
		return err
	})
}

// SaveConferenceView keeps what the caller narrowed the list to.
func (s RoundService) SaveConferenceView(ctx context.Context, req *commv1.SaveConferenceViewRequest) (*commv1.SaveConferenceViewResponse, error) {
	out := &commv1.SaveConferenceViewResponse{}
	return out, s.command(ctx, req.GetIdempotencyKey(), "SaveConferenceView", out, func(tx pgx.Tx, p session.Principal, _ time.Time) error {
		v := req.GetChoice()
		for _, id := range []string{v.GetRoundId(), v.GetSiteId(), v.GetLevelId(), v.GetUserId()} {
			if id != "" && !isUUID(id) {
				return invalid("choice")
			}
		}
		if _, ok := statusTexts[v.GetStatus()]; !ok {
			return invalid("choice")
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO conference_list_views (user_id, round_id, by_person, site_id, level_id, person_id, status)
			VALUES ($1::uuid, NULLIF($2, '')::uuid, $3, NULLIF($4, '')::uuid, NULLIF($5, '')::uuid, NULLIF($6, '')::uuid, $7)
			ON CONFLICT (user_id) DO UPDATE SET round_id = EXCLUDED.round_id, by_person = EXCLUDED.by_person, site_id = EXCLUDED.site_id, level_id = EXCLUDED.level_id,
				person_id = EXCLUDED.person_id, status = EXCLUDED.status`,
			p.UserID, v.GetRoundId(), v.GetByPerson(), v.GetSiteId(), v.GetLevelId(), v.GetUserId(), int32(v.GetStatus()))
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23503" {
			return invalid("choice")
		}
		return err
	})
}

// roundRow is a row of the list with what it is sorted and printed by.
type roundRow struct {
	*commv1.ConferenceRow
	from time.Time
}

// rowsOf reads what the caller sees of a round. A child of her own stands there as a guardian reads it: her own conference alone, without a word of the team.
func (s *Service) rowsOf(ctx context.Context, tx pgx.Tx, now time.Time, r round, x insight) ([]roundRow, []roundChild, error) {
	children, err := roundChildren(ctx, tx, r.id)
	if err != nil {
		return nil, nil, err
	}
	reads, today := x.places(children), dayOf(now)
	separate, series := map[string]bool{}, []string{}
	for _, c := range children {
		separate[c.student] = c.separate
		if c.series != "" {
			series = append(series, c.series)
		}
	}
	all, err := parties(ctx, tx, today, separate)
	if err != nil {
		return nil, nil, err
	}
	booked, err := bookings(ctx, tx, today, `WHERE b.status = 'CONFIRMED' AND c.round_id = $1::uuid`, r.id)
	if err != nil {
		return nil, nil, err
	}
	said, err := answers(ctx, tx, series)
	if err != nil {
		return nil, nil, err
	}
	var out []roundRow
	for _, c := range children {
		g := r.group(c.group)
		own := x.own[c.student]
		if g == nil || !x.office && !reads[c.place()] {
			continue
		}
		row := func(p party) roundRow {
			w := &commv1.ConferenceRow{StudentId: c.student, StudentName: c.name, GroupId: c.group, LevelId: c.level, SiteId: c.site, GuardianNames: p.names, Separate: c.separate && !own, Manage: x.manages(c.student), Inside: x.inside(c)}
			for _, m := range c.team {
				w.Team = append(w.Team, &commv1.ConferencePerson{UserId: m.user, Name: m.name})
			}
			if w.Inside {
				w.Remark, w.Reason, w.Version, w.RoundTeam = c.remark, c.reason, c.version, w.Team
			}
			if w.Manage {
				w.GuardianIds = p.users
			}
			return roundRow{ConferenceRow: w}
		}
		with := func(w roundRow, b booking) roundRow {
			day := dayOf(b.slot.from)
			w.from, w.Day, w.StartsAt, w.EndsAt, w.BookingId, w.SlotId, w.Note = b.slot.from, wireDay(&day), hourOf(b.slot.from), hourOf(b.slot.to), b.id, b.slot.id, b.note
			w.Status = commv1.ConferenceStatus_CONFERENCE_STATUS_BOOKED
			if b.assigned {
				w.Status = commv1.ConferenceStatus_CONFERENCE_STATUS_ASSIGNED
			}
			if !b.slot.grouped { // a date of its own has the team that offered it
				w.Team = nil
				names := strings.Split(b.slot.teacherName, ", ")
				for i, u := range b.slot.people {
					w.Team = append(w.Team, &commv1.ConferencePerson{UserId: u, Name: names[i]})
				}
			}
			return w
		}
		list := all[c.student]
		if len(list) == 0 {
			list = []party{{student: c.student}} // nobody may confer about her: the school sees that she has none
		}
		var used []string
		for _, p := range list {
			if own && !p.has(x.user) {
				continue
			}
			w := row(p)
			if i := slices.IndexFunc(booked, func(b booking) bool { return b.student == c.student && p.meets(b.users) }); i >= 0 {
				out, used = append(out, with(w, booked[i])), append(used, booked[i].id)
				continue
			}
			a, until := answerOf(said, c.series, p, g.deadline)
			if own && a.kind != answerOther && a.kind != answerNone {
				continue // whether and how the school plans a conference is not for a parent
			}
			switch {
			case c.excluded:
				w.Status = commv1.ConferenceStatus_CONFERENCE_STATUS_NOT_INVITED
			case c.series == "":
			case a.kind == answerOther:
				w.Status, w.Note = commv1.ConferenceStatus_CONFERENCE_STATUS_OTHER, a.note
			case a.kind == answerNone:
				w.Status, w.Note = commv1.ConferenceStatus_CONFERENCE_STATUS_NONE, a.note
			case !g.forAll && today.After(until):
				w.Status = commv1.ConferenceStatus_CONFERENCE_STATUS_NOT_REGISTERED
			default:
				w.Status = commv1.ConferenceStatus_CONFERENCE_STATUS_OPEN
				w.Unplaced = c.unplaced
			}
			out = append(out, w)
		}
		// A conference of somebody who is in none of them any more, because a pickup restriction names her.
		for _, b := range booked {
			if b.student == c.student && len(b.users) > 0 && !slices.Contains(used, b.id) && (!own || slices.Contains(b.users, x.user)) {
				names := make([]string, len(b.names))
				for i, n := range b.names {
					names[i], _, _ = strings.Cut(n, " ")
				}
				out = append(out, with(row(party{users: b.users, names: names}), b))
			}
		}
	}
	slices.SortStableFunc(out, func(a, b roundRow) int {
		if a.from.IsZero() != b.from.IsZero() {
			if a.from.IsZero() {
				return 1
			}
			return -1
		}
		return cmp.Or(a.from.Compare(b.from), cmp.Compare(a.StudentName, b.StudentName))
	})
	return out, children, nil
}

// readRound is the round of a request for whoever may read something of it.
func (s *Service) readRound(ctx context.Context, tx pgx.Tx, now time.Time, id string, p session.Principal) (round, insight, []roundRow, []roundChild, error) {
	x, err := s.insightOf(ctx, tx, p, now)
	if err != nil {
		return round{}, x, nil, nil, err
	}
	if !isUUID(id) {
		return round{}, x, nil, nil, missing("round")
	}
	list, err := readRounds(ctx, tx, id)
	if err != nil {
		return round{}, x, nil, nil, err
	}
	if len(list) == 0 {
		return round{}, x, nil, nil, missing("round")
	}
	rows, children, err := s.rowsOf(ctx, tx, now, list[0], x)
	if err == nil && !x.office && len(x.places(children)) == 0 {
		err = missing("round")
	}
	return list[0], x, rows, children, err
}

// GetConferenceRound reads a round with its children.
func (s RoundService) GetConferenceRound(ctx context.Context, req *commv1.GetConferenceRoundRequest) (*commv1.GetConferenceRoundResponse, error) {
	out := &commv1.GetConferenceRoundResponse{}
	return out, s.read(ctx, "reading a round", func(tx pgx.Tx, p session.Principal, now time.Time) error {
		r, x, rows, children, err := s.readRound(ctx, tx, now, req.GetRoundId(), p.InView(req.GetView()))
		if err != nil {
			return err
		}
		out.Round, out.Office, out.UserId = r.wire(), x.office, p.UserID
		if out.Levels, err = namedPlaces(ctx, tx, levelsSQL); err != nil {
			return err
		}
		if out.Sites, err = namedPlaces(ctx, tx, sitesSQL); err != nil {
			return err
		}
		manages, team := x.office, map[string]bool{}
		for _, c := range children {
			manages = manages || x.manages(c.student)
			for _, m := range c.team {
				team[m.user] = true
			}
		}
		for _, w := range rows {
			out.Rows = append(out.Rows, w.ConferenceRow)
		}
		if manages {
			if out.Staff, err = readStaff(ctx, tx, now); err != nil {
				return err
			}
		}
		whose := []string{p.UserID}
		if x.office {
			whose = append(whose, keys(team)...)
		}
		days := []string{}
		for _, g := range r.groups {
			days = append(days, iso(g.day))
		}
		if team[p.UserID] {
			out.MayBlock = true
			for _, g := range r.groups {
				open, err := openOn(ctx, tx, p.UserID, g.day)
				if err != nil {
					return err
				}
				out.MayBlock = out.MayBlock && (x.office || !open)
			}
		}
		list, err := tx.Query(ctx, `
			SELECT busy_id::text, user_id::text, lower(period), upper(period) FROM conference_busy
			WHERE slot_id IS NULL AND user_id = ANY($1::uuid[]) AND (lower(period) AT TIME ZONE 'Europe/Zurich')::date = ANY($2::text[]::date[]) ORDER BY lower(period), user_id`, whose, days)
		if err != nil {
			return err
		}
		out.Blocks, err = pgx.CollectRows(list, func(r pgx.CollectableRow) (*commv1.ConferenceBlock, error) {
			b := &commv1.ConferenceBlock{}
			var from, to time.Time
			err := r.Scan(&b.BlockId, &b.UserId, &from, &to)
			day := dayOf(from)
			b.Day, b.StartsAt, b.EndsAt = wireDay(&day), hourOf(from), hourOf(to)
			return b, err
		})
		return err
	})
}

// ListChildConferences lists the conferences about a child that have taken place, as long as she is at the school (the retention deletes them afterwards).
func (s RoundService) ListChildConferences(ctx context.Context, req *commv1.ListChildConferencesRequest) (*commv1.ListChildConferencesResponse, error) {
	out := &commv1.ListChildConferencesResponse{}
	return out, s.read(ctx, "listing the conferences about a child", func(tx pgx.Tx, p session.Principal, now time.Time) error {
		student := req.GetStudentId()
		if !isUUID(student) {
			return denied("student")
		}
		x, err := s.insightOf(ctx, tx, p, now, student)
		if err != nil {
			return err
		}
		if !x.manages(student) {
			var member bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM conference_round_team WHERE student_id = $1::uuid AND user_id = $2::uuid)`, student, p.UserID).Scan(&member); err != nil {
				return err
			}
			if !member || x.own[student] {
				return denied("student")
			}
		}
		rows, err := tx.Query(ctx, `
			SELECT lower(s.period), coalesce(r.name, ''),
			       ARRAY(SELECT u.first_name || ' ' || u.last_name FROM conference_people(c.series_id) w JOIN users u ON u.user_id = w.user_id ORDER BY w.place, u.user_id),
			       ARRAY(SELECT u.first_name FROM conference_booking_attendees a JOIN users u USING (user_id) WHERE a.booking_id = b.booking_id ORDER BY u.last_name, u.first_name)
			FROM conference_bookings b JOIN conference_slots s USING (slot_id) JOIN conference_series c USING (series_id) LEFT JOIN conference_rounds r ON r.round_id = c.round_id
			WHERE b.student_id = $1::uuid AND b.status = 'CONFIRMED' AND upper(s.period) <= $2 ORDER BY lower(s.period) DESC`, student, now)
		if err != nil {
			return err
		}
		out.Conferences, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (*commv1.PastConference, error) {
			w := &commv1.PastConference{}
			var from time.Time
			err := r.Scan(&from, &w.RoundName, &w.Team, &w.GuardianNames)
			day := dayOf(from)
			w.Day, w.StartsAt = wireDay(&day), hourOf(from)
			return w, err
		})
		return err
	})
}

// ExportConferenceRoundPdf prints the list as the caller has narrowed it.
func (s RoundService) ExportConferenceRoundPdf(ctx context.Context, req *commv1.ExportConferenceRoundPdfRequest) (*commv1.ExportConferenceRoundPdfResponse, error) {
	out := &commv1.ExportConferenceRoundPdfResponse{}
	search, err := lists.ReadSearch(req.GetSearch())
	if err != nil {
		return nil, err
	}
	return out, s.read(ctx, "printing a round", func(tx pgx.Tx, p session.Principal, now time.Time) error {
		r, _, rows, _, err := s.readRound(ctx, tx, now, req.GetRoundId(), p.InView(req.GetView()))
		if err != nil {
			return err
		}
		rows = slices.DeleteFunc(rows, func(w roundRow) bool {
			if req.GetLevelId() != "" && w.LevelId != req.GetLevelId() || req.GetSiteId() != "" && w.SiteId != req.GetSiteId() ||
				req.GetStatus() != 0 && w.Status != req.GetStatus() ||
				req.GetUserId() != "" && !slices.ContainsFunc(w.Team, func(m *commv1.ConferencePerson) bool { return m.UserId == req.GetUserId() }) {
				return true
			}
			return false
		})
		rows = lists.Found(search, rows, func(w roundRow) string { return w.StudentId })
		// A list without anybody is printed as such: an error would tell somebody named in a pickup restriction that a child was left out.
		var where []string
		for _, x := range []struct{ id, sql string }{{req.GetSiteId(), sitesSQL}, {req.GetLevelId(), levelsSQL}} {
			all, err := namedPlaces(ctx, tx, x.sql)
			if err != nil {
				return err
			}
			for _, p := range all {
				if p.Id == x.id {
					where = append(where, p.Name)
				}
			}
		}
		look, err := lists.ReadLook(ctx, tx, now, p.UserID)
		if err != nil {
			return err
		}
		if search.On() {
			where = append(where, search.Line(look.Locale))
		}
		out.FileName = i18n.T(look.Locale, i18n.ConferencePDFFile, nil) + "-" + look.Now.Format(time.DateOnly) + ".pdf"
		out.Data = roundPDF(look, r, strings.Join(where, " · "), byWhom(rows, req.GetByPerson(), req.GetUserId()), req.GetByPerson())
		return nil
	})
}

// rowGroup is a heading of the printed list with its conferences.
type rowGroup struct {
	name string
	rows []roundRow
}

// byWhom groups the rows by the whole team, or by every person of it; only is one person alone.
func byWhom(rows []roundRow, person bool, only string) []rowGroup {
	var out []rowGroup
	put := func(name string, w roundRow) {
		i := slices.IndexFunc(out, func(g rowGroup) bool { return g.name == name })
		if i < 0 {
			i, out = len(out), append(out, rowGroup{name: name})
		}
		out[i].rows = append(out[i].rows, w)
	}
	for _, w := range rows {
		if !person {
			put(teamNames(w.ConferenceRow), w)
			continue
		}
		for _, m := range w.Team {
			if only == "" || m.UserId == only {
				put(m.Name, w)
			}
		}
	}
	slices.SortStableFunc(out, func(a, b rowGroup) int { return cmp.Compare(a.name, b.name) })
	return out
}

func teamNames(w *commv1.ConferenceRow) string {
	names := make([]string, len(w.Team))
	for i, m := range w.Team {
		names[i] = m.Name
	}
	return strings.Join(names, ", ")
}

var statusTexts = map[commv1.ConferenceStatus]i18n.Key{
	commv1.ConferenceStatus_CONFERENCE_STATUS_UNSPECIFIED:    i18n.ConferenceReady,
	commv1.ConferenceStatus_CONFERENCE_STATUS_BOOKED:         i18n.ConferenceBooked,
	commv1.ConferenceStatus_CONFERENCE_STATUS_ASSIGNED:       i18n.ConferenceAssigned,
	commv1.ConferenceStatus_CONFERENCE_STATUS_OTHER:          i18n.ConferenceOther,
	commv1.ConferenceStatus_CONFERENCE_STATUS_NONE:           i18n.ConferenceNone,
	commv1.ConferenceStatus_CONFERENCE_STATUS_OPEN:           i18n.ConferenceOpen,
	commv1.ConferenceStatus_CONFERENCE_STATUS_NOT_REGISTERED: i18n.ConferenceNotRegistered,
	commv1.ConferenceStatus_CONFERENCE_STATUS_NOT_INVITED:    i18n.ConferenceNotInvited,
}

// printed are the texts of a conference on paper. The internal remark and the reason of an exclusion are not among them, whoever prints.
func printed(l i18n.Locale, w roundRow) [6]string {
	when := ""
	if !w.from.IsZero() {
		when = readDay(iso(dayOf(w.from))) + "\n" + w.StartsAt + "–" + w.EndsAt
	}
	return [6]string{when, w.StudentName, strings.Join(w.GuardianNames, ", "), teamNames(w.ConferenceRow), i18n.T(l, statusTexts[w.Status], nil), w.Note}
}

// roundPDF draws the list: a heading per team or person, never at the foot of a page without its first conference.
func roundPDF(l lists.Look, r round, where string, groups []rowGroup, person bool) []byte {
	const size, lead, pad = 8.5, 10.5, 4.0
	columns := [6]float64{62, 95, 72, 105, 68, 0}
	width := pdf.PageWidth - 2*pdf.Margin
	columns[5] = width
	for _, w := range columns[:5] {
		columns[5] -= w
	}
	t := func(k i18n.Key) string { return i18n.T(l.Locale, k, nil) }
	how := i18n.ConferencePDFByTeam
	if person {
		how = i18n.ConferencePDFByPerson
	}
	lh := l.Letterhead()
	var pages []*pdf.Page
	var page *pdf.Page
	y := 0.0
	draw := func(cells [6][]string, bold bool) {
		x := pdf.Margin
		for i, lines := range cells {
			for j, text := range lines {
				page.TextIn(bold, size, x, y-float64(j+1)*lead+2, columns[i]-4, text)
			}
			x += columns[i]
		}
	}
	wrap := func(texts [6]string, bold bool) (out [6][]string, height float64) {
		lines := 1
		for i, text := range texts {
			out[i] = pdf.Wrap(text, columns[i]-5, size, bold, 0)
			lines = max(lines, len(out[i]))
		}
		return out, float64(lines)*lead + pad
	}
	head, headHeight := wrap([6]string{t(i18n.ConferencePDFTime), t(i18n.ConferencePDFChild), t(i18n.ConferencePDFParents), t(i18n.ConferencePDFTeam), t(i18n.ConferencePDFStatus), t(i18n.ConferencePDFNote)}, true)
	need := func(height float64) {
		if page != nil && y-height >= pdf.Margin {
			return
		}
		page = pdf.NewPage()
		pages = append(pages, page)
		y = pdf.PageHeight - pdf.Margin
		if len(pages) == 1 {
			y = page.Header(r.name, strings.Trim(where+" · "+t(how), " ·"), lh)
		}
		draw(head, true)
		y -= headHeight
		page.Line(pdf.Margin, y+1, pdf.PageWidth-pdf.Margin, y+1, .8)
	}
	need(headHeight)
	for _, g := range groups {
		for i, w := range g.rows {
			cells, height := wrap(printed(l.Locale, w), false)
			if i == 0 {
				need(lead + 10 + height)
				page.TextIn(true, 11, pdf.Margin, y-lead-3, width, g.name)
				y -= lead + 10
			}
			need(height)
			draw(cells, false)
			y -= height
			page.Line(pdf.Margin, y+1, pdf.PageWidth-pdf.Margin, y+1, .3)
		}
	}
	for i, p := range pages {
		p.Footer(lh, i+1, len(pages))
	}
	return pdf.Compose(pages)
}
