package auth_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	wsgrpc "github.com/helios57/NgGoRPC/wsgrpc/v2"
	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// The paired devices (slice 3A.5; UJ-11.S6, E26, E27).

func (f *fixture) pair(t *testing.T, code string) (string, error) {
	t.Helper()
	var id string
	err := pgx.BeginFunc(context.Background(), f.pool, func(tx pgx.Tx) (err error) {
		var by string
		if err := tx.QueryRow(context.Background(), `SELECT user_id::text FROM users ORDER BY user_id LIMIT 1`).Scan(&by); err != nil {
			return err
		}
		id, err = auth.PairDevice(context.Background(), tx, f.clock.Now(), code, "Küchentablet", "kitchen", by)
		return err
	})
	return id, err
}

func (f *fixture) one(t *testing.T, sql string) (v string) {
	t.Helper()
	if err := f.pool.QueryRow(context.Background(), sql).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestDevice_codePairingSessionAndEnd(t *testing.T) {
	ctx, f := context.Background(), setup(t)
	code, token, expires, err := f.svc.NewDeviceCode(ctx, "")
	if err != nil || len(code) != 8 || code[3] != '-' || !expires.Equal(f.clock.Now().Add(auth.DeviceCodeTTL)) {
		t.Fatalf("the code: %q until %v, %v", code, expires, err)
	}
	if _, _, waiting, err := f.svc.RefreshDevice(ctx, token); !errors.Is(err, auth.ErrNoSession) || !waiting {
		t.Errorf("before the pairing: waiting %v, %v", waiting, err)
	}
	if _, err := f.pair(t, "AAA-AAAA"); !errors.Is(err, auth.ErrDeviceCode) {
		t.Errorf("a wrong code: %v", err)
	}
	id, err := f.pair(t, " "+code[:3]+code[4:]+" ")
	if err != nil {
		t.Fatalf("the code without its hyphen: %v", err)
	}
	if _, err := f.pair(t, code); !errors.Is(err, auth.ErrDeviceCode) {
		t.Errorf("a used code: %v", err)
	}

	d, first, _, err := f.svc.RefreshDevice(ctx, token)
	if err != nil || d.DeviceID != id || d.Name != "Küchentablet" || d.Scope != "kitchen" || first.Refresh != token || first.RefreshExpires.Before(f.clock.Now().AddDate(0, 0, 89)) {
		t.Fatalf("the session: %+v, %+v, %v", d, first, err)
	}
	if again, second, _, err := f.svc.RefreshDevice(ctx, token); err != nil || again != d || second.Session != first.Session {
		t.Errorf("a second refresh at once hands out the same token: %v", err)
	}
	if got, err := f.svc.AuthenticateDevice(ctx, first.Session); err != nil || got != d {
		t.Errorf("the device of the token: %+v, %v", got, err)
	}
	// The server restarts: everything a pairing needs is in the database.
	restarted := auth.New(auth.Options{Pool: f.pool, Clock: f.clock, Log: quiet(), BaseURL: baseURL + "/", FieldKeys: f.keys})
	if got, tokens, _, err := restarted.RefreshDevice(ctx, token); err != nil || got != d || tokens.Session != first.Session {
		t.Errorf("after a restart: %+v, %v", got, err)
	}
	// It is nobody's session for everything a person has.
	if _, err := f.svc.Authenticate(ctx, first.Session); !errors.Is(err, auth.ErrNoSession) {
		t.Errorf("a person's session from a device's token: %v", err)
	}
	if _, _, err := f.svc.Refresh(ctx, token); !errors.Is(err, auth.ErrNoSession) {
		t.Errorf("a person's refresh from a device's token: %v", err)
	}

	// The ticket: once, with the device's claims, which are no role.
	ticket, err := f.svc.IssueDeviceTicket(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	claims, err := f.svc.Tickets().Redeem(ctx, ticket)
	if err != nil || claims.SessionID != id {
		t.Fatalf("the claims: %+v, %v", claims, err)
	}
	if scope, ok := auth.DeviceScope(claims); !ok || scope != "kitchen" {
		t.Errorf("the scope: %q, %v", scope, ok)
	}
	if _, ok := auth.DeviceScope(&wsgrpc.TicketClaims{Roles: []string{"TEACHER"}}); ok {
		t.Error("a teacher is a device")
	}
	if _, err := f.svc.Tickets().Redeem(ctx, ticket); !errors.Is(err, wsgrpc.ErrTicketInvalid) {
		t.Errorf("redeemed twice: %v", err)
	}
	late, err := f.svc.IssueDeviceTicket(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	f.clock.Advance(auth.TicketTTL)
	if _, err := f.svc.Tickets().Redeem(ctx, late); !errors.Is(err, wsgrpc.ErrTicketInvalid) {
		t.Errorf("an old ticket: %v", err)
	}

	// Used every day it stays paired; after 90 days without use it is over, on the day and not before.
	for range 100 {
		f.clock.Advance(24 * time.Hour)
		if _, _, _, err := f.svc.RefreshDevice(ctx, token); err != nil {
			t.Fatalf("a tablet that is used every day: %v", err)
		}
	}
	f.clock.Advance(90*24*time.Hour - time.Hour)
	if _, err := f.svc.DeviceByID(ctx, id); err != nil {
		t.Errorf("an hour before the end: %v", err)
	}
	f.clock.Advance(time.Hour)
	if _, _, waiting, err := f.svc.RefreshDevice(ctx, token); !errors.Is(err, auth.ErrNoSession) || waiting {
		t.Errorf("after 90 days: waiting %v, %v", waiting, err)
	}
	if _, err := f.svc.DeviceByID(ctx, id); !errors.Is(err, auth.ErrNoSession) {
		t.Errorf("its socket's principal: %v", err)
	}
	if _, err := f.svc.IssueDeviceTicket(ctx, d); !errors.Is(err, auth.ErrNoSession) {
		t.Errorf("a ticket for a device that ended: %v", err)
	}
}

func TestDevice_codesExpireAreReplacedAndCapped(t *testing.T) {
	ctx, f := context.Background(), setup(t)
	old, token, _, err := f.svc.NewDeviceCode(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	code, token, _, err := f.svc.NewDeviceCode(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.pair(t, old); !errors.Is(err, auth.ErrDeviceCode) {
		t.Errorf("the code before the new one: %v", err)
	}
	f.clock.Advance(auth.DeviceCodeTTL)
	if _, err := f.pair(t, code); !errors.Is(err, auth.ErrDeviceCode) {
		t.Errorf("after ten minutes: %v", err)
	}
	if _, _, waiting, err := f.svc.RefreshDevice(ctx, token); !errors.Is(err, auth.ErrNoSession) || waiting {
		t.Errorf("the tablet after ten minutes: waiting %v, %v", waiting, err)
	}
	if _, err := f.pool.Exec(ctx, `INSERT INTO device_codes (code_hash, refresh_hash, created_at, expires_at)
		SELECT sha256(('c' || g)::bytea), sha256(('r' || g)::bytea), $1::timestamptz, $1::timestamptz + interval '10 minutes' FROM generate_series(1, 4998) g`, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		if _, _, _, err := f.svc.NewDeviceCode(ctx, ""); err != nil {
			t.Fatalf("code %d: %v", i, err)
		}
	}
	if _, _, _, err := f.svc.NewDeviceCode(ctx, ""); !errors.Is(err, auth.ErrDeviceBusy) {
		t.Errorf("one more: %v", err)
	}
	if n := f.one(t, `SELECT count(*)::text FROM device_codes`); n != "5000" {
		t.Errorf("a refused code took the place of another: %s", n)
	}
	for _, bad := range []string{"", "x"} {
		if _, _, _, err := f.svc.RefreshDevice(ctx, bad); !errors.Is(err, auth.ErrNoSession) {
			t.Errorf("the token %q: %v", bad, err)
		}
		if _, err := f.svc.AuthenticateDevice(ctx, bad); !errors.Is(err, auth.ErrNoSession) {
			t.Errorf("the session %q: %v", bad, err)
		}
	}
}

// A tablet whose socket stays open for months is in use: noted once a day, and it stays paired. The cookie alone says whether it is paired.
func TestDevice_inUseWhileItsSocketLives(t *testing.T) {
	ctx, f := context.Background(), setup(t)
	code, token, _, err := f.svc.NewDeviceCode(auth.WithUserAgent(ctx, "Mozilla/5.0 (iPad; CPU OS 17_4) AppleWebKit/605.1.15 Version/17.4 Safari/604.1"), "")
	if err != nil {
		t.Fatal(err)
	}
	paired := func(token string) bool {
		t.Helper()
		ok, err := f.svc.DevicePaired(ctx, token)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if paired(token) || paired("") {
		t.Error("paired before the code was confirmed")
	}
	id, err := f.pair(t, code)
	if err != nil {
		t.Fatal(err)
	}
	if !paired(token) {
		t.Error("the pairing is not known")
	}
	if got := f.one(t, `SELECT device || ' ' || browser FROM device_pairings`); got != "IPAD SAFARI" {
		t.Errorf("what was paired: %q", got)
	}
	start := f.one(t, `SELECT last_seen_at::text FROM device_pairings`)
	for minute := range 60 {
		f.clock.Advance(time.Minute)
		if err := f.svc.TouchDevice(ctx, id); err != nil {
			t.Fatal(err)
		}
		if seen := f.one(t, `SELECT last_seen_at::text FROM device_pairings`); (seen != start) != (minute >= 59) {
			t.Fatalf("after %d minutes: last seen %s", minute+1, seen)
		}
	}
	for range 100 {
		f.clock.Advance(24 * time.Hour)
		if err := f.svc.TouchDevice(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	if !paired(token) {
		t.Error("a tablet that was on all the time has ended")
	}
	f.clock.Advance(90 * 24 * time.Hour)
	if paired(token) {
		t.Error("paired after 90 days without use")
	}
}

// Two admins type the same code at the same time: one pairing. Two refreshes at the same time: one token.
func TestDevice_atTheSameTime(t *testing.T) {
	ctx, f := context.Background(), setup(t)
	code, token, _, err := f.svc.NewDeviceCode(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	paired := make([]error, 4)
	for i := range paired {
		wg.Go(func() { _, paired[i] = f.pair(t, code) })
	}
	wg.Wait()
	ok := 0
	for _, err := range paired {
		if err == nil {
			ok++
		} else if !errors.Is(err, auth.ErrDeviceCode) {
			t.Error(err)
		}
	}
	if ok != 1 {
		t.Errorf("one code paired %d devices", ok)
	}
	sessions := make([]string, 4)
	for i := range sessions {
		wg.Go(func() {
			_, tokens, _, err := f.svc.RefreshDevice(ctx, token)
			if err != nil {
				t.Error(err)
			}
			sessions[i] = tokens.Session
		})
	}
	wg.Wait()
	for _, s := range sessions[1:] {
		if s != sessions[0] {
			t.Error("two refreshes at the same time return two tokens")
		}
	}
}

// A tablet that asks at the very moment somebody enters its code is waiting or paired, never without a code (UJ-11.S6).
func TestDevice_askedWhileItIsPaired(t *testing.T) {
	ctx, f := context.Background(), setup(t)
	for round := range 40 {
		code, token, _, err := f.svc.NewDeviceCode(ctx, "")
		if err != nil {
			t.Fatal(err)
		}
		paired := make(chan error, 1)
		go func() {
			_, err := f.pair(t, code)
			paired <- err
		}()
		for waiting := true; waiting; {
			if _, _, waiting, err = f.svc.RefreshDevice(ctx, token); err != nil && !waiting {
				t.Errorf("round %d: neither waiting nor paired: %v", round, err)
			}
		}
		if err := <-paired; err != nil {
			t.Fatal(err)
		}
	}
}

func TestDevice_databaseGone(t *testing.T) {
	f := setup(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	token := make([]byte, 43)
	for i := range token {
		token[i] = 'a'
	}
	if _, _, _, err := f.svc.NewDeviceCode(ctx, ""); err == nil {
		t.Error("NewDeviceCode")
	}
	if _, _, _, err := f.svc.RefreshDevice(ctx, string(token)); err == nil || errors.Is(err, auth.ErrNoSession) {
		t.Errorf("RefreshDevice: %v", err)
	}
	if _, err := f.svc.AuthenticateDevice(ctx, string(token)); err == nil || errors.Is(err, auth.ErrNoSession) {
		t.Errorf("AuthenticateDevice: %v", err)
	}
	if _, err := f.svc.IssueDeviceTicket(ctx, auth.DeviceSession{}); err == nil || errors.Is(err, auth.ErrNoSession) {
		t.Errorf("IssueDeviceTicket: %v", err)
	}
}

// A person's session on a paired tablet is short: each use moves its end, and only an idle one ends.
func TestDevice_aPersonsSessionOnIt(t *testing.T) {
	ctx, f := context.Background(), setup(t)
	code, token, _, err := f.svc.NewDeviceCode(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.pair(t, code); err != nil {
		t.Fatal(err)
	}
	id, tokens := f.identity(t, seed.Mirjam)
	if _, ok, err := f.svc.ShortenOnDevice(ctx, id.SessionID, "x"); ok || err != nil {
		t.Errorf("a browser that is no tablet: %v, %v", ok, err)
	}
	if minutes, ok, err := f.svc.ShortenOnDevice(ctx, id.SessionID, token); minutes != 15 || !ok || err != nil {
		t.Fatalf("on the tablet: %d, %v, %v", minutes, ok, err)
	}
	if _, ok, err := f.svc.ShortenOnDevice(ctx, id.SessionID, token); ok || err != nil {
		t.Errorf("twice: %v, %v", ok, err)
	}
	f.clock.Advance(14 * time.Minute)
	if got, next, err := f.svc.Refresh(ctx, tokens.Refresh); err != nil || got.IdleMinutes != 15 || !next.RefreshExpires.Equal(f.clock.Now().Add(15*time.Minute)) {
		t.Errorf("used after 14 minutes: %+v, %+v, %v", got, next, err)
	}
	f.clock.Advance(15 * time.Minute)
	if err := f.svc.EndIdle(ctx, id.SessionID); err != nil || f.count(t, `SELECT count(*) FROM auth_sessions WHERE session_id = $1::uuid`, id.SessionID) != 0 {
		t.Errorf("an idle session goes on: %v", err)
	}
	gone, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := f.svc.DevicePaired(gone, token); err == nil {
		t.Error("DevicePaired hides a database error")
	}
	if _, _, err := f.svc.ShortenOnDevice(gone, id.SessionID, token); err == nil {
		t.Error("ShortenOnDevice hides a database error")
	}
	if err := f.svc.EndIdle(gone, id.SessionID); err == nil {
		t.Error("EndIdle hides a database error")
	}
}
