package chores_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/chores"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	"github.com/helios57/schulkern/backend/internal/core/onsite"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
)

var errGone = errors.New("the database is gone")

// failing is a database that loses one statement of a call, counted from 1.
type failing struct {
	command.DB
	at, asked int
}

func (f *failing) Begin(ctx context.Context) (pgx.Tx, error) {
	tx, err := f.DB.Begin(ctx)
	return &failingTx{tx, f}, err
}

func (f *failing) BeginTx(ctx context.Context, o pgx.TxOptions) (pgx.Tx, error) {
	tx, err := f.DB.BeginTx(ctx, o)
	return &failingTx{tx, f}, err
}

func (f *failing) lost() bool {
	f.asked++
	return f.asked == f.at
}

type failingTx struct {
	pgx.Tx
	f *failing
}

type noRow struct{}

func (noRow) Scan(...any) error { return errGone }

func (t *failingTx) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	if t.f.lost() {
		return nil, errGone
	}
	return t.Tx.Query(ctx, sql, args...)
}

func (t *failingTx) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	if t.f.lost() {
		return noRow{}
	}
	return t.Tx.QueryRow(ctx, sql, args...)
}

func (t *failingTx) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if t.f.lost() {
		return pgconn.CommandTag{}, errGone
	}
	return t.Tx.Exec(ctx, sql, args...)
}

// Whatever statement of a call fails, the answer is INTERNAL and nothing is stored: a half list would pass for the whole one.
func TestEveryStatementFails(t *testing.T) {
	l := newList(t, "Orientierungsschule", &corev1.ChoreRules{ByLevel: true, Period: oneDay, Checking: daily, Again: true, Parents: true})
	karin, mirjam := l.as(seed.Karin), l.as(seed.Mirjam)
	l.must(l.add(karin, &corev1.Chore{Name: "Küche", Extra: true}))
	l.must(l.add(karin, &corev1.Chore{Name: "oben"}))
	mo, tu := day(2026, 11, 9), day(2026, 11, 10)
	skipped, err := l.give(karin, "Norah Keller", "oben", &corev1.AssignChoreRequest{Day: mo})
	l.must(err)
	l.must(l.mark(karin, skipped, gone))
	primary := l.id(`SELECT level_id::text FROM school_levels WHERE name = 'Primarschule'`)
	_, err = l.svc.SaveChoreRules(karin, &corev1.SaveChoreRulesRequest{IdempotencyKey: key(), Rules: &corev1.ChoreRules{LevelId: primary, ByLevel: true, Period: epoch, Checking: never, Parents: true}})
	l.must(err)
	made, err := l.svc.AddChore(karin, &corev1.AddChoreRequest{IdempotencyKey: key(), LevelId: primary, Name: "Garderobe"})
	l.must(err)
	leo := l.pupils["Leo Keller"]
	had, err := l.svc.AssignChore(karin, &corev1.AssignChoreRequest{IdempotencyKey: key(), ChoreId: made.Chore.Id, StudentId: leo, TermId: term1})
	l.must(err)
	class := l.class("OS 7/8")

	terms, who := &halfdays.Hooks{}, &presence.Hooks{}
	terms.SetTerms(epochsOf{})
	who.AddSource(l.away)
	who.SetAttends(l.week.attends)
	db := &failing{DB: l.pool}
	svc := chores.NewServiceOn(command.Runner{Feature: "chores", Pool: db, Clock: l.clock, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}).
		WithHooks(terms, who, onsite.NewHooks(who), &duty.Hooks{})
	for name, call := range map[string]func() error{
		"ListChoreClasses": func() error { _, err := svc.ListChoreClasses(karin, nil); return err },
		"GetClassChores": func() error {
			_, err := svc.GetClassChores(karin, &corev1.GetClassChoresRequest{LevelId: l.level})
			return err
		},
		"ListFamilyChores": func() error { _, err := svc.ListFamilyChores(mirjam, nil); return err },
		"GetChorePlan, day": func() error {
			_, err := svc.GetChorePlan(karin, &corev1.GetChorePlanRequest{LevelId: l.level})
			return err
		},
		"GetChorePlan, epoch": func() error {
			_, err := svc.GetChorePlan(karin, &corev1.GetChorePlanRequest{LevelId: primary})
			return err
		},
		"ExportChoreGrid": func() error {
			_, err := svc.ExportChoreGrid(karin, &corev1.ExportChoreGridRequest{LevelId: l.level, Day: mo})
			return err
		},
		"ListChoreRules": func() error { _, err := svc.ListChoreRules(karin, nil); return err },
		"SaveChoreRules": func() error {
			_, err := svc.SaveChoreRules(karin, &corev1.SaveChoreRulesRequest{IdempotencyKey: key(), Rules: &corev1.ChoreRules{LevelId: l.level, ByLevel: true, Period: oneDay, Checking: daily, Again: true, Parents: true, Version: 1}})
			return err
		},
		"MarkChore": func() error {
			_, err := svc.MarkChore(karin, &corev1.MarkChoreRequest{IdempotencyKey: key(), AssignmentId: skipped, State: gone})
			return err
		},
		"AssignChore, day": func() error {
			_, err := svc.AssignChore(karin, &corev1.AssignChoreRequest{IdempotencyKey: key(), ChoreId: l.chores["oben"], StudentId: l.pupils["Norah Keller"], Day: tu, AgainOf: skipped})
			return err
		},
		"AssignChore, epoch": func() error {
			_, err := svc.AssignChore(karin, &corev1.AssignChoreRequest{IdempotencyKey: key(), LevelId: primary, StudentId: leo, TermId: term1})
			return err
		},
	} {
		l.fails(name, db, call)
	}
	l.fails("AssignChore, a day that she has", db, func() error {
		_, err := svc.AssignChore(karin, &corev1.AssignChoreRequest{IdempotencyKey: key(), ChoreId: l.chores["oben"], StudentId: l.pupils["Norah Keller"], Day: tu, AgainOf: skipped})
		return err
	})
	// One after the other: each takes away what the next one needs no more.
	l.fails("WaiveChore", db, func() error {
		_, err := svc.WaiveChore(karin, &corev1.WaiveChoreRequest{IdempotencyKey: key(), AssignmentId: skipped})
		return err
	})
	if out, err := l.svc.AssignChore(karin, &corev1.AssignChoreRequest{IdempotencyKey: key(), ChoreId: made.Chore.Id, StudentId: leo, TermId: term1}); err != nil {
		t.Fatal(err)
	} else {
		had = out
	}
	l.fails("RemoveChoreAssignment", db, func() error {
		_, err := svc.RemoveChoreAssignment(karin, &corev1.RemoveChoreAssignmentRequest{IdempotencyKey: key(), AssignmentId: had.AssignmentId})
		return err
	})
	if _, err := l.svc.AssignChore(karin, &corev1.AssignChoreRequest{IdempotencyKey: key(), ChoreId: made.Chore.Id, StudentId: leo, TermId: term2}); err != nil {
		t.Fatal(err)
	}
	l.fails("RemoveChore", db, func() error {
		_, err := svc.RemoveChore(karin, &corev1.RemoveChoreRequest{IdempotencyKey: key(), ChoreId: made.Chore.Id})
		return err
	})

	// The list of a class by the weeks.
	_, err = l.svc.SaveChoreRules(karin, &corev1.SaveChoreRulesRequest{IdempotencyKey: key(), Rules: &corev1.ChoreRules{LevelId: l.level, Period: weeks, Checking: weekly, Parents: true, Version: 2}})
	l.must(err)
	tafel, err := l.svc.AddChore(karin, &corev1.AddChoreRequest{IdempotencyKey: key(), ClassId: class, Name: "Tafel"})
	l.must(err)
	give := &corev1.AssignChoreRequest{ChoreId: tafel.Chore.Id, StudentId: l.pupils["Finn Gerber"], FirstWeek: mo, LastWeek: mo, OverrideReason: "noch einmal"}
	give.IdempotencyKey = key()
	first, err := l.svc.AssignChore(karin, give)
	l.must(err)
	l.fails("AssignChore, weeks", db, func() error {
		give.IdempotencyKey = key()
		_, err := svc.AssignChore(karin, give)
		return err
	})
	l.fails("SetChoreCheck", db, func() error {
		_, err := svc.SetChoreCheck(karin, &corev1.SetChoreCheckRequest{IdempotencyKey: key(), AssignmentId: first.AssignmentId, WeekStart: mo, Done: true})
		return err
	})
	l.fails("ExportChoreGrid, weeks", db, func() error {
		_, err := svc.ExportChoreGrid(karin, &corev1.ExportChoreGridRequest{ClassId: class, FirstWeek: mo, LastWeek: mo})
		return err
	})
	l.fails("GetClassChores, a class", db, func() error {
		_, err := svc.GetClassChores(karin, &corev1.GetClassChoresRequest{ClassId: class})
		return err
	})
	l.fails("ListFamilyChores, weeks", db, func() error { _, err := svc.ListFamilyChores(mirjam, nil); return err })
	l.fails("AddChore", db, func() error {
		_, err := svc.AddChore(karin, &corev1.AddChoreRequest{IdempotencyKey: key(), ClassId: class, Name: "Fenster", Extra: true})
		return err
	})
	l.fails("ChangeChore", db, func() error {
		_, err := svc.ChangeChore(karin, &corev1.ChangeChoreRequest{IdempotencyKey: key(), Chore: &corev1.Chore{Id: tafel.Chore.Id, Name: "Tafel", Extra: true, Parts: []corev1.DayPart{corev1.DayPart_DAY_PART_MORNING}, Version: 1}})
		return err
	})
	// The job in the night answers nobody: it hands on what the database said.
	l.fails("Maintain", db, func() error {
		err := svc.Maintain(context.Background(), time.Date(2029, 9, 1, 3, 30, 0, 0, clock.Zurich))
		if errors.Is(err, errGone) {
			return status.Error(codes.Internal, err.Error())
		}
		return err
	})
}

// fails runs a call with its first statement lost, then its second, until nothing is lost any more.
func (l *list) fails(name string, db *failing, call func() error) {
	l.t.Helper()
	for db.at = 1; ; db.at++ {
		db.asked = 0
		err := call()
		if db.asked < db.at {
			if err != nil {
				l.t.Errorf("%s with every statement: %v", name, err)
			}
			break
		}
		if code(err) != codes.Internal {
			l.t.Errorf("%s without statement %d: %v", name, db.at, err)
		}
	}
	db.at = 0
}

// The settings do not take away a level or a site whose list has chores.
func TestUses(t *testing.T) {
	l := newList(t, "Orientierungsschule", &corev1.ChoreRules{ByLevel: true, Period: oneDay, Checking: daily})
	l.must(l.add(l.as(seed.Karin), &corev1.Chore{Name: "oben"}))
	got, err := chores.Uses{}.ListUses(context.Background(), l.pool, time.Time{})
	if err != nil || got.Levels[l.level] != 1 || len(got.Sites) != 0 {
		t.Errorf("%v %v", got, err)
	}
	l.pool.Close()
	if _, err := (chores.Uses{}).ListUses(context.Background(), l.pool, time.Time{}); err == nil {
		t.Error("no error without a database")
	}
}

// Between two epochs is counted from the end of the one to the beginning of the other.
func TestPlan_betweenEpochs(t *testing.T) {
	l := newList(t, "Orientierungsschule", &corev1.ChoreRules{ByLevel: true, Period: oneDay, Checking: daily})
	karin := l.as(seed.Karin)
	l.must(l.add(karin, &corev1.Chore{Name: "oben", Parts: []corev1.DayPart{corev1.DayPart_DAY_PART_AFTERNOON}}))
	for _, d := range []int{13, 16} {
		l.clock.Set(time.Date(2026, 11, d, 9, 0, 0, 0, clock.Zurich))
		if _, err := l.give(karin, "Finn Gerber", "oben", &corev1.AssignChoreRequest{Day: day(2026, 11, d)}); err != nil {
			t.Fatal(err)
		}
	}
	l.clock.Set(time.Date(2026, 11, 17, 9, 0, 0, 0, clock.Zurich))
	if p := l.plan(karin, nil, ""); p.TermId != "" || count(p, "Finn") != 1 {
		t.Errorf("between the epochs: %q, %d", p.TermId, count(p, "Finn"))
	}
	for want, req := range map[string]*corev1.GetChorePlanRequest{"day": {LevelId: l.level, Day: day(2026, 2, 30)}, "term_id": {LevelId: l.level, TermId: "x"}, "class_id": {},
		"site_id": {LevelId: l.level, SiteId: "x"}} {
		if _, err := l.svc.GetChorePlan(karin, req); code(err) != codes.InvalidArgument || message(err) != want {
			t.Errorf("%v, want %s", err, want)
		}
	}
	if _, err := l.svc.GetChorePlan(karin, &corev1.GetChorePlanRequest{LevelId: l.level, TermId: key()}); message(err) != "term_id" {
		t.Errorf("an epoch that nobody knows: %v", err)
	}
	if _, err := l.svc.GetChorePlan(karin, &corev1.GetChorePlanRequest{LevelId: l.level, Day: day(2020, 1, 6)}); message(err) != "day" {
		t.Errorf("a day of another year: %v", err)
	}
	if _, err := l.svc.GetChorePlan(karin, &corev1.GetChorePlanRequest{ClassId: l.class("3./4. Klasse")}); message(err) != "period" {
		t.Errorf("a list by the weeks: %v", err)
	}
	for want, req := range map[string]*corev1.AssignChoreRequest{"period": {FirstWeek: day(2026, 11, 16), LastWeek: day(2026, 11, 16)}, "no_school": {Day: day(2026, 12, 25)},
		"again_of": {Day: day(2026, 11, 17), Extra: true}, "assignment": {Day: day(2026, 11, 17), AgainOf: key()}, "day": {Day: &commonv1.LocalDate{Year: 2026, Month: 2, Day: 30}}} {
		if _, err := l.give(karin, "Finn Gerber", "oben", req); message(err) != want {
			t.Errorf("%v, want %s", err, want)
		}
	}
	if err := l.mark(karin, key(), 0); message(err) != "state" {
		t.Errorf("no state: %v", err)
	}
	if err := l.mark(karin, "x", isDone); message(err) != "assignment_id" {
		t.Errorf("no ID: %v", err)
	}
	if _, err := l.svc.ExportChoreGrid(karin, &corev1.ExportChoreGridRequest{LevelId: l.level, NoteColumns: 4}); message(err) != "note_columns" {
		t.Errorf("four columns: %v", err)
	}
	if _, err := l.svc.ExportChoreGrid(karin, &corev1.ExportChoreGridRequest{LevelId: l.level}); message(err) != "day" {
		t.Errorf("without a day: %v", err)
	}
}
