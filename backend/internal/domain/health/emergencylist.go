package health

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/core/accesslog"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/importantinfo"
	"github.com/helios57/schulkern/backend/internal/core/lists"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	healthv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/health/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The pieces of a stream: a message of wsgrpc holds 256 KiB.
const (
	childrenPerPiece = 60
	bytesPerPiece    = 128 << 10
)

// sheet is the emergency list as a viewer reads it, by last name.
type sheet struct {
	rows []lists.EmergencyRow
	seen lists.Seen
	// read are the texts that stand on it and those that did not open, for the access log.
	read map[string]importantinfo.Text
}

// sheetOf reads the list for a viewer: the children with whom to call from the telephone list, and the important information where the guardians agree
// that it stands on a list on the wall. Of her own child somebody reads the text only with custody, and a child kept from her says what every child
// without a consent says.
func (s *EmergencyList) sheetOf(ctx context.Context, tx pgx.Tx, now time.Time, v lists.Viewer) (sheet, error) {
	list, seen, err := lists.Reader{Now: now, Duty: s.duty}.ToCall(ctx, tx, v, authz.ActionEmergencyList)
	if err != nil {
		return sheet{}, err
	}
	out := sheet{rows: make([]lists.EmergencyRow, len(list)), seen: seen, read: map[string]importantinfo.Text{}}
	ids, own := make([]string, len(list)), []string{}
	for i, c := range list {
		if ids[i] = c.ID; c.Own {
			own = append(own, c.ID)
		}
	}
	infos, err := importantinfo.OfEach(ctx, tx, s.keys, ids)
	if err != nil {
		return sheet{}, err
	}
	custodians, err := people.CustodiansOfEach(ctx, tx, duty.DayOf(now), own)
	if err != nil {
		return sheet{}, err
	}
	for i, c := range list {
		row := lists.EmergencyRow{Child: c}
		x := infos[c.ID]
		if c.Own && !slices.ContainsFunc(custodians[c.ID], func(g people.Custodian) bool { return g.UserID == v.UserID }) {
			row.Important = true
		} else if x.Stored {
			row.Important, row.Version = true, x.Version
			if x.OnList {
				row.Text = x.Value
				out.read[c.ID] = x.Text
			}
		}
		out.rows[i] = row
	}
	return out, nil
}

// narrow keeps the children of a site, a level and a class, "" for all, and with only those with important information.
func narrow(rows []lists.EmergencyRow, siteID, levelID, classID string, only bool) []lists.EmergencyRow {
	return slices.DeleteFunc(slices.Clone(rows), func(r lists.EmergencyRow) bool {
		return siteID != "" && r.SiteID != siteID || levelID != "" && r.LevelID != levelID || classID != "" && r.ClassID != classID || only && !r.Important
	})
}

// listed is the role in which somebody reads the list.
func listed(p session.Principal) string {
	switch {
	case p.Roles&authz.Office != 0:
		return officeRole(p)
	case p.Roles.Has(authz.RoleTeacher):
		return asTeacher
	}
	return asCare
}

// GetEmergencyList reads the list. See the contract in emergency_list.proto.
func (s *EmergencyList) GetEmergencyList(_ *healthv1.GetEmergencyListRequest, stream grpc.ServerStreamingServer[healthv1.GetEmergencyListResponse]) error {
	ctx := stream.Context()
	p, err := principal(ctx)
	if err != nil {
		return err
	}
	now := s.clock.Now()
	var got sheet
	var head *corev1.ListHead
	if err := s.access(ctx, func(tx pgx.Tx) error {
		if err := auth.StepUp(ctx, tx, p.SessionID, now); err != nil {
			return err
		}
		var err error
		if got, err = s.sheetOf(ctx, tx, now, lists.Viewer{UserID: p.UserID, Roles: p.Roles}); err != nil {
			return err
		}
		if head, err = (lists.Reader{Now: now, Duty: s.duty}).Head(ctx, tx, p.UserID, lists.ListEmergency, got.seen); err != nil {
			return err
		}
		e := accesslog.Entry{At: now, Actor: p.UserID, Role: listed(p), Action: accesslog.Read, Purpose: purposeList}
		return importantinfo.Record(ctx, tx, s.log, e, importantinfo.Field, got.read)
	}); err != nil {
		return s.done("reading the emergency list", err)
	}
	for rows := got.rows; ; {
		n := min(childrenPerPiece, len(rows))
		piece := &healthv1.GetEmergencyListResponse{Head: head}
		for _, r := range rows[:n] {
			piece.Children = append(piece.Children, &healthv1.EmergencyListChild{Child: r.Proto(), ClassId: r.ClassID, Important: r.Important, Text: r.Text})
		}
		if err := stream.Send(piece); err != nil {
			return err
		}
		if head, rows = nil, rows[n:]; len(rows) == 0 {
			return nil
		}
	}
}

// placeNames are the names of the places a list is narrowed to, in the order site, level, class; NOT_FOUND for one that is gone.
func placeNames(ctx context.Context, db people.Querier, siteID, levelID, classID string) ([]string, error) {
	out := []string{}
	for _, x := range []struct{ id, what, table string }{{siteID, "site", "sites"}, {levelID, "level", "school_levels"}, {classID, "class", "classes"}} {
		if x.id == "" {
			continue
		}
		if !isUUID(x.id) {
			return nil, invalid(x.what + "_id")
		}
		var name string
		err := db.QueryRow(ctx, `SELECT name FROM `+x.table+` WHERE `+x.what+`_id = $1::uuid`, x.id).Scan(&name)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, status.Error(codes.NotFound, x.what)
		}
		if err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	return out, nil
}

// printed is what a print leaves in the audit trail: what the list was narrowed to and how many children it holds, never whom.
type printed struct {
	Site     string `json:"site,omitempty"`
	Level    string `json:"level,omitempty"`
	Class    string `json:"class,omitempty"`
	Only     bool   `json:"only,omitempty"`
	Children int    `json:"children"`
	// Searched: the page was searched. For what stands nowhere (REQ-CUST-GOV-078).
	Searched bool `json:"searched,omitempty"`
}

// PrintEmergencyList renders the list and notes the print. See the contract in emergency_list.proto.
func (s *EmergencyList) PrintEmergencyList(req *healthv1.PrintEmergencyListRequest, stream grpc.ServerStreamingServer[healthv1.PrintEmergencyListResponse]) error {
	ctx := stream.Context()
	p, err := principal(ctx)
	if err != nil {
		return err
	}
	now := s.clock.Now()
	var name string
	var data []byte
	if err := s.access(ctx, func(tx pgx.Tx) error {
		if err := auth.StepUp(ctx, tx, p.SessionID, now); err != nil {
			return err
		}
		var err error
		name, data, err = s.print(ctx, tx, now, p, req)
		return err
	}); err != nil {
		return s.done("printing the emergency list", err)
	}
	for piece := range slices.Chunk(data, bytesPerPiece) {
		if err := stream.Send(&healthv1.PrintEmergencyListResponse{File: &corev1.ListFile{FileName: name, Data: piece}}); err != nil {
			return err
		}
		name = ""
	}
	return nil
}

func (s *EmergencyList) print(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, req *healthv1.PrintEmergencyListRequest) (string, []byte, error) {
	site, level, class, only := req.GetSiteId(), req.GetLevelId(), req.GetClassId(), req.GetOnlyImportant()
	search, err := lists.ReadSearch(req.GetSearch())
	if err != nil {
		return "", nil, err
	}
	places, err := placeNames(ctx, tx, site, level, class)
	if err != nil {
		return "", nil, err
	}
	// What the office compares later is read before what is printed: a change in between makes the print out of date at once, never unnoticed.
	all, err := s.sheetOf(ctx, tx, now, lists.Everybody)
	if err != nil {
		return "", nil, err
	}
	got, err := s.sheetOf(ctx, tx, now, lists.Viewer{UserID: p.UserID, Roles: p.Roles})
	if err != nil {
		return "", nil, err
	}
	// Of a child whom she reads about only as a guardian does, the paper says to ask, whether there is a text or not: what stands there would be the
	// numbers of one parent, or none, and everybody who reads the wall would take it for the whole.
	partly := false
	for i, r := range got.rows {
		if r.Own {
			got.rows[i] = lists.EmergencyRow{Child: lists.Child{ListedStudent: people.ListedStudent{ID: r.ID, FirstName: r.FirstName, LastName: r.LastName,
				SiteID: r.SiteID, LevelID: r.LevelID, ClassID: r.ClassID}}, Important: true, NameOnly: true}
			delete(got.read, r.ID)
		}
	}
	rows := lists.Found(search, narrow(got.rows, site, level, class, only), func(r lists.EmergencyRow) string { return r.ID })
	for _, r := range rows {
		partly = partly || r.NameOnly
	}
	if len(rows) == 0 {
		return "", nil, status.Error(codes.FailedPrecondition, "empty")
	}
	if req.GetByFirstName() {
		slices.SortStableFunc(rows, func(a, b lists.EmergencyRow) int { return people.Naturally(a.FirstName, b.FirstName) })
	}
	foot, err := readFoot(ctx, tx, false)
	if err != nil {
		return "", nil, err
	}
	page := foot.sheet(rows, places)
	page.Only, page.Search = only, search
	// A teacher whose school shows her only her own sites reads on the paper too which ones it holds.
	if site == "" && got.seen.OwnSite {
		head, err := (lists.Reader{Now: now, Duty: s.duty}).Head(ctx, tx, p.UserID, lists.ListEmergency, got.seen)
		if err != nil {
			return "", nil, err
		}
		var sites []string
		for _, x := range head.Sites {
			sites = append(sites, x.Name)
		}
		page.Places = append([]string{strings.Join(sites, ", ")}, places...)
	}
	name, data, err := lists.EmergencyPDF(ctx, tx, now, p.UserID, page)
	if err != nil {
		return "", nil, err
	}
	// Every print has an ID of its own: *Hängt nicht mehr* on a hint of the print before must not forget this one.
	// The office hears when this list is out of date, once it holds every child of its places: a teacher whose school shows her only her own sites may
	// have printed a part of it, and neither a print with a name alone nor one of a search is a list to hang up.
	if whole := narrow(all.rows, site, level, class, only); len(whole) == len(rows) && !partly && !search.On() {
		content, err := lists.Digest(foot.sheet(whole, places))
		if err != nil {
			return "", nil, err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO emergency_list_prints (site_id, level_id, class_id, only_important, content, printed_by, printed_at)
			VALUES (NULLIF($1, '')::uuid, NULLIF($2, '')::uuid, NULLIF($3, '')::uuid, $4, $5, $6::uuid, $7)
			ON CONFLICT (site_id, level_id, class_id, only_important) DO UPDATE SET print_id = DEFAULT, content = EXCLUDED.content, printed_by = EXCLUDED.printed_by, printed_at = EXCLUDED.printed_at`,
			site, level, class, only, content, p.UserID, now); err != nil {
			return "", nil, err
		}
	}
	what := printed{Only: only, Children: len(rows), Searched: search.On()}
	for _, x := range []struct {
		id string
		to *string
	}{{site, &what.Site}, {level, &what.Level}, {class, &what.Class}} {
		if x.id != "" {
			*x.to, places = places[0], places[1:]
		}
	}
	after, err := json.Marshal(what)
	if err != nil {
		return "", nil, err
	}
	if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.EmergencyListPrinted, SubjectKind: audit.KindSchool,
		SubjectID: audit.SchoolID, Field: fieldListPDF, After: string(after)}); err != nil {
		return "", nil, err
	}
	if err := importantChanged(ctx, tx, now, ""); err != nil {
		return "", nil, err
	}
	read := map[string]importantinfo.Text{}
	for _, r := range rows {
		if t, ok := got.read[r.ID]; ok {
			read[r.ID] = t
		}
	}
	e := accesslog.Entry{At: now, Actor: p.UserID, Role: listed(p), Action: accesslog.Export, Purpose: purposeList}
	return name, data, importantinfo.Record(ctx, tx, s.log, e, importantinfo.Field, read)
}

// GetEmergencyListTasks reads the open reports and the prints that are out of date. See the contract in emergency_list.proto.
func (s *EmergencyList) GetEmergencyListTasks(ctx context.Context, _ *healthv1.GetEmergencyListTasksRequest) (*healthv1.GetEmergencyListTasksResponse, error) {
	now := s.clock.Now()
	out := &healthv1.GetEmergencyListTasksResponse{}
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	err = s.access(ctx, func(tx pgx.Tx) error {
		// About a child kept from her, or one she has no custody of, she hears nothing here either.
		own, err := people.OwnChildren(ctx, tx, duty.DayOf(now), p.UserID)
		if err != nil {
			return err
		}
		for id := range own {
			custodians, err := people.CustodiansOf(ctx, tx, duty.DayOf(now), id)
			if err != nil {
				return err
			}
			if slices.ContainsFunc(custodians, func(g people.Custodian) bool { return g.UserID == p.UserID }) {
				delete(own, id)
			}
		}
		rows, err := tx.Query(ctx, `
			SELECT r.student_id::text, s.first_name || ' ' || s.last_name, r.reported_at FROM student_important_info_reports r JOIN students s USING (student_id)
			ORDER BY r.reported_at, r.student_id`)
		if err != nil {
			return err
		}
		var id, name string
		var at time.Time
		if _, err := pgx.ForEachRow(rows, []any{&id, &name, &at}, func() error {
			if own[id] {
				return nil
			}
			out.Reports = append(out.Reports, &healthv1.OpenImportantInfoReport{StudentId: id, StudentName: name, ReportedAt: timestamppb.New(at)})
			return nil
		}); err != nil {
			return err
		}
		// For whom a child is left out every list with her would look changed; she prints none either, somebody else in the office does.
		if len(people.LeftOut(ctx)) > 0 {
			return nil
		}
		out.Outdated, err = s.outdated(ctx, tx, now)
		return err
	})
	if err != nil {
		return nil, s.done("reading the tasks", err)
	}
	return out, nil
}

// outdated are the prints whose list says something else today.
func (s *EmergencyList) outdated(ctx context.Context, tx pgx.Tx, now time.Time) ([]*healthv1.OutdatedEmergencyList, error) {
	rows, err := tx.Query(ctx, `
		SELECT x.print_id::text, coalesce(x.site_id::text, ''), coalesce(x.level_id::text, ''), coalesce(x.class_id::text, ''), x.only_important, x.content, x.printed_at,
		       coalesce(u.first_name || ' ' || u.last_name, '')
		FROM emergency_list_prints x LEFT JOIN users u ON u.user_id = x.printed_by ORDER BY x.printed_at, x.print_id`)
	if err != nil {
		return nil, err
	}
	type hung struct {
		list    *healthv1.OutdatedEmergencyList
		content []byte
	}
	prints, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (hung, error) {
		h := hung{list: &healthv1.OutdatedEmergencyList{}}
		var at time.Time
		err := r.Scan(&h.list.PrintId, &h.list.SiteId, &h.list.LevelId, &h.list.ClassId, &h.list.OnlyImportant, &h.content, &at, &h.list.PrintedByName)
		h.list.PrintedAt = timestamppb.New(at)
		return h, err
	})
	if err != nil || len(prints) == 0 {
		return nil, err
	}
	all, err := s.sheetOf(ctx, tx, now, lists.Everybody)
	if err != nil {
		return nil, err
	}
	foot, err := readFoot(ctx, tx, false)
	if err != nil {
		return nil, err
	}
	var out []*healthv1.OutdatedEmergencyList
	for _, h := range prints {
		x := h.list
		if x.Places, err = placeNames(ctx, tx, x.SiteId, x.LevelId, x.ClassId); err != nil {
			return nil, err
		}
		content, err := lists.Digest(foot.sheet(narrow(all.rows, x.SiteId, x.LevelId, x.ClassId, x.OnlyImportant), x.Places))
		if err != nil {
			return nil, err
		}
		if bytes.Equal(content, h.content) {
			continue
		}
		out = append(out, x)
	}
	return out, nil
}

// TakeDownEmergencyList forgets a print. See the contract in emergency_list.proto.
func (s *EmergencyList) TakeDownEmergencyList(ctx context.Context, req *healthv1.TakeDownEmergencyListRequest) (*healthv1.TakeDownEmergencyListResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !isUUID(req.GetPrintId()) {
		return nil, invalid("print_id")
	}
	out := &healthv1.TakeDownEmergencyListResponse{}
	return out, s.done("taking a list down", s.command(ctx, p, req.GetIdempotencyKey(), "TakeDownEmergencyList", out, noRights, func(tx pgx.Tx, now time.Time) error {
		tag, err := tx.Exec(ctx, `DELETE FROM emergency_list_prints WHERE print_id = $1::uuid`, req.GetPrintId())
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return importantChanged(ctx, tx, now, "")
	}))
}

// noRights is for a command that the role alone allows.
func noRights(pgx.Tx, time.Time) error { return nil }

// foot is what stands below the printed list; "" is the wording it starts with.
type foot struct {
	phone, numbers, sentence string
	version                  int64
}

// sheet is a page with the foot below the children.
func (f foot) sheet(rows []lists.EmergencyRow, places []string) lists.EmergencySheet {
	return lists.EmergencySheet{Rows: rows, Places: places, SchoolPhone: f.phone, Numbers: f.numbers, Sentence: f.sentence}
}

func readFoot(ctx context.Context, db people.Querier, lock bool) (foot, error) {
	sql := `SELECT coalesce(phone, ''), coalesce(numbers, ''), coalesce(sentence, ''), row_version FROM emergency_list_settings`
	if lock {
		sql += ` FOR UPDATE`
	}
	var f foot
	err := db.QueryRow(ctx, sql).Scan(&f.phone, &f.numbers, &f.sentence, &f.version)
	return f, err
}

// GetEmergencyListSettings reads the foot in the language of the reader. See the contract in emergency_list.proto.
func (s *EmergencyList) GetEmergencyListSettings(ctx context.Context, _ *healthv1.GetEmergencyListSettingsRequest) (*healthv1.GetEmergencyListSettingsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &healthv1.GetEmergencyListSettingsResponse{}
	err = s.access(ctx, func(tx pgx.Tx) error {
		f, err := readFoot(ctx, tx, false)
		if err != nil {
			return err
		}
		locale, err := localeOf(ctx, tx, p.UserID)
		out.SchoolPhone, out.RowVersion = f.phone, f.version
		out.Numbers, out.Sentence = lists.EmergencyFoot(locale, f.numbers, f.sentence)
		return err
	})
	if err != nil {
		return nil, s.done("reading the foot of the list", err)
	}
	return out, nil
}

func localeOf(ctx context.Context, db people.Querier, userID string) (i18n.Locale, error) {
	var tag string
	err := db.QueryRow(ctx, `SELECT preferred_locale FROM users WHERE user_id = $1::uuid`, userID).Scan(&tag)
	return i18n.Parse(tag), err
}

// SaveEmergencyListSettings changes the foot. A text that is the wording the list starts with is not stored, so it goes on in the language of whoever
// prints. See the contract in emergency_list.proto.
func (s *EmergencyList) SaveEmergencyListSettings(ctx context.Context, req *healthv1.SaveEmergencyListSettingsRequest) (*healthv1.SaveEmergencyListSettingsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	next := foot{numbers: line(req.GetNumbers()), sentence: line(req.GetSentence())}
	if strings.TrimSpace(req.GetSchoolPhone()) != "" {
		var ok bool
		if next.phone, ok = people.NormalizePhone(req.GetSchoolPhone()); !ok {
			return nil, invalid("school_phone")
		}
	}
	switch {
	case utf8.RuneCountInString(next.numbers) > maxFoot:
		return nil, invalid("numbers")
	case utf8.RuneCountInString(next.sentence) > maxFoot:
		return nil, invalid("sentence")
	}
	out := &healthv1.SaveEmergencyListSettingsResponse{}
	return out, s.done("saving the foot of the list", s.command(ctx, p, req.GetIdempotencyKey(), "SaveEmergencyListSettings", out, noRights, func(tx pgx.Tx, now time.Time) error {
		was, err := readFoot(ctx, tx, true)
		if err != nil {
			return err
		}
		if was.version != req.GetRowVersion() {
			return status.Error(codes.Aborted, "stale")
		}
		locale, err := localeOf(ctx, tx, p.UserID)
		if err != nil {
			return err
		}
		numbers, sentence := lists.EmergencyFoot(locale, "", "")
		if next.numbers == numbers {
			next.numbers = ""
		}
		if next.sentence == sentence {
			next.sentence = ""
		}
		out.SavedAt = timestamppb.New(now)
		if next.phone == was.phone && next.numbers == was.numbers && next.sentence == was.sentence {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE emergency_list_settings SET phone = NULLIF($1, ''), numbers = NULLIF($2, ''), sentence = NULLIF($3, ''), row_version = row_version + 1`,
			next.phone, next.numbers, next.sentence); err != nil {
			return err
		}
		// Every list on a wall has the old foot now.
		if err := importantChanged(ctx, tx, now, ""); err != nil {
			return err
		}
		words := func(f foot) string {
			n, t := lists.EmergencyFoot(locale, f.numbers, f.sentence)
			return strings.TrimPrefix(lists.FormatPhone(f.phone)+" · ", " · ") + n + " · " + t
		}
		return audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.EmergencyListSettingsChanged, SubjectKind: audit.KindSchool,
			SubjectID: audit.SchoolID, Field: fieldFoot, Before: words(was), After: words(next)})
	}))
}

// line is a text of one line.
func line(s string) string { return strings.Join(strings.Fields(s), " ") }
