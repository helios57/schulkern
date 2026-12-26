package testfx

import (
	"context"
	"testing"

	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/notify"
)

// A test takes away its own mail alone: the tag of another one may begin with the same characters.
func TestForgetMail_onlyTheOwnTag(t *testing.T) {
	const nora = "nora.keller@example.ch"
	fake := clocktest.NewFakeClock(FixtureStart())
	own, other := NewMailbox(t, fake), NewMailbox(t, fake)
	longer := &Mailbox{tag: own.tag + "f", api: own.api, smtp: own.smtp}
	t.Cleanup(func() { _ = ForgetMail(longer.api, longer.tag) })
	boxes := map[string]*Mailbox{"own": own, "other": other, "longer": longer}
	for name, box := range boxes {
		if err := box.Send(context.Background(), notify.Message{To: []string{nora}, Subject: name, Text: name}); err != nil {
			t.Fatal(err)
		}
		if got := box.To(t, nora); len(got) != 1 || got[0].Subject != name {
			t.Fatalf("%s: %+v before anything is deleted", name, got)
		}
	}
	if err := ForgetMail(own.api, own.tag); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]int{"own": 0, "other": 1, "longer": 1} {
		if got := boxes[name].To(t, nora); len(got) != want {
			t.Errorf("%s: %d messages, want %d", name, len(got), want)
		}
	}
}
