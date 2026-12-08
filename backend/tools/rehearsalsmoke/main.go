// Command rehearsalsmoke is the smoke test of the manifest rehearsal (ci/rehearsal-inner.sh): the
// K2 login chain and the K4 live chain against the real image in the kind cluster, through its
// node ports, with the same client as the Go step tests (internal/testfx.Client).
//
//	REHEARSAL_URL=http://<node>:30080 REHEARSAL_ORIGIN=https://… REHEARSAL_MAILPIT=http://<node>:30025 \
//	go run ./tools/rehearsalsmoke install|restored
//
// install   the first admin's invitation is in Mailpit; she signs in, sets up her second factor,
//
//	and a feedback note arrives live on her open event stream;
//
// restored  after the full restore she signs in again and is asked for her (restored) second factor.
//
// Exit codes: 0 passed, 1 failed.
package main

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/testfx"
)

const admin = "admin@demo.schulkern.test"

// smokeT stands in for *testing.T outside a test: Fatal ends the program, Cleanup runs at the
// end. The embedded interface is nil; only the methods below are called by testfx.
type smokeT struct {
	testing.TB
	cleanups []func()
}

type failed struct{}

func (t *smokeT) Helper()                   {}
func (t *smokeT) Cleanup(f func())          { t.cleanups = append(t.cleanups, f) }
func (t *smokeT) Fatal(args ...any)         { fmt.Fprintln(os.Stderr, args...); panic(failed{}) }
func (t *smokeT) Fatalf(f string, a ...any) { fmt.Fprintf(os.Stderr, f+"\n", a...); panic(failed{}) }
func (t *smokeT) Errorf(f string, a ...any) { t.Fatalf(f, a...) }
func (t *smokeT) Logf(f string, a ...any)   { fmt.Printf(f+"\n", a...) }

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: rehearsalsmoke install|restored")
		os.Exit(1)
	}
	t := &smokeT{}
	code := 0
	func() {
		defer func() {
			for i := len(t.cleanups) - 1; i >= 0; i-- {
				t.cleanups[i]()
			}
			if r := recover(); r != nil {
				if _, ok := r.(failed); !ok {
					panic(r)
				}
				code = 1
			}
		}()
		run(t, os.Args[1])
	}()
	if code != 0 {
		fmt.Println("rehearsalsmoke: FAILED")
		os.Exit(code)
	}
	fmt.Println("rehearsalsmoke: " + os.Args[1] + " passed")
}

func run(t *smokeT, phase string) {
	base, origin, api := os.Getenv("REHEARSAL_URL"), os.Getenv("REHEARSAL_ORIGIN"), os.Getenv("REHEARSAL_MAILPIT")
	if base == "" || origin == "" || api == "" {
		t.Fatal("REHEARSAL_URL, REHEARSAL_ORIGIN and REHEARSAL_MAILPIT are required (ci/rehearsal-inner.sh sets them)")
	}
	c := testfx.NewClient(t, base, origin, api)
	testfx.EventuallyWithin(t, time.Minute, "/readyz answers 200", func() bool { return c.Status("/readyz") == 200 })
	switch phase {
	case "install":
		var mails []testfx.MailpitMessage
		testfx.EventuallyWithin(t, time.Minute, "the invitation is in Mailpit", func() bool {
			mails = c.MailTo(admin)
			return len(mails) > 0
		})
		if len(mails) != 1 {
			t.Fatalf("%d invitations, want 1", len(mails))
		}
		fmt.Println("UJ-12.S1: the first admin's invitation is in Mailpit")
		cookies := c.Confirm(c.MailText(mails[0].ID))
		if state := c.SessionState(cookies); state != "MFA_SETUP_REQUIRED" {
			t.Fatalf("the first admin signs in to %q", state)
		}
		c.SetUpSecondFactor(cookies)
		if state := c.SessionState(cookies); state != "FULL" {
			t.Fatalf("after the second factor: %q", state)
		}
		fmt.Println("K2: signed in with the link from Mailpit, second factor set up: FULL")
		rpc := c.Socket(cookies)
		stream := testfx.Subscribe(t, rpc)
		send := c.Socket(cookies)
		code, msg, item := testfx.SendFeedback(t, send, "Probelauf: alles da")
		if code != 0 {
			t.Fatalf("Send: %d %s", code, msg)
		}
		if got := testfx.NextEvents(t, rpc, stream); len(got) != 1 || got[0].EntityId != item.Id {
			t.Fatalf("live events: %+v", got)
		}
		fmt.Println("K4: the feedback note arrived live on the open event stream")
	case "restored":
		cookies := c.SignIn(admin)
		if state := c.SessionState(cookies); state != "MFA_REQUIRED" {
			t.Fatalf("after the restore the admin signs in to %q, want MFA_REQUIRED (her second factor is restored)", state)
		}
		fmt.Println("after the restore: the admin signs in and her second factor is asked for (restored data)")
	default:
		t.Fatalf("phase %q: install or restored", phase)
	}
}
