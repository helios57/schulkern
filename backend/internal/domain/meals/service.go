package meals

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/dbfail"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/core/session"
	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
)

// The types of the live events (their payload messages).
var (
	EventStudent = string((&mealsv1.StudentMealsChanged{}).ProtoReflect().Descriptor().FullName())
	EventKitchen = string((&mealsv1.KitchenChanged{}).ProtoReflect().Descriptor().FullName())
	EventList    = string((&mealsv1.LunchListChanged{}).ProtoReflect().Descriptor().FullName())
)

// MaxText is the longest reason or message.
const MaxText = 500

// Service implements MealService.
type Service struct {
	mealsv1.UnimplementedMealServiceServer
	pool  *pgxpool.Pool
	clock clock.Clock
	log   *slog.Logger
	// absences knows who is reported absent; without the feature nobody is.
	absences Absences
	// commands is where the commands run: the pool, or the transaction of a caller (NewServiceOn).
	commands beginner
}

type beginner interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

// NewService returns the service.
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger) *Service {
	return &Service{pool: pool, commands: pool, clock: c, log: log}
}

// NewServiceOn returns a service for the commands only, inside a transaction of the caller (the demo seed, whose reset is one
// transaction): each runs as a savepoint of it.
func NewServiceOn(tx pgx.Tx, c clock.Clock, log *slog.Logger) *Service {
	return &Service{commands: tx, clock: c, log: log}
}

// WithPresence sets who is expected at the school (feature.Deps.Presence).
func (s *Service) WithPresence(p *presence.Hooks) *Service {
	s.absences = Absences{Presence: p}
	return s
}

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// dayOf is the date of an instant in Zurich.
func dayOf(now time.Time) time.Time {
	z := now.In(clock.Zurich)
	return date(z.Year(), z.Month(), z.Day())
}

func principal(ctx context.Context) (session.Principal, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return session.Principal{}, status.Error(codes.Unauthenticated, "no session")
	}
	return p, nil
}

func subject(p session.Principal) authz.Subject {
	return authz.Subject{UserID: p.UserID, Roles: p.Roles}
}

func isUUID(s string) bool {
	_, err := uuid.Parse(s)
	return err == nil
}

func invalid(field string) error { return status.Error(codes.InvalidArgument, field) }

func refused(why string) error { return status.Error(codes.FailedPrecondition, why) }

// done maps an error to the answer: a status error as it is, anything else INTERNAL, logged without detail.
func (s *Service) done(what string, err error) error {
	if err == nil {
		return nil
	}
	if st, ok := status.FromError(err); ok {
		return st.Err()
	}
	return dbfail.Internal(s.log, "meals", what, err)
}

// read runs do on one snapshot.
func (s *Service) read(ctx context.Context, what string, do func(tx pgx.Tx, now time.Time) error) error {
	return s.done(what, pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		return do(tx, s.clock.Now())
	}))
}

// again reads the answer of a repeated request, whose change ran at the instant at.
type again func(tx pgx.Tx, now, at time.Time) error

// command runs a change once per idempotency key (PROTO-CONTRACTS §4). In the change's own transaction it stores what is bare of the answer, and
// a repeated request reads the rest again, with the rights the caller has then.
func (s *Service) command(ctx context.Context, p session.Principal, key, method string, out proto.Message, do func(tx pgx.Tx, now time.Time) error, repeat again) error {
	if !isUUID(key) {
		return invalid("idempotency_key")
	}
	now := s.clock.Now()
	return s.done(method, pgx.BeginFunc(ctx, s.commands, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('command:' || $1))`, key); err != nil {
			return err
		}
		var stored []byte
		var owner, storedMethod string
		var at time.Time
		err := tx.QueryRow(ctx, `SELECT response, user_id::text, method, created_at FROM processed_commands WHERE idempotency_key = $1::uuid`, key).
			Scan(&stored, &owner, &storedMethod, &at)
		if err == nil {
			if owner != p.UserID || storedMethod != method {
				return invalid("idempotency_key")
			}
			if err := proto.Unmarshal(stored, out); err != nil {
				return err
			}
			return repeat(tx, now, at)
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
		kept := proto.Clone(out)
		bare(kept.ProtoReflect())
		response, err := proto.Marshal(kept)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO processed_commands (idempotency_key, user_id, method, response, created_at)
			VALUES ($1::uuid, $2::uuid, $3, $4, $5)`, key, p.UserID, method, response, now)
		return err
	}))
}

// bare leaves in an answer its IDs, states, counts, yes and no. Names, texts, days, times, amounts and lists go: processed_commands holds
// nothing personal.
func bare(m protoreflect.Message) {
	m.Range(func(f protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		name := string(f.Name())
		switch {
		case f.IsList() || f.IsMap() || f.Kind() == protoreflect.Int64Kind || f.Kind() == protoreflect.BytesKind:
			m.Clear(f)
		case f.Kind() == protoreflect.MessageKind && f.Message().ParentFile().Package() != m.Descriptor().ParentFile().Package():
			m.Clear(f)
		case f.Kind() == protoreflect.MessageKind:
			bare(v.Message())
		case f.Kind() == protoreflect.StringKind && name != "id" && !strings.HasSuffix(name, "_id"):
			m.Clear(f)
		}
		return true
	})
}

// studentAgain reads a student's lunch for a repeated request.
func studentAgain(ctx context.Context, p session.Principal, studentID string, out **mealsv1.StudentMeals) again {
	return func(tx pgx.Tx, now, _ time.Time) error {
		c, err := mayChange(ctx, tx, p, studentID, dayOf(now))
		if err != nil {
			return err
		}
		r, err := readRules(ctx, tx, false)
		if err != nil {
			return err
		}
		*out, err = answer(ctx, tx, now, r, c, studentID)
		return err
	}
}

// from is a set of weekdays that holds from a day on.
type from struct {
	Day  time.Time
	Days Weekdays
}

// site is a site of the school with its meal weekdays; the one entry of a school without sites has no ID and no name.
type site struct {
	ID, Name string
	// Days are the weekdays of the last entry: those that hold in the end.
	Days Weekdays
	held []from // by day, the last one first
}

// tariff is what a meal and a staff meal cost from a day on.
type tariff struct {
	Day          time.Time
	Price, Staff int64
}

// rules are the lunch settings.
type rules struct {
	tariffs    []tariff // by day, the last one first
	Cutoff     string   // "08:00"
	Periods    []string
	CostCentre string
	Version    int64
	Sites      []site // by name, never empty
	Office     string // the address a guardian writes to
	Phone      string // the phone number of the office
	ByOffice   bool   // the office alone enters the weekdays
	modes      []mode // by day, the last one first
}

// tariff is what holds on the day. The first entry has no beginning, so every day has one.
func (r rules) tariff(d time.Time) tariff {
	for _, t := range r.tariffs {
		if !t.Day.After(d) {
			return t
		}
	}
	return tariff{}
}

func (r rules) price(d time.Time) int64 { return r.tariff(d).Price }

func (r rules) staffPrice(d time.Time) int64 { return r.tariff(d).Staff }

// readRules reads the settings; with lock they stay as they are until the transaction ends. The settings are always locked before a
// student (lockStudent), so a change of the settings and a command never wait for each other.
func readRules(ctx context.Context, db querier, lock bool) (r rules, err error) {
	sql := `SELECT to_char(cutoff, 'HH24:MI'), periods, cost_centre, row_version, weekdays_by = 'OFFICE' FROM meal_settings`
	if lock {
		sql += ` FOR SHARE`
	}
	if err = db.QueryRow(ctx, sql).Scan(&r.Cutoff, &r.Periods, &r.CostCentre, &r.Version, &r.ByOffice); err != nil {
		return r, err
	}
	if r.modes, err = readModes(ctx, db); err != nil {
		return r, err
	}
	rows, err := db.Query(ctx, `SELECT valid_from, price_rappen, staff_price_rappen FROM meal_prices ORDER BY valid_from DESC`)
	if err != nil {
		return r, err
	}
	if r.tariffs, err = pgx.CollectRows(rows, pgx.RowToStructByPos[tariff]); err != nil {
		return r, err
	}
	// A site without its own weekdays has those of the school before it had sites, else every weekday.
	rows, err = db.Query(ctx, `
		SELECT coalesce(s.site_id::text, ''), coalesce(s.name, ''), coalesce(own.valid_from, school.valid_from, '0001-01-01'::date), coalesce(own.weekdays, school.weekdays, $1)
		FROM (SELECT 1) one LEFT JOIN sites s ON true
		LEFT JOIN meal_weekdays own ON own.site_id = s.site_id
		LEFT JOIN meal_weekdays school ON school.site_id IS NULL AND own.site_id IS NULL
		ORDER BY s.name, 1, 3 DESC`, int16(EveryWeekday))
	if err != nil {
		return r, err
	}
	type entry struct {
		ID, Name string
		from
	}
	entries, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (e entry, err error) {
		err = row.Scan(&e.ID, &e.Name, &e.Day, &e.Days)
		return
	})
	if err != nil {
		return r, err
	}
	for _, e := range entries {
		if n := len(r.Sites); n == 0 || r.Sites[n-1].ID != e.ID {
			r.Sites = append(r.Sites, site{ID: e.ID, Name: e.Name, Days: e.Days})
		}
		last := &r.Sites[len(r.Sites)-1]
		last.held = append(last.held, e.from)
	}
	err = db.QueryRow(ctx, `
		SELECT coalesce((SELECT email::text FROM users WHERE roles & $1 <> 0 AND status = 'ACTIVE'
		                 ORDER BY roles & $2 <> 0 DESC, created_at, user_id LIMIT 1), ''), coalesce((SELECT phone FROM school_settings), '')`,
		int32(authz.Office), int32(authz.RoleSecretary)).Scan(&r.Office, &r.Phone)
	return r, err
}

// site is the site with the ID; ok is false for an unknown one.
func (r rules) site(id string) (site, bool) {
	for _, s := range r.Sites {
		if s.ID == id {
			return s, true
		}
	}
	return site{}, false
}

// place is the site a subscription or a class belongs to: its own, or the school's first (the oldest) when it names none, as after
// the school got its first sites.
func (r rules) place(id string) string {
	if id != "" {
		return id
	}
	first := r.Sites[0].ID
	for _, s := range r.Sites {
		first = min(first, s.ID)
	}
	return first
}

// served are the weekdays on which the site serves lunch as they hold on the day. A site whose own weekdays begin later served every weekday
// before.
func (r rules) served(id string, d time.Time) Weekdays {
	s, _ := r.site(r.place(id))
	return s.on(d)
}

func (s site) on(d time.Time) Weekdays {
	for _, h := range s.held {
		if !h.Day.After(d) {
			return h.Days
		}
	}
	return EveryWeekday
}

// serves reports whether the site serves lunch on the day; no site: whether any site does.
func (r rules) serves(c Calendar, id string, d time.Time) bool {
	if !c.SchoolDay(d) {
		return false
	}
	if id != "" {
		return r.served(id, d).Has(d)
	}
	return slices.ContainsFunc(r.Sites, func(s site) bool { return s.on(d).Has(d) })
}

// closed reports whether the cutoff of the day has passed at now.
func (r rules) closed(day, now time.Time) bool {
	today := dayOf(now)
	return day.Before(today) || (day.Equal(today) && now.In(clock.Zurich).Format("15:04") >= r.Cutoff)
}

// openDay is the first day whose cutoff has not passed.
func (r rules) openDay(now time.Time) time.Time {
	today := dayOf(now)
	if r.closed(today, now) {
		return today.AddDate(0, 0, 1)
	}
	return today
}

func (r rules) wire(now time.Time) *mealsv1.MealRules {
	open := r.openDay(now)
	out := &mealsv1.MealRules{PriceRappen: r.price(open), Cutoff: r.Cutoff, FirstOpenDay: wireDay(open), OfficeEmail: r.Office, OfficePhone: r.Phone, WeekdaysByOffice: r.ByOffice,
		Billing: r.mode(open).wire(open)}
	if next, ok := r.next(open); ok {
		out.NextBilling = next.wire(open)
	}
	for _, p := range r.Periods {
		out.Periods = append(out.Periods, wirePeriod(p))
	}
	slices.Sort(out.Periods)
	for _, s := range r.Sites {
		out.Sites = append(out.Sites, s.wire())
	}
	return out
}

func (s site) wire() *mealsv1.MealSite {
	return &mealsv1.MealSite{SiteId: s.ID, Name: s.Name, Weekdays: s.Days.List()}
}

// siteOf is the site of the student's class on the day; between two school years the class she goes to next, else her last one. The first
// site for a class or a student without one, empty in a school without sites.
func siteOf(ctx context.Context, db querier, studentID string, day time.Time) (id string, err error) {
	err = db.QueryRow(ctx, `
		SELECT coalesce(coalesce((SELECT c.site_id FROM student_enrollments e JOIN classes c USING (class_id)
		                 WHERE e.student_id = $1::uuid
		                 ORDER BY e.active_period @> $2::date DESC, lower(e.active_period) > $2::date DESC, abs(lower(e.active_period) - $2::date) LIMIT 1),
		                (SELECT site_id FROM sites ORDER BY site_id LIMIT 1))::text, '')`, studentID, iso(day)).Scan(&id)
	return
}

// lockStudent makes the commands on one student's lunch wait for each other. Whoever needs several students in one transaction (the import, a change
// of the calendar) takes them in the order of their IDs.
func lockStudent(ctx context.Context, tx pgx.Tx, studentID string) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('meals:' || $1))`, studentID)
	return err
}

// caller is who asks about one student.
type caller struct {
	session.Principal
	// staff keeps the lunch of every child: finance and the office.
	staff bool
	// waives may give Kulanz.
	waives bool
	// billing sees the amounts: staff, and a guardian with the right billing.
	billing bool
	// byPhone: a pickup restriction names the guardian for the child. She reads what is ordered and paid and changes nothing of it: whoever
	// cancels a lunch decides where the child is at noon (REQ-CUST-SAFE-012).
	byPhone bool
}

// mayChange is access for a command: whoever only reads the lunch is refused like anybody else.
func mayChange(ctx context.Context, db querier, p session.Principal, studentID string, today time.Time) (caller, error) {
	c, err := access(ctx, db, p, studentID, today)
	if err == nil && c.byPhone {
		err = status.Error(codes.PermissionDenied, "student")
	}
	return c, err
}

// access decides whether the caller may keep the student's lunch: staff every student's, a guardian the children she acts for. Anyone
// else gets PERMISSION_DENIED, also for an ID that does not exist.
func access(ctx context.Context, db querier, p session.Principal, studentID string, today time.Time) (caller, error) {
	c := caller{Principal: p, staff: authz.Allow(subject(p), authz.ActionMealsOverview), waives: authz.Allow(subject(p), authz.ActionMealsWaive)}
	if !isUUID(studentID) {
		return c, invalid("student_id")
	}
	denied := status.Error(codes.PermissionDenied, "student")
	if c.staff {
		c.billing = true
		var known bool
		if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM students WHERE student_id = $1::uuid)`, studentID).Scan(&known); err != nil {
			return c, err
		}
		if !known {
			return c, denied
		}
		return c, nil
	}
	rel, err := people.Relations(ctx, db, today, p.UserID)
	if err != nil {
		return c, err
	}
	if !p.Roles.Has(authz.RoleGuardian) || !rel.ActsFor(studentID) {
		return c, denied
	}
	c.byPhone = rel.WhereaboutsWithheld(studentID)
	err = db.QueryRow(ctx, `
		SELECT coalesce(bool_or(sg.billing), false) FROM student_guardians sg JOIN guardians g USING (guardian_id)
		WHERE sg.student_id = $1::uuid AND g.user_id = $2::uuid AND sg.valid_period @> $3::date`, studentID, p.UserID, iso(today)).Scan(&c.billing)
	return c, err
}

// text reads an optional text of a request: trimmed, at most MaxText characters.
func text(field, value string) (string, error) {
	value = strings.TrimSpace(value)
	if utf8.RuneCountInString(value) > MaxText {
		return "", invalid(field)
	}
	return value, nil
}

// guardian is an account of a student's guardian.
type guardian struct {
	UserID, Name string
	Billing      bool
	// Kept: a pickup restriction names her for the child, so nobody tells her of a change (REQ-CUST-SAFE-012); she still pays.
	Kept bool
}

// guardians are the guardians who keep the student's lunch today (custody or academic view) and those with billing, never one who is
// linked for information only, by name. Whom a pickup restriction names for the child is marked as Kept.
func guardians(ctx context.Context, db querier, studentID string, today time.Time) (booking, billing []guardian, err error) {
	rows, err := db.Query(ctx, `
		SELECT g.user_id::text, u.first_name || ' ' || u.last_name, sg.billing, pickup_restricted(sg.student_id, g.user_id, daterange($2::date, NULL)),
		       sg.custody OR sg.academic_view
		FROM student_guardians sg JOIN guardians g USING (guardian_id) JOIN users u ON u.user_id = g.user_id
		WHERE sg.student_id = $1::uuid AND sg.valid_period @> $2::date AND NOT sg.info_only
		ORDER BY u.first_name, u.last_name, g.user_id`, studentID, iso(today))
	if err != nil {
		return nil, nil, err
	}
	var g guardian
	var books bool
	_, err = pgx.ForEachRow(rows, []any{&g.UserID, &g.Name, &g.Billing, &g.Kept, &books}, func() error {
		if books {
			booking = append(booking, g)
		}
		if g.Billing {
			billing = append(billing, g)
		}
		return nil
	})
	return booking, billing, err
}

// told are those of the list who hear of a change.
func told(list []guardian) []guardian {
	return slices.DeleteFunc(slices.Clone(list), func(g guardian) bool { return g.Kept })
}

func ids(list []guardian) []string {
	out := make([]string, 0, len(list))
	for _, g := range told(list) {
		out = append(out, g.UserID)
	}
	return out
}

func names(list []guardian) []string {
	out := make([]string, 0, len(list))
	for _, g := range told(list) {
		out = append(out, g.Name)
	}
	return out
}

// announce writes the live events of a change of a student's lunch: her guardians and the staff read the student again, the kitchen
// the days from first to last (last zero: every later day). The kitchen's event names no student. silent are guardians who hear nothing.
func announce(ctx context.Context, tx pgx.Tx, now time.Time, studentID string, first, last time.Time, silent ...string) error {
	booking, billing, err := guardians(ctx, tx, studentID, dayOf(now))
	if err != nil {
		return err
	}
	scopes := []string{events.ScopeOffice, events.ScopeFinance}
	for _, g := range told(append(booking, billing...)) {
		if scope := events.UserScope(g.UserID); !slices.Contains(scopes, scope) && !slices.Contains(silent, g.UserID) {
			scopes = append(scopes, scope)
		}
	}
	payload, err := proto.Marshal(&mealsv1.StudentMealsChanged{StudentId: studentID})
	if err != nil {
		return err
	}
	version := now.UnixMicro() // the lunch of a student is several rows; the instant orders its changes
	if err := events.Append(ctx, tx, now, events.New{Scopes: scopes, Type: EventStudent, EntityID: studentID, RowVersion: version, Payload: payload}); err != nil {
		return err
	}
	return announceKitchen(ctx, tx, now, first, last)
}

// kitchenID is the entity of the kitchen's events: there is one kitchen list.
const kitchenID = "00000000-0000-0000-0000-000000000000"

// announceKitchen tells the kitchen the days on which the count changed, and the readers of the lunch list that it changed.
func announceKitchen(ctx context.Context, tx pgx.Tx, now time.Time, first, last time.Time) error {
	k := &mealsv1.KitchenChanged{FirstDay: wireDay(first)}
	if !last.IsZero() {
		k.LastDay = wireDay(last)
	}
	payload, err := proto.Marshal(k)
	if err != nil {
		return err
	}
	if err := events.Append(ctx, tx, now, events.New{Scopes: []string{events.ScopeKitchen}, Type: EventKitchen, EntityID: kitchenID, RowVersion: now.UnixMicro(), Payload: payload}); err != nil {
		return err
	}
	return announceList(ctx, tx, now)
}

// announceList tells the open lunch lists to read again: the kitchen, the care staff, the teachers and the office. It says neither the days nor whom it is
// about, because some of them must not learn where a child is (REQ-CUST-SAFE-012).
func announceList(ctx context.Context, tx pgx.Tx, now time.Time) error {
	payload, err := proto.Marshal(&mealsv1.LunchListChanged{})
	if err != nil {
		return err
	}
	return events.Append(ctx, tx, now, events.New{Scopes: []string{events.ScopeKitchen, events.ScopeCare, events.ScopeTeachers, events.ScopeOffice}, Type: EventList, EntityID: kitchenID,
		RowVersion: now.UnixMicro(), Payload: payload})
}
