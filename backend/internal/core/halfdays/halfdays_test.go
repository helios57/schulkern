package halfdays_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

const leo = "1111001010" // Monday to Thursday morning, Tuesday and Thursday afternoon

func TestMask(t *testing.T) {
	m, err := halfdays.Parse(leo)
	if err != nil || m.String() != leo || m.Len() != 6 || halfdays.All.Len() != halfdays.Count {
		t.Fatalf("%s: %d half-days, %v", m, m.Len(), err)
	}
	var names string
	for _, d := range m.Days() {
		names += d.Name(i18n.DeCH) + ", "
	}
	if want := "Mo Vormittag, Di Vormittag, Di Nachmittag, Mi Vormittag, Do Vormittag, Do Nachmittag, "; names != want {
		t.Errorf("the days: %s, want %s", names, want)
	}
	for _, bad := range []string{"", "111100101", "11110010101", "111100101x"} {
		if _, err := halfdays.Parse(bad); !errors.Is(err, halfdays.ErrMask) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	for _, d := range []halfdays.HalfDay{{Weekday: 0}, {Weekday: 6, Afternoon: true}} {
		if d.Mask() != 0 || d.Name(i18n.En) != "" {
			t.Errorf("%+v is no half-day: %s %q", d, d.Mask(), d.Name(i18n.En))
		}
	}
}

// The half-days of a block: before the school's noon the morning, after it the afternoon; one that goes over it lies in both.
func TestTouched(t *testing.T) {
	for _, c := range []struct {
		day                int
		from, to           string
		morning, afternoon bool
	}{
		{1, "11:00", "12:15", true, false}, {1, "11:59", "12:30", true, true}, {1, "12:15", "13:00", false, true},
		{1, "12:14", "12:15", true, false}, {5, "13:30", "15:45", false, true}, {3, "09:00", "15:00", true, true},
		{0, "09:00", "15:00", false, false}, {2, "", "", false, false},
	} {
		want := halfdays.Mask(0)
		if c.morning {
			want |= halfdays.HalfDay{Weekday: c.day}.Mask()
		}
		if c.afternoon {
			want |= halfdays.HalfDay{Weekday: c.day, Afternoon: true}.Mask()
		}
		if got := halfdays.Touched(c.day, c.from, c.to, "12:15"); got != want {
			t.Errorf("%d %s–%s: %s, want %s", c.day, c.from, c.to, got, want)
		}
	}
}

type owner struct {
	err     error
	attends halfdays.Mask // 0: all of them
}

var day = time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)

func (o owner) Attended(context.Context, halfdays.Querier, []string, time.Time, time.Time) (map[string][]halfdays.Period, error) {
	if o.attends == 0 {
		o.attends = halfdays.All
	}
	return map[string][]halfdays.Period{"leo": {{From: day, To: day.AddDate(0, 1, 0), Attends: o.attends}}}, o.err
}

func (o owner) HalfDayEffects(_ context.Context, _ halfdays.Querier, _ time.Time, c halfdays.Change) ([]halfdays.Effect, error) {
	return []halfdays.Effect{{Kind: halfdays.EffectModules, Title: "Module", Text: c.Weeks[0].After.String()}}, o.err
}

func (o owner) HalfDaysChanged(context.Context, pgx.Tx, time.Time, string, halfdays.Change) error {
	return o.err
}

func (o owner) NextEpochStart(context.Context, halfdays.Querier, time.Time) (time.Time, bool, error) {
	return day, true, o.err
}

func (o owner) Epochs(context.Context, halfdays.Querier, time.Time, time.Time) ([]halfdays.Epoch, error) {
	return []halfdays.Epoch{{ID: "e", Number: 2, First: day, Last: day}}, o.err
}

// Without a feature (nil or empty hooks) nothing is known: everyone attends every half-day, nothing is touched, no epoch.
func TestHooks_defaults(t *testing.T) {
	ctx := context.Background()
	for name, h := range map[string]*halfdays.Hooks{"nil": nil, "empty": {}} {
		if got, err := h.Attended(ctx, nil, []string{"leo"}, day, day); err != nil || got != nil {
			t.Errorf("%s: presence %v, %v", name, got, err)
		}
		if got, err := h.HalfDayEffects(ctx, nil, day, halfdays.Change{}); err != nil || got != nil {
			t.Errorf("%s: effects %v, %v", name, got, err)
		}
		if err := h.HalfDaysChanged(ctx, nil, day, "", halfdays.Change{}); err != nil {
			t.Errorf("%s: a change %v", name, err)
		}
		if _, ok, err := h.NextEpochStart(ctx, nil, day); err != nil || ok || h.HasTerms() {
			t.Errorf("%s: an epoch: %v, %v", name, ok, err)
		}
	}
}

func TestHooks_registered(t *testing.T) {
	ctx := context.Background()
	h := &halfdays.Hooks{}
	h.SetPresence(owner{})
	h.AddEffects(owner{})
	h.AddEffects(owner{})
	h.SetTerms(owner{})
	if got, err := h.Attended(ctx, nil, []string{"leo"}, day, day); err != nil || len(got["leo"]) != 1 {
		t.Errorf("presence: %v, %v", got, err)
	}
	// A pupil at school on Monday morning and nothing else; of somebody nobody knows the week she is there all day (people.WeekAttendance).
	monday := owner{attends: halfdays.HalfDay{Weekday: 1}.Mask()}
	for _, c := range []struct {
		student            string
		by                 owner
		on                 time.Time
		morning, afternoon bool
	}{{"leo", monday, day, true, false}, {"leo", monday, day.AddDate(0, 0, 1), false, false}, {"leo", owner{}, day, true, true}, {"norah", monday, day, true, true}} {
		k := &halfdays.Hooks{}
		k.SetPresence(c.by)
		if m, a, err := k.AtSchool(ctx, nil, c.student, c.on); err != nil || m != c.morning || a != c.afternoon {
			t.Errorf("%s on %s: %v, %v, %v", c.student, c.on.Format("Mon"), m, a, err)
		}
	}
	broken := &halfdays.Hooks{}
	broken.SetPresence(owner{err: errors.New("no answer")})
	if m, a, err := broken.AtSchool(ctx, nil, "leo", day); err == nil || m || a {
		t.Errorf("a failed read says %v, %v", m, a)
	}
	if !halfdays.BeforeNoon("11:59", "12:15") || halfdays.BeforeNoon("12:15", "12:15") {
		t.Error("the border between the halves of a day")
	}
	if got, err := h.Attended(ctx, nil, nil, day, day); err != nil || got != nil {
		t.Errorf("nobody asked for: %v, %v", got, err)
	}
	pool := testfx.NewPool(t)
	var mael, reto, sandra string
	if err := pool.QueryRow(ctx, `SELECT (SELECT student_id::text FROM students WHERE first_name = 'Mael'), (SELECT user_id::text FROM users WHERE email = 'reto@example.ch'),
		(SELECT user_id::text FROM users WHERE email = 'sandra@example.ch')`).Scan(&mael, &reto, &sandra); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO pickup_restrictions (student_id, guardian_id, reference, valid_period, recorded_at)
		SELECT $1::uuid, g.guardian_id, 'Entscheid', '[2027-02-10,)', '2027-02-01' FROM guardians g JOIN users u USING (user_id) WHERE u.email = 'reto@example.ch'`, mael); err != nil {
		t.Fatal(err)
	}
	c := halfdays.Change{StudentID: mael, Reader: sandra, Weeks: []halfdays.Week{{From: day, To: day.AddDate(0, 0, 9), After: halfdays.All}}}
	if got, err := h.HalfDayEffects(ctx, pool, day, c); err != nil || len(got) != 2 || got[1].Text != "1111111111" {
		t.Errorf("effects: %v, %v", got, err)
	}
	// Whom a pickup restriction names on one of the days or from a later one on reads no line of any feature; once it is over she does.
	c.Reader = reto
	if got, err := h.HalfDayEffects(ctx, pool, day, c); err != nil || len(got) != 0 {
		t.Errorf("before a restriction that begins later: %v, %v", got, err)
	}
	c.Weeks = append(c.Weeks, halfdays.Week{From: day.AddDate(0, 0, 9), To: day.AddDate(0, 1, 0), After: halfdays.All})
	if got, err := h.HalfDayEffects(ctx, pool, day, c); err != nil || len(got) != 0 {
		t.Errorf("a restricted guardian reads %v, %v", got, err)
	}
	c.Reader = ""
	if _, err := h.HalfDayEffects(ctx, pool, day, c); err == nil {
		t.Error("a preview for nobody")
	}
	if got, ok, err := h.NextEpochStart(ctx, nil, day); err != nil || !ok || !got.Equal(day) || !h.HasTerms() {
		t.Errorf("the epoch: %v %v %v", got, ok, err)
	}
	h.AddFollower(owner{})
	if err := h.HalfDaysChanged(ctx, nil, day, "", halfdays.Change{}); err != nil {
		t.Errorf("a change: %v", err)
	}
	h.AddFollower(owner{err: errors.New("broken")})
	if err := h.HalfDaysChanged(ctx, nil, day, "", halfdays.Change{}); err == nil {
		t.Error("the error of a follower is swallowed")
	}
	h.AddEffects(owner{err: errors.New("broken")})
	c.Reader = sandra
	if _, err := h.HalfDayEffects(ctx, pool, day, c); err == nil {
		t.Error("an effect's error is swallowed")
	}
}

// The epochs are those of the feature that keeps them, and none without it.
func TestHooks_epochs(t *testing.T) {
	h := &halfdays.Hooks{}
	if got, err := h.Epochs(context.Background(), nil, day, day); err != nil || got != nil {
		t.Errorf("without a feature: %v, %v", got, err)
	}
	h.SetTerms(owner{})
	if got, err := h.Epochs(context.Background(), nil, day, day); err != nil || len(got) != 1 || got[0].Number != 2 {
		t.Errorf("%v, %v", got, err)
	}
}
