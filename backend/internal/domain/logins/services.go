package logins

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	loginsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/logins/v1"
)

// The limits of a service.
const (
	MaxName      = 60
	MaxFieldName = 40
	MaxAddress   = 300
	MaxFields    = 6
)

// Services implements LoginServicesService: the services of the school and the log.
type Services struct {
	loginsv1.UnimplementedLoginServicesServiceServer
	run command.Runner
}

// Services returns the service for the school admin.
func (s *Service) Services() *Services { return &Services{run: s.run} }

// ListLoginServices lists the services for the school admin.
func (s *Services) ListLoginServices(ctx context.Context, _ *loginsv1.ListLoginServicesRequest) (*loginsv1.ListLoginServicesResponse, error) {
	out := &loginsv1.ListLoginServicesResponse{}
	if err := s.run.Read(ctx, "listing the services", func(tx pgx.Tx, _ time.Time) error {
		services, err := readServices(ctx, tx, "", "")
		if err != nil {
			return err
		}
		for _, x := range services {
			filled, children, err := counts(ctx, tx, x.id)
			if err != nil {
				return err
			}
			row := &loginsv1.LoginServiceSettings{Id: x.id, RowVersion: x.version, Name: x.name, Address: x.address, AllLevels: x.allLevels, LevelIds: x.levels, Children: children}
			for _, f := range x.fields {
				row.Fields = append(row.Fields, &loginsv1.LoginField{Id: f.id, Name: f.name, Secret: f.secret, Filled: filled[f.id]})
			}
			out.Services = append(out.Services, row)
		}
		if out.LogReads, err = logReads(ctx, tx); err != nil {
			return err
		}
		out.Levels, err = readNamed(ctx, tx, levelsSQL)
		return err
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// counts returns how many children have a value in each field of a service, and in any of them.
func counts(ctx context.Context, db people.Querier, serviceID string) (filled map[string]int32, children int32, err error) {
	rows, err := db.Query(ctx, `SELECT field_id::text, count(*)::int FROM student_login_values WHERE service_id = $1::uuid GROUP BY field_id`, serviceID)
	if err != nil {
		return nil, 0, fmt.Errorf("logins: counting: %w", err)
	}
	filled = map[string]int32{}
	var id string
	var n int32
	if _, err := pgx.ForEachRow(rows, []any{&id, &n}, func() error { filled[id] = n; return nil }); err != nil {
		return nil, 0, fmt.Errorf("logins: counting: %w", err)
	}
	if err := db.QueryRow(ctx, `SELECT count(DISTINCT student_id)::int FROM student_login_values WHERE service_id = $1::uuid`, serviceID).Scan(&children); err != nil {
		return nil, 0, fmt.Errorf("logins: counting: %w", err)
	}
	return filled, children, nil
}

// address reports whether a text is an address a browser opens: http or https, a host, and no user name or password in it. It returns the text with
// its scheme in lower case, as login_services holds it.
func address(text string) (string, bool) {
	u, err := url.Parse(text)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil || strings.ContainsAny(text, " \t\r\n") {
		return "", false
	}
	return u.Scheme + text[len(u.Scheme):], true
}

// check reads the typed service.
func check(in *loginsv1.LoginServiceSettings) (service, error) {
	x := service{id: in.GetId(), version: in.GetRowVersion(), allLevels: in.GetAllLevels()}
	var err error
	if x.id != "" && !command.IsUUID(x.id) {
		return x, command.Missing("service")
	}
	if x.name, err = command.Name("name", in.GetName(), MaxName); err != nil {
		return x, err
	}
	if x.address, err = command.Text("address", in.GetAddress(), MaxAddress); err != nil {
		return x, err
	}
	if x.address != "" {
		var ok bool
		if x.address, ok = address(x.address); !ok {
			return x, command.Invalid("address")
		}
	}
	if !x.allLevels {
		x.levels = slices.Clone(in.GetLevelIds())
		slices.Sort(x.levels)
		if len(x.levels) == 0 || len(slices.Compact(slices.Clone(x.levels))) != len(x.levels) || slices.ContainsFunc(x.levels, func(id string) bool { return !command.IsUUID(id) }) {
			return x, command.Invalid("level_ids")
		}
	}
	if n := len(in.GetFields()); n == 0 || n > MaxFields {
		return x, command.Invalid("fields")
	}
	names := map[string]bool{}
	for _, f := range in.GetFields() {
		name, err := command.Name("fields", f.GetName(), MaxFieldName)
		if err != nil || names[strings.ToLower(name)] || (f.GetId() != "" && !command.IsUUID(f.GetId())) {
			return x, command.Invalid("fields")
		}
		names[strings.ToLower(name)] = true
		x.fields = append(x.fields, field{id: f.GetId(), name: name, secret: f.GetSecret()})
	}
	return x, nil
}

// SaveLoginService adds or changes a service.
func (s *Services) SaveLoginService(ctx context.Context, req *loginsv1.SaveLoginServiceRequest) (*loginsv1.SaveLoginServiceResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	typed, err := check(req.GetService())
	if err != nil {
		return nil, err
	}
	out := &loginsv1.SaveLoginServiceResponse{}
	if err := s.run.Change(ctx, p, req.GetIdempotencyKey(), "SaveLoginService", out, func(tx pgx.Tx, now time.Time) error {
		x := typed
		x.fields = slices.Clone(typed.fields)
		before, err := write(ctx, tx, now, p, &x, req.GetRemovedValues())
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.ConstraintName == "login_services_name_key" {
			return status.Error(codes.AlreadyExists, "name")
		}
		if err != nil {
			return err
		}
		out.ServiceId, out.RowVersion = x.id, x.version
		after, err := readService(ctx, tx, x.id, "")
		if err != nil {
			return err
		}
		if err := audited(ctx, tx, now, p, before, &after); err != nil {
			return err
		}
		return changed(ctx, tx, now, &loginsv1.LoginsChanged{ServiceId: x.id}, x.id, x.version, events.ScopeSchool)
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// write stores the service and returns the one before, nil for a new one.
func write(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, x *service, removedValues int32) (before *service, err error) {
	var known int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM school_levels WHERE level_id = ANY($1::uuid[])`, append([]string{}, x.levels...)).Scan(&known); err != nil {
		return nil, err
	}
	if known != len(x.levels) {
		return nil, command.Stale() // a level was removed since the page was opened
	}
	if x.id == "" {
		if err := tx.QueryRow(ctx, `INSERT INTO login_services (name, address, all_levels) VALUES ($1, NULLIF($2, ''), $3) RETURNING service_id::text, row_version`,
			x.name, x.address, x.allLevels).Scan(&x.id, &x.version); err != nil {
			return nil, err
		}
	} else {
		old, err := readService(ctx, tx, x.id, " FOR UPDATE OF s")
		if err != nil {
			return nil, err
		}
		if old.version != x.version {
			return nil, command.Stale()
		}
		before = &old
		if err := tx.QueryRow(ctx, `
			UPDATE login_services SET name = $2, address = NULLIF($3, ''), all_levels = $4, row_version = row_version + 1 WHERE service_id = $1::uuid RETURNING row_version`,
			x.id, x.name, x.address, x.allLevels).Scan(&x.version); err != nil {
			return nil, err
		}
	}
	if err := writeFields(ctx, tx, now, p, before, x, removedValues); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM login_service_levels WHERE service_id = $1::uuid`, x.id); err != nil {
		return nil, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO login_service_levels (service_id, level_id) SELECT $1::uuid, unnest($2::uuid[])`, x.id, append([]string{}, x.levels...))
	return before, err
}

// writeFields stores the fields. A removed one takes its values along, as many as the school admin was asked about; a secret one with values stays
// secret, since else they would stand open on every page without anybody uncovering them.
func writeFields(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, before *service, x *service, removedValues int32) error {
	var old []field
	if before != nil {
		old = before.fields
	}
	filled, _, err := counts(ctx, tx, x.id)
	if err != nil {
		return err
	}
	kept := map[string]bool{}
	for _, f := range x.fields {
		if f.id == "" {
			continue
		}
		at := slices.IndexFunc(old, func(o field) bool { return o.id == f.id })
		if at < 0 || kept[f.id] {
			return command.Stale()
		}
		if kept[f.id] = true; old[at].secret && !f.secret && filled[f.id] > 0 {
			return command.Refused("field_open")
		}
	}
	gone, n := []string{}, int32(0)
	for _, o := range old {
		if !kept[o.id] {
			gone, n = append(gone, o.id), n+filled[o.id]
		}
	}
	if n != removedValues {
		return command.Stale()
	}
	if n > 0 {
		if _, err := tx.Exec(ctx, `
			WITH hit AS (SELECT DISTINCT student_id FROM student_login_values WHERE service_id = $1::uuid AND field_id = ANY($2::uuid[])),
			next AS (UPDATE student_logins l SET row_version = row_version + 1, updated_at = $3 FROM hit WHERE l.student_id = hit.student_id AND l.service_id = $1::uuid)
			INSERT INTO login_log (at, actor_user_id, actor_role, action, reason, student_id, services) SELECT $3, $4::uuid, $5, $6, $8, student_id, ARRAY[$7::text] FROM hit`,
			x.id, gone, now, p.UserID, roles(p), actionChanged, before.name, reasonOffice); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM login_fields WHERE field_id = ANY($1::uuid[])`, gone); err != nil {
		return err
	}
	for i := range x.fields {
		f := &x.fields[i]
		if f.id == "" {
			err = tx.QueryRow(ctx, `INSERT INTO login_fields (service_id, name, secret, place) VALUES ($1::uuid, $2, $3, $4) RETURNING field_id::text`, x.id, f.name, f.secret, i+1).Scan(&f.id)
		} else {
			_, err = tx.Exec(ctx, `UPDATE login_fields SET name = $2, secret = $3, place = $4 WHERE field_id = $1::uuid`, f.id, f.name, f.secret, i+1)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// describe is a service in one line for the audit trail: its name, its address and its fields, a covered one with *.
func describe(x *service) string {
	if x == nil {
		return ""
	}
	parts := []string{x.name}
	if x.address != "" {
		parts = append(parts, x.address)
	}
	var fields []string
	for _, f := range x.fields {
		if f.secret {
			f.name += "*"
		}
		fields = append(fields, f.name)
	}
	return strings.Join(append(parts, strings.Join(fields, ", ")), " · ")
}

// audited writes the change of a service into the audit trail of the settings; before is nil for a new one, after for a removed one.
func audited(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, before, after *service) error {
	return audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.LoginServiceChanged, SubjectKind: audit.KindSchool, SubjectID: audit.SchoolID,
		Field: "login_service", Before: describe(before), After: describe(after)})
}

// DeleteLoginService removes a service with its logins for all children.
func (s *Services) DeleteLoginService(ctx context.Context, req *loginsv1.DeleteLoginServiceRequest) (*loginsv1.DeleteLoginServiceResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	if !command.IsUUID(req.GetServiceId()) {
		return nil, command.Invalid("service_id")
	}
	out := &loginsv1.DeleteLoginServiceResponse{}
	if err := s.run.Change(ctx, p, req.GetIdempotencyKey(), "DeleteLoginService", out, func(tx pgx.Tx, now time.Time) error {
		x, err := readService(ctx, tx, req.GetServiceId(), " FOR UPDATE OF s")
		if err != nil {
			return err
		}
		_, children, err := counts(ctx, tx, x.id)
		if err != nil {
			return err
		}
		if children != req.GetChildren() {
			return command.Stale()
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO login_log (at, actor_user_id, actor_role, action, reason, student_id, services)
			SELECT $2, $3::uuid, $4, $5, $7, student_id, ARRAY[$6::text] FROM student_login_values WHERE service_id = $1::uuid GROUP BY student_id`,
			x.id, now, p.UserID, roles(p), actionDeleted, x.name, reasonOffice); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM login_services WHERE service_id = $1::uuid`, x.id); err != nil {
			return err
		}
		if err := audited(ctx, tx, now, p, &x, nil); err != nil {
			return err
		}
		return changed(ctx, tx, now, &loginsv1.LoginsChanged{ServiceId: x.id}, x.id, x.version+1, events.ScopeSchool)
	}); err != nil {
		return nil, err
	}
	return out, nil
}
