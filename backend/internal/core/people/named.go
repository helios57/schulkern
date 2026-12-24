package people

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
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
	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// The person whom a pickup restriction names finds nothing of the child in the program (REQ-CUST-SAFE-012), in no role. That is decided in one
// place, before a method runs, so a new RPC is closed until somebody opens it (authz.OpenToNamed: what a guardian still reads and does):
//   - a request of hers with the ID of the child, of a record about the child or of another guardian of the child ends with PERMISSION_DENIED
//     "student", never with a reason;
//   - a read of hers runs in a school without the child: every list, count and file is made without her (PrepareConn);
//   - a command of hers that names nobody runs in the whole school, so that everybody concerned is told and nothing is lost; what it answers with a
//     list of children is read again in the school without the child (Again).
// Which tables and records are about a child says the schema itself.

// Hidden says what the schema cannot say: when a row of a table is about children although no column names them. The conditions are SQL on the row
// {t}; {students} are the children kept from the reader.
type Hidden struct {
	Table string
	// View hides the row from her reads: every child it is about is kept from her. Record is whether a request may not name it: one of them is.
	View, Record string
}

// AddHidden registers such a table of a feature.
func (h *Hooks) AddHidden(more ...Hidden) { h.hidden = append(h.hidden, more...) }

// coreHidden are those of core.
var coreHidden = []Hidden{
	// The address of another guardian.
	{Table: "households", View: `EXISTS (SELECT 1 FROM public.guardians x WHERE x.household_id = {t}.household_id AND x.guardian_id = ANY({guardians}))`},
	// The report and the files of an import name everybody in it.
	{Table: "sync_runs", View: `true`},
}

// Keeper keeps the children from whoever a pickup restriction names.
type Keeper struct {
	clock  clock.Clock
	log    *slog.Logger
	hooks  *Hooks
	schema atomic.Pointer[schema]
}

// NewKeeper returns the keeper; hooks may be filled until the installation serves.
func NewKeeper(clk clock.Clock, log *slog.Logger, hooks *Hooks) *Keeper {
	return &Keeper{clock: clk, log: log, hooks: hooks}
}

// keptOut is what somebody named finds nowhere: the children, their other guardians, and the accounts of both but for the members of the staff.
type keptOut struct{ students, guardians, users []string }

func (k keptOut) everybody() []string { return slices.Concat(k.students, k.guardians, k.users) }

func (k keptOut) signature() string {
	return strings.Join(slices.Concat(k.students, []string{"/"}, k.guardians, []string{"/"}, k.users), " ")
}

type (
	keptOutKey struct{} // the children this very call reads without
	keptForKey struct{} // the children kept from the caller of a command
	askedKey   struct{} // the account of a caller from whom nobody was kept when her command began
)

// readKept reads whom the restrictions keep from the account from today on, also one that begins later.
func readKept(ctx context.Context, db Querier, now time.Time, userID string) (keptOut, error) {
	var k keptOut
	kept, err := RestrictedFor(ctx, db, Days{From: now.In(clock.Zurich)}, userID)
	if err != nil || len(kept) == 0 {
		return k, err
	}
	k.students = slices.Sorted(maps.Keys(kept))
	// The other guardians of the child and her own account; a guardian who works at the school stays a colleague by her account.
	err = db.QueryRow(ctx, `
		WITH others AS (
			SELECT DISTINCT g.guardian_id, g.user_id FROM student_guardians sg JOIN guardians g USING (guardian_id)
			WHERE sg.student_id = ANY($1::uuid[]) AND g.user_id IS DISTINCT FROM $2::uuid)
		SELECT ARRAY(SELECT guardian_id::text FROM others ORDER BY 1),
		       ARRAY(SELECT user_id::text FROM users WHERE roles_at(user_id, roles, $4) & $3 = 0 AND user_id <> $2::uuid
		             AND (user_id IN (SELECT user_id FROM others) OR user_id IN (SELECT user_id FROM students WHERE student_id = ANY($1::uuid[]))) ORDER BY 1)`,
		k.students, userID, int32(staffMask), now).Scan(&k.guardians, &k.users)
	return k, err
}

// KeptFrom returns the IDs somebody named finds nowhere: of the children, of their other guardians and of the accounts of both; none for
// everybody else.
func (x *Keeper) KeptFrom(ctx context.Context, db Querier, userID string) ([]string, error) {
	k, err := readKept(ctx, db, x.clock.Now(), userID)
	return k.everybody(), err
}

// Guard returns what the transport asks before every RPC, once the request is decoded: the context the method runs in, or the refusal.
func (x *Keeper) Guard(pool *pgxpool.Pool) func(ctx context.Context, method string, req any) (context.Context, error) {
	return func(ctx context.Context, method string, req any) (context.Context, error) {
		p, ok := session.PrincipalFrom(ctx)
		open := p.Roles.Has(authz.RoleGuardian) && authz.OpenToNamed(method)
		if !ok || p.Device != "" || open && p.Roles == authz.RoleGuardian || authz.JudgesEverybody(method) {
			return ctx, nil // a shared tablet is no person (ADR-23)
		}
		m, ok := req.(proto.Message)
		if !ok {
			return ctx, status.Error(codes.Internal, "internal")
		}
		k, err := readKept(ctx, pool, x.clock.Now(), p.UserID)
		if err != nil {
			return ctx, x.failed(err)
		}
		if len(k.students) == 0 {
			if !open && !authz.Reads(method) {
				ctx = context.WithValue(ctx, askedKey{}, asked{p.UserID, x.clock.Now().In(clock.Zurich)})
			}
			return ctx, nil
		}
		if open {
			// Whoever works at the school too reads and does it as a guardian alone: the lists of the staff are not open to her.
			if !authz.JudgesNamed(method) {
				p = p.InView(corev1.Role_ROLE_GUARDIAN)
			}
			return session.WithPrincipal(ctx, p), nil
		}
		if authz.ClosedToNamed(method) {
			return ctx, status.Error(codes.PermissionDenied, "student")
		}
		reads := authz.Reads(method)
		named, err := x.names(ctx, pool, k, namedIn(m.ProtoReflect(), nil), !reads)
		if err != nil {
			return ctx, x.failed(err)
		}
		if named {
			return ctx, status.Error(codes.PermissionDenied, "student")
		}
		if reads {
			return context.WithValue(ctx, keptOutKey{}, k), nil
		}
		return context.WithValue(ctx, keptForKey{}, k), nil
	}
}

// asked is who was asked for by the Guard, and on which day.
type asked struct {
	user  string
	today time.Time
}

// AskAgain asks for the caller of a command again before it is kept: what it changes is locked by now, so a restriction that was recorded while it
// waited is found, and it is refused as the Guard would have done. Every runner of commands about children asks here.
func AskAgain(ctx context.Context, db Querier) error {
	who, ok := ctx.Value(askedKey{}).(asked)
	if !ok {
		return nil
	}
	kept, err := RestrictedFor(ctx, db, Days{From: who.today}, who.user)
	if err == nil && len(kept) > 0 {
		err = status.Error(codes.PermissionDenied, "student")
	}
	return err
}

// Asking is what a transaction runs that reads or writes about children outside a runner of commands: do, and then AskAgain.
func Asking(ctx context.Context, do func(tx pgx.Tx) error) func(tx pgx.Tx) error {
	return func(tx pgx.Tx) error {
		if err := do(tx); err != nil {
			return err
		}
		return AskAgain(ctx, tx)
	}
}

// Reading is the Guard of what is read without an RPC: a file of a feature, the calendar link. It returns the context to read in. A guardian and
// nothing else reads by the rules of the feature, like the RPCs of authz.OpenToNamed.
func (x *Keeper) Reading(ctx context.Context, db Querier, p session.Principal) (context.Context, error) {
	if p.Device != "" || p.Roles == authz.RoleGuardian {
		return ctx, nil
	}
	k, err := readKept(ctx, db, x.clock.Now(), p.UserID)
	if err != nil || len(k.students) == 0 {
		return ctx, err
	}
	return context.WithValue(ctx, keptOutKey{}, k), nil
}

func (x *Keeper) failed(err error) error {
	if err == nil {
		return nil
	}
	return dbfail.Internal(x.log, "people", "asking for the pickup restrictions", err)
}

// Again returns the context in which a command reads the lists it answers with, after its transaction: for somebody named a school without the
// child. ok is false for everybody else, whose answer stands.
func Again(ctx context.Context) (_ context.Context, ok bool) {
	k, ok := ctx.Value(keptForKey{}).(keptOut)
	if !ok {
		return ctx, false
	}
	return context.WithValue(ctx, keptOutKey{}, k), true
}

// keptBack are the children kept from the caller of a command, for what it answers with from inside its transaction, such as the names in a warning.
func keptBack(ctx context.Context) []string {
	k, _ := ctx.Value(keptForKey{}).(keptOut)
	return k.students
}

// LeftOut returns the students a read is made without, for what no view stands in front of: the access log of the health data, which only its own
// functions read.
func LeftOut(ctx context.Context) []string {
	k, _ := ctx.Value(keptOutKey{}).(keptOut)
	return k.students
}

// names reports whether one of the IDs is one of the children, of their other guardians or of a record about the children: of them alone, and with
// command also of a record about others too (a group), which a command would save without them.
func (x *Keeper) names(ctx context.Context, db Querier, k keptOut, ids []string, command bool) (bool, error) {
	if len(ids) == 0 {
		return false, nil
	}
	everybody := k.everybody()
	if slices.ContainsFunc(ids, func(id string) bool { return slices.Contains(everybody, id) }) {
		return true, nil
	}
	s, err := x.schemaOf(ctx, db)
	if err != nil {
		return false, err
	}
	var parts []string
	for _, t := range s.names {
		if key := s.tables[t].key; key != "" {
			if cond := s.hides(t, "t0", 0, k, x.hidden(), command); cond != "" {
				parts = append(parts, `EXISTS (SELECT 1 FROM public.`+quoted(t)+` t0 WHERE t0.`+quoted(key)+` = ANY($1::uuid[]) AND (`+cond+`))`)
			}
		}
	}
	var named bool
	err = db.QueryRow(ctx, `SELECT `+strings.Join(parts, " OR "), ids).Scan(&named)
	return named, err
}

func (x *Keeper) hidden() map[string]Hidden {
	out := map[string]Hidden{}
	for _, h := range coreHidden {
		out[h.Table] = h
	}
	if x.hooks != nil {
		for _, h := range x.hooks.hidden {
			out[h.Table] = h
		}
	}
	return out
}

// keptConn is where a connection remembers for whom it has views, and whether they stand in front of the tables now.
const keptConn = "schulkern.kept"

type keptViews struct {
	signature string
	front     bool
}

// The views stand in front of the tables, or behind them, where no name finds them: the schema of the temporary objects is the last one then. The setting
// tells a query that somebody named reads, although the restriction itself is not there (core notify). The changed path also makes the statements the
// connection has prepared look for their tables again.
const (
	viewsInFront = `SELECT set_config('schulkern.named', 'yes', false), set_config('search_path', 'pg_temp, public', false)`
	viewsBehind  = `SELECT set_config('schulkern.named', '', false), set_config('search_path', 'public, pg_temp', false)`
)

// PrepareConn gives a read of somebody named a connection on which the children kept from her are not there: a temporary view stands in front of
// every table about them. Every other call, also her own question who is kept from her, gets the tables: on a connection with views they go behind first.
// They are built once for a connection and serve one person; for another one the connection is closed. It is the PrepareConn of the pool.
func (x *Keeper) PrepareConn(ctx context.Context, conn *pgx.Conn) (bool, error) {
	k, named := ctx.Value(keptOutKey{}).(keptOut)
	have, _ := conn.PgConn().CustomData()[keptConn].(keptViews)
	if have.front == named && (!named || have.signature == k.signature()) {
		return true, nil
	}
	if named && have.signature != "" && have.signature != k.signature() {
		return false, nil
	}
	sql := viewsBehind
	if named {
		sql = viewsInFront
		if have.signature == "" {
			s, err := x.schemaOf(ctx, conn)
			if err != nil {
				return false, err
			}
			sql = s.views(k, x.hidden()) + viewsInFront
		}
		have.signature = k.signature()
	}
	have.front = named
	// Noted before it runs: a connection on which it failed is closed.
	conn.PgConn().CustomData()[keptConn] = have
	_, err := conn.Exec(ctx, sql)
	return err == nil, err
}

// schema is what the database says about its tables.
type schema struct {
	names  []string
	tables map[string]*table
}

type table struct {
	columns []column
	key     string // the one column of the primary key, when it is a uuid
	student bool   // a column holds a student
}

type column struct {
	name, typ string
	student   bool // it holds a student, directly or by way of another table (a week plan names her enrollment)
	guardian  bool // it holds a guardian in the same way
	refs      []ref
}

// ref is a foreign key of a column; part: the row goes when the row it names goes.
type ref struct {
	table, column string
	part          bool
}

func quoted(name string) string { return pgx.Identifier{name}.Sanitize() }

// schemaOf reads the tables once: they do not change while an installation runs.
func (x *Keeper) schemaOf(ctx context.Context, db Querier) (*schema, error) {
	if s := x.schema.Load(); s != nil {
		return s, nil
	}
	s := &schema{tables: map[string]*table{}}
	rows, err := db.Query(ctx, `
		SELECT c.relname, a.attname, format_type(a.atttypid, a.atttypmod),
		       coalesce((SELECT cardinality(p.conkey) = 1 AND p.conkey[1] = a.attnum FROM pg_constraint p WHERE p.conrelid = c.oid AND p.contype = 'p'), false),
		       coalesce((SELECT array_agg(t.relname || '|' || ta.attname || '|' || (f.confdeltype = 'c' AND cardinality(f.conkey) = 1)::text ORDER BY f.conname)
		                 FROM pg_constraint f CROSS JOIN LATERAL unnest(f.conkey, f.confkey) k (here, there) JOIN pg_class t ON t.oid = f.confrelid
		                 JOIN pg_attribute ta ON ta.attrelid = t.oid AND ta.attnum = k.there
		                 WHERE f.contype = 'f' AND f.conrelid = c.oid AND k.here = a.attnum), '{}')
		FROM pg_class c JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped
		WHERE c.relnamespace = 'public'::regnamespace AND c.relkind IN ('r', 'p') ORDER BY c.relname, a.attnum`)
	if err != nil {
		return nil, err
	}
	var name string
	var c column
	var key bool
	var refs []string
	if _, err := pgx.ForEachRow(rows, []any{&name, &c.name, &c.typ, &key, &refs}, func() error {
		t := s.tables[name]
		if t == nil {
			t = &table{}
			s.tables[name], s.names = t, append(s.names, name)
		}
		c.refs = nil
		for _, r := range refs {
			p := strings.Split(r, "|")
			c.refs = append(c.refs, ref{p[0], p[1], p[2] == "true"})
		}
		if key && c.typ == "uuid" {
			t.key = c.name
		}
		t.columns = append(t.columns, c)
		return nil
	}); err != nil {
		return nil, err
	}
	s.follow()
	x.schema.Store(s)
	return s, nil
}

// follow marks the columns that hold a student or a guardian.
func (s *schema) follow() {
	at := func(t, c string) *column {
		if s.tables[t] == nil {
			return nil
		}
		i := slices.IndexFunc(s.tables[t].columns, func(x column) bool { return x.name == c })
		if i < 0 {
			return nil
		}
		return &s.tables[t].columns[i]
	}
	if c := at("students", "student_id"); c != nil {
		c.student = true
	}
	if c := at("guardians", "guardian_id"); c != nil {
		c.guardian = true
	}
	for found := true; found; {
		found = false
		for _, t := range s.tables {
			for i := range t.columns {
				c := &t.columns[i]
				for _, r := range c.refs {
					to := at(r.table, r.column)
					if to != nil && (to.student && !c.student || to.guardian && !c.guardian) {
						c.student, c.guardian, found = c.student || to.student, c.guardian || to.guardian, true
					}
				}
				t.student = t.student || c.student
			}
		}
	}
}

func in(column string, ids []string) string { return column + ` = ANY(` + list(ids) + `)` }

// list is the IDs as SQL; they come from the database.
func list(ids []string) string { return `'{` + strings.Join(ids, ",") + `}'::uuid[]` }

// hides is the condition of the rows of a table that somebody named does not find ("" for none), or with record that her request may not name:
//   - a row with the child, and a row that is a part of such a row (an enrolment of a plan, a registration for a personal offering);
//   - a row of another guardian of the child, or of the account of one, in a table without students (a number, an invitation); with a student the
//     row is about that child, who may be another one;
//   - a row that holds one of these IDs without a foreign key (the audit trail);
//   - what a feature adds (Hidden).
func (s *schema) hides(name, as string, depth int, k keptOut, more map[string]Hidden, record bool) string {
	t := s.tables[name]
	if t == nil {
		return ""
	}
	var or []string
	add := func(cond string) {
		if cond != "" && !slices.Contains(or, cond) {
			or = append(or, cond)
		}
	}
	for _, c := range t.columns {
		at := as + "." + quoted(c.name)
		switch {
		case c.student:
			add(in(at, k.students))
		case c.guardian && !t.student:
			add(in(at, k.guardians))
		case len(c.refs) == 0 && c.typ == "uuid" && t.key != c.name:
			add(in(at, k.everybody()))
		}
		for _, r := range c.refs {
			switch {
			case !r.part || depth == 4 || c.student || c.guardian:
			case r.table == "users":
				if !t.student && name != "guardians" {
					add(in(at, k.users))
				}
			default:
				next := "t" + strconv.Itoa(depth+1)
				if cond := s.hides(r.table, next, depth+1, k, more, record); cond != "" {
					add(`EXISTS (SELECT 1 FROM public.` + quoted(r.table) + ` ` + next + ` WHERE ` + next + `.` + quoted(r.column) + ` = ` + at + ` AND (` + cond + `))`)
				}
			}
		}
	}
	cond := more[name].View
	if record {
		cond = more[name].Record
	}
	add(strings.NewReplacer("{t}", as, "{students}", list(k.students), "{guardians}", list(k.guardians)).Replace(cond))
	return strings.Join(or, " OR ")
}

// masked are the columns of an account that say whose it is. The account of another guardian stays in the reads without them: a row she wrote about
// another child stays that child's.
var masked = []string{"first_name", "last_name", "email"}

// views writes the views of somebody named.
func (s *schema) views(k keptOut, more map[string]Hidden) string {
	var out strings.Builder
	for _, name := range s.names {
		cond := ""
		if name != "users" {
			cond = s.hides(name, "t0", 0, k, more, false)
		}
		columns, plain := make([]string, 0, len(s.tables[name].columns)), true
		for _, c := range s.tables[name].columns {
			at := "t0." + quoted(c.name)
			switch {
			case name == "users" && slices.Contains(masked, c.name):
				at, plain = `CASE WHEN `+in("t0.user_id", k.users)+` THEN ''::`+c.typ+` ELSE `+at+` END AS `+quoted(c.name), false
			case c.typ == "uuid[]":
				at, plain = `CASE WHEN `+at+` && `+list(k.everybody())+` THEN ARRAY(SELECT x FROM unnest(`+at+`) x WHERE NOT `+in("x", k.everybody())+`) ELSE `+at+` END AS `+quoted(c.name), false
			}
			columns = append(columns, at)
		}
		if cond == "" && plain {
			continue
		}
		out.WriteString(`CREATE TEMP VIEW ` + quoted(name) + ` AS SELECT ` + strings.Join(columns, ", ") + ` FROM public.` + quoted(name) + ` t0`)
		if cond != "" {
			out.WriteString(` WHERE (` + cond + `) IS NOT TRUE`)
		}
		out.WriteString("; ")
	}
	return out.String()
}

// withID adds an ID as the database spells it: an upper-case one is the same child.
func withID(ids []string, text string) []string {
	if id, err := uuid.Parse(text); err == nil {
		return append(ids, id.String())
	}
	return ids
}

// namedIn collects the IDs a request holds, but for the key that makes it repeatable.
func namedIn(m protoreflect.Message, ids []string) []string {
	add := func(fd protoreflect.FieldDescriptor, v protoreflect.Value) {
		switch fd.Kind() {
		case protoreflect.StringKind:
			if fd.Name() != "idempotency_key" {
				ids = withID(ids, v.String())
			}
		case protoreflect.MessageKind:
			ids = namedIn(v.Message(), ids)
		}
	}
	m.Range(func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		switch {
		case fd.IsMap():
			v.Map().Range(func(k protoreflect.MapKey, x protoreflect.Value) bool {
				if fd.MapKey().Kind() == protoreflect.StringKind {
					ids = withID(ids, k.String())
				}
				add(fd.MapValue(), x)
				return true
			})
		case fd.IsList():
			for i := range v.List().Len() {
				add(fd, v.List().Get(i))
			}
		default:
			add(fd, v)
		}
		return true
	})
	return ids
}
