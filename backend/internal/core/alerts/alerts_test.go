package alerts_test

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/alerts"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// An alarm about a value goes out once a day however often the value is met, one about the log once a day per episode; a mail once a day for each recipient. The
// payload is read back as it was written.
func TestRaise(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool, now := testfx.NewPool(t), testfx.FixtureStart()
	broken := alerts.Alarm{Kind: alerts.ChainBroken, Entry: 7, Episode: "a"}
	other := alerts.Alarm{Kind: alerts.ChainBroken, Entry: 7, Episode: "b"}
	restored := alerts.Alarm{Kind: alerts.LogRestored, Entry: 9, Episode: "restored", Detail: "Reto Keller · 20270110T020000 · 5–8"}
	for _, a := range []struct {
		at time.Time
		a  alerts.Alarm
	}{
		{now, alerts.Alarm{Kind: alerts.KeyUnavailable, Entry: 3}}, {now.Add(time.Hour), alerts.Alarm{Kind: alerts.KeyUnavailable, Entry: 4}},
		{now.AddDate(0, 0, 1), alerts.Alarm{Kind: alerts.KeyUnavailable, Entry: 6}}, {now, alerts.Alarm{Kind: alerts.AADFailure, Entry: 5}},
		{now, broken}, {now.Add(time.Hour), broken}, {now.AddDate(0, 0, 1), broken}, {now, other}, {now, restored},
	} {
		if err := alerts.Raise(ctx, pool, a.at, a.a); err != nil {
			t.Fatal(err)
		}
	}
	read := func(kind string) (out []string) {
		t.Helper()
		rows, err := pool.Query(ctx, `SELECT payload FROM background_jobs WHERE kind = $1 ORDER BY payload`, kind)
		if err != nil {
			t.Fatal(err)
		}
		var p []byte
		if _, err := pgx.ForEachRow(rows, []any{&p}, func() error {
			a, err := alerts.Parse(p)
			out = append(out, fmt.Sprintf("%s %d %s %s %s", a.Kind, a.Entry, a.Episode, a.To, a.Detail))
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return out
	}
	want := []string{"AuditChainBroken 7 a  ", "AuditChainBroken 7 a  ", "AuditChainBroken 7 b  ", "AuditLogRestored 9 restored  Reto Keller · 20270110T020000 · 5–8",
		"CiphertextAADFailure 5   ", "CiphertextKeyUnavailable 3   ", "CiphertextKeyUnavailable 6   "}
	if got := read(alerts.Job); !slices.Equal(got, want) {
		t.Errorf("the alarms:\n%q\nwant\n%q", got, want)
	}
	for _, at := range []time.Time{now, now.Add(time.Hour), now.AddDate(0, 0, 1)} {
		for _, who := range []string{alerts.Operator, "marc"} {
			if err := alerts.Send(ctx, pool, at, restored, who); err != nil {
				t.Fatal(err)
			}
		}
	}
	if got := read(alerts.Mail); len(got) != 4 || got[0] != "AuditLogRestored 9 restored marc Reto Keller · 20270110T020000 · 5–8" {
		t.Errorf("one mail a day for each of the two: %q", got)
	}
	for _, bad := range []string{"", "AuditChainBroken 7", "AuditChainBroken\nx\n\n\n"} {
		if _, err := alerts.Parse([]byte(bad)); err == nil {
			t.Errorf("%q was read as an alarm", bad)
		}
	}
}
