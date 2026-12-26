package logins

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/alerts"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/dbfail"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/crypto"
	loginsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/logins/v1"
)

// EventChanged is the type of the live event of changed logins or services.
var EventChanged = string((&loginsv1.LoginsChanged{}).ProtoReflect().Descriptor().FullName())

var errDenied = command.Denied("student")

// Service implements LoginsService.
type Service struct {
	loginsv1.UnimplementedLoginsServiceServer
	run  command.Runner
	keys *crypto.Keys
	duty *duty.Hooks
}

// NewService returns the service. hooks may be nil: nobody teaches anybody. wake may be nil.
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger, keys *crypto.Keys, hooks *duty.Hooks, wake func()) *Service {
	return &Service{run: command.Runner{Feature: Name, Pool: pool, Clock: c, Log: log, Wake: wake}, keys: keys, duty: hooks}
}

// uncover runs what opens secret values in a transaction that commits with its entries of the log: no entry, no answer.
func (s *Service) uncover(ctx context.Context, what string, do func(tx pgx.Tx, now time.Time) error) error {
	err := pgx.BeginFunc(ctx, s.run.Pool, people.Asking(ctx, func(tx pgx.Tx) error { return do(tx, s.run.Clock.Now()) }))
	if err == nil {
		return nil
	}
	if st, ok := status.FromError(err); ok {
		return st.Err()
	}
	return dbfail.Internal(s.run.Log, "logins", what, err)
}

// confirmed is auth.Confirmed with the answers of the RPCs.
func confirmed(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time) error {
	err := auth.Confirmed(ctx, tx, p.SessionID, now)
	switch {
	case errors.Is(err, auth.ErrStepUpRequired):
		return command.Refused(auth.StepUpRequired)
	case errors.Is(err, auth.ErrSignInAgain):
		return command.Refused(auth.SignInAgainRequired)
	case errors.Is(err, auth.ErrNoSession):
		return status.Error(codes.Unauthenticated, "no session")
	}
	return err
}

// field is a field of a service.
type field struct {
	id, name string
	secret   bool
}

// service is a service of the school.
type service struct {
	id, name, address string
	version           int64
	allLevels         bool
	levels            []string
	fields            []field
}

// holdsFor reports whether the children of a level have the service.
func (x service) holdsFor(level string) bool { return x.allLevels || slices.Contains(x.levels, level) }

func (x service) proto() *loginsv1.LoginService {
	return &loginsv1.LoginService{Id: x.id, Name: x.name, Address: x.address}
}

// readServices reads the services by name, all or the one of id; lock holds them until the transaction ends (" FOR SHARE").
func readServices(ctx context.Context, db people.Querier, id, lock string) ([]service, error) {
	rows, err := db.Query(ctx, `
		SELECT s.service_id::text, s.name, coalesce(s.address, ''), s.row_version, s.all_levels
		FROM login_services s WHERE $1 = '' OR s.service_id = NULLIF($1, '')::uuid ORDER BY lower(s.name)`+lock, id)
	if err != nil {
		return nil, fmt.Errorf("logins: reading the services: %w", err)
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (x service, err error) {
		err = r.Scan(&x.id, &x.name, &x.address, &x.version, &x.allLevels)
		return x, err
	})
	if err != nil {
		return nil, fmt.Errorf("logins: reading the services: %w", err)
	}
	at := map[string]*service{}
	for i := range list {
		at[list[i].id] = &list[i]
	}
	// The levels and fields are read after the lock, so they are the ones it holds.
	var of, level string
	if rows, err = db.Query(ctx, `SELECT service_id::text, level_id::text FROM login_service_levels ORDER BY level_id`); err != nil {
		return nil, fmt.Errorf("logins: reading the levels of the services: %w", err)
	}
	if _, err := pgx.ForEachRow(rows, []any{&of, &level}, func() error {
		if x := at[of]; x != nil {
			x.levels = append(x.levels, level)
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("logins: reading the levels of the services: %w", err)
	}
	var f field
	if rows, err = db.Query(ctx, `SELECT service_id::text, field_id::text, name, secret FROM login_fields ORDER BY service_id, place`); err != nil {
		return nil, fmt.Errorf("logins: reading the fields: %w", err)
	}
	if _, err := pgx.ForEachRow(rows, []any{&of, &f.id, &f.name, &f.secret}, func() error {
		if x := at[of]; x != nil {
			x.fields = append(x.fields, f)
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("logins: reading the fields: %w", err)
	}
	return list, nil
}

// readService is readServices for one; NOT_FOUND "service" without it.
func readService(ctx context.Context, db people.Querier, id, lock string) (service, error) {
	list, err := readServices(ctx, db, id, lock)
	if err != nil {
		return service{}, err
	}
	if len(list) != 1 {
		return service{}, command.Missing("service")
	}
	return list[0], nil
}

// login is what is stored of a child for a service: the version and the sealed values by field.
type login struct {
	version int64
	values  map[string][]byte
}

// stored is the logins by child and service.
type stored map[string]map[string]*login

// of returns the login of a child for a service; an empty one with version 0 when nothing was ever saved.
func (x stored) of(studentID, serviceID string) *login {
	if l := x[studentID][serviceID]; l != nil {
		return l
	}
	return &login{}
}

// readLogins reads the logins of the children the caller may open, for one service or ("") for all.
func readLogins(ctx context.Context, db people.Querier, serviceID string, children ...child) (stored, error) {
	ids := []string{}
	for _, c := range children {
		if c.read {
			ids = append(ids, c.id)
		}
	}
	out := stored{}
	rows, err := db.Query(ctx, `
		SELECT l.student_id::text, l.service_id::text, l.row_version, coalesce(v.field_id::text, ''), v.value_sealed
		FROM student_logins l LEFT JOIN student_login_values v USING (student_id, service_id)
		WHERE l.student_id = ANY($1::uuid[]) AND ($2 = '' OR l.service_id = NULLIF($2, '')::uuid)`, ids, serviceID)
	if err != nil {
		return nil, fmt.Errorf("logins: reading the logins: %w", err)
	}
	var student, of, fieldID string
	var version int64
	var held []byte
	if _, err := pgx.ForEachRow(rows, []any{&student, &of, &version, &fieldID, &held}, func() error {
		if out[student] == nil {
			out[student] = map[string]*login{}
		}
		l := out[student][of]
		if l == nil {
			l = &login{version: version, values: map[string][]byte{}}
			out[student][of] = l
		}
		if fieldID != "" {
			l.values[fieldID] = slices.Clone(held)
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("logins: reading the logins: %w", err)
	}
	return out, nil
}

// aad binds a value to its child, its service and its field; student_login_values.place spells the last two.
func aad(studentID, serviceID, fieldID string) crypto.Binding {
	return crypto.AAD(studentID, serviceID+"/"+fieldID)
}

// open opens one value; false when it does not open. The log line names no child.
func (s *Service) open(studentID, serviceID, fieldID string, held []byte) (text string, ok bool, failure alerts.Kind) {
	plain, err := s.keys.Open(held, aad(studentID, serviceID, fieldID))
	switch {
	case err == nil:
		return string(plain), true, ""
	case errors.Is(err, crypto.ErrGivenUp):
		return "", false, "" // the operator gave it up herself and hears no more of it
	case errors.Is(err, crypto.ErrKeyUnavailable):
		failure = alerts.KeyUnavailable
	default:
		failure = alerts.AADFailure
	}
	s.run.Log.Error("logins: a stored value does not open", "class", string(failure))
	return "", false, failure
}

// openLoud is open for a value somebody uncovers: one that does not open is an alarm for the operator, once a day.
func (s *Service) openLoud(ctx context.Context, tx pgx.Tx, now time.Time, studentID, serviceID, fieldID string, held []byte) (text string, ok bool, err error) {
	text, ok, failure := s.open(studentID, serviceID, fieldID, held)
	if failure != "" {
		err = alerts.Raise(ctx, tx, now, alerts.Alarm{Kind: failure, Episode: Name, Detail: "student_login_values"})
	}
	return text, ok, err
}

// values are the fields of a login for an answer: the values that are not secret opened, the secret ones only as stored or not.
func (s *Service) values(studentID string, x service, l *login) []*loginsv1.LoginValue {
	var out []*loginsv1.LoginValue
	for _, f := range x.fields {
		held := l.values[f.id]
		v := &loginsv1.LoginValue{FieldId: f.id, Name: f.name, Secret: f.secret, Filled: held != nil}
		if held != nil && !f.secret {
			text, ok, _ := s.open(studentID, x.id, f.id, held)
			v.Text, v.Unreadable = text, !ok
		}
		out = append(out, v)
	}
	return out
}

func (c child) proto(services []service, logins stored) *loginsv1.LoginStudent {
	out := &loginsv1.LoginStudent{Id: c.id, FirstName: c.first, LastName: c.last, ClassId: c.classID, ClassName: c.class, SiteId: c.site, LevelId: c.level,
		Readable: c.read, Writable: c.write}
	if !c.read {
		return out
	}
	if c.leftOn != nil {
		out.LeftOn, out.DeletedOn = command.WireDay(*c.leftOn), command.WireDay(*c.goesOn)
	}
	for _, x := range services {
		n := len(logins.of(c.id, x.id).values)
		if n == 0 && !x.holdsFor(c.level) {
			continue
		}
		state := loginsv1.LoginState_LOGIN_STATE_PARTLY
		switch n {
		case 0:
			state = loginsv1.LoginState_LOGIN_STATE_EMPTY
		case len(x.fields):
			state = loginsv1.LoginState_LOGIN_STATE_FULL
		}
		out.Logins = append(out.Logins, &loginsv1.LoginSummary{ServiceId: x.id, State: state})
	}
	return out
}

func readNamed(ctx context.Context, db people.Querier, sql string) ([]*loginsv1.Named, error) {
	rows, err := db.Query(ctx, sql)
	if err != nil {
		return nil, fmt.Errorf("logins: reading names: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*loginsv1.Named, error) {
		n := &loginsv1.Named{}
		return n, r.Scan(&n.Id, &n.Name)
	})
	if err != nil {
		return nil, fmt.Errorf("logins: reading names: %w", err)
	}
	return out, nil
}

const (
	sitesSQL  = `SELECT site_id::text, name FROM sites ORDER BY lower(name)`
	levelsSQL = `SELECT level_id::text, name FROM school_levels ORDER BY grade_from`
)

// ListLogins lists the children with the state of their logins.
func (s *Service) ListLogins(ctx context.Context, _ *loginsv1.ListLoginsRequest) (*loginsv1.ListLoginsResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &loginsv1.ListLoginsResponse{CanPrintClass: p.Roles&authz.Office != 0, CanEditServices: p.Roles.Has(authz.RoleSchoolAdmin)}
	if err := s.run.Read(ctx, "listing the logins", func(tx pgx.Tx, now time.Time) error {
		services, err := readServices(ctx, tx, "", "")
		if err != nil {
			return err
		}
		children, err := s.children(ctx, tx, now, p)
		if err != nil {
			return err
		}
		logins, err := readLogins(ctx, tx, "", children...)
		if err != nil {
			return err
		}
		for _, x := range services {
			out.Services = append(out.Services, x.proto())
		}
		for _, c := range children {
			out.Students = append(out.Students, c.proto(services, logins))
		}
		if out.Scope, err = scopeOf(ctx, tx, p.UserID); err != nil {
			return err
		}
		if out.LogReads, err = logReads(ctx, tx); err != nil {
			return err
		}
		if out.Sites, err = readNamed(ctx, tx, sitesSQL); err != nil {
			return err
		}
		out.Levels, err = readNamed(ctx, tx, levelsSQL)
		return err
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// scopeOf is the site and the level somebody narrowed the list to last; nil until she chose.
func scopeOf(ctx context.Context, db people.Querier, userID string) (*loginsv1.LoginScope, error) {
	out := &loginsv1.LoginScope{}
	err := db.QueryRow(ctx, `SELECT coalesce(site_id::text, ''), coalesce(level_id::text, '') FROM login_list_scopes WHERE user_id = $1::uuid`, userID).
		Scan(&out.SiteId, &out.LevelId)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("logins: reading the choice: %w", err)
	}
	return out, nil
}

// SetLoginScope keeps the site and the level the caller narrowed the list to.
func (s *Service) SetLoginScope(ctx context.Context, req *loginsv1.SetLoginScopeRequest) (*loginsv1.SetLoginScopeResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	places := []struct{ name, table, id string }{{"site", "sites", req.GetScope().GetSiteId()}, {"level", "school_levels", req.GetScope().GetLevelId()}}
	for _, x := range places {
		if x.id != "" && !command.IsUUID(x.id) {
			return nil, command.Invalid(x.name + "_id")
		}
	}
	out := &loginsv1.SetLoginScopeResponse{}
	return out, s.run.Change(ctx, p, req.GetIdempotencyKey(), "SetLoginScope", out, func(tx pgx.Tx, now time.Time) error {
		for _, x := range places {
			if x.id == "" {
				continue
			}
			var one int
			err := tx.QueryRow(ctx, `SELECT 1 FROM `+x.table+` WHERE `+x.name+`_id = $1::uuid FOR SHARE`, x.id).Scan(&one)
			if errors.Is(err, pgx.ErrNoRows) {
				return command.Missing(x.name)
			}
			if err != nil {
				return fmt.Errorf("logins: reading a %s: %w", x.name, err)
			}
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO login_list_scopes (user_id, site_id, level_id, updated_at) VALUES ($1::uuid, NULLIF($2, '')::uuid, NULLIF($3, '')::uuid, $4)
			ON CONFLICT (user_id) DO UPDATE SET site_id = EXCLUDED.site_id, level_id = EXCLUDED.level_id, updated_at = EXCLUDED.updated_at`,
			p.UserID, places[0].id, places[1].id, now)
		return err
	})
}

// GetStudentLogins reads one child without the secret values.
func (s *Service) GetStudentLogins(ctx context.Context, req *loginsv1.GetStudentLoginsRequest) (*loginsv1.GetStudentLoginsResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	if !command.IsUUID(req.GetStudentId()) {
		return nil, command.Invalid("student_id")
	}
	out := &loginsv1.GetStudentLoginsResponse{}
	if err := s.run.Read(ctx, "reading a child", func(tx pgx.Tx, now time.Time) error {
		c, err := s.one(ctx, tx, now, p, req.GetStudentId())
		if err != nil {
			return err
		}
		services, err := readServices(ctx, tx, "", "")
		if err != nil {
			return err
		}
		logins, err := readLogins(ctx, tx, "", c)
		if err != nil {
			return err
		}
		out.Student, out.CanPrint, out.ForSchool = c.proto(services, logins), c.prints(), c.staff
		if c.staff {
			out.Mobile, out.Email = c.mobile, c.email
			if c.birth != nil {
				out.BirthDate = command.WireDay(*c.birth)
			}
		}
		for _, x := range services {
			l, holds := logins.of(c.id, x.id), x.holdsFor(c.level)
			if len(l.values) == 0 && !holds {
				continue
			}
			out.Logins = append(out.Logins, &loginsv1.Login{Service: x.proto(), RowVersion: l.version, Values: s.values(c.id, x, l), OutsideLevel: !holds})
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// RevealLogin uncovers the secret values of one service of one child.
func (s *Service) RevealLogin(ctx context.Context, req *loginsv1.RevealLoginRequest) (*loginsv1.RevealLoginResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	if !command.IsUUID(req.GetStudentId()) {
		return nil, command.Invalid("student_id")
	}
	if !command.IsUUID(req.GetServiceId()) {
		return nil, command.Invalid("service_id")
	}
	out := &loginsv1.RevealLoginResponse{}
	if err := s.uncover(ctx, "uncovering a login", func(tx pgx.Tx, now time.Time) error {
		c, err := s.one(ctx, tx, now, p, req.GetStudentId())
		if err != nil {
			return err
		}
		if err := confirmed(ctx, tx, p, now); err != nil {
			return err
		}
		services, err := readServices(ctx, tx, req.GetServiceId(), "")
		if err != nil {
			return err
		}
		if len(services) != 1 {
			return command.Missing("login")
		}
		x := services[0]
		logins, err := readLogins(ctx, tx, x.id, c)
		if err != nil {
			return err
		}
		held, action := logins.of(c.id, x.id).values, actionUnreadable
		for _, f := range x.fields {
			if !f.secret || held[f.id] == nil {
				continue
			}
			text, ok, err := s.openLoud(ctx, tx, now, c.id, x.id, f.id, held[f.id])
			if err != nil {
				return err
			}
			if ok {
				action = actionViewed
			}
			out.Values = append(out.Values, &loginsv1.LoginValue{FieldId: f.id, Name: f.name, Secret: true, Filled: true, Text: text, Unreadable: !ok})
		}
		if len(out.Values) == 0 {
			return command.Missing("login")
		}
		return noteRead(ctx, tx, now, p, action, c, x.name)
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// changed tells the open pages what changed: the login of a child for a service with the fields that were saved, or without a child the services. It
// holds IDs only.
func changed(ctx context.Context, tx pgx.Tx, now time.Time, what *loginsv1.LoginsChanged, entityID string, version int64, scopes ...string) error {
	payload, err := proto.Marshal(what)
	if err != nil {
		return err
	}
	return events.Append(ctx, tx, now, events.New{Scopes: scopes, Type: EventChanged, EntityID: entityID, RowVersion: version, Payload: payload})
}

// roles names the roles of the caller for the log.
func roles(p session.Principal) string { return strings.Join(p.Roles.Names(), "|") }
