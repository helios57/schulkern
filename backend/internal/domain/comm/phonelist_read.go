package comm

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/lists"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
)

// PhoneListService implements the service of the same name: *Telefonnummern zum Abmachen* (slices 8A.10 and 9B.8; REQ-CUST-COMM-017, -019). A list
// holds the numbers that were released for it, and nothing of the contact data. Who reads which list is decided in one place (book), who decides for a
// child in another (keepsNumbers); the pages, the file and the changes all ask them.
type PhoneListService struct {
	commv1.UnimplementedPhoneListServiceServer
	*Service
}

const (
	perLevel = "LEVEL"
	perClass = "CLASS"
	// maxPhoneEntries is the most the school can allow for a child.
	maxPhoneEntries = 5
)

var phonePers = map[string]commv1.PhoneListPer{perLevel: commv1.PhoneListPer_PHONE_LIST_PER_LEVEL, perClass: commv1.PhoneListPer_PHONE_LIST_PER_CLASS}

// phoneEntry is a number released for a child.
type phoneEntry struct {
	id, student, label, number, by string
	// numberBy is the account of the guardian who entered it herself.
	numberBy string
	at       time.Time
	version  int64
	byOffice bool
}

// phoneEntries reads the entries of the children in the order they were released. Those of somebody whom the school does not
// hand the child over to (isHers) are left out: they are on no list (REQ-CUST-SAFE-012).
func phoneEntries(ctx context.Context, db querier, students []string, notTo map[string][]people.NotTo) (map[string][]phoneEntry, error) {
	rows, err := db.Query(ctx, `
		SELECT e.entry_id::text, e.student_id::text, e.label, e.number, coalesce(e.number_by::text, ''),
		       coalesce(u.first_name || ' ' || u.last_name, ''), e.released_at, e.row_version, e.by_office
		FROM phone_entries e LEFT JOIN users u ON u.user_id = e.released_by WHERE e.student_id = ANY($1::uuid[]) ORDER BY e.entry_id`, students)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (e phoneEntry, err error) {
		return e, r.Scan(&e.id, &e.student, &e.label, &e.number, &e.numberBy, &e.by, &e.at, &e.version, &e.byOffice)
	})
	if err != nil {
		return nil, err
	}
	out := map[string][]phoneEntry{}
	for _, e := range list {
		if !isHers(e, notTo[e.student]) {
			out[e.student] = append(out[e.student], e)
		}
	}
	return out, nil
}

// isHers reports whether an entry is the number of somebody of the notes of its child: she entered it herself, it is hers in the contact data, or the
// label is her name.
func isHers(e phoneEntry, notTo []people.NotTo) bool {
	return slices.ContainsFunc(notTo, func(n people.NotTo) bool {
		return e.numberBy != "" && e.numberBy == n.UserID || slices.Contains(n.Phones, e.number) || people.SameName(e.label, n.Name)
	})
}

// phoneBook is what somebody may read: the children of the school in their lists.
type phoneBook struct {
	rules rules
	seen  lists.Seen
	// own are her children as a guardian, notTo whom the school does not hand each child over to.
	own   map[string]bool
	notTo map[string][]people.NotTo
	// sites are the names by ID, none while the school has only one site.
	sites, levels map[string]string
	entries       map[string][]phoneEntry
}

// listOf is the list a child belongs to.
func (b phoneBook) listOf(c people.ListedStudent) string {
	if b.rules.phonePer == perClass {
		return c.ClassID
	}
	return c.SiteID + "." + c.LevelID
}

// place is the site and the level or the class of the list of a child.
func (b phoneBook) place(c people.ListedStudent) (site, name string) {
	if b.rules.phonePer == perClass {
		return b.sites[c.SiteID], c.ClassName
	}
	return b.sites[c.SiteID], b.levels[c.LevelID]
}

// book reads the lists for a person in the capacity of the action. A list with a child whom the school does not hand over to her is left out as a
// whole; the entries of her other children on it are hers to keep all the same (REQ-CUST-SAFE-012).
func (s PhoneListService) book(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, action authz.Action) (phoneBook, error) {
	b := phoneBook{own: map[string]bool{}, sites: map[string]string{}, levels: map[string]string{}}
	var err error
	if b.rules, err = readRules(ctx, tx, ""); err != nil || !b.rules.phoneList {
		return b, err
	}
	today := dayOf(now)
	if b.seen, err = (lists.Reader{Now: now, Duty: s.Duty}).Enrolled(ctx, tx, lists.Viewer{UserID: p.UserID, Roles: p.Roles}, action); err != nil {
		return b, err
	}
	if p.Roles.Has(authz.RoleGuardian) {
		r, err := people.GuardianRelations(ctx, tx, today, p.UserID)
		if err != nil {
			return b, err
		}
		for id := range r.Guardian {
			b.own[id] = true
		}
	}
	sites, err := people.Sites(ctx, tx)
	if err != nil {
		return b, err
	}
	for _, x := range sites {
		if len(sites) > 1 {
			b.sites[x.ID] = x.Name
		}
	}
	levels, err := settings.ReadLevels(ctx, tx)
	if err != nil {
		return b, err
	}
	for _, l := range levels {
		b.levels[l.ID] = l.Name
	}
	ids := make([]string, len(b.seen.List))
	for i, c := range b.seen.List {
		ids[i] = c.ID
	}
	if b.notTo, err = people.NotHandedTo(ctx, tx, ids); err != nil {
		return b, err
	}
	shut := map[string]bool{}
	for _, c := range b.seen.List {
		if people.NamesAccount(b.notTo[c.ID], p.UserID) {
			shut[b.listOf(c)] = true
		}
	}
	b.seen.List = slices.DeleteFunc(b.seen.List, func(c people.ListedStudent) bool {
		return people.NamesAccount(b.notTo[c.ID], p.UserID) || action != authz.ActionPhoneEntries && shut[b.listOf(c)]
	})
	slices.SortStableFunc(b.seen.List, func(x, y people.ListedStudent) int {
		return cmp.Or(strings.Compare(strings.ToLower(x.FirstName), strings.ToLower(y.FirstName)), strings.Compare(strings.ToLower(x.LastName), strings.ToLower(y.LastName)))
	})
	b.entries, err = phoneEntries(ctx, tx, ids, b.notTo)
	return b, err
}

// pupil is a child as the list shows her; without a number she is on none.
func (b phoneBook) pupil(c people.ListedStudent) *commv1.PhoneListPupil {
	out := &commv1.PhoneListPupil{StudentId: c.ID, FirstName: c.FirstName, LastName: c.LastName}
	for _, e := range b.entries[c.ID] {
		out.Numbers = append(out.Numbers, &commv1.PhoneNumber{Label: e.label, Number: e.number})
	}
	return out
}

// groups are the lists of her children, the youngest child's first as her other pages have them.
func (b phoneBook) groups() []*commv1.PhoneListGroup {
	mine := slices.DeleteFunc(slices.Clone(b.seen.List), func(c people.ListedStudent) bool { return !b.own[c.ID] })
	slices.SortStableFunc(mine, func(x, y people.ListedStudent) int {
		if x.BirthDate == nil || y.BirthDate == nil {
			return 0
		}
		return y.BirthDate.Compare(*x.BirthDate)
	})
	var out []*commv1.PhoneListGroup
	for _, c := range mine {
		id := b.listOf(c)
		i := slices.IndexFunc(out, func(g *commv1.PhoneListGroup) bool { return g.Id == id })
		if i < 0 {
			i = len(out)
			g := &commv1.PhoneListGroup{Id: id}
			g.Site, g.Name = b.place(c)
			out = append(out, g)
		}
		out[i].Children = append(out[i].Children, c.FirstName)
	}
	return out
}

// GetPhoneList reads a list for a guardian.
func (s PhoneListService) GetPhoneList(ctx context.Context, req *commv1.GetPhoneListRequest) (*commv1.GetPhoneListResponse, error) {
	out := &commv1.GetPhoneListResponse{}
	return out, s.read(ctx, "reading the phone list", func(tx pgx.Tx, p session.Principal, now time.Time) error {
		b, err := s.book(ctx, tx, p, now, authz.ActionPhoneList)
		if err != nil || !b.rules.phoneList {
			return err
		}
		out.Groups = b.groups()
		if req.GetListId() == "" && len(out.Groups) == 0 && p.Roles.Has(authz.RoleGuardian) {
			return nil // every list with a child of hers also holds one whom the school does not hand over to her, or she has none here
		}
		at := slices.IndexFunc(out.Groups, func(g *commv1.PhoneListGroup) bool { return req.GetListId() == "" || g.Id == req.GetListId() })
		if at < 0 {
			return denied("list")
		}
		out.Offered, out.ListId = true, out.Groups[at].Id
		for _, c := range b.seen.List {
			if x := b.pupil(c); b.listOf(c) == out.ListId && len(x.Numbers) > 0 {
				out.Pupils = append(out.Pupils, x)
			}
		}
		return nil
	})
}

// GetSchoolPhoneList reads every list for teachers and the office.
func (s PhoneListService) GetSchoolPhoneList(ctx context.Context, _ *commv1.GetSchoolPhoneListRequest) (*commv1.GetSchoolPhoneListResponse, error) {
	out := &commv1.GetSchoolPhoneListResponse{}
	return out, s.read(ctx, "reading the phone lists", func(tx pgx.Tx, p session.Principal, now time.Time) error {
		b, err := s.book(ctx, tx, p, now, authz.ActionPhoneSchool)
		if err != nil || !b.rules.phoneList {
			return err
		}
		out.Offered, out.CanEnter, out.Per = true, isOffice(p), phonePers[b.rules.phonePer]
		if out.Head, err = (lists.Reader{Now: now, Duty: s.Duty}).Head(ctx, tx, p.UserID, lists.ListNumbers, b.seen); err != nil {
			return err
		}
		for _, c := range b.seen.List {
			if x := b.pupil(c); len(x.Numbers) > 0 || out.CanEnter {
				x.SiteId, x.LevelId, x.ClassName = c.SiteID, c.LevelID, c.ClassName
				out.Pupils = append(out.Pupils, x)
			}
		}
		return nil
	})
}

// ExportPhoneListPdf renders a list as a PDF.
func (s PhoneListService) ExportPhoneListPdf(ctx context.Context, req *commv1.ExportPhoneListPdfRequest) (*commv1.ExportPhoneListPdfResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	search, err := lists.ReadSearch(req.GetSearch())
	if err != nil {
		return nil, err
	}
	out := &commv1.ExportPhoneListPdfResponse{}
	err = pgx.BeginTxFunc(ctx, s.Pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead}, func(tx pgx.Tx) error {
		now := s.Clock.Now()
		action := authz.ActionPhoneList
		staff := req.GetListId() == "" && authz.Allow(authz.Subject{UserID: p.UserID, Roles: p.Roles}, authz.ActionPhoneSchool)
		if staff {
			action = authz.ActionPhoneSchool
		}
		b, err := s.book(ctx, tx, p, now, action)
		if err != nil {
			return err
		}
		if !b.rules.phoneList {
			return refused("not_offered")
		}
		site, place := b.sites[req.GetSiteId()], b.levels[req.GetLevelId()]
		if !staff {
			mine := b.groups()
			at := slices.IndexFunc(mine, func(g *commv1.PhoneListGroup) bool { return g.Id == req.GetListId() })
			if at < 0 {
				return denied("list")
			}
			site, place = mine[at].Site, mine[at].Name
		}
		asked := func(c people.ListedStudent) bool {
			if !staff {
				return b.listOf(c) == req.GetListId()
			}
			return (req.GetSiteId() == "" || c.SiteID == req.GetSiteId()) && (req.GetLevelId() == "" || c.LevelID == req.GetLevelId())
		}
		var groups []lists.NumberGroup
		at := map[string]int{}
		children, of := 0, 0
		for _, c := range b.seen.List {
			x := b.pupil(c)
			if len(x.Numbers) == 0 || !asked(c) {
				continue
			}
			if of++; !search.Has(c.ID) {
				continue
			}
			id := b.listOf(c)
			if _, ok := at[id]; !ok {
				where, name := b.place(c)
				at[id] = len(groups)
				groups = append(groups, lists.NumberGroup{Name: strings.Trim(where+" · "+name, " ·")})
			}
			row := lists.NumberRow{Name: x.FirstName + " " + x.LastName}
			for _, n := range x.Numbers {
				row.Numbers = append(row.Numbers, [2]string{n.Label, n.Number})
			}
			groups[at[id]].Rows = append(groups[at[id]].Rows, row)
			children++
		}
		if children == 0 {
			return refused("empty")
		}
		slices.SortStableFunc(groups, func(x, y lists.NumberGroup) int { return strings.Compare(x.Name, y.Name) })
		if out.FileName, out.Data, err = lists.NumbersPDF(ctx, tx, now, p.UserID, site, place, search, groups); err != nil || !staff {
			return err
		}
		what, err := json.Marshal(lists.Export{Site: site, Level: place, Children: children, Of: of})
		if err != nil {
			return err
		}
		return audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.NumberListPrinted, SubjectKind: audit.KindSchool,
			SubjectID: audit.SchoolID, Field: "number_list_pdf", After: string(what)})
	})
	return out, s.done("exporting the phone list", err)
}

// GetPhoneEntries reads the entries to keep.
func (s PhoneListService) GetPhoneEntries(ctx context.Context, req *commv1.GetPhoneEntriesRequest) (*commv1.GetPhoneEntriesResponse, error) {
	out := &commv1.GetPhoneEntriesResponse{}
	return out, s.read(ctx, "reading the entries of the phone list", func(tx pgx.Tx, p session.Principal, now time.Time) error {
		if req.GetStudentId() != "" && !isUUID(req.GetStudentId()) {
			return invalid("student_id")
		}
		b, err := s.book(ctx, tx, p, now, authz.ActionPhoneEntries)
		if err != nil || !b.rules.phoneList {
			return err
		}
		asked := slices.DeleteFunc(slices.Clone(b.seen.List), func(c people.ListedStudent) bool {
			return c.ID != req.GetStudentId() && (req.GetStudentId() != "" || !b.own[c.ID])
		})
		ids := make([]string, len(asked))
		for i, c := range asked {
			ids[i] = c.ID
		}
		may, asOffice, err := keepsNumbers(ctx, tx, p, dayOf(now), ids, b.notTo)
		if err != nil {
			return err
		}
		read, err := column(ctx, tx, `SELECT entry_id::text FROM phone_entry_seen WHERE user_id = $1::uuid`, p.UserID)
		if err != nil {
			return err
		}
		for _, c := range asked {
			if !may[c.ID] {
				continue
			}
			x := &commv1.PhoneEntryChild{StudentId: c.ID, FirstName: c.FirstName, Name: c.FirstName + " " + c.LastName}
			x.Site, x.Group = b.place(c)
			for _, e := range b.entries[c.ID] {
				x.Entries = append(x.Entries, &commv1.PhoneEntry{Id: e.id, Label: e.label, Number: e.number, Version: e.version, By: e.by, At: timestamppb.New(e.at),
					ByOffice: e.byOffice, New: e.byOffice && !asOffice[c.ID] && !slices.Contains(read, e.id)})
			}
			out.Children = append(out.Children, x)
		}
		if len(out.Children) == 0 {
			if req.GetStudentId() != "" {
				return denied("student")
			}
			return nil
		}
		out.Offered, out.TextVersion, out.Most, out.Per = true, phoneText, int32(b.rules.phoneMost), phonePers[b.rules.phonePer]
		return nil
	})
}
