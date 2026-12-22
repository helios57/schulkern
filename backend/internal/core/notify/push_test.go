package notify_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protowire"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The payload of a push names a device and a notice, whatever else a later version adds to it; anything else is refused.
func TestDecodePush(t *testing.T) {
	const device, notice = "01a29f00-fe4c-7966-8438-c78f7beb552d", "01a29f00-fe4c-7966-8438-c78f7beb552e"
	text := func(n protowire.Number, v string) []byte {
		return protowire.AppendString(protowire.AppendTag(nil, n, protowire.BytesType), v)
	}
	good := slices.Concat(text(1, device), text(2, notice), protowire.AppendVarint(protowire.AppendTag(nil, 3, protowire.VarintType), 7))
	if d, n, err := notify.DecodePush(good); err != nil || d != device || n != notice {
		t.Errorf("%q %q %v", d, n, err)
	}
	for what, b := range map[string][]byte{"nothing": nil, "no notice": text(1, device), "no ID": slices.Concat(text(1, device), text(2, "x")), "no tag": {0xff}, "cut off": good[:len(good)-1]} {
		if _, _, err := notify.DecodePush(b); err == nil {
			t.Errorf("%s is read", what)
		}
	}
}

// One reads one entry of the person's own list, and nothing for an ID that is not on it.
func TestReader_one(t *testing.T) {
	pool := testfx.NewPool(t)
	ctx := context.Background()
	rd := notify.NewReader(notify.NewRegistry())
	today := time.Date(2027, 1, 11, 0, 0, 0, 0, time.UTC)
	var user, id string
	if err := pool.QueryRow(ctx, `INSERT INTO notifications (user_id, created_at, category, kind, subject_kind, subject_id, payload, mail_state)
		SELECT user_id, $1, 'people', $2, 'ACCOUNT', user_id, '', 'IMMEDIATE' FROM users WHERE email = 'mirjam@example.ch' RETURNING user_id::text, notification_id::text`, today, notify.KindLanguageOff).Scan(&user, &id); err != nil {
		t.Fatal(err)
	}
	reader := authz.Subject{UserID: user, Roles: authz.RoleGuardian}
	if e, ok, err := rd.One(ctx, pool, reader, today, i18n.DeCH, id); err != nil || !ok || e.Kind != notify.KindLanguageOff || e.Read {
		t.Errorf("her entry: %+v %v %v", e, ok, err)
	}
	if _, ok, err := rd.One(ctx, pool, reader, today, i18n.DeCH, user); err != nil || ok {
		t.Errorf("no entry: %v %v", ok, err)
	}
	pool.Close()
	if _, _, err := rd.One(ctx, pool, reader, today, i18n.DeCH, id); err == nil {
		t.Error("without a database")
	}
	if topic, known := notify.NeutralTopic(i18n.En, "nobody.registered"); known || topic != "Change" {
		t.Errorf("a kind without a topic: %q %v", topic, known)
	}
}
