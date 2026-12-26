package lists

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/contacts"
	"github.com/helios57/schulkern/backend/internal/core/dbfail"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// Service implements ContactListService.
type Service struct {
	corev1.UnimplementedContactListServiceServer
	pool  *pgxpool.Pool
	clock clock.Clock
	log   *slog.Logger
	duty  *duty.Hooks
}

// NewService returns the service. hooks may be nil.
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger, hooks *duty.Hooks) *Service {
	return &Service{pool: pool, clock: c, log: log, duty: hooks}
}

// The pieces of a stream: a message of wsgrpc holds 256 KiB.
const (
	childrenPerPiece = 100
	bytesPerPiece    = 128 << 10
)

func isUUID(s string) bool {
	_, err := uuid.Parse(s)
	return err == nil
}

func invalid(field string) error { return status.Error(codes.InvalidArgument, field) }

// caller is the signed-in person, when the action is hers; the RPC rule says the same.
func caller(ctx context.Context, action authz.Action) (session.Principal, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return p, status.Error(codes.Unauthenticated, "no session")
	}
	if !authz.Allow(authz.Subject{UserID: p.UserID, Roles: p.Roles}, action) {
		return p, status.Error(codes.PermissionDenied, "lists")
	}
	return p, nil
}

func viewer(p session.Principal) Viewer { return Viewer{UserID: p.UserID, Roles: p.Roles} }

// done maps an error to the answer; what a list holds never reaches the log.
func (s *Service) done(what string, err error) error {
	if err == nil {
		return nil
	}
	var field contacts.InvalidError
	var used *contacts.RoleInUseError
	switch {
	case errors.As(err, &field):
		return invalid(field.Field)
	case errors.As(err, &used):
		return status.Error(codes.FailedPrecondition, fmt.Sprintf("role_in_use:%d:%s", used.People, used.Name))
	case errors.Is(err, settings.ErrStale):
		return status.Error(codes.Aborted, "stale")
	case errors.Is(err, contacts.ErrUnknown):
		return status.Error(codes.NotFound, "person")
	}
	if st, ok := status.FromError(err); ok {
		return st.Err()
	}
	return dbfail.Internal(s.log, "lists", what, err)
}

// read runs do on one state of the database.
func (s *Service) read(ctx context.Context, do func(tx pgx.Tx, r Reader) error) error {
	r := Reader{Now: s.clock.Now(), Duty: s.duty}
	return pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error { return do(tx, r) })
}

// command runs a change once per idempotency key (PROTO-CONTRACTS §4). What is kept with the key is the key alone: no name, no number.
func (s *Service) command(ctx context.Context, p session.Principal, id, method string, do func(tx pgx.Tx, now time.Time) error) error {
	if !isUUID(id) {
		return invalid("idempotency_key")
	}
	now := s.clock.Now()
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('command:' || $1))`, id); err != nil {
			return err
		}
		var owner, stored string
		err := tx.QueryRow(ctx, `SELECT user_id::text, method FROM processed_commands WHERE idempotency_key = $1::uuid`, id).Scan(&owner, &stored)
		if err == nil {
			if owner != p.UserID || stored != method {
				return invalid("idempotency_key")
			}
			return nil // done before
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err := do(tx, now); err != nil {
			return err
		}
		if err := people.AskAgain(ctx, tx); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO processed_commands (idempotency_key, user_id, method, response, created_at) VALUES ($1::uuid, $2::uuid, $3, '', $4)`,
			id, p.UserID, method, now)
		return err
	})
}

// GetPhoneList reads the telephone list. See the contract in lists.proto.
func (s *Service) GetPhoneList(_ *corev1.GetPhoneListRequest, stream grpc.ServerStreamingServer[corev1.GetPhoneListResponse]) error {
	ctx := stream.Context()
	p, err := caller(ctx, authz.ActionContactLists)
	if err != nil {
		return err
	}
	var list []Child
	head := &corev1.ListHead{}
	if err := s.read(ctx, func(tx pgx.Tx, r Reader) error {
		children, seen, err := r.Phones(ctx, tx, viewer(p))
		if err != nil {
			return err
		}
		list = children
		head, err = r.head(ctx, tx, p.UserID, ListPhones, seen)
		return err
	}); err != nil {
		return s.done("the telephone list", err)
	}
	for {
		n := min(childrenPerPiece, len(list))
		piece := &corev1.GetPhoneListResponse{Head: head}
		for _, c := range list[:n] {
			piece.Children = append(piece.Children, c.proto())
		}
		if err := stream.Send(piece); err != nil {
			return err
		}
		if head, list = nil, list[n:]; len(list) == 0 {
			return nil
		}
	}
}

func (r Reader) head(ctx context.Context, db people.Querier, userID, list string, seen Seen) (*corev1.ListHead, error) {
	scope, err := r.ScopeOf(ctx, db, userID, list)
	if err != nil {
		return nil, err
	}
	sites, levels, err := places(ctx, db, seen.List)
	if err != nil {
		return nil, err
	}
	head := &corev1.ListHead{Scope: scope.proto(), OwnSiteOnly: seen.OwnSite, NoOwnSite: seen.NoSite, OthersOnly: len(seen.List) == 0 && seen.Others,
		Children: int32(len(seen.List))}
	for _, x := range sites {
		head.Sites = append(head.Sites, &corev1.ListPlace{Id: x.ID, Name: x.Name})
	}
	for _, l := range levels {
		head.Levels = append(head.Levels, &corev1.ListPlace{Id: l.ID, Name: l.Name})
	}
	return head, nil
}

func (s Scope) proto() *corev1.ListScope {
	return &corev1.ListScope{SiteId: s.SiteID, LevelId: s.LevelID, Chosen: s.Chosen}
}

func (c Child) proto() *corev1.PhoneListChild {
	out := &corev1.PhoneListChild{StudentId: c.ID, FirstName: c.FirstName, LastName: c.LastName, BirthDate: localDate(c.BirthDate), ClassName: c.ClassName,
		SiteId: c.SiteID, LevelId: c.LevelID, Mobile: c.Mobile, Emails: c.Emails, NotTo: c.NotTo, OwnChild: c.Own}
	for _, h := range c.Homes {
		home := &corev1.PhoneListHome{Phones: h.Phones, Guardians: h.Guardians}
		if a := h.Address; !a.Empty() {
			home.Address = &corev1.Address{Street: a.Street, BuildingNumber: a.BuildingNumber, PostalCode: a.PostalCode, Town: a.Town, CountryCode: a.CountryCode}
		}
		out.Homes = append(out.Homes, home)
	}
	for _, p := range c.Persons {
		out.Persons = append(out.Persons, p.proto())
	}
	return out
}

func (p Person) proto() *corev1.ContactPerson {
	out := &corev1.ContactPerson{Id: p.ID, Guardian: p.Guardian, RoleId: p.RoleID, Role: p.Role, FirstName: p.FirstName, LastName: p.LastName, Email: p.Email,
		NoCustody: p.NoCustody, Forbidden: p.Forbidden}
	for _, n := range p.Phones {
		out.Phones = append(out.Phones, &corev1.Phone{Kind: corev1.PhoneKind(corev1.PhoneKind_value["PHONE_KIND_"+n.Kind]), Number: n.Number})
	}
	return out
}

func localDate(t *time.Time) *commonv1.LocalDate {
	if t == nil {
		return nil
	}
	return &commonv1.LocalDate{Year: int32(t.Year()), Month: int32(t.Month()), Day: int32(t.Day())}
}

// place returns the name of the site or level with the ID, "" for "". hold keeps the row until the commit, for a choice that names it.
func place(ctx context.Context, db people.Querier, what, id string, hold bool) (string, error) {
	if id == "" {
		return "", nil
	}
	if !isUUID(id) {
		return "", invalid(what + "_id")
	}
	table := map[string]string{"site": "sites", "level": "school_levels"}[what]
	lock := ""
	if hold {
		lock = " FOR SHARE"
	}
	var name string
	err := db.QueryRow(ctx, `SELECT name FROM `+table+` WHERE `+what+`_id = $1::uuid`+lock, id).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", status.Error(codes.NotFound, what)
	}
	if err != nil {
		return "", fmt.Errorf("lists: reading a %s: %w", what, err)
	}
	return name, nil
}

// SetListScope saves the caller's own choice for a list. See the contract in lists.proto.
func (s *Service) SetListScope(ctx context.Context, req *corev1.SetListScopeRequest) (*corev1.SetListScopeResponse, error) {
	list := strings.TrimPrefix(req.GetList().String(), "LIST_KIND_")
	action, ok := ScopeLists[list]
	if !ok {
		return nil, invalid("list")
	}
	// Whoever may read the list keeps a choice for it.
	p, err := caller(ctx, action)
	if err != nil {
		return nil, err
	}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SetListScope", func(tx pgx.Tx, now time.Time) error {
		if _, err := place(ctx, tx, "site", req.GetSiteId(), true); err != nil {
			return err
		}
		if _, err := place(ctx, tx, "level", req.GetLevelId(), true); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO contact_list_scopes (user_id, list, site_id, level_id, updated_at) VALUES ($1::uuid, $2, NULLIF($3, '')::uuid, NULLIF($4, '')::uuid, $5)
			ON CONFLICT (user_id, list) DO UPDATE SET site_id = EXCLUDED.site_id, level_id = EXCLUDED.level_id, updated_at = EXCLUDED.updated_at`,
			p.UserID, list, req.GetSiteId(), req.GetLevelId(), now)
		return err
	})
	if err != nil {
		return nil, s.done("saving a choice", err)
	}
	return &corev1.SetListScopeResponse{Scope: Scope{SiteID: req.GetSiteId(), LevelID: req.GetLevelId(), Chosen: true}.proto()}, nil
}

// Export is what a download of a list leaves in the audit trail: what the page was narrowed to and how many children the file holds, never whom.
type Export struct {
	Site     string `json:"site,omitempty"`
	Level    string `json:"level,omitempty"`
	Year     string `json:"year,omitempty"`
	Children int    `json:"children"`
	// Of is how many children the site and the level have; more than Children when the page was searched.
	Of    int  `json:"of"`
	Coach bool `json:"coach,omitempty"`
	// bySite and byLevel: the reader's children are at several sites and of several levels, so the line under the title says which.
	bySite, byLevel bool
	// prepared: the list is of the school year in preparation, and the file says so.
	prepared bool
	// search is what the page was searched for; it goes into the head of the file and never into the audit row.
	search Search
}

// picked returns the children of the site and the level among those the viewer may see, in the order of the IDs, and how many there are in all.
func picked[T any](list []T, student func(T) people.ListedStudent, siteID, levelID string, ids []string) (out []T, of int) {
	at := map[string]T{}
	for _, c := range list {
		if s := student(c); (siteID == "" || s.SiteID == siteID) && (levelID == "" || s.LevelID == levelID) {
			at[s.ID] = c
		}
	}
	of = len(at)
	for _, id := range ids {
		if c, ok := at[id]; ok {
			out = append(out, c)
			delete(at, id)
		}
	}
	return out, of
}

func checkIDs(ids []string) error {
	if len(ids) == 0 || slices.ContainsFunc(ids, func(id string) bool { return !isUUID(id) }) {
		return invalid("student_ids")
	}
	return nil
}

// export renders a list in the transaction that writes its audit row, so a file never leaves without one.
func (s *Service) export(ctx context.Context, p session.Principal, action audit.Action, field string, render func(tx pgx.Tx, r Reader, look Look) ([]byte, Export, error)) ([]byte, error) {
	r := Reader{Now: s.clock.Now(), Duty: s.duty}
	var file []byte
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead}, func(tx pgx.Tx) error {
		look, err := ReadLook(ctx, tx, r.Now, p.UserID)
		if err != nil {
			return err
		}
		var what Export
		if file, what, err = render(tx, r, look); err != nil {
			return err
		}
		after, err := json.Marshal(what)
		if err != nil {
			return err
		}
		return audit.Append(ctx, tx, r.Now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: action, SubjectKind: audit.KindSchool,
			SubjectID: audit.SchoolID, Field: field, After: string(after)})
	})
	return file, err
}

// ExportPhoneList sends the telephone list as a PDF. See the contract in lists.proto.
func (s *Service) ExportPhoneList(req *corev1.ExportPhoneListRequest, stream grpc.ServerStreamingServer[corev1.ExportPhoneListResponse]) error {
	ctx := stream.Context()
	p, err := caller(ctx, authz.ActionContactLists)
	if err != nil {
		return err
	}
	if err := checkIDs(req.GetStudentIds()); err != nil {
		return err
	}
	search, err := ReadSearch(req.GetSearch())
	if err != nil {
		return err
	}
	var name string
	data, err := s.export(ctx, p, audit.PhoneListExported, "phone_list", func(tx pgx.Tx, r Reader, look Look) ([]byte, Export, error) {
		what := Export{search: search}
		var err error
		if what.Site, err = place(ctx, tx, "site", req.GetSiteId(), false); err != nil {
			return nil, what, err
		}
		if what.Level, err = place(ctx, tx, "level", req.GetLevelId(), false); err != nil {
			return nil, what, err
		}
		list, seen, err := r.Phones(ctx, tx, viewer(p))
		if err != nil {
			return nil, what, err
		}
		sites, levels, err := places(ctx, tx, seen.List)
		if err != nil {
			return nil, what, err
		}
		what.bySite, what.byLevel = len(sites) > 1, len(levels) > 1
		list, what.Of = picked(list, func(c Child) people.ListedStudent { return c.ListedStudent }, req.GetSiteId(), req.GetLevelId(), req.GetStudentIds())
		what.Children = len(list)
		name = look.phonesName()
		return look.phones(list, what), what, nil
	})
	if err != nil {
		return s.done("exporting the telephone list", err)
	}
	return Pieces(data, func(b []byte) error {
		return stream.Send(&corev1.ExportPhoneListResponse{File: &corev1.ListFile{FileName: name, Data: b}})
	})
}

// Pieces sends a file in the pieces that a message holds.
func Pieces(data []byte, send func([]byte) error) error {
	for piece := range slices.Chunk(data, bytesPerPiece) {
		if err := send(piece); err != nil {
			return err
		}
	}
	return nil
}

// GetContactPersons reads the contact persons of a child for her page in the office. See the contract in lists.proto.
func (s *Service) GetContactPersons(ctx context.Context, req *corev1.GetContactPersonsRequest) (*corev1.GetContactPersonsResponse, error) {
	p, err := caller(ctx, authz.ActionContactRoles)
	if err != nil {
		return nil, err
	}
	if !isUUID(req.GetStudentId()) {
		return nil, invalid("student_id")
	}
	out := &corev1.GetContactPersonsResponse{}
	err = s.read(ctx, func(tx pgx.Tx, r Reader) error {
		var known bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM students WHERE student_id = $1::uuid)`, req.GetStudentId()).Scan(&known); err != nil {
			return err
		}
		if !known {
			return status.Error(codes.NotFound, "student")
		}
		list, err := r.children(ctx, tx, viewer(p), []people.ListedStudent{{ID: req.GetStudentId()}}, true)
		if err != nil {
			return err
		}
		for _, x := range list[0].Persons {
			out.Persons = append(out.Persons, x.proto())
		}
		// A restricted person who stands among the persons is marked there.
		for _, n := range list[0].NotTo {
			if !slices.ContainsFunc(list[0].Persons, func(x Person) bool { return x.Forbidden && people.SameName(x.Name(), n) }) {
				out.NotTo = append(out.NotTo, n)
			}
		}
		roles, err := contacts.Roles(ctx, tx, r.today())
		out.Roles = rolesProto(roles)
		return err
	})
	if err != nil {
		return nil, s.done("the contact persons", err)
	}
	return out, nil
}

func rolesProto(roles []contacts.Role) []*corev1.ContactRole {
	var out []*corev1.ContactRole
	for _, r := range roles {
		out = append(out, &corev1.ContactRole{Id: r.ID, Name: r.Name, People: int32(r.People)})
	}
	return out
}

// SetGuardianRole says what a guardian is to a child. See the contract in lists.proto.
func (s *Service) SetGuardianRole(ctx context.Context, req *corev1.SetGuardianRoleRequest) (*corev1.SetGuardianRoleResponse, error) {
	p, err := caller(ctx, authz.ActionContactRoles)
	if err != nil {
		return nil, err
	}
	for field, id := range map[string]string{"student_id": req.GetStudentId(), "guardian_id": req.GetGuardianId()} {
		if !isUUID(id) {
			return nil, invalid(field)
		}
	}
	if req.GetRoleId() != "" && !isUUID(req.GetRoleId()) {
		return nil, invalid("role_id")
	}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SetGuardianRole", func(tx pgx.Tx, now time.Time) error {
		if err := people.LockStudents(ctx, tx, []string{req.GetStudentId()}); err != nil {
			return err
		}
		before, after, err := contacts.SetGuardianRole(ctx, tx, duty.DayOf(now).Format(time.DateOnly), req.GetStudentId(), req.GetGuardianId(), req.GetRoleId())
		if err != nil || before == after {
			return err
		}
		if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.ContactRoleSet, SubjectKind: audit.KindGuardian,
			SubjectID: req.GetGuardianId(), RelatedID: req.GetStudentId(), Field: "contact_role", Before: before, After: after}); err != nil {
			return err
		}
		return people.Announce(ctx, tx, now, req.GetGuardianId())
	})
	var field contacts.InvalidError
	if errors.As(err, &field) && field.Field == "role" {
		return nil, status.Error(codes.NotFound, "role")
	}
	if err != nil {
		return nil, s.done("setting a role", err)
	}
	return &corev1.SetGuardianRoleResponse{}, nil
}

// GetRoleHolders names who has a role. See the contract in lists.proto.
func (s *Service) GetRoleHolders(ctx context.Context, req *corev1.GetRoleHoldersRequest) (*corev1.GetRoleHoldersResponse, error) {
	p, err := caller(ctx, authz.ActionContactRoles)
	if err != nil {
		return nil, err
	}
	if !isUUID(req.GetRoleId()) {
		return nil, invalid("role_id")
	}
	out := &corev1.GetRoleHoldersResponse{}
	err = s.read(ctx, func(tx pgx.Tx, r Reader) error {
		banned, err := people.RestrictedFor(ctx, tx, people.Days{From: r.today()}, p.UserID)
		if err != nil {
			return err
		}
		list, err := contacts.Holders(ctx, tx, r.today(), req.GetRoleId(), slices.Collect(maps.Keys(banned)))
		for _, h := range list {
			out.Holders = append(out.Holders, &corev1.RoleHolder{StudentId: h.StudentID, StudentName: h.Student, ContactId: h.ContactID, Name: h.Name, Guardian: h.Guardian})
		}
		return err
	})
	if err != nil {
		return nil, s.done("who has a role", err)
	}
	return out, nil
}

// ClearContactRole takes the role away from an emergency contact and tells the parents. See the contract in lists.proto.
func (s *Service) ClearContactRole(ctx context.Context, req *corev1.ClearContactRoleRequest) (*corev1.ClearContactRoleResponse, error) {
	p, err := caller(ctx, authz.ActionContactRoles)
	if err != nil {
		return nil, err
	}
	if !isUUID(req.GetStudentId()) {
		return nil, invalid("student_id")
	}
	if !isUUID(req.GetContactId()) {
		return nil, invalid("contact_id")
	}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "ClearContactRole", func(tx pgx.Tx, now time.Time) error {
		role, version, err := contacts.ClearRole(ctx, tx, req.GetStudentId(), req.GetContactId())
		if err != nil || role == "" {
			return err
		}
		if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.ContactRoleSet, SubjectKind: audit.KindStudent,
			SubjectID: req.GetStudentId(), Field: "contact_role", Before: role}); err != nil {
			return err
		}
		today := duty.DayOf(now)
		parents, err := people.InformedGuardians(ctx, tx, today, people.Days{From: today}, req.GetStudentId())
		if err != nil {
			return err
		}
		batch := notify.NewBatch(p.UserID, now)
		if _, err := batch.Add(ctx, tx, notify.Notice{Kind: notify.KindContactRoleGone, SubjectKind: notify.SubjectStudent, SubjectID: req.GetStudentId(),
			Params: notify.Params{Before: role}}, people.UserIDs(people.WithCustody(parents))...); err != nil {
			return err
		}
		if err := batch.Close(ctx, tx); err != nil {
			return err
		}
		return contacts.Announce(ctx, tx, now, today, req.GetStudentId(), version)
	})
	if err != nil {
		return nil, s.done("taking a role away", err)
	}
	return &corev1.ClearContactRoleResponse{}, nil
}

// GetContactRoles reads the roles and the settings of the lists. See the contract in lists.proto.
func (s *Service) GetContactRoles(ctx context.Context, _ *corev1.GetContactRolesRequest) (*corev1.GetContactRolesResponse, error) {
	if _, err := caller(ctx, authz.ActionContactRoles); err != nil {
		return nil, err
	}
	out := &corev1.GetContactRolesResponse{}
	err := s.read(ctx, func(tx pgx.Tx, r Reader) error {
		set, err := ReadSettings(ctx, tx, false)
		if err != nil {
			return err
		}
		sites, err := people.Sites(ctx, tx)
		if err != nil {
			return err
		}
		out.TeachersOwnSite, out.Version, out.SeveralSites = set.TeachersOwnSite, set.Version, len(sites) > 1
		roles, err := contacts.Roles(ctx, tx, r.today())
		out.Roles = rolesProto(roles)
		return err
	})
	if err != nil {
		return nil, s.done("the roles", err)
	}
	return out, nil
}

// change holds the settings, checks the version the caller saw and, when do reports changes, writes one audit row for each and a new version.
func (s *Service) change(ctx context.Context, p session.Principal, id, method string, version int64, do func(tx pgx.Tx, now time.Time, was Settings) ([]settings.Change, error)) error {
	return s.command(ctx, p, id, method, func(tx pgx.Tx, now time.Time) error {
		was, err := ReadSettings(ctx, tx, true)
		if err != nil {
			return err
		}
		if was.Version != version {
			return settings.ErrStale
		}
		changes, err := do(tx, now, was)
		if err != nil || len(changes) == 0 {
			return err
		}
		for _, c := range changes {
			if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.SettingsChanged, SubjectKind: audit.KindSchool,
				SubjectID: audit.SchoolID, Field: c.Field, Before: c.Before, After: c.After}); err != nil {
				return err
			}
		}
		if _, err = tx.Exec(ctx, `UPDATE contact_list_settings SET row_version = row_version + 1`); err != nil {
			return err
		}
		// The open lists show the new names of the roles, and the office hears that a printed one is out of date.
		return people.AnnounceLists(ctx, tx, now)
	})
}

// SaveContactRoles replaces the roles. See the contract in lists.proto.
func (s *Service) SaveContactRoles(ctx context.Context, req *corev1.SaveContactRolesRequest) (*corev1.SaveContactRolesResponse, error) {
	p, err := caller(ctx, authz.ActionContactRoles)
	if err != nil {
		return nil, err
	}
	next := make([]contacts.Role, len(req.GetRoles()))
	for i, r := range req.GetRoles() {
		if r.GetId() != "" && !isUUID(r.GetId()) {
			return nil, invalid("roles")
		}
		next[i] = contacts.Role{ID: r.GetId(), Name: r.GetName()}
	}
	err = s.change(ctx, p, req.GetIdempotencyKey(), "SaveContactRoles", req.GetExpectedVersion(), func(tx pgx.Tx, now time.Time, _ Settings) ([]settings.Change, error) {
		return contacts.SaveRoles(ctx, tx, duty.DayOf(now), next)
	})
	if err != nil {
		return nil, s.done("saving the roles", err)
	}
	return &corev1.SaveContactRolesResponse{}, nil
}

// SaveContactListSettings sets who sees which children. See the contract in lists.proto.
func (s *Service) SaveContactListSettings(ctx context.Context, req *corev1.SaveContactListSettingsRequest) (*corev1.SaveContactListSettingsResponse, error) {
	p, err := caller(ctx, authz.ActionSettings)
	if err != nil {
		return nil, err
	}
	err = s.change(ctx, p, req.GetIdempotencyKey(), "SaveContactListSettings", req.GetExpectedVersion(), func(tx pgx.Tx, _ time.Time, was Settings) ([]settings.Change, error) {
		if was.TeachersOwnSite == req.GetTeachersOwnSite() {
			return nil, nil
		}
		if _, err := tx.Exec(ctx, `UPDATE contact_list_settings SET teachers_own_site = $1`, req.GetTeachersOwnSite()); err != nil {
			return nil, err
		}
		word := map[bool]string{true: "own_site", false: "all"}
		return []settings.Change{{Field: "contact_list_children", Before: word[was.TeachersOwnSite], After: word[req.GetTeachersOwnSite()]}}, nil
	})
	if err != nil {
		return nil, s.done("saving the settings of the lists", err)
	}
	return &corev1.SaveContactListSettingsResponse{}, nil
}
